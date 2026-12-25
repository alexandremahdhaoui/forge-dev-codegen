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
	"strings"
	"testing"

	"example.org/stores/internal/adapter/storeadapter"
	"example.org/stores/internal/types/storestypes"
)

func chatLine(id, chat, postedAt string) storestypes.ChatLine {
	return storestypes.ChatLine{Id: id, ChatId: chat, AccountId: "account-1", Line: "line " + id, PostedAt: postedAt}
}

func inBothChatStores(t *testing.T, play func(t *testing.T, store storeadapter.ChatLineStore, kind string)) {
	t.Helper()

	opened := must[storeadapter.ChatLineStore](t)

	t.Run("sqlite", func(t *testing.T) {
		config := storeadapter.ChatLineStoreSqliteConfig{Path: freePath(t)}
		play(t, opened(storeadapter.NewChatLineStoreSqlite(t.Context(), config, storeadapter.NewSqliteDatabases())), "sqlite")
	})
	t.Run("memory", func(t *testing.T) {
		config := storeadapter.ChatLineStoreMemoryConfig{Capacity: 64}
		play(t, opened(storeadapter.NewChatLineStoreMemory(t.Context(), config, storeadapter.NewMemoryDatabase())), "memory")
	})
}

func idsOfLines(rows []storestypes.ChatLine) string {
	ids := []string{}
	for _, row := range rows {
		ids = append(ids, row.Id)
	}

	return strings.Join(ids, " ")
}

func putLines(t *testing.T, store storeadapter.ChatLineStore, rows ...storestypes.ChatLine) {
	t.Helper()

	for _, row := range rows {
		done(t, store.Put(t.Context(), row))
	}
}

func TestBothStoresAnswerAPageInTheDeclaredOrderAndNotInKeyOrder(t *testing.T) {
	inBothChatStores(t, func(t *testing.T, store storeadapter.ChatLineStore, _ string) {
		putLines(t, store,
			chatLine("line-a", "chat-1", "2026-10-30T12:00:03.000Z"), chatLine("line-b", "chat-1", "2026-10-30T12:00:01.000Z"),
			chatLine("line-c", "chat-1", "2026-10-30T12:00:02.000Z"), chatLine("line-d", "chat-2", "2026-10-30T12:00:00.000Z"))

		same(t, idsOfLines(must[[]storestypes.ChatLine](t)(store.PageByChatId(t.Context(), "chat-1", nil, nil))), "line-b line-c line-a")
	})
}

func TestBothStoresResumeAfterACursorWhoseRowWasDeletedBetweenPages(t *testing.T) {
	inBothChatStores(t, func(t *testing.T, store storeadapter.ChatLineStore, _ string) {
		putLines(t, store,
			chatLine("line-d", "chat-1", "2026-10-30T12:00:01.000Z"), chatLine("line-c", "chat-1", "2026-10-30T12:00:02.000Z"),
			chatLine("line-b", "chat-1", "2026-10-30T12:00:03.000Z"), chatLine("line-a", "chat-1", "2026-10-30T12:00:04.000Z"))

		page := must[[]storestypes.ChatLine](t)
		first := page(store.PageByChatId(t.Context(), "chat-1", nil, new(int64(2))))
		cursor := storeadapter.ChatLineCursorOf(first[1])
		done(t, store.Delete(t.Context(), "line-c"))

		same(t, idsOfLines(first), "line-d line-c")
		same(t, idsOfLines(page(store.PageByChatId(t.Context(), "chat-1", &cursor, new(int64(2))))), "line-b line-a")
	})
}

func TestBothStoresAnswerTheSamePagesForTheSameRowsAndCursors(t *testing.T) {
	inBothChatStores(t, func(t *testing.T, store storeadapter.ChatLineStore, _ string) {
		putLines(t, store,
			chatLine("line-f", "chat-1", "2026-10-30T12:00:02.000Z"), chatLine("line-e", "chat-1", "2026-10-30T12:00:01.000Z"),
			chatLine("line-d", "chat-1", "2026-10-30T12:00:02.000Z"), chatLine("line-c", "chat-1", "2026-10-30T11:59:59.999Z"),
			chatLine("line-b", "chat-1", "2026-10-30T12:00:01.000Z"), chatLine("line-a", "chat-1", "2026-10-30T12:00:03.000Z"),
			chatLine("line-g", "chat-2", "2026-10-30T12:00:00.000Z"))

		var after *storeadapter.ChatLineCursor

		walked := []string{}

		for range 8 {
			page := must[[]storestypes.ChatLine](t)(store.PageByAccountIdAndChatId(t.Context(), "account-1", "chat-1", after, new(int64(2))))
			if len(page) == 0 {
				break
			}

			walked = append(walked, idsOfLines(page))
			after = new(storeadapter.ChatLineCursorOf(page[len(page)-1]))
		}

		same(t, walked, []string{"line-c line-b", "line-e line-d", "line-f line-a"})
	})
}

func TestTheCursorOfARowCarriesItsOrderValueAndItsKey(t *testing.T) {
	same(t, storeadapter.ChatLineCursorOf(chatLine("line-a", "chat-1", "2026-10-30T12:00:01.000Z")),
		storeadapter.ChatLineCursor{Order: "2026-10-30T12:00:01.000Z", Key: "line-a"})
}

func TestBothStoresRefuseADateTimeOrderValueNotInTheFixedMillisecondForm(t *testing.T) {
	inBothChatStores(t, func(t *testing.T, store storeadapter.ChatLineStore, kind string) {
		for _, stamp := range []string{
			"2026-10-30T12:00:01Z", "2026-10-30T12:00:01.000+00:00", "2026-10-30T12:00:01.000000Z", "2026-10-30 12:00:01.000Z", "2026-10-30T12:00:01.000Z7",
		} {
			refused(t, store.Put(t.Context(), chatLine("line-a", "chat-1", stamp)),
				`putting chat_line "line-a": the chat_line `+kind+` store refuses postedAt "`+stamp+
					`", a date-time order value is written in the UTC millisecond form YYYY-MM-DDTHH:MM:SS.mmmZ`)
		}

		same(t, must[*storestypes.ChatLine](t)(store.Get(t.Context(), "line-a")), (*storestypes.ChatLine)(nil))
	})
}
