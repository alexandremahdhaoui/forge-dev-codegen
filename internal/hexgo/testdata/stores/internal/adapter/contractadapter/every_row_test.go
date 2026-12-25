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
	"errors"
	"strings"
	"testing"

	"example.org/stores/internal/adapter/fightstoreadapter"
	"example.org/stores/internal/adapter/memberstoreadapter"
	"example.org/stores/internal/types/storestypes"
)

func inBothFightStores(t *testing.T, play func(t *testing.T, store fightstoreadapter.FightStore)) {
	t.Helper()

	opened := must[fightstoreadapter.FightStore](t)

	t.Run("sqlite", func(t *testing.T) {
		play(t, opened(fightstoreadapter.NewSqlite(t.Context(), fightstoreadapter.SqliteConfig{Path: freePath(t)})))
	})
	t.Run("memory", func(t *testing.T) {
		play(t, opened(fightstoreadapter.NewMemory(t.Context(), fightstoreadapter.MemoryConfig{Capacity: 64})))
	})
}

func inBothMemberStores(t *testing.T, play func(t *testing.T, store memberstoreadapter.MemberStore)) {
	t.Helper()

	opened := must[memberstoreadapter.MemberStore](t)

	t.Run("sqlite", func(t *testing.T) {
		play(t, opened(memberstoreadapter.NewSqlite(t.Context(), memberstoreadapter.SqliteConfig{Path: freePath(t)})))
	})
	t.Run("memory", func(t *testing.T) {
		play(t, opened(memberstoreadapter.NewMemory(t.Context(), memberstoreadapter.MemoryConfig{Capacity: 64})))
	})
}

func idsOfFights(rows []storestypes.Fight) string {
	ids := []string{}
	for _, row := range rows {
		ids = append(ids, row.Id)
	}

	return strings.Join(ids, " ")
}

func idsOfMembers(rows []storestypes.Member) string {
	ids := []string{}
	for _, row := range rows {
		ids = append(ids, row.Id)
	}

	return strings.Join(ids, " ")
}

func putFourFights(t *testing.T, store fightstoreadapter.FightStore) {
	t.Helper()

	for _, row := range []storestypes.Fight{
		{Id: "fight-c", Place: "meadow", StartedAt: "2026-11-07T12:00:02.000Z"},
		{Id: "fight-a", Place: "forest", StartedAt: "2026-11-07T12:00:01.000Z"},
		{Id: "fight-b", Place: "meadow", StartedAt: "2026-11-07T12:00:01.000Z"},
		{Id: "fight-d", Place: "cave", StartedAt: "2026-11-07T12:00:00.000Z"},
	} {
		done(t, store.Put(t.Context(), row))
	}
}

func TestBothStoresPageEveryFightInStartOrderAndThenKeyOrder(t *testing.T) {
	inBothFightStores(t, func(t *testing.T, store fightstoreadapter.FightStore) {
		putFourFights(t, store)

		same(t, idsOfFights(must[[]storestypes.Fight](t)(store.PageAll(t.Context(), nil, nil))), "fight-d fight-a fight-b fight-c")
	})
}

func TestBothStoresWalkEveryFightPageByPageThroughTheCursor(t *testing.T) {
	inBothFightStores(t, func(t *testing.T, store fightstoreadapter.FightStore) {
		putFourFights(t, store)

		page := must[[]storestypes.Fight](t)
		first := page(store.PageAll(t.Context(), nil, new(int64(2))))
		second := page(store.PageAll(t.Context(), new(fightstoreadapter.FightCursorOf(first[1])), new(int64(2))))
		third := page(store.PageAll(t.Context(), new(fightstoreadapter.FightCursorOf(second[1])), new(int64(2))))

		same(t, []string{idsOfFights(first), idsOfFights(second), idsOfFights(third)}, []string{"fight-d fight-a", "fight-b fight-c", ""})
	})
}

func TestALimitOfZeroGivesNoRowAndANegativeLimitGivesEveryRow(t *testing.T) {
	inBothFightStores(t, func(t *testing.T, store fightstoreadapter.FightStore) {
		putFourFights(t, store)

		page := must[[]storestypes.Fight](t)
		same(t, len(page(store.PageAll(t.Context(), nil, new(int64(0))))), 0)
		same(t, len(page(store.PageAll(t.Context(), nil, new(int64(-3))))), 4)
	})
}

func TestBothStoresPageEveryMemberInKeyOrderWhateverItsFight(t *testing.T) {
	inBothMemberStores(t, func(t *testing.T, store memberstoreadapter.MemberStore) {
		for _, row := range []storestypes.Member{{Id: "member-c", FightId: "fight-1"}, {Id: "member-a", FightId: "fight-2"}, {Id: "member-b", FightId: "fight-1"}} {
			done(t, store.Put(t.Context(), row))
		}

		page := must[[]storestypes.Member](t)
		same(t, idsOfMembers(page(store.PageAll(t.Context(), nil, nil))), "member-a member-b member-c")
		same(t, idsOfMembers(page(store.PageAll(t.Context(), new("member-a"), new(int64(1))))), "member-b")
		same(t, idsOfMembers(page(store.PageByFightId(t.Context(), "fight-1", nil, nil))), "member-b member-c")
	})
}

func TestBothStoresAnswerAnEmptyPageWhenTheyHoldNoRow(t *testing.T) {
	inBothFightStores(t, func(t *testing.T, store fightstoreadapter.FightStore) {
		same(t, must[[]storestypes.Fight](t)(store.PageAll(t.Context(), nil, nil)), []storestypes.Fight{})
	})
	inBothMemberStores(t, func(t *testing.T, store memberstoreadapter.MemberStore) {
		same(t, must[[]storestypes.Member](t)(store.PageAll(t.Context(), nil, nil)), []storestypes.Member{})
	})
}

func TestTheSqliteFightTableCarriesNoIndexForTheLookupByNoProperty(t *testing.T) {
	path := freePath(t)
	must[fightstoreadapter.FightStore](t)(fightstoreadapter.NewSqlite(t.Context(), fightstoreadapter.SqliteConfig{Path: path}))

	var count int

	done(t, otherProgram(t, path).QueryRow(
		"SELECT count(*) FROM sqlite_master WHERE type = 'index' AND tbl_name = 'fight' AND name NOT LIKE 'sqlite_autoindex_%'",
	).Scan(&count))
	same(t, count, 0)
}

func TestAFailedSqlitePageOfEveryFightNamesTheFightStoreInEveryErrorOfItsChain(t *testing.T) {
	path := freePath(t)
	store := must[fightstoreadapter.FightStore](t)(fightstoreadapter.NewSqlite(t.Context(), fightstoreadapter.SqliteConfig{Path: path}))
	run(t, otherProgram(t, path), "DROP TABLE fight")

	_, err := store.PageAll(t.Context(), nil, nil)

	var failed *fightstoreadapter.FightStoreError
	if !errors.As(err, &failed) || failed.Failure != fightstoreadapter.FightStorePageAll || failed.Subject != "fight" {
		t.Fatalf("got %#v", err)
	}

	if text := err.Error(); !strings.HasPrefix(text, `paging every fight: running sql for fight "fight": `) || !strings.Contains(text, "no such table: fight") {
		t.Error(text)
	}
}
