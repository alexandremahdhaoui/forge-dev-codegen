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
	"runtime"
	"strings"
	"testing"

	"example.org/stores/internal/adapter/passchangesubscribeadapter"
	"example.org/stores/internal/adapter/storeadapter"
	"example.org/stores/internal/types/storestypes"
)

func TestTheMemoryStoreCopiesNoTextWhileAReadHoldsTheLock(t *testing.T) {
	const lengthOfTheText = 4 << 20

	store := profilesInMemory(t, 8)
	done(t, store.Put(t.Context(), storestypes.Profile{AccountId: "account-1", Alias: strings.Repeat("a", lengthOfTheText), Tag: "0001"}))

	var before, after runtime.MemStats

	runtime.ReadMemStats(&before)

	found := must[*storestypes.Profile](t)(store.Get(t.Context(), "account-1"))

	runtime.ReadMemStats(&after)

	if len(found.Alias) != lengthOfTheText {
		t.Errorf("the store answers a text of %d bytes, want %d", len(found.Alias), lengthOfTheText)
	}

	if used := after.TotalAlloc - before.TotalAlloc; used >= lengthOfTheText {
		t.Errorf("one read of a row with %d bytes allocates %d bytes", lengthOfTheText, used)
	}
}

func TestACallerChangesNoHeldRowThroughAnAnswer(t *testing.T) {
	inBothVisitorStores(t, func(t *testing.T, store storeadapter.VisitorStore) {
		done(t, store.Put(t.Context(), visitor("visitor-1")))

		found := must[*storestypes.Visitor](t)
		found(store.Get(t.Context(), "visitor-1")).EarlierAddresses[0].City = "Paris"
		found(store.GetByEmail(t.Context(), email)).EarlierAddresses[0].City = "Paris"

		same(t, found(store.Get(t.Context(), "visitor-1")).EarlierAddresses[0].City, "Lyon")
	})
	inBothPassStores(t, func(t *testing.T, store storeadapter.PassStore, _ passchangesubscribeadapter.PassChangeSubscribe) {
		labelled := pass("pass-1", secret)
		labelled.Label = new(new("gold"))
		done(t, store.Put(t.Context(), labelled))

		found := must[*storestypes.StoredPass](t)
		**found(store.Get(t.Context(), "pass-1")).Label = "silver"
		**found(store.GetBySecret(t.Context(), secret)).Label = "silver"

		same(t, **found(store.Get(t.Context(), "pass-1")).Label, "gold")
	})
}
