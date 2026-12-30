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
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"example.org/stores/internal/adapter/storeadapter"
)

const (
	oneBadge   = `CREATE TABLE "badge" ("id" TEXT PRIMARY KEY, body TEXT NOT NULL); INSERT INTO "badge" VALUES ('ada', '{}');`
	notes      = "CREATE TABLE note (text TEXT); INSERT INTO note VALUES ('of another program');"
	everyTable = "badge order outbox sample"
)

func fileWith(t *testing.T, script string) string {
	t.Helper()

	path := freePath(t)
	database := otherProgram(t, path)
	run(t, database, script)
	done(t, database.Close())

	return path
}

func openRecords(t *testing.T, path string, createsMissingTables bool) error {
	t.Helper()

	_, err := storeadapter.NewSqliteDatabases().Open(t.Context(), path, storeadapter.DomainOfRecords, createsMissingTables)

	return err
}

func textsOf(t *testing.T, path, query string) string {
	t.Helper()

	database := otherProgram(t, path)

	rows, err := database.Query(query)
	if err != nil {
		t.Fatal(err)
	}

	texts := []string{}

	for rows.Next() {
		var text string
		done(t, rows.Scan(&text))
		texts = append(texts, text)
	}

	done(t, errors.Join(rows.Err(), rows.Close(), database.Close()))

	return strings.Join(texts, " ")
}

func tablesOf(t *testing.T, path string) string {
	t.Helper()

	return textsOf(t, path, "SELECT name FROM sqlite_schema WHERE type = 'table' AND name <> 'sqlite_sequence' ORDER BY name")
}

func bytesOf(t *testing.T, path string) map[string]string {
	t.Helper()

	held := map[string]string{}

	for _, suffix := range []string{"", "-journal", "-wal"} {
		content, err := os.ReadFile(path + suffix)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}

		done(t, err)
		held[suffix] = string(content)
	}

	return held
}

func refusedWithoutAChange(t *testing.T, path, tables string) {
	t.Helper()

	done(t, os.Chmod(path, 0o644))
	before := bytesOf(t, path)

	refused(t, openRecords(t, path, false), `the sqlite file "`+path+`" is not empty and lacks these tables of the program: `+tables+
		`. Check the path of the file. If the file is the right one, `+
		`start the program once with --records-storage-sqlite-create-missing-tables, and the program creates the tables without rows`)

	for suffix, content := range bytesOf(t, path) {
		if before[suffix] != content {
			t.Errorf("the refused start changed the file %q", path+suffix)
		}
	}

	same(t, len(bytesOf(t, path)), len(before))
	same(t, modeOf(t, path), fs.FileMode(0o644))
}

func copyOfAFileInUse(t *testing.T, from string) string {
	t.Helper()

	path := freePath(t)
	for suffix, content := range bytesOf(t, from) {
		done(t, os.WriteFile(path+suffix, []byte(content), 0o600))
	}

	return path
}

func TestANewFileAndAnEmptyFileGetEveryTable(t *testing.T) {
	noBytes := freePath(t)
	done(t, os.WriteFile(noBytes, nil, 0o600))

	noTables := fileWith(t, "PRAGMA user_version = 7")
	if len(bytesOf(t, noTables)[""]) == 0 {
		t.Fatal("the file without tables has no bytes")
	}

	for _, path := range []string{freePath(t), noBytes, noTables} {
		done(t, openRecords(t, path, false))
		same(t, tablesOf(t, path), everyTable)
	}
}

func TestAFileWithEveryTableOpensAndKeepsEveryByte(t *testing.T) {
	path := freePath(t)
	done(t, openRecords(t, path, false))

	before := bytesOf(t, path)

	for _, createsMissingTables := range []bool{false, true} {
		done(t, openRecords(t, path, createsMissingTables))

		if after := bytesOf(t, path); after[""] != before[""] || len(after) != len(before) {
			t.Error("a start changed a file with every table")
		}
	}
}

func TestAFileWithSomeTablesIsRefusedUntilTheUserAllowsTheNewTables(t *testing.T) {
	path := fileWith(t, oneBadge)

	refusedWithoutAChange(t, path, `"order", "sample", "outbox"`)

	done(t, openRecords(t, path, true))
	same(t, tablesOf(t, path), everyTable)
	same(t, textsOf(t, path, "SELECT id FROM badge"), "ada")
	done(t, openRecords(t, path, false))
}

func TestAFileThatLacksOnlyTheTableOutboxIsRefused(t *testing.T) {
	path := freePath(t)
	done(t, openRecords(t, path, false))
	run(t, otherProgram(t, path), "DROP TABLE outbox")

	refusedWithoutAChange(t, path, `"outbox"`)
}

func TestAFileOfAnotherProgramIsRefusedUntilTheUserAllowsTheNewTables(t *testing.T) {
	path := fileWith(t, notes)

	refusedWithoutAChange(t, path, `"badge", "order", "sample", "outbox"`)

	done(t, openRecords(t, path, true))
	same(t, textsOf(t, path, "SELECT text FROM note"), "of another program")
	done(t, openRecords(t, path, false))
}

func TestAViewInPlaceOfATableIsRefusedByItsNameEvenWhenTheUserAllowsNewTables(t *testing.T) {
	path := fileWith(t, oneBadge+" CREATE VIEW Outbox AS SELECT 1")
	before := bytesOf(t, path)

	for _, createsMissingTables := range []bool{false, true} {
		refused(t, openRecords(t, path, createsMissingTables), `the sqlite file "`+path+`" holds a view in place of these tables of the program: "outbox". `+
			"Check the path of the file, or remove the view")

		if !maps.Equal(bytesOf(t, path), before) {
			t.Error("the refused start changed the file")
		}
	}
}

func TestARefusedStartLeavesTheWriteAheadLogOfAnotherProgramAlone(t *testing.T) {
	path := fileWith(t, oneBadge)
	other := otherProgram(t, path)
	run(t, other, "PRAGMA journal_mode = wal")
	run(t, other, "INSERT INTO badge VALUES ('bob', '{}')")

	refusedWithoutAChange(t, path, `"order", "sample", "outbox"`)

	leftAfterACrash := copyOfAFileInUse(t, path)
	if len(bytesOf(t, leftAfterACrash)["-wal"]) == 0 {
		t.Fatal("the copy has no write-ahead log")
	}

	refusedWithoutAChange(t, leftAfterACrash, `"order", "sample", "outbox"`)
	same(t, textsOf(t, leftAfterACrash, "SELECT id FROM badge ORDER BY id"), "ada bob")
}

func TestAFileWithAnUnfinishedTransactionOfACrashOpensWithoutItsChanges(t *testing.T) {
	path := freePath(t)
	done(t, openRecords(t, path, false))

	other := otherProgram(t, path)
	run(t, other, "INSERT INTO badge VALUES ('ada', '{}'); PRAGMA cache_size = 1; BEGIN; "+
		"WITH RECURSIVE number(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM number WHERE n < 2000) "+
		"INSERT INTO badge SELECT n || hex(randomblob(200)), '{}' FROM number;")

	leftAfterACrash := copyOfAFileInUse(t, path)
	if len(bytesOf(t, leftAfterACrash)["-journal"]) == 0 {
		t.Fatal("the copy has no journal")
	}

	done(t, openRecords(t, leftAfterACrash, false))
	same(t, textsOf(t, leftAfterACrash, "SELECT id FROM badge"), "ada")
}

func TestASecondDomainInAnOlderFileNeedsItsOwnPermission(t *testing.T) {
	path := freePath(t)
	done(t, openRecords(t, path, false))

	databases := storeadapter.NewSqliteDatabases()
	must[*storeadapter.SqliteDatabase](t)(databases.Open(t.Context(), path, storeadapter.DomainOfRecords, true))

	_, err := databases.Open(t.Context(), path, storeadapter.DomainOfHotel, false)
	if err == nil || !strings.Contains(err.Error(), `"guest"`) || !strings.Contains(err.Error(), "--hotel-storage-sqlite-create-missing-tables") {
		t.Fatalf("the refusal names no table or no flag of the domain hotel: %v", err)
	}

	if strings.Contains(err.Error(), `"outbox"`) {
		t.Errorf("the refusal names a table that exists: %v", err)
	}

	must[*storeadapter.SqliteDatabase](t)(databases.Open(t.Context(), path, storeadapter.DomainOfHotel, true))

	if tables := strings.Fields(tablesOf(t, path)); !slices.Contains(tables, "guest") {
		t.Errorf("the file holds only the tables %v", tables)
	}
}
