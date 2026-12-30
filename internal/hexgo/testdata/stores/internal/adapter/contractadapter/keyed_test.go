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
	"strconv"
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

func TestEachChangeWaitsInTheOutboxWithTheNamesOfTheChangedFields(t *testing.T) {
	path := freePath(t)
	store := profilesAt(t, path)

	done(t, store.Put(t.Context(), kayOne))
	done(t, store.Put(t.Context(), kayOne))
	done(t, store.Put(t.Context(), storestypes.Profile{AccountId: "account-1", Alias: "kay", Tag: "0002"}))
	done(t, store.Delete(t.Context(), "account-1"))

	rows, err := otherProgram(t, path).Query("SELECT json_remove(event, '$.time') FROM outbox ORDER BY position")
	done(t, err)

	defer func() { _ = rows.Close() }()

	got := []string{}

	for rows.Next() {
		var event string

		done(t, rows.Scan(&event))
		got = append(got, event)
	}

	done(t, rows.Err())

	same(t, got, []string{
		`{"object":"Profile","objectId":"account-1","change":"created","changedFields":["accountId","alias","tag"]}`,
		`{"object":"Profile","objectId":"account-1","change":"updated","changedFields":["tag"]}`,
		`{"object":"Profile","objectId":"account-1","change":"deleted","changedFields":["accountId","alias","tag"]}`,
	})
}

func TestAChangeOfTheLastDigitOfANumberIsAnEvent(t *testing.T) {
	path := freePath(t)
	store := must[storeadapter.SampleStore](t)(storeadapter.NewSampleStoreSqlite(t.Context(), storeadapter.SampleStoreSqliteConfig{Path: path}, storeadapter.NewSqliteDatabases()))
	numbers := [][2]float64{
		{-9.537606526623301e156, -9.5376065266233e156},
		{-2.3738950689163862e-11, -2.373895068916386e-11},
		{1.75410082946472e-137, 1.7541008294647201e-137},
		{-7.7168672790033304e-177, -7.71686727900333e-177},
		{1.953134219866258e-220, 1.9531342198662582e-220},
		{-5.69381408450711e163, -5.6938140845071097e163},
	}

	for index, pair := range numbers {
		for _, value := range pair {
			done(t, store.Put(t.Context(), storestypes.Sample{Id: strconv.Itoa(index), Value: value}))
		}
	}

	var updated int

	done(t, otherProgram(t, path).QueryRow(`SELECT count(*) FROM outbox WHERE event ->> 'change' = 'updated' AND event -> 'changedFields' = '["value"]'`).Scan(&updated))
	same(t, updated, len(numbers))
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
