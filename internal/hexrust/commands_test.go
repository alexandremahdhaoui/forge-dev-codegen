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
)

const greeterTool = `
parameters:
  homeDir: { type: string, format: directory, x-env: HOME, description: Home directory }
  configFile: { type: string, format: config-file, default: "{homeDir}/config.yaml", description: Config file }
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

func TestOnlyACommandThatReadsASecretHidesAWrongNameOfAnAdapter(t *testing.T) {
	const (
		hidden = `"building GreetingStore: the value names no adapter and is hidden, the adapters are sqlite"`
		shown  = `"building GreetingStore: {other:?} names no adapter, the adapters are sqlite"`
	)

	for secret, want := range map[string]string{"": shown, "x-secret: true, ": hidden} {
		tool := strings.Replace(greeterTool, "name: { type: string, default: world, ", "name: { type: string, "+secret, 1)

		files, err := generateGreeter(t, "greeter", tool, "binary: greeter\ndrivers:\n  rest: { enabled: true }\n", "rest")
		if err != nil {
			t.Fatalf("generating: %v", err)
		}

		at := slices.IndexFunc(files, func(f hexrust.File) bool { return f.Path == "src/bin/zz_generated_greeter.rs" })
		_, greet, _ := strings.Cut(files[at].Content, "fn run_greet(")
		greet, _, _ = strings.Cut(greet, "\nfn run_")

		if !strings.Contains(greet, want) {
			t.Errorf("the command greet misses %s\n%s", want, greet)
		}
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

func TestTheScreenKnowsASecretOfEveryType(t *testing.T) {
	for kind, want := range map[string]string{
		"type: string":                           "Screen::new(Some([vec![config.one.clone()]].concat(),))",
		"type: integer":                          "Screen::new(Some([vec![config.one.to_string()]].concat(),))",
		"type: boolean":                          "Screen::new(Some(Vec::new()))",
		"type: string, enum: [calm, loud]":       "Screen::new(Some(Vec::new()))",
		"type: string, format: duration":         "Screen::new(Some(Vec::new()))",
		"type: string, default: a, x-env: OTHER": "Screen::new(None)",
	} {
		t.Run(kind, func(t *testing.T) {
			declared := "{ " + kind + ", x-secret: true, description: A }"
			if strings.Contains(kind, "default") {
				declared = "{ " + kind + ", description: A }"
			}

			tool := "parameters:\n  one: " + declared + "\ncommands:\n  greet: { description: Greet, parameters: [one] }\n"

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
