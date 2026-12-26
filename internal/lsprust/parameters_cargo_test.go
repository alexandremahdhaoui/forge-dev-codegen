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

package lsprust_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	commandsFile = "src/driver/cli/cli.yaml"
	sellers      = "testdata/sellers"
)

func programWithSellers(t *testing.T, changes ...change) string {
	t.Helper()

	root := programtest.CopyFiles(t, demo, "Cargo.toml", "forge.yaml", "forge-dev.yaml", "wiring.yaml", "src/driver/cli/forge-dev.yaml", cellFile, schemas)
	programtest.Change(t, root, "Cargo.toml", "[[example]]\nname = \"cases\"\npath = \"e2e/zz_generated_cases.rs\"\n", "")

	for _, file := range []string{callsFile, commandsFile, document, bodies} {
		programtest.Write(t, root, file, programtest.Read(t, sellers, filepath.Base(file)))
	}

	for _, c := range changes {
		programtest.Change(t, root, c.file, c.old, c.replacement)
	}

	return root
}

func generatedProgram(t *testing.T, root string) (map[string]string, error) {
	t.Helper()

	for _, cell := range []string{"driver/cli", server} {
		files, err := programtest.GenerateCell(t, root, cell)
		if err != nil {
			return nil, err
		}

		for path, content := range files {
			programtest.Write(t, root, path, content)
		}
	}

	return programtest.GenerateRoot(t, root)
}

func TestALintReadsTheGeneralParametersOfTheProgram(t *testing.T) {
	root := programWithSellers(t)
	programtest.Build(t, root)

	target := t.TempDir()
	programtest.MustCargo(t, root, target, "build", "--bins")

	program := filepath.Join(target, "debug", "menu")

	programtest.Write(t, root, "menu.yaml", "dishes:\n  soup: {}\n")
	programtest.Write(t, root, ".config/menu/config.yaml", "currency: euro\napiKey: s3cret-key\nsellers:\n  - city: Rome\n    name: Ada\n  - city: Oslo\n    name: Bob\n")

	lint := func(arguments ...string) string {
		command := exec.Command(program, append([]string{"lint", root}, arguments...)...)
		command.Env = []string{"HOME=" + root}

		out, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("an info keeps the exit code 0, got %v\n%s", err, out)
		}

		return string(out)
	}

	place := root + "/menu.yaml:1:1: info: "

	if want, got := place+"Ada in Rome sells for euro\n"+place+"Bob in Oslo sells for euro\n", lint(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	if want, got := place+"Ada in Rome sells for dollar\n"+place+"Bob in Oslo sells for dollar\n", lint("--currency", "dollar"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	e := openEditor(t, program, root)
	e.opens("menu.yaml", "dishes: {}\n", "info: Ada in Rome sells for euro", "info: Bob in Oslo sells for euro")
	e.end()
}

func TestASecretParameterNeverReachesTheLanguageServer(t *testing.T) {
	root := programWithSellers(t)

	files, err := generatedProgram(t, root)
	if err != nil {
		t.Fatal(err)
	}

	main := files["src/bin/zz_generated_menu.rs"]

	for _, function := range []string{"fn run_lsp(", "fn run_lint("} {
		_, body, found := strings.Cut(main, function)
		body, _, _ = strings.Cut(body, "\n}\n")

		if !found || !strings.Contains(body, "config.currency") || strings.Contains(body, "api_key") {
			t.Errorf("%s reads currency and never the secret\n%s", function, body)
		}
	}

	if !strings.Contains(main, "config.api_key") {
		t.Errorf("the command reads the secret\n%s", main)
	}

	withSecret := programWithSellers(t, change{file: callsFile, old: "    text: string\n", replacement: "    text: string\n    apiKey:\n      type: string\n      x-secret: true\n"})

	want := "documents.menu.calls.lint: Document.apiKey is a secret, and a message or a log of the language server could show the secret, remove the field"
	if _, err := generatedProgram(t, withSecret); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want the refusal %q, got %v", want, err)
	}
}

func TestAFieldOfADocumentWithoutAGeneralParameterIsRefused(t *testing.T) {
	const text = "    text: string\n"

	for name, test := range map[string]struct {
		changes []change
		want    string
	}{
		"no parameter has the name": {
			[]change{{file: callsFile, old: text, replacement: text + "    colour: string\n"}},
			`wiring driver "lsp": its methods read the field colour, and cli.yaml has no general parameter with this name, declare the parameter and list it in no command. The general parameters are apiKey, currency, sellers`,
		},
		"the parameter belongs to one command": {
			[]change{
				{file: callsFile, old: text, replacement: text + "    city: string\n"},
				{file: callsFile, old: "  Filter:\n", replacement: "  Filter:\n    city: string\n"},
				{file: commandsFile, old: "parameters:\n", replacement: "parameters:\n  city:\n    type: string\n    description: City of the seller\n"},
				{file: commandsFile, old: "    calls: Menu.listSellers\n", replacement: "    calls: Menu.listSellers\n    parameters:\n      - city\n"},
			},
			"its methods read the field city, and cli.yaml has no general parameter with this name",
		},
		"the field has another type": {
			[]change{{file: callsFile, old: text + "    currency: string\n", replacement: text + "    currency: integer\n"}},
			"the parameter currency is string, and Document.currency is integer",
		},
		"two methods read the field with two types": {
			[]change{
				{file: callsFile, old: "  Filter:\n", replacement: "  Draft:\n    path: string\n    text: string\n    currency: integer\n  Filter:\n"},
				{file: callsFile, old: "    methods:\n", replacement: "    methods:\n      isMenu:\n        input: Draft\n        answer: boolean\n"},
				{file: document, old: "      lint: Menu.offers\n", replacement: "      lint: Menu.offers\n      match: Menu.isMenu\n"},
			},
			"the methods of the language server read currency with two types, and one of them is string in Document, give the field one name and one type",
		},
	} {
		if _, err := generatedProgram(t, programWithSellers(t, test.changes...)); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: got %v, want %s", name, err, test.want)
		}
	}
}
