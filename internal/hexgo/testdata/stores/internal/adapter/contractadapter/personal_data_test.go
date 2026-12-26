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
	"fmt"
	"strings"
	"testing"

	"example.org/stores/internal/adapter/storeadapter"
	"example.org/stores/internal/types/storestypes"
)

const (
	email   = "ada@example.org"
	street  = "Rue Haute 7"
	arrived = "2026-12-26T02:12:00.000Z"
)

func visitor(id string) storestypes.Visitor {
	address := storestypes.Address{City: "Lyon", Street: street}

	return storestypes.Visitor{Id: id, Address: address, ArrivedAt: arrived, Diet: storestypes.DietVegan, Email: email, EarlierAddresses: []storestypes.Address{address}, Nights: 3}
}

func visitorsAt(t *testing.T, path string) storeadapter.VisitorStore {
	t.Helper()

	return must[storeadapter.VisitorStore](t)(storeadapter.NewVisitorStoreSqlite(t.Context(), storeadapter.VisitorStoreSqliteConfig{Path: path}, storeadapter.NewSqliteDatabases()))
}

func inBothVisitorStores(t *testing.T, play func(t *testing.T, store storeadapter.VisitorStore)) {
	t.Helper()

	t.Run("sqlite", func(t *testing.T) { play(t, visitorsAt(t, freePath(t))) })
	t.Run("memory", func(t *testing.T) {
		play(t, must[storeadapter.VisitorStore](t)(storeadapter.NewVisitorStoreMemory(t.Context(), storeadapter.VisitorStoreMemoryConfig{Capacity: 8}, storeadapter.NewMemoryDatabase())))
	})
}

func hidesPersonalData(t *testing.T, text string) {
	t.Helper()

	for _, hidden := range []string{email, street, arrived} {
		if strings.Contains(text, hidden) {
			t.Errorf("the text holds %q\n%s", hidden, text)
		}
	}
}

func TestAStoreKeepsPersonalDataAndFindsARowByIt(t *testing.T) {
	inBothVisitorStores(t, func(t *testing.T, store storeadapter.VisitorStore) {
		done(t, store.Put(t.Context(), visitor("visitor-1")))

		kept := visitor("visitor-1")
		if found := must[*storestypes.Visitor](t)(store.GetByEmail(t.Context(), email)); found == nil || found.Email != kept.Email || found.Address != kept.Address || found.ArrivedAt != kept.ArrivedAt {
			t.Error("the store does not return the row as it was saved")
		}
	})
}

func TestASecondRowWithTheSameEmailIsRefusedWithoutTheEmail(t *testing.T) {
	inBothVisitorStores(t, func(t *testing.T, store storeadapter.VisitorStore) {
		done(t, store.Put(t.Context(), visitor("visitor-1")))

		err := store.Put(t.Context(), visitor("visitor-2"))
		refused(t, err, `the visitor store already holds "hidden" for the lookup by email, and that lookup answers one`)
		hidesPersonalData(t, fmt.Sprintf("%+v", err))
	})
}

func TestAnInstantInAWrongFormIsRefusedWithoutTheInstant(t *testing.T) {
	inBothVisitorStores(t, func(t *testing.T, store storeadapter.VisitorStore) {
		wrong := visitor("visitor-1")
		wrong.ArrivedAt = "born 1815"

		if err := store.Put(t.Context(), wrong); err == nil || !strings.Contains(err.Error(), `refuses arrivedAt "hidden"`) || strings.Contains(err.Error(), "1815") {
			t.Errorf("got %v", err)
		}
	})
}

func TestALookupByAValueThatIsNotAllowedIsRefusedWithoutTheValue(t *testing.T) {
	inBothVisitorStores(t, func(t *testing.T, store storeadapter.VisitorStore) {
		_, err := store.PageByDiet(t.Context(), "kosher", nil, nil)
		if err == nil || !strings.Contains(err.Error(), "the value is not allowed, and the value is not shown because it is personal data") || strings.Contains(err.Error(), "kosher") {
			t.Errorf("got %v", err)
		}
	})
}

func TestThePrintedFormOfARowHidesItsPersonalData(t *testing.T) {
	const want = "Visitor{Address:Address{City:Lyon Street:hidden} ArrivedAt:hidden Diet:hidden EarlierAddresses:[Address{City:Lyon Street:hidden}] Email:hidden Id:visitor-1 Nights:3}"

	for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
		same(t, fmt.Sprintf(verb, visitor("visitor-1")), want)
		same(t, fmt.Sprintf(verb, storeadapter.VisitorCursorOf(visitor("visitor-1"))), "VisitorCursor{Order:hidden Key:visitor-1}")
	}
}

func TestTheAuditTableHoldsARowWithoutItsPersonalData(t *testing.T) {
	path := freePath(t)
	store := visitorsAt(t, path)

	done(t, store.Put(t.Context(), visitor("visitor-1")))
	done(t, store.Delete(t.Context(), "visitor-1"))

	kept := sql.NullString{String: `{"address":{"city":"Lyon"},"id":"visitor-1","nights":3}`, Valid: true}

	for op, want := range map[string][2]sql.NullString{"put": {{}, kept}, "delete": {kept, {}}} {
		var before, after sql.NullString

		done(t, otherProgram(t, path).QueryRow("SELECT before, after FROM audit WHERE op = ?1", op).Scan(&before, &after))
		same(t, [2]sql.NullString{before, after}, want)
	}
}

func TestASavedRowThatDoesNotFitItsTypeIsRefusedWithoutItsContent(t *testing.T) {
	path := freePath(t)
	store := visitorsAt(t, path)

	done(t, store.Put(t.Context(), visitor("visitor-1")))
	run(t, otherProgram(t, path), "UPDATE visitor SET body = json_set(body, '$.nights', ?1)", email)

	_, byKey := store.Get(t.Context(), "visitor-1")
	_, byEmail := store.GetByEmail(t.Context(), email)
	_, page := store.PageAll(t.Context(), nil, nil)

	for _, err := range []error{byKey, byEmail, page} {
		if err == nil || !strings.Contains(err.Error(), "the row holds personal data, so the cause is not shown") {
			t.Errorf("got %v", err)

			continue
		}

		hidesPersonalData(t, err.Error())
	}
}
