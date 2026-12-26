// Copyright 2024 Alexandre Mahdhaoui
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
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	demo      = "../../demo/lsp-rust"
	callsFile = "controllers.yaml"
	document  = "src/driver/lsp/lsp.yaml"
	cellFile  = "src/driver/lsp/forge-dev.yaml"
	schemas   = "api/menu.v1.yaml"
	bodies    = "src/controller/menu_controller.rs"
	archive   = "src/controller/archive_controller.rs"
	server    = "driver/lsp"
)

func copyOfTheDemo(t *testing.T) string {
	t.Helper()

	root := programtest.CopyFiles(t, demo, "Cargo.toml", "forge.yaml", "forge-dev.yaml", "wiring.yaml", "src/driver/cli/cli.yaml", "src/driver/cli/forge-dev.yaml", callsFile, document, cellFile, schemas, bodies, archive)
	programtest.Change(t, root, "Cargo.toml", "[[example]]\nname = \"cases\"\npath = \"e2e/zz_generated_cases.rs\"\n", "")

	return root
}

type change struct{ file, old, replacement, want string }

func checkRefusals(t *testing.T, changes map[string]change) {
	t.Helper()

	for what, tc := range changes {
		t.Run(what, func(t *testing.T) {
			root := copyOfTheDemo(t)
			programtest.Change(t, root, tc.file, tc.old, tc.replacement)

			_, err := programtest.GenerateCell(t, root, server)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("wanted a refusal that holds %q, got %v", tc.want, err)
			}

			t.Log(err)
		})
	}
}

func TestAWrongSpecIsRefusedByName(t *testing.T) {
	const (
		menu  = "      - menu.yaml\n"
		check = "      lintOnSave: Menu.checkPrices\n"
		match = "      match: Menu.isCopy\n"
		open  = "      openSource:\n        description: Open the source file\n        calls: Menu.sourceOfCopy\n"

		ports  = "controllers:\n  Archive:\n    ports:\n      - kind: readTypedDocuments\n        spec:\n          directory: archiveDir\n          schema: Menu\n    methods:\n      listDishes:\n        answer:\n          list: ServedDish\n      listMenus:\n        answer:\n          list: Menu\n  Menu:\n    ports:\n      - kind: readFile\n        spec:\n          directory: menuDir\n"
		prices = "    methods:\n      checkPrices:\n        input: Document\n"
		writes = "      - kind: writeFile\n        spec:\n          directory: menuDir\n"
		login  = "login:\n  adapters:\n    - secret\n"
	)

	checkRefusals(t, map[string]change{
		"an unknown key of the file":          {document, "documents:", "old: {}\ndocuments:", `unknown key "old", the keys are documents`},
		"an unknown key of a document":        {document, "schema: Menu", "shema: Menu", `unknown key "shema"`},
		"a document that fits no file":        {document, match, "", "documents.copy: files and calls.match are missing, so no file belongs to this kind, write patterns such as menu.yaml or weeks/*.yaml below files"},
		"an absolute pattern":                 {document, menu, "      - /menu.yaml\n", `documents.menu: files names "/menu.yaml", a pattern is a path below the root`},
		"a pattern above the project":         {document, menu, "      - ../menu.yaml\n", "a pattern is a path below the root"},
		"a pattern for every file":            {document, menu, "      - \"menus/**\"\n", `files names "menus/**", a pattern ends with the name of a file, such as **/menu.yaml`},
		"one pattern for two documents":       {document, menu, "      - weeks/*.yaml\n", `documents.week: files names "weeks/*.yaml", and documents.menu names "weeks/*.yaml", so one file can fit both, give each file one document`},
		"a pattern that covers another one":   {document, menu, "      - weeks/one.yaml\n", `documents.week: files names "weeks/*.yaml", and documents.menu names "weeks/one.yaml", so one file can fit both`},
		"a pattern with a question mark":      {document, menu, "      - men?.yaml\n", `reading lsp.yaml: documents.menu: files names "men?.yaml", and ? has no meaning in a pattern, only * stands for other text`},
		"a pattern with a list of letters":    {document, menu, "      - men[u].yaml\n", "and [ has no meaning in a pattern"},
		"a pattern with a list of names":      {document, menu, "      - \"{menu,dish}.yaml\"\n", "and { has no meaning in a pattern"},
		"a pattern of Windows":                {document, menu, "      - weeks\\a.yaml\n", `and \ has no meaning in a pattern`},
		"two stars inside one name":           {document, menu, "      - a**b.yaml\n", "** stands for directories, so write ** between two /, such as **/menu.yaml, or write one * for a part of a name"},
		"calls without an event":              {document, "    calls:\n" + check, "    calls: {}\n", "documents.menu: calls is empty, remove the key"},
		"an unknown schema":                   {document, "schema: Menu", "schema: Menus", "documents.menu: schema is Menus, the schemas of the OpenAPI document are Dish, Drink, Juice, Menu, Spec, Tea, Week"},
		"a schema without an OpenAPI file":    {cellFile, "openapi:\n  specPath: ../../../api/menu.v1.yaml\n", "", "forge-dev.yaml names no document with schemas below openapi.specPath"},
		"a document that checks nothing":      {document, "    schema: Menu\n    calls:\n" + check, "", "documents.menu: schema, calls.lint, calls.lintOnSave and actions are missing, so the server would do nothing"},
		"names without a schema":              {document, "      lint: Menu.warnInCopy\n", "      lint: Menu.warnInCopy\n      names: Menu.guests\n", "documents.copy: calls.names needs schema, because only a schema refers to a name"},
		"an empty list of actions":            {document, "    actions:\n" + open, "    actions: {}\n", "documents.copy: actions is empty, remove the key"},
		"an action without its text":          {document, "        description: Open the source file\n", "", "documents.copy.actions.openSource: description is missing, the editor shows this text in its menu"},
		"an action without a method":          {document, "        calls: Menu.sourceOfCopy\n", "", "documents.copy.actions.openSource: calls is missing, name the method that answers the place to open, such as calls: Menu.sourceOfCopy"},
		"an unknown key of an action":         {document, "        calls: Menu.sourceOfCopy\n", "        calls: Menu.sourceOfCopy\n        title: Open\n", `documents.copy.actions.openSource: unknown key "title", the keys are calls, description`},
		"an action that is not camel case":    {document, "      openSource:", "      open-source:", "documents.copy.actions.open-source: the name is not camel case"},
		"one action in two documents":         {document, "      lintOnSave: Menu.checkPrices\n", "      lintOnSave: Menu.checkPrices\n    actions:\n" + open, "documents.menu.actions.openSource: documents.copy declares the same action, give each action its own name"},
		"an action with the wrong answer":     {document, "calls: Menu.sourceOfCopy", "calls: Menu.guests", "documents.copy.actions.openSource.calls: Menu.guests answers list of Name, and the event needs the answer Target"},
		"a place without its line":            {callsFile, "  Target:\n    path: string\n    line: integer\n", "  Target:\n    path: string\n", "add these lines below types in controllers.yaml:\n  Target:\n    line: integer"},
		"a file type with a space":            {document, "fileType: menu-copy", "fileType: menu copy", `documents.copy: fileType is "menu copy", a type of Neovim holds small letters, digits, - and _`},
		"an unknown event":                    {document, "lintOnSave: Menu", "lintOnSav: Menu", "documents.menu.calls names the unknown event lintOnSav, the events are match, lint, lintOnSave, names"},
		"an unknown controller":               {document, "Menu.checkPrices", "Menus.checkPrices", "documents.menu.calls.lintOnSave: controllers.yaml has no controller Menus, the controllers are Archive, Menu"},
		"an unknown method":                   {document, "Menu.checkPrices", "Menu.checkPrizes", "controller Menu has no method checkPrizes, the methods are checkPrices, guests, isCopy, listGuests, sourceOfCopy, warnInCopy"},
		"a method with the wrong answer":      {document, "Menu.checkPrices", "Menu.guests", "documents.menu.calls.lintOnSave: the type Name has not every field that the editor needs"},
		"a question with a list as answer":    {document, "match: Menu.isCopy", "match: Menu.guests", "documents.copy.calls.match: Menu.guests answers list of Name, and the event needs the answer boolean"},
		"a lint with a boolean as answer":     {document, "lint: Menu.warnInCopy", "lint: Menu.isCopy", "documents.copy.calls.lint: Menu.isCopy answers boolean, and the event needs the answer list of Finding"},
		"a method without an input":           {document, "Menu.checkPrices", "Menu.listGuests", "Menu.listGuests takes no input, and the event hands over a document with path and text"},
		"a method that changes something":     {callsFile, ports + prices + "        answer:\n          list: Finding\n", ports + writes + prices + "        changes: true\n", "documents.menu.calls.lintOnSave: Menu.checkPrices changes something, and only a command can show the changes and ask"},
		"a method that needs a subject":       {callsFile, ports + prices, login + ports + prices + "        subject: true\n", "documents.menu.calls.lintOnSave: Menu.checkPrices needs a subject, and an editor carries no ticket"},
		"a finding without its line and rule": {callsFile, "    line: integer\n    column: integer\n    endColumn: integer\n    rule: string\n", "    column: integer\n    endColumn: integer\n", "add these lines below types in controllers.yaml:\n  Finding:\n    line: integer\n    rule: string"},
		"a document without its text":         {callsFile, "    path: string\n    text: string\n", "    path: string\n", "add these lines below types in controllers.yaml:\n  Document:\n    text: string"},
		"a line that is a text":               {callsFile, "    line: integer\n", "    line: string\n", "in controllers.yaml it is string"},
		"a severity that takes any text":      {callsFile, "    severity: Severity\n", "    severity: string\n", "Finding.severity and Finding.severity: outside it is one of error, warning, info, and in controllers.yaml it is any text, declare a type with enum there"},
		"a severity with an unknown word":     {callsFile, "      - info\n", "      - note\n", `Severity has the value "note", and outside it is one of error, warning, info`},
		"a severity that may be absent":       {callsFile, "    severity: Severity\n", "    severity:\n      optional: Severity\n", "outside it is one of error, warning, info, and in controllers.yaml it is optional of Severity"},
		"a misspelled severity":               {callsFile, "    severity: Severity\n", "    severty: Severity\n", `documents.copy.calls.lint: type "Finding": unknown field "severty" of type Severity, did you mean "severity"?`},
		"a misspelled optional severity":      {callsFile, "    severity: Severity\n", "    level:\n      optional: Severity\n", `type "Finding": unknown field "level" of type Severity, did you mean "severity"?`},
		"calls in the layout":                 {cellFile, "generate:\n", "layout:\n  calls:\n    lint: {}\ngenerate:\n", "calls stands in lsp.yaml"},
		"a crate that is missing":             {"Cargo.toml", "\nrust-lsp-common = ", "\nother-common = ", "Cargo.toml names no rust-lsp-common under [dependencies]"},
	})
}

func TestAServerWithoutAnyMethodIsRefusedWithTheEventsThatNameOne(t *testing.T) {
	root := copyOfTheDemo(t)
	programtest.Write(t, root, document, "documents:\n  menu:\n    files:\n      - menu.yaml\n    schema: Menu\n")

	_, err := programtest.GenerateCell(t, root, server)

	want := "no document names a method, add lint or names below calls of one document"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("wanted a refusal that holds %q, got %v", want, err)
	}
}

func TestAFindingMayHaveAFieldThatOnlyACommandPrints(t *testing.T) {
	const (
		severity = "    severity: Severity\n"
		price    = "    price: integer\n"
		wire     = "src/driver/lsp/zz_generated_wire.rs"
	)

	for name, change := range map[string]struct{ fields, severity string }{
		"beside the severity":  {severity + price, "severity: v.severity.as_str().to_string()"},
		"without any severity": {price, `severity: "error".to_string()`},
	} {
		t.Run(name, func(t *testing.T) {
			root := copyOfTheDemo(t)
			programtest.Change(t, root, callsFile, severity, change.fields)
			programtest.Change(t, root, callsFile, "    methods:\n      checkPrices:\n", "    methods:\n      listPrices:\n        answer:\n          list: Finding\n      checkPrices:\n")
			programtest.Change(t, root, "src/driver/cli/cli.yaml", "  guests:\n", "  prices:\n    description: Print each price\n    calls: Menu.listPrices\n    print: \"{price}\"\n  guests:\n")

			files, err := programtest.GenerateCell(t, root, server)
			if err != nil {
				t.Fatalf("generating the language server: %v", err)
			}

			if !strings.Contains(files[wire], change.severity) || strings.Contains(files[wire], "price") {
				t.Errorf("wanted %q and no price in\n%s", change.severity, files[wire])
			}

			commands, err := programtest.GenerateCell(t, root, "driver/cli")
			if err != nil {
				t.Fatalf("generating the commands: %v", err)
			}

			if !slices.ContainsFunc(slices.Collect(maps.Values(commands)), func(file string) bool { return strings.Contains(file, ".price") }) {
				t.Error("no command prints the price")
			}
		})
	}
}

func TestANameMayHaveAFieldWithTheTypeOfASeverity(t *testing.T) {
	root := copyOfTheDemo(t)
	programtest.Change(t, root, callsFile, "  Name:\n", "  Name:\n    importance: Severity\n")

	if _, err := programtest.GenerateCell(t, root, server); err != nil {
		t.Fatal(err)
	}
}

func TestTheManifestNamesTheCommandAndTheMethodsOfTheServer(t *testing.T) {
	files, err := programtest.GenerateCell(t, copyOfTheDemo(t), server)
	if err != nil {
		t.Fatal(err)
	}

	manifest := files["src/driver/lsp/zz_generated_cell.yaml"]

	for _, want := range []string{"- Menu.checkPrices", "- Menu.guests", "- Menu.isCopy", "- Menu.sourceOfCopy", "- Menu.warnInCopy", "type: LspDriver", "module: driver::lsp", "command: lsp"} {
		if !strings.Contains(manifest, want) {
			t.Errorf("the manifest lacks %q\n%s", want, manifest)
		}
	}
}
