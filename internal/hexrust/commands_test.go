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

package hexrust_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clippylist"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clirust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const greeterTool = `
parameters:
  name: { type: string, default: world, description: Name to greet }
commands:
  greet:
    description: Print a greeting
    parameters: [name]
    ports: [GreetingStore]
  hello:
    description: Print a greeting without a store
    parameters: [name]
`

func generateGreeter(t *testing.T, program, tool, wiring string, cells ...string) ([]hexrust.File, error) {
	t.Helper()

	return generateGreeterIn(t, standUpCells(t, cells...), program, tool, wiring, cells...)
}

func generateGreeterIn(t *testing.T, root, program, tool, wiring string, cells ...string) ([]hexrust.File, error) {
	t.Helper()

	files, err := clirust.Generate([]byte(tool), clirust.Options{Tool: program})
	if err != nil {
		t.Fatalf("generating the command cell: %v", err)
	}

	for _, f := range files {
		writeUnder(t, root)(filepath.Join("src", "cli", f.Path), f.Content)
	}

	writeUnder(t, root)(filepath.Join("src", "cli", hexrust.CellConfigFile), "name: greeter\n")

	return hexrust.Generate(hexrust.Options{
		Service: "greeter",
		SrcDir:  root,
		Cells:   append([]string{"cli"}, cells...),
		Wiring:  []byte(wiring),
	})
}

func TestAToolWithAServerGetsTheCommandServeAndEachCommandGetsItsOwnKeys(t *testing.T) {
	files, err := generateGreeter(t, "greeter", greeterTool, "binary: greeter\ndrivers:\n  rest: { enabled: true }\n", "rest")
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	for _, f := range files {
		switch f.Path {
		case hexrust.ConfigSpecFile:
			for _, want := range []string{
				"      x-commands:\n      - greet\n      - hello\n      - serve\n",
				"        name:\n          default: world\n          description: Name to greet\n          type: string\n          x-commands:\n          - greet\n          - hello\n",
				"        rest_addr:\n",
			} {
				if !strings.Contains(f.Content, want) {
					t.Errorf("the config spec misses\n%s\n%s", want, f.Content)
				}
			}
		case "src/bin/zz_generated_greeter.rs":
			for _, want := range []string{
				`"greet" => run_greet(arguments),`,
				`"serve" => run_serve(arguments).await,`,
				`greeter::config::GreeterHelloConfig::load(arguments)`,
			} {
				if !strings.Contains(f.Content, want) {
					t.Errorf("main misses %s\n%s", want, f.Content)
				}
			}
		}
	}
}

const (
	hiddenAdapter = `"building GreetingStore: the value names no adapter and is hidden, the adapters are `
	shownAdapter  = `"building GreetingStore: {other:?} names no adapter, the adapters are `
)

func TestEveryCommandHidesAWrongNameOfAnAdapterWhenOneCommandReadsASecret(t *testing.T) {
	for secret, want := range map[string]string{"": shownAdapter, "x-secret: true, ": hiddenAdapter} {
		tool := strings.Replace(greeterTool, "  hello:\n    description: Print a greeting without a store\n    parameters: [name]\n",
			"  hello:\n    description: Print a greeting without a store\n    parameters: [key]\n", 1)
		tool = strings.Replace(tool, "commands:\n", "  key: { type: string, "+secret+"description: Key }\ncommands:\n", 1)

		files, err := generateGreeter(t, "greeter", tool, "binary: greeter\ndrivers:\n  rest: { enabled: true }\n", "rest")
		if err != nil {
			t.Fatalf("generating: %v", err)
		}

		at := slices.IndexFunc(files, func(f hexrust.File) bool { return f.Path == "src/bin/zz_generated_greeter.rs" })

		if count := strings.Count(files[at].Content, want); count != 2 {
			t.Errorf("%d of the commands greet and serve hold %s\n%s", count, want, files[at].Content)
		}
	}
}

func TestAServerWithASecretHidesAWrongNameOfAnAdapter(t *testing.T) {
	root := standUpCells(t, "rest")

	writeCell(t, root, "vault", cellmanifest.Manifest{
		Version:   cellmanifest.Version,
		Cell:      "vault",
		Generator: "a test",
		Provides: cellmanifest.Provides{
			Adapters: []cellmanifest.Adapter{{
				Name:       "vault",
				Type:       "VaultStore",
				Module:     "vault::adapter::vault",
				Implements: "GreetingStore",
				Config: map[string]cellmanifest.ConfigField{
					"token": {Type: cellmanifest.FieldTypeString, Required: true, Secret: true},
				},
			}},
		},
	})

	main := generateHello(t, root, "binary: hello\nports:\n  GreetingStore:\n    default: vault\ndrivers:\n  rest: { enabled: true }\n",
		"rest", "vault")["src/bin/zz_generated_hello.rs"]

	if !strings.Contains(main, hiddenAdapter) || strings.Contains(main, shownAdapter) {
		t.Errorf("the server shows a wrong name\n%s", main)
	}
}

func TestAToolWithoutAServerAndWithoutAPortOfAnotherCellNeedsNoAsyncRuntime(t *testing.T) {
	tool := strings.Replace(greeterTool, "    ports: [GreetingStore]\n", "", 1)

	files, err := generateGreeter(t, "greeter", tool, "binary: greeter\n")
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	for _, f := range files {
		if f.Path != clippylist.File && (strings.Contains(f.Content, "tokio") || strings.Contains(f.Content, "serve")) {
			t.Errorf("%s names a server\n%s", f.Path, f.Content)
		}
	}
}

func TestTheScreenKnowsEverySecretOfTheCommand(t *testing.T) {
	for keys, want := range map[string]string{
		"x-secret: true": "Screen::new(Some(vec![config.one.clone(), config.two.clone()]))",
		"default: a":     "Screen::new(None)",
	} {
		t.Run(keys, func(t *testing.T) {
			declared := "{ type: string, " + keys + ", description: A }"
			tool := "parameters:\n  one: " + declared + "\n  two: " + declared + "\ncommands:\n  greet: { description: Greet, parameters: [one, two] }\n"

			files, err := generateGreeter(t, "greeter", tool, "binary: greeter\n")
			if err != nil {
				t.Fatalf("generating: %v", err)
			}

			for _, f := range files {
				if f.Path != "src/bin/zz_generated_greeter.rs" {
					continue
				}

				if joined := strings.Join(strings.Fields(f.Content), ""); !strings.Contains(joined, strings.ReplaceAll(want, " ", "")) {
					t.Errorf("main misses %s\n%s", want, f.Content)
				}

				return
			}

			t.Fatal("the generator wrote no main")
		})
	}
}

func TestACommandWithAPortWithoutAnErrorTypeIsRefusedByName(t *testing.T) {
	const (
		declaration = "        - { kind: countUp, name: VisitCounter, adapters: [memory] }\n"
		wiring      = "binary: greeter\ndrivers:\n  rest: { enabled: true }\n"
	)

	counting := strings.Replace(helloSpec, "      x-ports: [GreetingStore]\n", "      x-ports:\n        - GreetingStore\n"+declaration, 1)

	cell, err := restrust.Generate([]byte(counting), restrust.Options{Service: "songe-hello"})
	if err != nil {
		t.Fatalf("generating the server cell: %v", err)
	}

	root := standUpCells(t, "rest")
	for _, f := range cell {
		writeUnder(t, root)(filepath.Join("src", "rest", f.Path), f.Content)
	}

	if _, err := generateGreeterIn(t, root, "greeter", greeterTool, wiring, "rest"); err != nil {
		t.Fatalf("a tool that does not count is refused: %v", err)
	}

	tool := strings.Replace(greeterTool, "ports: [GreetingStore]", "ports: [GreetingStore, VisitCounter]", 1)

	const want = `wiring the command "greet": the port "VisitCounter" never fails and has no error type, only a controller of a server can use such a port, remove VisitCounter from the ports of "greet"`

	if _, err := generateGreeterIn(t, root, "greeter", tool, wiring, "rest"); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got  %v\nwant %s", err, want)
	}
}

func TestAToolThatDoesNotFitTheWiringIsRefusedByName(t *testing.T) {
	for name, test := range map[string]struct {
		program, wiring, want string
		cells                 []string
	}{
		"two names for one program": {
			"greet", "binary: greeter\ndrivers:\n  rest: { enabled: true }\n",
			`wiring the commands: the cell "cli" names the program "greet" and the wiring names the binary "greeter", give both one name`,
			[]string{"rest"},
		},
		"a port that no cell provides": {
			"greeter", "binary: greeter\n",
			`wiring the ports: cell "cli" requires port "GreetingStore" and no cell manifest declares that port trait`,
			nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := generateGreeter(t, test.program, greeterTool, test.wiring, test.cells...)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}
