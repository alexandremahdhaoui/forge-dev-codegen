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
	"database/sql"
	"errors"
	"testing"

	"example.org/stores/internal/adapter/storeadapter"
	"example.org/stores/internal/types/storestypes"
)

var (
	kayOne   = storestypes.Profile{AccountId: "account-1", Alias: "kay", Tag: "0001"}
	kayTwo   = storestypes.Profile{AccountId: "account-2", Alias: "kay", Tag: "0002"}
	kayAgain = storestypes.Profile{AccountId: "account-2", Alias: "kay", Tag: "0001"}
)

func profilesAt(t *testing.T, path string) storeadapter.TransactionalProfileStore {
	t.Helper()

	return must[storeadapter.TransactionalProfileStore](t)(storeadapter.NewProfileStoreSqlite(t.Context(), storeadapter.ProfileStoreSqliteConfig{Path: path}, storeadapter.NewSqliteDatabases()))
}

func profilesInMemory(t *testing.T, capacity int64) storeadapter.ProfileStore {
	t.Helper()

	return must[storeadapter.ProfileStore](t)(storeadapter.NewProfileStoreMemory(t.Context(), storeadapter.ProfileStoreMemoryConfig{Capacity: capacity}, storeadapter.NewMemoryDatabase()))
}

func inBothProfileStores(t *testing.T, play func(t *testing.T, store storeadapter.ProfileStore)) {
	t.Helper()

	t.Run("sqlite", func(t *testing.T) { play(t, profilesAt(t, freePath(t))) })
	t.Run("memory", func(t *testing.T) { play(t, profilesInMemory(t, 8)) })
}

func TestBothStoresDeleteAHeldRowAndNoLookupAnswersItAgain(t *testing.T) {
	inBothProfileStores(t, func(t *testing.T, store storeadapter.ProfileStore) {
		done(t, store.Put(t.Context(), kayOne))
		done(t, store.Delete(t.Context(), "account-1"))

		found := must[*storestypes.Profile](t)
		same(t, found(store.Get(t.Context(), "account-1")), (*storestypes.Profile)(nil))
		same(t, found(store.GetByAliasAndTag(t.Context(), "kay", "0001")), (*storestypes.Profile)(nil))
	})
}

func TestBothStoresRefuseToDeleteAKeyThatHoldsNoRow(t *testing.T) {
	inBothProfileStores(t, func(t *testing.T, store storeadapter.ProfileStore) {
		err := store.Delete(t.Context(), "account-9")
		refused(t, err, `the profile store holds no row under accountId "account-9"`)

		var missing *storeadapter.ProfileStoreError
		if !errors.As(err, &missing) || missing.Failure != storeadapter.ProfileStoreMissing || missing.Subject != "account-9" {
			t.Errorf("got %#v", err)
		}
	})
}

func TestTheSqliteStoreWritesOneAuditRowForEachChange(t *testing.T) {
	path := freePath(t)
	store := profilesAt(t, path)

	done(t, store.Put(t.Context(), kayOne))
	done(t, store.Put(t.Context(), storestypes.Profile{AccountId: "account-1", Alias: "kay", Tag: "0002"}))
	done(t, store.Delete(t.Context(), "account-1"))

	rows, err := otherProgram(t, path).Query("SELECT table_name, key, op, before, after FROM audit ORDER BY rowid")
	done(t, err)

	defer func() { _ = rows.Close() }()

	type entry struct {
		table, key, op string
		before, after  sql.NullString
	}

	got := []entry{}

	for rows.Next() {
		var one entry

		done(t, rows.Scan(&one.table, &one.key, &one.op, &one.before, &one.after))
		got = append(got, one)
	}

	done(t, rows.Err())

	text := func(value string) sql.NullString { return sql.NullString{String: value, Valid: true} }
	first, second := text(`{"accountId":"account-1","alias":"kay","tag":"0001"}`), text(`{"accountId":"account-1","alias":"kay","tag":"0002"}`)

	same(t, got, []entry{
		{"profile", "account-1", "put", sql.NullString{}, first},
		{"profile", "account-1", "put", first, second},
		{"profile", "account-1", "delete", second, sql.NullString{}},
	})
}

func TestBothStoresFindARowByEveryFieldOfACompositeLookup(t *testing.T) {
	inBothProfileStores(t, func(t *testing.T, store storeadapter.ProfileStore) {
		done(t, store.Put(t.Context(), kayOne))
		done(t, store.Put(t.Context(), kayTwo))

		found := must[*storestypes.Profile](t)
		same(t, found(store.Get(t.Context(), "account-1")), &kayOne)
		same(t, found(store.GetByAliasAndTag(t.Context(), "kay", "0002")), &kayTwo)
		same(t, found(store.GetByAliasAndTag(t.Context(), "kay", "0003")), (*storestypes.Profile)(nil))
	})
}

func TestAStoreWhoseNameKeyAndLookupAreWordsOfSqlKeepsItsRows(t *testing.T) {
	config := storeadapter.OrderStoreSqliteConfig{Path: freePath(t)}
	store := must[storeadapter.OrderStore](t)(storeadapter.NewOrderStoreSqlite(t.Context(), config, storeadapter.NewSqliteDatabases()))
	found := must[*storestypes.Order](t)

	done(t, store.Put(t.Context(), storestypes.Order{Group: "select", Table: "from"}))
	done(t, store.Put(t.Context(), storestypes.Order{Group: "select", Table: "where"}))

	same(t, found(store.Get(t.Context(), "select")), &storestypes.Order{Group: "select", Table: "where"})
	same(t, found(store.GetByTable(t.Context(), "where")), &storestypes.Order{Group: "select", Table: "where"})
	same(t, found(store.GetByTable(t.Context(), "from")), (*storestypes.Order)(nil))
}

func TestBothStoresRefuseASecondKeyWithTheValuesOfALookupThatAnswersOne(t *testing.T) {
	inBothProfileStores(t, func(t *testing.T, store storeadapter.ProfileStore) {
		done(t, store.Put(t.Context(), kayOne))
		done(t, store.Put(t.Context(), kayOne))

		err := store.Put(t.Context(), kayAgain)
		refused(t, err, `the profile store already holds "kay, 0001" for the lookup by alias, tag, and that lookup answers one`)

		var twice *storeadapter.ProfileStoreError
		if !errors.As(err, &twice) || twice.Failure != storeadapter.ProfileStoreDuplicate || twice.By != "alias, tag" || twice.Subject != "kay, 0001" {
			t.Errorf("got %#v", err)
		}
	})
}

func TestAFullMemoryStoreRefusesANewRowAndStillReplacesAnOldOne(t *testing.T) {
	store := profilesInMemory(t, 1)

	done(t, store.Put(t.Context(), kayOne))
	done(t, store.Put(t.Context(), kayOne))
	refused(t, store.Put(t.Context(), kayTwo),
		`putting profile "account-2": the profile memory store holds its capacity of 1 rows and accountId "account-2" is a new one`)

	_, err := storeadapter.NewProfileStoreMemory(t.Context(), storeadapter.ProfileStoreMemoryConfig{}, storeadapter.NewMemoryDatabase())
	refused(t, err, "sizing the profile memory store: capacity 0 is below 1")
}
