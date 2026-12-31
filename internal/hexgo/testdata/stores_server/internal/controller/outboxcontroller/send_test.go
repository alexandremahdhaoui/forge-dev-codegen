// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package outboxcontroller_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"example.org/stores/internal/adapter/observabilityadapter"
	"example.org/stores/internal/adapter/storeadapter"
	"example.org/stores/internal/controller/outboxcontroller"
	"example.org/stores/internal/types/observabilitytypes"
	"example.org/stores/internal/types/outboxtypes"
	"example.org/stores/internal/types/storestypes"
)

const (
	shortPause = 5 * time.Second
	hour       = time.Hour
)

var start = time.Date(2026, time.December, 31, 12, 0, 0, 0, time.UTC)

type collector struct {
	received []string
	calls    []int
	counted  []float64
	answer   func(events []observabilitytypes.Event) error
}

func (c *collector) Measure(_ context.Context, measurement observabilitytypes.Measurement) error {
	if measurement.Name != "outbox.events" || measurement.Unit != "{event}" || measurement.Instrument != observabilitytypes.UpDownCounter {
		return fmt.Errorf("the measurement %+v is another one", measurement)
	}

	c.counted = append(c.counted, measurement.Value)

	return nil
}

func (*collector) Trace(context.Context, observabilitytypes.Span) error { return nil }

func (*collector) Close() error { return nil }

func (c *collector) SendEvents(_ context.Context, events []observabilitytypes.Event) error {
	c.calls = append(c.calls, len(events))

	if err := c.answer(events); err != nil {
		return err
	}

	for _, event := range events {
		c.received = append(c.received, objectOf(event))
	}

	return nil
}

func objectOf(event observabilitytypes.Event) string {
	_, rest, _ := strings.Cut(event.Text, `"objectId":"`)
	object, _, _ := strings.Cut(rest, `"`)

	return object
}

func accepts([]observabilitytypes.Event) error { return nil }

func fails(retryAfter time.Duration) func([]observabilitytypes.Event) error {
	return func([]observabilitytypes.Event) error {
		return &observabilityadapter.UnsentEvents{RetryAfter: retryAfter, Cause: errors.New("status 503")}
	}
}

func refuses(objects ...string) func([]observabilitytypes.Event) error {
	return func(events []observabilitytypes.Event) error {
		if slices.ContainsFunc(events, func(event observabilitytypes.Event) bool { return slices.Contains(objects, objectOf(event)) }) {
			return &observabilityadapter.UnsentEvents{IsRefused: true, Cause: errors.New("status 400")}
		}

		return nil
	}
}

type program struct {
	path       string
	guests     storeadapter.GuestStore
	other      *sql.DB
	collector  *collector
	controller outboxcontroller.Controller
}

func startProgram(t *testing.T) program {
	t.Helper()

	path := filepath.Join(t.TempDir(), "hotel.db")
	databases := storeadapter.NewSqliteDatabases()
	guests, err := storeadapter.NewGuestStoreSqlite(t.Context(), storeadapter.GuestStoreSqliteConfig{Path: path}, databases)
	done(t, err)

	outboxes, err := databases.Outboxes(t.Context())
	done(t, err)
	same(t, len(outboxes), 1)

	other, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	done(t, err)
	t.Cleanup(func() { _ = other.Close() })

	to := &collector{answer: accepts}

	return program{
		path: outboxes[0].File(), guests: guests, other: other, collector: to,
		controller: outboxcontroller.New(outboxcontroller.ControllerPorts{Observability: to, Outbox: outboxes[0]}),
	}
}

func (p program) add(t *testing.T, names ...string) {
	t.Helper()

	for _, name := range names {
		done(t, p.guests.Put(t.Context(), storestypes.Guest{Id: name, Name: name}))
	}
}

func (p program) addAtOnce(t *testing.T, names []string) {
	t.Helper()

	p.run(t, "INSERT INTO outbox (id, event) SELECT value, json_object('time', '2026-12-31T11:00:00.000Z', 'objectId', value) FROM json_each('[\""+strings.Join(names, `","`)+"\"]')")
}

func (p program) run(t *testing.T, statement string) {
	t.Helper()

	_, err := p.other.ExecContext(t.Context(), statement)
	done(t, err)
}

func (p program) count(t *testing.T, condition string) int {
	t.Helper()

	var count int

	done(t, p.other.QueryRowContext(t.Context(), "SELECT count(*) FROM outbox WHERE "+condition).Scan(&count))

	return count
}

func (p program) oldest(t *testing.T) string {
	t.Helper()

	var oldest string

	done(t, p.other.QueryRowContext(t.Context(), "SELECT event ->> 'time' FROM outbox WHERE confirmedAt IS NULL ORDER BY position").Scan(&oldest))

	return oldest
}

func (p program) sends(t *testing.T, now time.Time, pause time.Duration, lines ...outboxtypes.Line) {
	t.Helper()

	round := p.controller.Send(t.Context(), now)
	same(t, round.Pause, pause)

	if len(lines) > 0 || len(round.Lines) > 0 {
		same(t, round.Lines, lines)
	}
}

func done(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func same(t *testing.T, got, want any) {
	t.Helper()

	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func names(count int) []string {
	all := make([]string, 0, count)
	for number := range count {
		all = append(all, fmt.Sprintf("guest-%04d", number))
	}

	return all
}

func (p program) failure(waiting int, oldest string) outboxtypes.Line {
	return outboxtypes.Line{IsError: true, Text: fmt.Sprintf(
		"the events of %q wait, because this failed: sending the events: status 503. %d events wait, and the oldest one is from %s. The program tries again and deletes no event before a confirmation",
		p.path, waiting, oldest,
	)}
}

func (p program) refusal(t *testing.T, count int, object string) outboxtypes.Line {
	t.Helper()

	var id string

	done(t, p.other.QueryRowContext(t.Context(), "SELECT id FROM outbox WHERE event ->> 'objectId' = ?1", object).Scan(&id))

	return outboxtypes.Line{IsError: true, Text: fmt.Sprintf(
		"%d events of %q got refused, and the first one has the id %q: sending the events: status 400. They stay in the table outbox, and the program sends them again within one hour and after each start",
		count, p.path, id,
	)}
}

func TestEveryEventIsSentOnceInItsOrderAndStaysOneDay(t *testing.T) {
	p, wanted := startProgram(t), names(600)
	p.addAtOnce(t, wanted)

	p.sends(t, start, 0)
	p.sends(t, start, shortPause)
	p.sends(t, start.Add(shortPause), shortPause)

	same(t, p.collector.received, wanted)
	same(t, p.collector.calls, []int{512, 88})
	same(t, p.count(t, "confirmedAt IS NOT NULL"), 600)

	p.run(t, "UPDATE outbox SET confirmedAt = strftime('%Y-%m-%dT%H:%M:%fZ', 'now', '-23 hours') WHERE position <= 300")
	p.run(t, "UPDATE outbox SET confirmedAt = strftime('%Y-%m-%dT%H:%M:%fZ', 'now', '-25 hours') WHERE position <= 200")
	p.sends(t, start.Add(2*shortPause), shortPause)
	same(t, p.count(t, "true"), 400)
	same(t, p.count(t, "position <= 200"), 0)
}

func TestThePausesGrowDuringAFailureAndNoEventIsLost(t *testing.T) {
	p := startProgram(t)
	p.add(t, "ada", "bob")
	p.collector.answer = fails(0)
	oldest, now := p.oldest(t), start

	p.sends(t, now, shortPause, p.failure(2, oldest))

	for _, seconds := range []int{10, 20, 40, 60, 60} {
		p.sends(t, now, time.Duration(seconds)*time.Second)
	}

	p.add(t, "eve")
	p.sends(t, now.Add(hour), time.Minute, p.failure(3, oldest))
	p.sends(t, now.Add(hour+time.Minute), time.Minute)
	same(t, len(p.collector.received), 0)

	p.collector.answer = accepts
	p.sends(t, now.Add(2*hour), shortPause, outboxtypes.Line{Text: fmt.Sprintf("sending the events of %q works again. No event waits.", p.path)})
	p.sends(t, now.Add(2*hour), shortPause)
	same(t, p.collector.received, []string{"ada", "bob", "eve"})
	same(t, p.collector.counted, []float64{2, 1, -3})

	p.add(t, "kim")
	p.collector.answer = fails(0)
	p.sends(t, now.Add(2*hour), shortPause, p.failure(1, p.oldest(t)))
}

func TestTheProgramWaitsAsLongAsTheCollectorWantsAndAtMostOneHour(t *testing.T) {
	for wanted, pause := range map[time.Duration]time.Duration{time.Second: shortPause, 90 * time.Second: 90 * time.Second, 5 * hour: hour} {
		p := startProgram(t)
		p.add(t, "ada")
		p.collector.answer = fails(wanted)
		p.sends(t, start, pause, p.failure(1, p.oldest(t)))
	}
}

func TestOneRefusedEventStopsNoOtherEvent(t *testing.T) {
	p := startProgram(t)
	p.add(t, "ada", "bob", "eve")
	p.collector.answer = refuses("bob")

	p.sends(t, start, shortPause, p.refusal(t, 1, "bob"))
	same(t, p.collector.received, []string{"ada", "eve"})
	same(t, p.collector.calls, []int{3, 1, 1, 1})
	same(t, p.count(t, "confirmedAt IS NULL"), 1)

	p.add(t, "kim")
	p.sends(t, start.Add(hour-time.Second), shortPause)
	same(t, p.collector.received, []string{"ada", "eve", "kim"})

	p.sends(t, start.Add(hour), shortPause, p.refusal(t, 1, "bob"))

	p.collector.answer = accepts
	p.sends(t, start.Add(2*hour), shortPause)
	same(t, p.collector.received, []string{"ada", "eve", "kim", "bob"})
	same(t, p.count(t, "confirmedAt IS NULL"), 0)
}

func TestALaterRefusalPostponesNoEarlierOne(t *testing.T) {
	p := startProgram(t)
	p.add(t, "bob")
	p.collector.answer = refuses("bob", "eve")
	p.sends(t, start, shortPause, p.refusal(t, 1, "bob"))

	p.add(t, "eve")
	p.sends(t, start.Add(50*time.Minute), shortPause, p.refusal(t, 1, "eve"))
	p.sends(t, start.Add(59*time.Minute), shortPause)

	p.collector.answer = accepts
	p.sends(t, start.Add(hour), shortPause)
	same(t, p.collector.received, []string{"bob", "eve"})
}

func TestACollectorThatRefusesEverythingGetsNoFloodOfCalls(t *testing.T) {
	p, everyone := startProgram(t), names(600)
	p.addAtOnce(t, everyone)
	p.collector.answer = refuses(everyone...)

	p.sends(t, start, shortPause, p.refusal(t, 512, everyone[0]))
	p.sends(t, start.Add(shortPause), shortPause, p.refusal(t, 88, everyone[512]))
	p.sends(t, start.Add(2*shortPause), shortPause)
	same(t, len(p.collector.calls), 1+512+1+88)
	same(t, p.count(t, "confirmedAt IS NULL"), 600)
}

func TestAFailureInTheMiddleOfSingleEventsKeepsTheConfirmedOnes(t *testing.T) {
	p := startProgram(t)
	p.addAtOnce(t, []string{"ada", "bob", "eve", "kim"})
	p.collector.answer = func(events []observabilitytypes.Event) error {
		if len(events) == 1 && objectOf(events[0]) == "eve" {
			return fails(0)(events)
		}

		return refuses("bob")(events)
	}

	refused := p.refusal(t, 1, "bob")
	p.sends(t, start, shortPause, refused, p.failure(3, p.oldest(t)))
	same(t, p.collector.received, []string{"ada"})

	p.collector.answer = accepts
	p.sends(t, start.Add(shortPause), shortPause, outboxtypes.Line{Text: fmt.Sprintf(
		"sending the events of %q works again. 1 events wait, and the oldest one is from %s.", p.path, p.oldest(t),
	)})
	same(t, p.collector.received, []string{"ada", "eve", "kim"})
}

func TestAPersonCanSendConfirmedEventsASecondTime(t *testing.T) {
	p := startProgram(t)
	p.add(t, "ada", "bob")
	p.sends(t, start, shortPause)
	p.run(t, "UPDATE outbox SET confirmedAt = NULL WHERE confirmedAt > '2026-12-31T13:00:00.000Z' OR event ->> 'objectId' = 'ada'")
	p.sends(t, start.Add(shortPause), shortPause)
	same(t, p.collector.received[:3], []string{"ada", "bob", "ada"})
}

func TestTheMetricOfAProgramWithoutEventsIsZero(t *testing.T) {
	p := startProgram(t)
	p.sends(t, start, shortPause)
	p.sends(t, start.Add(shortPause), shortPause)
	same(t, p.collector.counted, []float64{0})
}

func TestTheStopNamesTheNumberOfEventsThatWait(t *testing.T) {
	p := startProgram(t)
	same(t, len(p.controller.Rest(t.Context())), 0)

	p.add(t, "ada", "bob")
	same(t, p.controller.Rest(t.Context()), []outboxtypes.Line{{
		Text: fmt.Sprintf("the program stops before it sent all events of %q. 2 events wait, and the oldest one is from %s. The next start sends them", p.path, p.oldest(t)),
	}})
}

func TestARowThatIsNoJSONReachesTheCollectorAsAText(t *testing.T) {
	p := startProgram(t)
	p.run(t, "INSERT INTO outbox (id, event) VALUES ('broken', 'no \"json\"'), ('empty', '{ }')")

	texts, times := []string{}, []int64{}
	p.collector.answer = func(events []observabilitytypes.Event) error {
		for _, event := range events {
			texts, times = append(texts, event.ID+" "+event.Text), append(times, event.Time.UnixMilli())
		}

		return nil
	}
	p.sends(t, start, shortPause)
	same(t, texts, []string{`broken "no \"json\""`, "empty {}"})
	same(t, times, []int64{0, 0})
}

func TestEachFileHasOneOutboxAndATableOfAnOlderVersionIsRefused(t *testing.T) {
	directory := t.TempDir()
	hotel, records, databases := filepath.Join(directory, "hotel.db"), filepath.Join(directory, "records.db"), storeadapter.NewSqliteDatabases()

	_, err := storeadapter.NewGuestStoreSqlite(t.Context(), storeadapter.GuestStoreSqliteConfig{Path: hotel}, databases)
	done(t, err)
	_, err = storeadapter.NewStayStoreSqlite(t.Context(), storeadapter.StayStoreSqliteConfig{Path: hotel}, databases, func(context.Context, string, storestypes.Stay) error { return nil })
	done(t, err)
	_, err = storeadapter.NewOrderStoreSqlite(t.Context(), storeadapter.OrderStoreSqliteConfig{Path: records}, databases)
	done(t, err)

	outboxes, err := databases.Outboxes(t.Context())
	done(t, err)
	same(t, len(outboxes), 2)

	other, err := sql.Open("sqlite", hotel)
	done(t, err)
	_, err = other.ExecContext(t.Context(), "DROP TABLE outbox; CREATE TABLE outbox (position INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL UNIQUE, event TEXT NOT NULL)")
	done(t, errors.Join(err, other.Close()))

	_, err = databases.Outboxes(t.Context())
	if err == nil || !strings.Contains(err.Error(), "preparing the table outbox of the sqlite file ") || !strings.Contains(err.Error(), "confirmedAt") {
		t.Errorf("a table without the column confirmedAt gives %v", err)
	}
}
