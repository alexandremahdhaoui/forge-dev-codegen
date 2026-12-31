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

package hexgo_test

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/testenvsqlite"
)

const (
	stores         = "testdata/stores"
	storesInRust   = "../hexrust/testdata/stores"
	portOfALogin   = "      - kind: verifyToken\n"
	methodsOfStore = "    methods:\n"

	serverOfTheStores       = "testdata/stores_server"
	serverOfTheStoresInRust = "../hexrust/testdata/stores_server"
	documentOfTheServer     = "api/stores.v1.yaml"

	fieldsOfEveryShape = `    edits: integer
    mood: Mood
    moods:
      map: Mood
    weights:
      list: number
  Mood:
    enum:
      - calm
      - very-loud
`

	twoDomainsInOneNewFile = `package storeadapter

import (
	"path/filepath"
	"testing"
)

func TestTwoDomainsInOneNewFile(t *testing.T) {
	path, databases := filepath.Join(t.TempDir(), "shared.db"), NewSqliteDatabases()

	if _, err := NewGuestStoreSqlite(t.Context(), GuestStoreSqliteConfig{Path: path}, databases); err != nil {
		t.Fatal(err)
	}

	if _, err := NewOrderStoreSqlite(t.Context(), OrderStoreSqliteConfig{Path: path}, databases); err != nil {
		t.Fatal(err)
	}
}
`
)

func copyOfTheStores(t *testing.T) string {
	t.Helper()

	declared := goprogramtest.Read(t, storesInRust, "controllers.yaml")
	above, rest, hasALogin := strings.Cut(declared, portOfALogin)
	_, below, hasMethods := strings.Cut(rest, methodsOfStore)

	if !hasALogin || !hasMethods {
		t.Fatalf("%s/controllers.yaml misses the port verifyToken or its methods", storesInRust)
	}

	root := goprogramtest.Copy(t, stores)
	goprogramtest.Write(t, root, "controllers.yaml", above+methodsOfStore+below)

	return root
}

func copyOfTheStoresWithAServer(t *testing.T) string {
	t.Helper()

	root := copyOfTheStores(t)
	programtest.CopyOver(t, root, serverOfTheStores)
	goprogramtest.Write(t, root, documentOfTheServer, goprogramtest.Read(t, serverOfTheStoresInRust, documentOfTheServer))
	goprogramtest.Change(t, root, "controllers.yaml", programtest.ErrorOfTheStores, programtest.ErrorOfTheStores+programtest.StatusOfTheError)

	return root
}

func TestOnlyADomainThatAServerUsesHasATableForEvents(t *testing.T) {
	storesWith := func(root, text string) []string {
		names := []string{}

		for file, content := range goprogramtest.Build(t, root) {
			if strings.HasSuffix(file, ".go") && strings.Contains(content, text) {
				names = append(names, strings.TrimPrefix(file, "internal/adapter/storeadapter/zz_generated."))
			}
		}

		return slices.Sorted(slices.Values(names))
	}

	if files := storesWith(copyOfTheStores(t), "outbox"); len(files) > 0 {
		t.Errorf("a program without a server writes events in %v", files)
	}

	const writes = "INSERT INTO outbox"

	records := []string{"badge_store_sqlite.go", "order_store_sqlite.go", "sample_store_sqlite.go"}
	root := copyOfTheStoresWithAServer(t)

	if files := storesWith(root, writes); !slices.Contains(files, records[1]) || !slices.Contains(files, "stay_store_sqlite.go") {
		t.Errorf("a program whose server uses both domains writes events only in %v", files)
	}

	programtest.RemoveTheBookingFromTheServer(t, root, "internal/driver/restdriver/forge-dev.yaml")

	if files := storesWith(root, writes); !slices.Equal(files, records) {
		t.Errorf("a server of the domain records writes events in %v, want %v", files, records)
	}

	goprogramtest.Go(t, root, "build", "./...")
}

func TestATypeWithTheNameOfTheFunctionThatMakesAStoredRowIsRefused(t *testing.T) {
	root := copyOfTheStores(t)
	goprogramtest.Change(t, root, "controllers.yaml", "  Voucher:\n", "  StoredVoucherOf:\n    id: string\n  Voucher:\n")

	files, err := goprogramtest.GenerateCommands(t, root)
	if err != nil {
		t.Fatal(err)
	}

	for file, content := range files {
		goprogramtest.Write(t, root, file, content)
	}

	const want = "types: the function that makes StoredVoucher gets the Go name StoredVoucherOf, and the type StoredVoucherOf has the same name, rename one of them"
	if _, err := goprogramtest.GenerateRoot(t, root); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("got  %v\nwant %s", err, want)
	}
}

var longestWrite = regexp.MustCompile(`the longest write of .* ms`)

type exchange struct {
	goRoot, rustRoot, directory string
}

var stepsInRust = map[string]string{
	"TestBothLanguagesUseOneFile":              "both_languages_use_one_file",
	"TestAWriterAmongOtherWritersLosesNoWrite": "a_writer_among_other_writers_loses_no_write",
}

func (e exchange) command(language, test, file string, settings ...string) *exec.Cmd {
	command := exec.Command("go", "test", "-v", "-count=1", "-run", "^"+test+"$", "./internal/adapter/exchangeadapter")
	command.Dir = e.goRoot

	if language == "rust" {
		command = exec.Command("cargo", "test", "--test", "exchange", "--", "--exact", "--nocapture", stepsInRust[test])
		command.Dir = e.rustRoot
	}

	command.Env = append(os.Environ(), "GOWORK=off", "CARGO_TARGET_DIR="+filepath.Join(e.rustRoot, "target"), "EXCHANGED_FILE="+filepath.Join(e.directory, file))
	command.Env = append(command.Env, settings...)

	return command
}

func (e exchange) everyWriterSavesItsRows(t *testing.T, file string) {
	t.Helper()

	languages := map[string]string{"go-1": "go", "go-2": "go", "rust-1": "rust", "rust-2": "rust"}
	names := strings.Join(slices.Sorted(maps.Keys(languages)), ",")

	var writers sync.WaitGroup
	for writer, language := range languages {
		writers.Go(func() {
			out, err := e.command(language, "TestAWriterAmongOtherWritersLosesNoWrite", file, "WRITER="+writer, "WRITERS="+names).CombinedOutput()
			if err != nil {
				t.Errorf("%s: %v\n%s", writer, err, out)

				return
			}

			t.Log(longestWrite.FindString(string(out)))
		})
	}

	writers.Wait()

	tables := e.run(t, "go", "TestEveryTableAsText", file, "tables-of-the-writers")

	for writer := range languages {
		for what, line := range map[string]string{"rows": `"alias":"` + writer + `"`, "events": `"objectId":"` + writer + `-`} {
			if saved := strings.Count(tables, line); saved != 500 {
				t.Errorf("the file holds %d %s of %s, want 500", saved, what, writer)
			}
		}
	}
}

func (e exchange) run(t *testing.T, language, test, file, answers string) string {
	t.Helper()

	command := e.command(language, test, file)
	if answers != "" {
		command.Env = append(command.Env, "ANSWERS_FILE="+filepath.Join(e.directory, answers))
	}

	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%s %s %s: %v\n%s", language, test, file, err, out)
	}

	if answers == "" {
		return ""
	}

	return goprogramtest.Read(t, e.directory, answers)
}

func TestGoAndRustReadAndWriteTheSameDatabaseFile(t *testing.T) {
	t.Parallel()

	const (
		steps  = "TestBothLanguagesUseOneFile"
		tables = "TestEveryTableAsText"
	)

	e := exchange{goRoot: copyOfTheStoresWithAServer(t), rustRoot: programtest.Copy(t, storesInRust), directory: t.TempDir()}
	programtest.CopyOver(t, e.rustRoot, serverOfTheStoresInRust)
	programtest.Change(t, e.rustRoot, "controllers.yaml", programtest.ErrorOfTheStores, programtest.ErrorOfTheStores+programtest.StatusOfTheError)

	for _, root := range []string{e.goRoot, e.rustRoot} {
		goprogramtest.Change(t, root, "controllers.yaml", "    edits: integer\n", fieldsOfEveryShape)
	}

	goprogramtest.Build(t, e.goRoot)
	goprogramtest.Write(t, e.goRoot, "internal/adapter/exchangeadapter/exchange_test.go", goprogramtest.Read(t, "testdata/exchange", "exchange_test.go"))
	programtest.Build(t, e.rustRoot)
	programtest.Write(t, e.rustRoot, "tests/exchange.rs", programtest.Read(t, "testdata/exchange", "exchange.rs"))
	programtest.MustCargo(t, e.rustRoot, filepath.Join(e.rustRoot, "target"), "test", "--no-run", "--test", "exchange")

	e.run(t, "go", "TestARowThatRustCannotReadIsRefused", "refused.db", "")
	e.run(t, "go", steps, "from-go.db", "")
	e.run(t, "rust", steps, "from-rust.db", "")

	same := func(what, fromGo, fromRust string) {
		t.Helper()

		if fromGo != fromRust || fromGo == "" {
			t.Errorf("%s differ\nGo\n%s\nRust\n%s", what, fromGo, fromRust)
		}
	}

	same("the tables", e.run(t, "go", tables, "from-go.db", "go-tables"), e.run(t, "go", tables, "from-rust.db", "rust-tables"))
	same("the answers", e.run(t, "go", steps, "from-rust.db", "go-answers"), e.run(t, "rust", steps, "from-go.db", "rust-answers"))
	same("the tables after the exchange", e.run(t, "go", tables, "from-rust.db", "go-tables"), e.run(t, "go", tables, "from-go.db", "rust-tables"))

	e.everyWriterSavesItsRows(t, "from-go.db")
}

func TestTheStoresKeepTheContractOfTheRustStores(t *testing.T) {
	t.Parallel()

	root := copyOfTheStoresWithAServer(t)
	goprogramtest.Build(t, root)
	goprogramtest.Go(t, root, "vet", "./...")
	goprogramtest.Go(t, root, "test", "-race", "./...")

	if findings, err := goldenpath.Check(goldenpath.Options{Layout: "go", RootDir: root}); err != nil || len(findings) > 0 {
		t.Errorf("the layers of the program with stores: %v and the error %v", findings, err)
	}
}

func TestAProgramWithoutAServerCreatesTheTablesOfItsStoresAndNoOtherTable(t *testing.T) {
	t.Parallel()

	root := copyOfTheStores(t)
	goprogramtest.Build(t, root)
	goprogramtest.Go(t, root, "vet", "./...")

	bin := filepath.Join(t.TempDir(), "stores")
	goprogramtest.Go(t, root, "build", "-o", bin, "./cmd/stores")

	home := t.TempDir()
	hotel, records, old := filepath.Join(home, "hotel.db"), filepath.Join(home, "records.db"), filepath.Join(home, "old.db")

	expect := func(want string, exit int, words ...string) {
		t.Helper()

		if stdout, stderr, code := play(t, bin, home, "", words...); code != exit || stdout+stderr != want {
			t.Errorf("%v gives %d\ngot  %s%s\nwant %s", words, code, stdout, stderr, want)
		}
	}

	expect("stores: loading the configuration: resolving hotel_storage_sqlite_path when hotel_storage is sqlite: set it with --hotel-storage-sqlite-path, STORES_HOTEL_STORAGE_SQLITE_PATH or the config file: required config key has no value\n", 1, "rest")
	expect("stores: unknown value of --hotel-storage, expected memory, sqlite. The value is not shown because it may contain a secret\n", 1, "rest", "--hotel-storage=postgres")
	expect("", 0, "rest", "--hotel-storage-sqlite-path="+hotel)
	expect("", 0, "file", "--records-storage-sqlite-path="+records)
	expect("", 0, "rest", "--hotel-storage=memory")

	files, err := filepath.Glob(filepath.Join(home, "*.db"))
	if err != nil || !slices.Equal(files, []string{hotel, records}) {
		t.Errorf("two domains created the files %v and the error is %v", files, err)
	}

	writer, err := testenvsqlite.DetectWriter()
	if err != nil {
		t.Skip(err)
	}

	if err := writer.Write(t.Context(), old, `CREATE TABLE "Badge" ("id" TEXT PRIMARY KEY, body TEXT NOT NULL);`); err != nil {
		t.Fatal(err)
	}

	goprogramtest.Write(t, root, "internal/adapter/storeadapter/domains_test.go", twoDomainsInOneNewFile)

	command := exec.Command("go", "test", "-count=1", "-run", "TestTwoDomainsInOneNewFile", "./internal/adapter/storeadapter")
	command.Dir, command.Env = root, append(os.Environ(), "GOWORK=off")

	if out, err := command.CombinedOutput(); err != nil || strings.Contains(string(out), "created the table") {
		t.Errorf("two domains in one new file end with %v and print\n%s", err, out)
	}

	inTheOldFile := "--records-storage-sqlite-path=" + old
	created := "created the table %q in the sqlite file " + strconv.Quote(old) + ", because the file existed without this table\n"

	expect("stores: building BadgeStore: the sqlite file "+strconv.Quote(old)+` is not empty and lacks these tables of the program: "order", "sample". `+
		"Check the path of the file. If the file is the right one, "+
		"start the program once with --records-storage-sqlite-create-missing-tables, and the program creates the tables without rows\n", 1, "file", inTheOldFile)
	expect(fmt.Sprintf(created+created, "order", "sample"), 0, "file", inTheOldFile, "--records-storage-sqlite-create-missing-tables")
	expect("", 0, "file", inTheOldFile)
}
