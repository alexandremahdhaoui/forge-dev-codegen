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
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	stores         = "testdata/stores"
	storesInRust   = "../hexrust/testdata/stores"
	portOfALogin   = "      - kind: verifyToken\n"
	methodsOfStore = "    methods:\n"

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
)

func copyOfTheStores(t *testing.T) string {
	t.Helper()

	declared := goprogramtest.Read(t, storesInRust, "controllers.yaml")
	above, _, hasALogin := strings.Cut(declared, portOfALogin)
	_, below, hasMethods := strings.Cut(declared, methodsOfStore)

	if !hasALogin || !hasMethods {
		t.Fatalf("%s/controllers.yaml misses the port verifyToken or its methods", storesInRust)
	}

	root := goprogramtest.Copy(t, stores)
	goprogramtest.Write(t, root, "controllers.yaml", above+methodsOfStore+below)

	return root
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

type exchange struct {
	goRoot, rustRoot, directory string
}

func (e exchange) run(t *testing.T, language, test, file, answers string) string {
	t.Helper()

	command := exec.Command("go", "test", "-count=1", "-run", "^"+test+"$", "./internal/adapter/exchangeadapter")
	command.Dir = e.goRoot

	if language == "rust" {
		command = exec.Command("cargo", "test", "--test", "exchange")
		command.Dir = e.rustRoot
	}

	place := filepath.Join(e.directory, answers)
	command.Env = append(os.Environ(), "GOWORK=off", "CARGO_TARGET_DIR="+filepath.Join(e.rustRoot, "target"), "EXCHANGED_FILE="+filepath.Join(e.directory, file))

	if answers != "" {
		command.Env = append(command.Env, "ANSWERS_FILE="+place)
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

	e := exchange{goRoot: copyOfTheStores(t), rustRoot: programtest.Copy(t, storesInRust), directory: t.TempDir()}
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
}

func TestTheStoresKeepTheContractOfTheRustStores(t *testing.T) {
	t.Parallel()

	root := copyOfTheStores(t)
	goprogramtest.Build(t, root)
	goprogramtest.Go(t, root, "vet", "./...")
	goprogramtest.Go(t, root, "test", "-race", "./...")

	if findings, err := goldenpath.Check(goldenpath.Options{Layout: "go", RootDir: root}); err != nil || len(findings) > 0 {
		t.Errorf("the layers of the program with stores: %v and the error %v", findings, err)
	}

	bin := filepath.Join(t.TempDir(), "stores")
	goprogramtest.Go(t, root, "build", "-o", bin, "./cmd/stores")

	if stdout, stderr, code := play(t, bin, t.TempDir(), "", "rest"); code != 0 || stdout+stderr != "" {
		t.Errorf("the program that opens every store gives %d\n%s%s", code, stdout, stderr)
	}
}
