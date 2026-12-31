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

package storeadapter

import (
	"path/filepath"
	"testing"
)

func TestARunningStoreForcesTheEndOfEachTransactionOntoTheDisk(t *testing.T) {
	const extra = 3

	databases := NewSqliteDatabases()
	if _, err := NewGuestStoreSqlite(t.Context(), GuestStoreSqliteConfig{Path: filepath.Join(t.TempDir(), "hotel.db")}, databases); err != nil {
		t.Fatal(err)
	}

	for file, held := range databases.files {
		var (
			synchronous int
			journal     string
		)

		if err := held.database.QueryRowContext(t.Context(), "SELECT synchronous, journal_mode FROM pragma_synchronous, pragma_journal_mode").Scan(&synchronous, &journal); err != nil {
			t.Fatal(err)
		}

		if synchronous != extra || journal != "delete" {
			t.Errorf("the file %s has the setting synchronous %d and the journal mode %s", file, synchronous, journal)
		}
	}
}
