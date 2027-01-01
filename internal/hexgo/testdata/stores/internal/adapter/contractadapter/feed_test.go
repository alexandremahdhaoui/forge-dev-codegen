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

package contractadapter_test

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"example.org/stores/internal/adapter/linesubscribeadapter"
	"example.org/stores/internal/adapter/storeadapter"
	"example.org/stores/internal/types/storestypes"
	"example.org/stores/internal/util/eventstream"
)

type lines = eventstream.Events[storestypes.Line]

var line = storestypes.Line{ChatId: "chat-1", LineId: "line-1", Text: "hello"}

func feedOf(t *testing.T, size string) (linesubscribeadapter.LineSubscribe, error) {
	t.Helper()

	return linesubscribeadapter.NewMemory(t.Context(), linesubscribeadapter.MemoryConfig{KeptEvents: size})
}

func newFeed(t *testing.T) linesubscribeadapter.LineSubscribe {
	t.Helper()

	return must[linesubscribeadapter.LineSubscribe](t)(feedOf(t, "8MB"))
}

func smallFeed(t *testing.T) linesubscribeadapter.LineSubscribe {
	t.Helper()

	return must[linesubscribeadapter.LineSubscribe](t)(feedOf(t, "10kB"))
}

func arrival[T any](t *testing.T, events eventstream.Events[T]) T {
	t.Helper()

	ctx, end := context.WithTimeout(t.Context(), time.Minute)
	defer end()

	return must[T](t)(events.Next(ctx))
}

func publish(t *testing.T, feed linesubscribeadapter.LineSubscribe, chat string, from, to int) {
	t.Helper()

	for i := from; i < to; i++ {
		done(t, feed.Publish(t.Context(), chat, storestypes.Line{LineId: strconv.Itoa(i), Text: strings.Repeat("a", 1000)}))
	}
}

func waiting(t *testing.T, events lines) []string {
	t.Helper()

	seen := []string{}

	for {
		ctx, end := context.WithTimeout(t.Context(), 50*time.Millisecond)
		event, err := events.Next(ctx)
		reset, isReset := errors.AsType[*eventstream.ResetError](err)

		end()

		switch {
		case isReset:
			seen = append(seen, reset.Error())
		case err != nil:
			return seen
		default:
			seen = append(seen, event.LineId)
		}
	}
}

func TestAPutReachesTheChatSubscriberAndNeverTheLineSubscriber(t *testing.T) {
	inSqlite, inMemory := newFeed(t), newFeed(t)
	opened := must[storeadapter.LineStore](t)
	sqlite, memory := storeadapter.LineStoreSqliteConfig{Path: freePath(t)}, storeadapter.LineStoreMemoryConfig{Capacity: 8}

	for name, test := range map[string]struct {
		feed  linesubscribeadapter.LineSubscribe
		store storeadapter.LineStore
	}{
		"sqlite": {inSqlite, opened(storeadapter.NewLineStoreSqlite(t.Context(), sqlite, storeadapter.NewSqliteDatabases(), inSqlite.Publish))},
		"memory": {inMemory, opened(storeadapter.NewLineStoreMemory(t.Context(), memory, storeadapter.NewMemoryDatabase(), inMemory.Publish))},
	} {
		t.Run(name, func(t *testing.T) {
			subscribed := must[lines](t)
			byChat := subscribed(test.feed.Subscribe(t.Context(), "chat-1"))
			byLine := subscribed(test.feed.Subscribe(t.Context(), "line-1"))

			done(t, test.store.Put(t.Context(), line))
			same(t, arrival(t, byChat), line)
			same(t, waiting(t, byLine), []string{})
		})
	}
}

func TestASubscriberThatReadsLateStillGetsEveryEventInOrder(t *testing.T) {
	feed := newFeed(t)
	events := must[lines](t)(feed.Subscribe(t.Context(), "chat-1"))

	for i := range 500 {
		done(t, feed.Publish(t.Context(), "chat-1", storestypes.Line{LineId: strconv.Itoa(i)}))
	}

	for i := range 500 {
		same(t, arrival(t, events).LineId, strconv.Itoa(i))
	}
}

func TestThePublisherWritesTheTextOfAnEventOnceForAllSubscribers(t *testing.T) {
	allocationsWith := func(subscribers int) float64 {
		feed := newFeed(t)
		for range subscribers {
			must[lines](t)(feed.Subscribe(t.Context(), "chat-1"))
		}

		return testing.AllocsPerRun(100, func() { done(t, feed.Publish(t.Context(), "chat-1", line)) })
	}

	if one, hundred := allocationsWith(1), allocationsWith(100); hundred > 2*one {
		t.Errorf("an event for 100 subscribers needs %v allocations, and an event for one subscriber needs %v", hundred, one)
	}
}

func TestASubscriberThatIsTooFarBehindGetsAResetAndThenTheNewEvents(t *testing.T) {
	feed := smallFeed(t)
	silent, other := must[lines](t)(feed.Subscribe(t.Context(), "chat-1")), must[lines](t)(feed.Subscribe(t.Context(), "chat-2"))

	publish(t, feed, "chat-1", 0, 5)
	same(t, waiting(t, silent), []string{"0", "1", "2", "3", "4"})

	publish(t, feed, "chat-1", 5, 45)
	same(t, waiting(t, silent), []string{"40 events behind"})
	same(t, waiting(t, other), []string{})

	publish(t, feed, "chat-1", 45, 46)
	same(t, waiting(t, silent), []string{"45"})
}

func TestASubscriberContinuesAfterThePositionThatItHas(t *testing.T) {
	feed := smallFeed(t)
	ctx, end := context.WithCancel(t.Context())
	first := must[lines](t)(feed.Subscribe(ctx, "chat-1"))
	opened := first.Position()

	publish(t, feed, "chat-1", 0, 2)
	same(t, arrival(t, first).LineId, "0")

	position := first.Position()

	end()

	after := func(position string) []string {
		events := must[lines](t)(feed.Subscribe(t.Context(), "chat-1"))
		events.ContinueAfter(position)

		return waiting(t, events)
	}

	same(t, after(position), []string{"1"})
	same(t, after(opened), []string{"0", "1"})

	start, _, _ := strings.Cut(position, "-")
	for _, unknown := range []string{"", "1", "7f3a-1", start + "-3", start + "-", start + "--1"} {
		same(t, after(unknown), []string{"an unknown number of events behind"})
	}

	publish(t, feed, "chat-1", 2, 42)
	same(t, after(position), []string{"41 events behind"})
}

func TestAChatThatTheListForgotAndThatIsWrittenAgainResetsAnOldSubscriber(t *testing.T) {
	feed := smallFeed(t)
	old := must[lines](t)(feed.Subscribe(t.Context(), "chat-2")).Position()

	publish(t, feed, "chat-1", 0, 1)
	publish(t, feed, "chat-2", 1, 41)
	publish(t, feed, "chat-1", 41, 42)

	events := must[lines](t)(feed.Subscribe(t.Context(), "chat-1"))
	events.ContinueAfter(old)
	same(t, waiting(t, events), []string{"42 events behind"})
}

func TestABusyChatResetsNoOpenStreamOfAQuietChat(t *testing.T) {
	feed := smallFeed(t)
	quiet := must[lines](t)(feed.Subscribe(t.Context(), "chat-1"))

	publish(t, feed, "chat-2", 0, 40)
	publish(t, feed, "chat-1", 40, 41)
	same(t, waiting(t, quiet), []string{"40"})

	publish(t, feed, "chat-2", 41, 81)
	same(t, waiting(t, quiet), []string{})
}

func TestAnEventThatIsLargerThanTheListGivesAReset(t *testing.T) {
	feed := must[linesubscribeadapter.LineSubscribe](t)(feedOf(t, "1kB"))
	events := must[lines](t)(feed.Subscribe(t.Context(), "chat-1"))

	publish(t, feed, "chat-1", 0, 1)
	same(t, waiting(t, events), []string{"1 event behind"})
}

func TestASizeWithoutAKnownUnitIsRefused(t *testing.T) {
	for _, size := range []string{"", "8", "MB", "0MB", "8mb", "8 MB", "1.5MB", "-1MB", "8M", "99999999999999999999MB"} {
		_, err := feedOf(t, size)
		refused(t, err, fmt.Sprintf("opening the line memory feed: the size of the kept events is %q, write a number above 0 with one of the units kB, MB, GB, KiB, MiB and GiB, such as 8MB", size))
	}

	for _, size := range []string{"1kB", "1MB", "1GB", "1KiB", "1MiB", "1GiB"} {
		must[linesubscribeadapter.LineSubscribe](t)(feedOf(t, size))
	}
}

func TestAnEndedSubscriptionEndsItsEventsAndNeverStopsThePublisher(t *testing.T) {
	feed := newFeed(t)
	ctx, end := context.WithCancel(t.Context())
	events := must[lines](t)(feed.Subscribe(ctx, "chat-1"))

	end()
	publish(t, feed, "chat-1", 0, 100)

	for {
		if _, err := events.Next(t.Context()); err != nil {
			if !errors.Is(err, eventstream.ErrEnded) {
				t.Errorf("an ended subscription ends with %v", err)
			}

			return
		}
	}
}

func TestASubscriptionToAnEmptyKeyIsRefused(t *testing.T) {
	_, err := newFeed(t).Subscribe(t.Context(), "")
	refused(t, err, `subscribing to line events for "": opening the line memory feed: the key is empty`)
}

func TestManySubscribersComeAndGoWhileOthersPublish(t *testing.T) {
	const (
		publishers  = 8
		subscribers = 50
		eventsEach  = 100
	)

	feed := smallFeed(t)
	ctx, end := context.WithTimeout(t.Context(), time.Minute)

	defer end()

	var running sync.WaitGroup

	for publisher := range publishers {
		running.Go(func() {
			for number := range eventsEach {
				if err := feed.Publish(ctx, "chat-"+strconv.Itoa(publisher%2), storestypes.Line{LineId: strconv.Itoa(number)}); err != nil {
					t.Error(err)
				}
			}
		})
	}

	for subscriber := range subscribers {
		running.Go(func() {
			for range 5 {
				subscription, leave := context.WithCancel(ctx)

				events, err := feed.Subscribe(subscription, "chat-"+strconv.Itoa(subscriber%2))
				if err != nil {
					t.Error(err)
				}

				events.ContinueAfter(events.Position())

				short, stop := context.WithTimeout(subscription, 5*time.Millisecond)
				_, _ = events.Next(short)

				stop()
				leave()
			}
		})
	}

	running.Wait()

	last := must[lines](t)(feed.Subscribe(ctx, "chat-0"))
	done(t, feed.Publish(ctx, "chat-0", line))

	if got := arrival(t, last); got != line {
		t.Errorf("the feed gives %+v after many subscribers, want %+v", got, line)
	}
}
