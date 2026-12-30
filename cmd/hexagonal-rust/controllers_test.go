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

package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
)

func TestAMistakeInTheControllersStandsInThatFile(t *testing.T) {
	root := programtest.CopyFiles(t, "../../demo/lsp-rust",
		"Cargo.toml", "controllers.yaml", "forge-dev.yaml", "wiring.yaml", "zz_generated_config_spec.yaml", "api/menu.v1.yaml",
		"e2e/cases.yaml", "e2e/forge-dev.yaml", "src/driver/cli/cli.yaml", "src/driver/cli/forge-dev.yaml", "src/driver/cli/zz_generated_cell.yaml",
		"src/driver/lsp/lsp.yaml", "src/driver/lsp/forge-dev.yaml", "src/driver/lsp/zz_generated_cell.yaml")
	cell := filepath.Join(root, ".")

	refusaltest.CheckControllers(t, GenerateInput{
		Name: "menu", Kind: "hexagonal", Language: "rust", SrcDir: cell,
		OpenapiSpec: programtest.Read(t, root, "api/menu.v1.yaml"),
		WiringSpec:  programtest.Read(t, root, "wiring.yaml"),
		Layout:      map[string]interface{}{"cells": []interface{}{"driver/cli", "driver/lsp"}},
	}, cell, "controllers.yaml", generate, NewHandlers().Generate, func(o *GenerateOutput) ([]Refusal, []string) {
		return o.Refusals, o.Reads
	})
}

func TestEachBlockOfTheControllersShowsTheLineOfItsMistake(t *testing.T) {
	const store = "  MemoStore:\n    storage: memos\n    row: Memo\n"

	for name, test := range map[string]struct{ old, new, want string }{
		"an unknown key of a setting": {
			"    format: directory\n", "    colour: red\n    format: directory\n", `18: unknown key "colour"`,
		},
		"a wrong type of a setting": {"  memoDir:\n    type: string\n", "  memoDir:\n    type: text\n", `17: type "text" is not a config type`},
		"a setting without a description": {
			"    description: Directory that holds the memos\n", "", `16: setting "memoDir": `,
		},
		"a wrong name of a type":       {"  Draft:\n", "  draft:\n", `22: type "draft": the name starts with an upper case letter`},
		"an unknown type of a field":   {"    mood: Mood\n", "    mood: Moody\n", `26: type "Draft": field "mood": Moody is not a type`},
		"an unknown scalar of a field": {"    text: string\n    title: string\n", "    text: text\n    title: string\n", `29: field "text": "text" is not a type`},
		"a type that holds itself":     {"  Title:\n    title: string\n", "  Title:\n    title: Title\n", `38: type "Title": it holds itself`},
		"an unknown key of a store":    {store, store + "    colour: red\n", `44: unknown key "colour"`},
		"an unknown row of a store":    {store, "  MemoStore:\n    storage: memos\n    row: Note\n", `41: store "MemoStore": its row Note is not a type`},
		"a store without a domain":     {store, "  MemoStore:\n    row: Memo\n", `41: store "MemoStore": it names no storage`},
		"a domain that is no name":     {store, "  MemoStore:\n    storage: my memos\n    row: Memo\n", `42: storage "my memos": the name is not camel case`},
		"a method that changes tables of two domains": {
			"controllers:\n  Memo:\n    ports:\n", "  TitleStore:\n    storage: titles\n    row: Title\n    key: title\n    lookups: []\n    adapters:\n      - sqlite\ncontrollers:\n  Memo:\n    ports:\n      - TitleStore\n",
			`62: controller "Memo": the method create can change tables of the domains memos with MemoStore and titles with TitleStore`,
		},
		"an unknown adapter of a store": {"      - sqlite\n", "      - postgres\n", `41: store "MemoStore": it names the adapter "postgres"`},
		"a store that nobody uses": {
			"controllers:\n", "  TitleStore:\n    storage: titles\n    row: Title\n    key: title\n    lookups: []\n    adapters:\n      - memory\ncontrollers:\n",
			`49: store "TitleStore": no controller lists it below ports`,
		},
		"an unknown input":             {"        input: Title\n", "        input: Heading\n", `64: method "find": input Heading is not a type`},
		"an unknown answer":            {"        input: Title\n        answer: Memo\n", "        input: Title\n        answer: Note\n", `64: method "find": answer Note is not a type`},
		"an unknown key of a method":   {"        changes: true\n", "        change: true\n", `78: unknown key "change"`},
		"an unknown kind of a port":    {"  Show:\n    ports:\n", "  Show:\n    ports:\n      - kind: sendLetter\n        name: Letters\n", `59: port "Letters" is of kind "sendLetter"`},
		"an unknown setting of a port": {"          directory: memoDir\n      - MemoStore\n", "          directory: noDir\n      - MemoStore\n", `58: port 0: `},
		"a port that nobody declares":  {"      - MemoStore\n    methods:\n      find:\n", "      - OtherStore\n    methods:\n      find:\n", `58: controller "Show": port OtherStore is not declared`},
		"a controller without methods": {"    methods:\n      find:\n        input: Title\n        answer: Memo\n", "", `57: controller "Show": it has no methods`},
		"a kind of an error":           {"    httpStatus: 400\n", "    kind: invalid\n", `81: unknown key "kind", the keys are httpStatus, message`},
		"an error without a status":    {"    httpStatus: 400\n", "", `80: error "memoHasNoText": it has no httpStatus`},
		"a status that is no error":    {"    httpStatus: 400\n", "    httpStatus: 200\n", `81: httpStatus is 200, and the status of an error is a number from 400 to 599`},
		"an error without a message":   {"    message: 'no memo has the title \"{memoTitle}\"'\n", "", `83: error "memoIsUnknown": it has no message`},
		"a login that nobody needs":    {"errors:\n", "login:\n  adapters:\n    - secret\nerrors:\n", `79: login: no method carries subject: true`},
		"a setting that nobody uses": {
			"settings:\n", "settings:\n  cacheDir:\n    type: string\n    format: directory\n    default: /a\n    description: Cache\n",
			`16: setting "cacheDir": no port and no default of another setting uses it`,
		},
		"a method that no command and no server calls": {
			"    methods:\n      find:\n", "    methods:\n      search:\n        input: Title\n        answer: Memo\n      find:\n",
			`64: no driver calls Show.search, remove the method`,
		},
		"an empty block": {
			"errors:\n  memoHasNoText:\n    httpStatus: 400\n    message: 'the memo \"{memoTitle}\" has no text'\n  memoIsUnknown:\n    httpStatus: 404\n    message: 'no memo has the title \"{memoTitle}\"'\n",
			"errors: {}\n", `79: errors is empty, leave the key out`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := programtest.CopyFiles(t, "../../demo/memo", "Cargo.toml", "controllers.yaml", "wiring.yaml",
				"src/driver/cli/forge-dev.yaml", "src/driver/cli/zz_generated_cell.yaml", "src/driver/rest/forge-dev.yaml", "src/driver/rest/zz_generated_cell.yaml")
			programtest.Change(t, root, "controllers.yaml", test.old, test.new)

			output, err := NewHandlers().Generate(context.Background(), GenerateInput{
				Name: "memo", Kind: "hexagonal", Language: "rust", SrcDir: root, WiringSpec: programtest.Read(t, root, "wiring.yaml"),
				Layout: map[string]any{"cells": []any{"driver/cli", "driver/rest"}},
			})
			if err != nil {
				t.Fatalf("the answer has no refusal: %v", err)
			}

			document := programtest.Read(t, root, "controllers.yaml")
			if found := refusaltest.LinesOf(t, document, output.Refusals); len(found) != 1 || !strings.HasPrefix(found[0], test.want) {
				t.Errorf("got  %q\nwant %q", found, test.want)
			}
		})
	}
}
