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

package restgo_test

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/collectorgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/collectortest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	idsOfTheEvents     = "SELECT id FROM outbox ORDER BY position"
	idsOfWaitingEvents = "SELECT id FROM outbox WHERE confirmedAt IS NULL ORDER BY position"
	objectsOfTheEvents = "SELECT event ->> 'objectId' FROM outbox ORDER BY position"

	addressOfTheRealCollector = "127.0.0.1:24318"

	idOfACrash   = "crash"
	textOfACrash = "the sender crashes"
)

var (
	fewestEvents  = flag.Int("events", 300, "how many events the kill test saves at least in each language")
	realCollector = flag.Bool("collector", false, "the kill test starts the real collector with the settings of collector-gen and kills it too")
)

type collectorOfEvents struct {
	*httptest.Server
	lock  sync.Mutex
	calls int
	times map[string]int
}

func newCollectorOfEvents(t *testing.T, answer func(call int, w http.ResponseWriter, keep func())) *collectorOfEvents {
	t.Helper()

	c := &collectorOfEvents{times: map[string]int{}}
	c.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/logs" {
			w.Header().Set("Content-Type", "application/x-protobuf")

			return
		}

		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}

		c.lock.Lock()
		c.calls++
		call := c.calls
		c.lock.Unlock()

		w.Header().Set("Content-Type", "application/json")
		answer(call, w, func() { c.keep(t, body) })
	}))
	t.Cleanup(c.Close)

	return c
}

func (c *collectorOfEvents) keep(t *testing.T, body []byte) {
	t.Helper()

	var sent struct {
		ResourceLogs []struct {
			ScopeLogs []struct {
				LogRecords []struct {
					Attributes []struct {
						Key   string
						Value struct{ StringValue string }
					}
				}
			}
		}
	}

	if err := json.Unmarshal(body, &sent); err != nil {
		t.Errorf("the collector received no JSON: %v", err)
	}

	c.lock.Lock()
	defer c.lock.Unlock()

	for _, resource := range sent.ResourceLogs {
		for _, scope := range resource.ScopeLogs {
			for _, record := range scope.LogRecords {
				for _, attribute := range record.Attributes {
					if attribute.Key == "log.record.uid" {
						c.times[attribute.Value.StringValue]++
					}
				}
			}
		}
	}
}

func (c *collectorOfEvents) received() map[string]int {
	c.lock.Lock()
	defer c.lock.Unlock()

	times := map[string]int{}
	for id, count := range c.times {
		times[id] = count
	}

	return times
}

func confirms(_ int, w http.ResponseWriter, keep func()) {
	keep()

	_, _ = io.WriteString(w, `{"partialSuccess":{}}`)
}

func diesOften(call int, w http.ResponseWriter, keep func()) {
	switch call % 5 {
	case 1:
		panic(http.ErrAbortHandler)
	case 2:
		keep()
		panic(http.ErrAbortHandler)
	case 3:
		w.WriteHeader(http.StatusServiceUnavailable)
	default:
		confirms(call, w, keep)
	}
}

func rowsOf(t *testing.T, printer, database, query string) []string {
	t.Helper()

	out, err := exec.Command(printer, database, query).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", query, err, out)
	}

	return strings.Fields(string(out))
}

func (p *program) startWithEvents(t *testing.T, database, url string, more ...string) {
	t.Helper()

	p.start(t, append([]string{
		"--notes-storage=sqlite", "--notes-storage-sqlite-path=" + database, "--observability=observability_collector", "--observability-collector-url=" + url,
	}, more...)...)
}

func isSaved(address, text string) bool {
	connection, err := net.Dial("tcp", address)
	if err != nil {
		return false
	}

	defer func() { _ = connection.Close() }()

	if err := connection.SetDeadline(time.Now().Add(longestAnswer)); err != nil {
		return false
	}

	if _, err := io.WriteString(connection, request("POST", "/notes", `{"links":{},"text":"`+text+`","tone":"calm"}`)); err != nil {
		return false
	}

	status, err := bufio.NewReader(connection).ReadString('\n')

	return err == nil && strings.HasPrefix(status, "HTTP/1.1 201 ")
}

func (p *program) save(t *testing.T, texts ...string) {
	t.Helper()

	for _, text := range texts {
		if !isSaved(p.notes, text) {
			t.Fatalf("the %s server does not save %q\n%s", p.language, text, p.printed(t))
		}
	}
}

func (p *program) saveUntilItDies(life int) []string {
	const writers = 4

	var (
		saved  = make([][]string, writers)
		number atomic.Int64
		all    sync.WaitGroup
	)

	for writer := range writers {
		all.Go(func() {
			for {
				text := fmt.Sprintf("event-%d-%d", life, number.Add(1))
				if !isSaved(p.notes, text) {
					return
				}

				saved[writer] = append(saved[writer], text)
			}
		})
	}

	all.Wait()

	return slices.Concat(saved...)
}

func noDeathLosesAnEvent(t *testing.T, inGo, inRust *program, printer string) {
	t.Helper()

	for _, p := range []*program{inGo, inRust} {
		t.Run(p.language, func(t *testing.T) {
			if *realCollector {
				noDeathOfTheProgramLosesAnEvent(t, p, printer, *fewestEvents, "http://"+addressOfTheRealCollector, killTheRealCollectorAgainAndAgain(t))

				return
			}

			collector := newCollectorOfEvents(t, diesOften)
			noDeathOfTheProgramLosesAnEvent(t, p, printer, *fewestEvents, collector.URL, collector.received)
		})
	}
}

func killTheRealCollectorAgainAndAgain(t *testing.T) (received func() map[string]int) {
	t.Helper()

	const (
		longestLife  = 2500 * time.Millisecond
		longestDrain = time.Minute
	)

	program, directory := collectortest.Program(t), t.TempDir()
	store, holds := newStoreThatIsOftenAway(t)

	settings := must(collectorgen.Read(map[string]any{
		"addr":      addressOfTheRealCollector,
		"directory": directory,
		"exporters": []any{map[string]any{"name": "fast-store", "url": store, "signals": []any{collectorgen.Events, collectorgen.Metrics, collectorgen.Traces}}},
	}))
	for _, file := range must(collectorgen.Generate(settings)) {
		programtest.Write(t, directory, file.Path, file.Content)
	}

	stop, deaths := make(chan struct{}), make(chan int, 1)

	go func() {
		count := 0
		defer func() { deaths <- count }()

		for isRunning := true; isRunning; {
			collector := exec.Command(program, "--config="+filepath.Join(directory, collectorgen.CollectorFile), "--set=service.telemetry.metrics.level=none")
			if err := collector.Start(); err != nil {
				t.Errorf("starting the collector: %v", err)

				return
			}

			select {
			case <-stop:
				isRunning = false
			case <-time.After(longestLife):
				count++
			}

			_ = collector.Process.Kill()
			_ = collector.Wait()
		}
	}()

	return func() map[string]int {
		kept := &collectorOfEvents{times: map[string]int{}}

		for _, file := range must(filepath.Glob(filepath.Join(directory, "events", "*.jsonl"))) {
			for line := range strings.Lines(string(must(os.ReadFile(file)))) {
				if json.Valid([]byte(line)) {
					kept.keep(t, []byte(line))
				}
			}
		}

		times := kept.received()
		missing := slices.Collect(maps.Keys(times))

		for end := time.Now().Add(longestDrain); len(missing) > 0 && time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			missing = slices.DeleteFunc(missing, holds)
		}

		if len(missing) > 0 {
			t.Errorf("the store never received %d of %d events, for example %s", len(missing), len(times), missing[0])
		}

		close(stop)
		t.Logf("the collector died %d times, and the store holds %d events", <-deaths, len(times)-len(missing))

		return times
	}
}

func newStoreThatIsOftenAway(t *testing.T) (url string, holds func(id string) bool) {
	t.Helper()

	var (
		lock  sync.Mutex
		calls int
		texts strings.Builder
	)

	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lock.Lock()
		defer lock.Unlock()

		if calls++; calls%3 == 0 {
			w.WriteHeader(http.StatusServiceUnavailable)

			return
		}

		if text, err := gzip.NewReader(r.Body); err == nil {
			_, _ = io.Copy(&texts, text)
		}
	}))
	t.Cleanup(store.Close)

	return store.URL, func(id string) bool {
		lock.Lock()
		defer lock.Unlock()

		return strings.Contains(texts.String(), id)
	}
}

func noDeathOfTheProgramLosesAnEvent(t *testing.T, p *program, printer string, fewestEvents int, url string, received func() map[string]int) {
	t.Helper()

	const (
		fewestDeaths = 20
		shortestLife = 100 * time.Millisecond
		spreadOfLife = 600 * time.Millisecond
		longestDrain = 2 * time.Minute
	)

	database, saved, life := filepath.Join(t.TempDir(), "notes.db"), []string{}, 0

	for ; life < fewestDeaths || len(saved) < fewestEvents; life++ {
		p.startWithEvents(t, database, url)

		process := p.process
		time.AfterFunc(shortestLife+rand.N(spreadOfLife), func() { _ = process.Kill() })

		saved = append(saved, p.saveUntilItDies(life)...)
		_, _ = process.Wait()
	}

	p.startWithEvents(t, database, url)

	waiting := rowsOf(t, printer, database, idsOfWaitingEvents)
	atTheLastStart := len(waiting)

	for end := time.Now().Add(longestDrain); len(waiting) > 0 && time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		waiting = rowsOf(t, printer, database, idsOfWaitingEvents)
	}

	p.end(t)

	if len(waiting) > 0 {
		t.Errorf("%d events still wait", len(waiting))
	}

	times, twice := received(), 0
	held := rowsOf(t, printer, database, idsOfTheEvents)

	lost := slices.DeleteFunc(slices.Clone(held), func(id string) bool { return times[id] > 0 })
	if len(lost) > 0 {
		t.Errorf("the collector never received %d of %d events, for example %s", len(lost), len(held), lost[0])
	}

	if len(times) != len(held) {
		t.Errorf("the collector received %d events, and the table holds %d", len(times), len(held))
	}

	for _, count := range times {
		if count > 1 {
			twice++
		}
	}

	objects := map[string]bool{}
	for _, object := range rowsOf(t, printer, database, objectsOfTheEvents) {
		objects[object] = true
	}

	for _, text := range saved {
		if !objects[guest+"-"+text] {
			t.Errorf("the saved note %s has no event", text)
		}
	}

	t.Logf("%s: %d deaths, %d answers with 201, %d events, %d of them waited at the last start and %d arrived more than once", p.language, life, len(saved), len(held), atTheLastStart, twice)
}

func aStopSendsTheLastEvents(t *testing.T, inGo, inRust *program, printer string) {
	t.Helper()

	for _, p := range []*program{inGo, inRust} {
		arrived, answers := make(chan struct{}), make(chan struct{})
		collector := newCollectorOfEvents(t, func(call int, w http.ResponseWriter, keep func()) {
			if call == 1 {
				close(arrived)
				<-answers
			}

			confirms(call, w, keep)
		})
		database := filepath.Join(t.TempDir(), "notes.db")

		p.startWithEvents(t, database, collector.URL)
		p.save(t, "first")
		<-arrived
		p.save(t, "second", "third")
		p.askToEnd(t)
		time.Sleep(500 * time.Millisecond)
		close(answers)

		if log := p.ended(t); strings.Contains(log, "events") {
			t.Errorf("the log of the %s server names events\n%s", p.language, log)
		}

		if held, times := rowsOf(t, printer, database, idsOfTheEvents), collector.received(); len(held) != 3 || len(times) != 3 {
			t.Errorf("the %s server saved %d events and sent %d", p.language, len(held), len(times))
		}

		if waiting := rowsOf(t, printer, database, idsOfWaitingEvents); len(waiting) > 0 {
			t.Errorf("%d events of the %s server wait after the stop", len(waiting), p.language)
		}
	}
}

func aCrashOfTheSenderEndsTheProgram(t *testing.T, inGo, inRust *program, printer string) {
	t.Helper()

	for _, p := range []*program{inGo, inRust} {
		database := filepath.Join(t.TempDir(), "notes.db")
		p.startWithEvents(t, database, newCollectorOfEvents(t, confirms).URL)
		rowsOf(t, printer, database, "INSERT INTO outbox (id, event) VALUES ('"+idOfACrash+"', '{}') RETURNING id")

		timer := time.AfterFunc(longestEnd, func() { _ = p.process.Kill() })

		state, err := p.process.Wait()
		if timer.Stop(); err != nil || state.ExitCode() != 1 {
			t.Errorf("a crash of the sender ends the %s server with %v and %v, want the exit code 1", p.language, state, err)
		}

		if log := p.printed(t); strings.Count(log, textOfACrash) != 1 {
			t.Errorf("the log of the %s server does not name the crash once\n%s", p.language, log)
		}
	}
}

func aStopNamesTheEventsThatWait(t *testing.T, inGo, inRust *program, printer string) {
	t.Helper()

	const (
		timeLimit   = 5 * time.Second
		longestStop = 14 * time.Second
	)

	path, moment := regexp.MustCompile(`"[^"]*notes\.db"`), regexp.MustCompile(`\d{4}-\d\d-\d\dT[\d:.]+Z`)
	silent, logs := "http://"+programtest.SilentServer(t), []string{}

	for _, p := range []*program{inGo, inRust} {
		database := filepath.Join(t.TempDir(), "notes.db")

		p.startWithEvents(t, database, silent, "--observability-collector-default-operation-time-limit="+timeLimit.String())
		p.save(t, "first", "second")

		stream := eventsOf(t, p.notes)
		asked := time.Now()
		log := p.end(t)
		took := time.Since(asked)
		_ = stream.Body.Close()

		if t.Logf("the %s server with an open stream and a silent collector stops after %s", p.language, took); took > longestStop {
			t.Errorf("the %s server got the signal at %s and stops after %s, want at most %s\n%s", p.language, asked.UTC().Format(time.RFC3339Nano), took, longestStop, p.log())
		}

		if waiting := rowsOf(t, printer, database, idsOfWaitingEvents); len(waiting) != 2 {
			t.Errorf("%d events of the %s server wait, want 2", len(waiting), p.language)
		}

		collector := newCollectorOfEvents(t, func(call int, w http.ResponseWriter, keep func()) {
			if call == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)

				return
			}

			confirms(call, w, keep)
		})
		p.startWithEvents(t, database, collector.URL)

		for end := time.Now().Add(longestEnd); len(collector.received()) < 2 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		}

		log += p.end(t)

		lines := []string{}

		for line := range strings.Lines(moment.ReplaceAllString(path.ReplaceAllString(log, "FILE"), "TIME")) {
			if strings.Contains(line, " FILE") {
				lines = append(lines, line)
			}
		}

		logs = append(logs, strings.Join(lines, ""))
	}

	const (
		rest = "the program stops before it sent all events of FILE. 2 events wait, and the oldest one is from TIME. The next start sends them\n"
		fail = "the events of FILE wait, because this failed: sending the events: the collector answered with the status 503. 2 events wait, and the oldest one is from TIME. The program tries again and deletes no event before a confirmation\n"
		good = "sending the events of FILE works again. No event waits.\n"
	)

	for i, language := range []string{"Go", "Rust"} {
		if !strings.HasSuffix(logs[i], rest+fail+good) {
			t.Errorf("the log of the %s server is\n%s\nand does not end with\n%s", language, logs[i], rest+fail+good)
		}
	}
}
