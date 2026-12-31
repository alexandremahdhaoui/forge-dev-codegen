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
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexgo"
)

const (
	adapterDirectory = "internal/adapter/clockadapter/"
	fixedNow         = "func fixedNow(ctx context.Context, adapter *fixed) (string, error)"
)

func rootAfter(t *testing.T, change func(root string)) error {
	t.Helper()

	root := goprogramtest.Copy(t, desk)

	files, err := goprogramtest.GenerateCommands(t, root)
	if err != nil {
		t.Fatal(err)
	}

	for file, content := range files {
		goprogramtest.Write(t, root, file, content)
	}

	change(root)

	_, err = goprogramtest.GenerateRoot(t, root)

	return err
}

func TestAWrongFileOfAPersonIsRefusedWithTheSignatureThatItNeeds(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct{ file, old, new, want string }{
		"a function with another answer": {
			"fixed_now.go", "(string, error)", "(int, error)", "fixed_now.go does not hold the expected code, write " + fixedNow,
		},
		"a function with another name": {
			"fixed_now.go", "func fixedNow", "func now", "fixed_now.go does not hold the expected code, write " + fixedNow,
		},
		"a struct with another name": {
			"fixed.go", "type fixed", "type frozen", "fixed.go does not hold the expected code, write type fixed struct",
		},
		"a file that is no Go code": {"fixed.go", "struct", "strukt {", "fixed.go is no Go code: "},
		"an adapter of one system without its build line": {
			"system_now.go", "//go:build linux\n", "", "system_now.go needs the first line //go:build linux, because the adapter has the target linux",
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := rootAfter(t, func(root string) { goprogramtest.Change(t, root, adapterDirectory+test.file, test.old, test.new) })

			want := `runConcreteFunctions port "Clock": ` + adapterDirectory + test.want
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("got  %v\nwant %s", err, want)
			}
		})
	}
}

func TestEveryMissingFileIsNamedAtOnce(t *testing.T) {
	t.Parallel()

	err := rootAfter(t, func(root string) {
		for _, file := range []string{"fixed_now.go", "system_open.go"} {
			if err := os.Remove(filepath.Join(root, adapterDirectory, file)); err != nil {
				t.Fatal(err)
			}
		}
	})

	for _, want := range []string{
		"fixed_now.go is missing, create the file with " + fixedNow,
		"system_open.go is missing, create the file with func openSystem(ctx context.Context, config SystemConfig) (*system, error)",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}

func TestTheRootComparesTheParametersOfACommandWithTheInputOfItsMethod(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct{ input, want string }{
		"a field without a parameter": {
			"        input: Draft\n", `wiring the command "open": Draft.importance gets no value, give the command a parameter with this name`,
		},
		"a parameter without a field": {
			"        input: Answer\n", `wiring the command "open": it reads the parameter title, and Answer has no field with this name, the fields are text`,
		},
		"a method without an input": {
			"", `wiring the command "open": it reads the parameter title, and the method takes no input`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := rootAfter(t, func(root string) {
				goprogramtest.Change(t, root, "controllers.yaml", "      open:\n        input: Title\n", "      open:\n"+test.input)
			})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}

func TestADeclarationWithoutGoCodeIsRefusedByName(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct{ file, old, new, want string }{
		"a store in a file without the library of SQLite": {
			"controllers.yaml", "controllers:\n  Mail:\n    ports:\n",
			"stores:\n  TitleStore:\n    storage: titles\n    row: Title\n    key: title\n    lookups: []\n    adapters:\n      - sqlite\ncontrollers:\n  Mail:\n    ports:\n      - TitleStore\n",
			`modernc.org/sqlite`,
		},
		"a login through a missing client": {
			"controllers.yaml", "controllers:\n  Mail:\n    ports:\n",
			"login:\n  adapters:\n    - client\n  spec:\n    client:\n      port: IdentityClient\n      rpc: VerifyTicket\n      request:\n        token: token\n      reply:\n        id: account_id\ncontrollers:\n  Door:\n    methods:\n      open:\n        subject: true\n  Mail:\n    ports:\n",
			`login: declaring the client adapter of TicketVerifier: port "IdentityClient" is provided by no cell, the cells provide none`,
		},
		"a stream that no server answers": {
			"controllers.yaml", "      ask:\n", "      watch:\n        stream: Answer\n      ask:\n",
			`no driver calls Mail.watch, remove the method from controllers.yaml or call it in a driver`,
		},
		"a port without a kind": {
			"controllers.yaml", "controllers:\n  Mail:\n    ports:\n", "controllers:\n  Mail:\n    ports:\n      - PostOffice\n",
			`controller "Mail": port PostOffice is not declared, give the entry a kind`,
		},
		"a type and a value of an enum with one name": {
			"controllers.yaml", "  Mood:\n", "  MoodCalm:\n    text: string\n  Mood:\n",
			`types: the type MoodCalm gets the Go name MoodCalm, and the value "calm" of Mood has the same name, rename one of them`,
		},
		"a method that Go reads as a test": {
			"controllers.yaml", "- name: now", "- name: runTest", `method "runTest": Go reads the last word of the file name as a system or as a test, choose another name`,
		},
		"a method for another system": {
			"controllers.yaml", "- name: now", "- name: sealNacl", `method "sealNacl": Go reads the last word of the file name as a system or as a test, choose another name`,
		},
		"a field that hides the method of a type with a secret": {
			"controllers.yaml", "  Note:\n    byMood:\n", "  Note:\n    format: string\n    byMood:\n",
			"types: Note: a field gets the Go name Format, and the generated method Format hides the secrets and the personal data, choose another name",
		},
		"a setting that hides the method of the config": {
			"controllers.yaml", "              time:\n", "              format:\n",
			`adapter "fixed": config: a field gets the Go name Format, and the generated method Format hides the secrets and the personal data, choose another name`,
		},
		"a setting with the name of the generated version": {
			"controllers.yaml", "              time:\n", "              programVersion:\n",
			`adapter "fixed": config: a field gets the Go name ProgramVersion, and the generator adds this field with the version of the program, choose another name`,
		},
		"a missing library": {
			"go.mod", "\tgolang.org/x/sys v0.51.0\n", "", "the port kind readFile needs the library golang.org/x/sys, and go.mod does not require it, run go get golang.org/x/sys",
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := rootAfter(t, func(root string) { goprogramtest.Change(t, root, test.file, test.old, test.new) })
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}

func TestAListOfObjectsAsAParameterIsRefusedInAGoProgram(t *testing.T) {
	root := goprogramtest.Copy(t, desk)
	goprogramtest.Change(t, root, "controllers.yaml", "    tags:\n      list: string\n    text: string\n", "    tags:\n      list: Answer\n    text: string\n")
	goprogramtest.Change(t, root, "internal/driver/clidriver/cli.yaml", "    items:\n      type: string\n",
		"    items:\n      type: object\n      required:\n        - text\n      properties:\n        text:\n          type: string\n")

	files, err := goprogramtest.GenerateCommands(t, root)
	if err != nil {
		t.Fatal(err)
	}

	for file, content := range files {
		goprogramtest.Write(t, root, file, content)
	}

	_, err = goprogramtest.GenerateRoot(t, root)
	if want := "the parameter tags is a list of objects, which only a Rust program supports"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("got  %v\nwant %s", err, want)
	}
}

func TestTheRootNeedsTheCellOfTheCommands(t *testing.T) {
	root := goprogramtest.Copy(t, desk)

	_, err := goprogramtest.GenerateRoot(t, root)
	if want := "internal/driver/clidriver/zz_generated_cell.yaml is missing, build the cell before the root"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("got  %v\nwant %s", err, want)
	}

	for want, layout := range map[string]map[string]any{
		`unknown key "modules", the only key is cells`:                            {"modules": 1, "cells": []any{"driver/clidriver"}},
		"cells is a list of directories below internal, such as driver/clidriver": {},
		"invalid cell driver/rest: use driver/clidriver, controller/reconcilercontroller, a server such as driver/restdriver or a client such as adapter/placesclientadapter": {"cells": []any{"driver/rest"}},
		"invalid cell controller/reconcilercontroller: a program with controller/reconcilercontroller cannot have other cells":                                                {"cells": []any{"driver/clidriver", "controller/reconcilercontroller"}},
		"invalid cell driver/restdriver: a program with controller/reconcilercontroller cannot have other cells":                                                              {"cells": []any{"controller/reconcilercontroller", "driver/restdriver"}},
		"invalid cell driver/restdriver: it is listed twice":                                                                                                                  {"cells": []any{"driver/restdriver", "driver/restdriver"}},
		"invalid cell driver/healthdriver: the name is reserved for a driver that hexagonal-go writes itself":                                                                 {"cells": []any{"driver/healthdriver"}},
	} {
		if _, err := hexgo.CellsFromLayout(layout); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}
