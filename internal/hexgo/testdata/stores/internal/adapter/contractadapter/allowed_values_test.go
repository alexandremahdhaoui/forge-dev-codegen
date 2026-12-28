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
	"slices"
	"strings"
	"sync"
	"testing"
	"unsafe"

	"modernc.org/libc"
	sqlite3 "modernc.org/sqlite/lib"

	"example.org/stores/internal/adapter/storeadapter"
	"example.org/stores/internal/types/storestypes"
)

func inBothRoomStores(t *testing.T, play func(t *testing.T, store storeadapter.RoomStore)) {
	t.Helper()

	opened := must[storeadapter.RoomStore](t)

	t.Run("sqlite", func(t *testing.T) {
		play(t, opened(storeadapter.NewRoomStoreSqlite(t.Context(), storeadapter.RoomStoreSqliteConfig{Path: freePath(t)}, storeadapter.NewSqliteDatabases())))
	})
	t.Run("memory", func(t *testing.T) {
		play(t, opened(storeadapter.NewRoomStoreMemory(t.Context(), storeadapter.RoomStoreMemoryConfig{Capacity: 8}, storeadapter.NewMemoryDatabase())))
	})
}

func TestBothStoresAnswerOnlyTheRowsWithTheAskedValue(t *testing.T) {
	first := storestypes.Room{Id: "1", Floor: "a", State: storestypes.RoomStateFree}
	second := storestypes.Room{Id: "2", Floor: "b", State: storestypes.RoomStateFree}
	full := storestypes.Room{Id: "3", Floor: "a", State: storestypes.RoomStateVeryFull}

	inBothRoomStores(t, func(t *testing.T, store storeadapter.RoomStore) {
		for _, room := range []storestypes.Room{full, second, first} {
			done(t, store.Put(t.Context(), room))
		}

		rows, found := must[[]storestypes.Room](t), must[*storestypes.Room](t)
		same(t, rows(store.PageByState(t.Context(), storestypes.RoomStateFree, nil, nil)), []storestypes.Room{first, second})
		same(t, rows(store.PageByState(t.Context(), storestypes.RoomStateFree, &first.Id, nil)), []storestypes.Room{second})
		same(t, found(store.GetByFloorAndState(t.Context(), "a", storestypes.RoomStateVeryFull)), &full)
		same(t, found(store.GetByFloorAndState(t.Context(), "b", storestypes.RoomStateVeryFull)), (*storestypes.Room)(nil))
	})
}

var statements struct {
	sync.Mutex

	sent []string
}

func pointerTo[T any](function T) uintptr {
	return *(*uintptr)(unsafe.Pointer(&struct{ function T }{function}))
}

func keepStatement(_ *libc.TLS, _ uint32, _, _, text uintptr) int32 {
	statements.Lock()
	defer statements.Unlock()

	statements.sent = append(statements.sent, libc.GoString(text))

	return sqlite3.SQLITE_OK
}

func keepEveryStatement(tls *libc.TLS, database, _, _ uintptr) int32 {
	return sqlite3.Xsqlite3_trace_v2(tls, database, sqlite3.SQLITE_TRACE_STMT, pointerTo(keepStatement), 0)
}

func sentRows(t *testing.T) string {
	t.Helper()

	statements.Lock()
	defer statements.Unlock()

	at := slices.IndexFunc(statements.sent, func(statement string) bool { return strings.HasPrefix(statement, "SELECT body") })
	if at < 0 {
		t.Fatalf("the store sends no statement that reads rows, it sends %q", statements.sent)
	}

	defer func() { statements.sent = nil }()

	return statements.sent[at]
}

func TestTheStatementOfTheStoreFindsTheRowsWithAValueThroughAnIndex(t *testing.T) {
	tls := libc.NewTLS()
	defer tls.Close()

	if code := sqlite3.Xsqlite3_auto_extension(tls, pointerTo(keepEveryStatement)); code != sqlite3.SQLITE_OK {
		t.Fatalf("watching the statements gives the code %d", code)
	}

	defer sqlite3.Xsqlite3_cancel_auto_extension(tls, pointerTo(keepEveryStatement))

	path, first := freePath(t), "1"
	store := must[storeadapter.RoomStore](t)(storeadapter.NewRoomStoreSqlite(t.Context(), storeadapter.RoomStoreSqliteConfig{Path: path}, storeadapter.NewSqliteDatabases()))
	database := otherProgram(t, path)

	for _, asked := range []struct {
		after  *string
		values []any
	}{
		{nil, []any{"free", -1}},
		{&first, []any{"free", first, -1}},
	} {
		must[[]storestypes.Room](t)(store.PageByState(t.Context(), storestypes.RoomStateFree, asked.after, nil))

		var (
			statement = sentRows(t)
			unread    any
			plan      string
		)

		done(t, database.QueryRow("EXPLAIN QUERY PLAN "+statement, asked.values...).Scan(&unread, &unread, &unread, &plan))

		if !strings.HasPrefix(plan, "SEARCH room USING INDEX room_page_by_state") {
			t.Errorf("%s gives %s", statement, plan)
		}
	}
}

func TestBothStoresRefuseAValueThatIsNotAllowed(t *testing.T) {
	inBothRoomStores(t, func(t *testing.T, store storeadapter.RoomStore) {
		_, err := store.PageByState(t.Context(), "empty", nil, nil)
		refused(t, err, `looking room up by state "empty": it is "empty", and the values are ["free" "very-full"]`)

		_, err = store.GetByFloorAndState(t.Context(), "a", "")
		refused(t, err, `looking room up by floor, state "a, ": it is "", and the values are ["free" "very-full"]`)
	})
}

func TestBothStoresRefuseASecondRowWithTheValueOfALookupThatAnswersOne(t *testing.T) {
	inBothRoomStores(t, func(t *testing.T, store storeadapter.RoomStore) {
		done(t, store.Put(t.Context(), storestypes.Room{Id: "1", Floor: "a", State: storestypes.RoomStateVeryFull}))
		refused(t, store.Put(t.Context(), storestypes.Room{Id: "2", Floor: "a", State: storestypes.RoomStateVeryFull}),
			`the room store already holds "a, very-full" for the lookup by floor, state, and that lookup answers one`)
	})
}
