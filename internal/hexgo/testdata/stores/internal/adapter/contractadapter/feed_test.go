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
	"strconv"
	"testing"
	"time"

	"example.org/stores/internal/adapter/linesubscribeadapter"
	"example.org/stores/internal/adapter/storeadapter"
	"example.org/stores/internal/types/storestypes"
)

var line = storestypes.Line{ChatId: "chat-1", LineId: "line-1", Text: "hello"}

func newFeed(t *testing.T) linesubscribeadapter.LineSubscribe {
	t.Helper()

	return must[linesubscribeadapter.LineSubscribe](t)(linesubscribeadapter.NewMemory(t.Context(), linesubscribeadapter.MemoryConfig{}))
}

func arrival(t *testing.T, events <-chan storestypes.Line) storestypes.Line {
	t.Helper()

	select {
	case event := <-events:
		return event
	case <-time.After(10 * time.Second):
		t.Fatal("no event arrives")

		return storestypes.Line{}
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
			subscribed := must[<-chan storestypes.Line](t)
			byChat := subscribed(test.feed.Subscribe(t.Context(), "chat-1"))
			byLine := subscribed(test.feed.Subscribe(t.Context(), "line-1"))

			done(t, test.store.Put(t.Context(), line))
			same(t, arrival(t, byChat), line)

			select {
			case event := <-byLine:
				t.Errorf("the line subscriber gets %+v", event)
			default:
			}
		})
	}
}

func TestASubscriberThatReadsLateStillGetsEveryEventInOrder(t *testing.T) {
	feed := newFeed(t)
	events := must[<-chan storestypes.Line](t)(feed.Subscribe(t.Context(), "chat-1"))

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
			must[<-chan storestypes.Line](t)(feed.Subscribe(t.Context(), "chat-1"))
		}

		return testing.AllocsPerRun(100, func() { done(t, feed.Publish(t.Context(), "chat-1", line)) })
	}

	if one, hundred := allocationsWith(1), allocationsWith(100); hundred > 10*one {
		t.Errorf("an event for 100 subscribers needs %v allocations, and an event for one subscriber needs %v", hundred, one)
	}
}

func TestAnEndedSubscriptionClosesItsChannelAndNeverStopsThePublisher(t *testing.T) {
	feed := newFeed(t)
	ctx, end := context.WithCancel(t.Context())
	events := must[<-chan storestypes.Line](t)(feed.Subscribe(ctx, "chat-1"))

	end()

	for range 100 {
		done(t, feed.Publish(t.Context(), "chat-1", line))
	}

	for range events {
	}
}

func TestASubscriptionToAnEmptyKeyIsRefused(t *testing.T) {
	_, err := newFeed(t).Subscribe(t.Context(), "")
	refused(t, err, `subscribing to line events for "": opening the line memory feed: the key is empty`)
}
