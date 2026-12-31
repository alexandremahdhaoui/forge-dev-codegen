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
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const greetingCommands = `
parameters:
  name:
    type: string
    default: world
    description: Name to greet
commands:
  greet:
    description: Print a greeting
    parameters:
      - name
    calls: Greeting.greet
    print: "{text}"
`

const greetingController = `
types:
  Greeting:
    text: string
  Guest:
    name: string
controllers:
  Greeting:
    methods:
      greet:
        input: Guest
        answer: Greeting
`

func TestAMistakeInTheDocumentOfTheProgramNamesItsFileBecauseTheCommandsHaveNoSuchDocument(t *testing.T) {
	const menu = "../../demo/lsp-rust"

	root := programtest.CopyFiles(t, menu, "Cargo.toml", "controllers.yaml", "forge-dev.yaml", "wiring.yaml", "api/menu.v1.yaml")
	programtest.Set(t, root, "api/menu.v1.yaml", "components schemas Tea properties minutes", "type: integer\nformat: int64")

	answer, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Name: "menu", Kind: "cli", Language: "rust",
		WiringSpec: programtest.Read(t, menu, "src/driver/cli/cli.yaml"),
		SrcDir:     filepath.Join(root, "src/driver/cli"),
	})
	if answer != nil || err == nil || !strings.Contains(err.Error(), "reading api/menu.v1.yaml: a method answers the schema Menu: ") || !strings.Contains(err.Error(), `schema "Tea"`) || !strings.Contains(err.Error(), `unknown key "format"`) {
		t.Fatalf("got %+v and %v, want an error that names api/menu.v1.yaml, Tea and format", answer, err)
	}
}

func layoutCommands() map[string]interface{} {
	return map[string]interface{}{
		"commands": []interface{}{map[string]interface{}{"name": "greet", "description": "Print a greeting"}},
	}
}

func TestAFileWithCommandsFillsTheWholeCellAndLayoutCommandsFillOneDispatcher(t *testing.T) {
	root := t.TempDir()
	programtest.Write(t, root, "Cargo.toml", "[package]\nname = \"demo\"\n\n[dependencies]\nclap = \"4\"\nthiserror = \"2\"\n")
	programtest.Write(t, root, "controllers.yaml", greetingController)

	for name, test := range map[string]struct {
		input    GenerateInput
		path     string
		manifest bool
	}{
		"the file of wiring.specPath": {
			GenerateInput{WiringSpec: greetingCommands, Layout: map[string]interface{}{"cell": "cli"}, SrcDir: filepath.Join(root, "src/driver/cli")},
			cellmanifest.FileName, true,
		},
		"no command": {
			GenerateInput{Layout: map[string]interface{}{"cell": "cli"}, SrcDir: filepath.Join(root, "src/driver/cli")}, cellmanifest.FileName, true,
		},
		"layout.commands": {GenerateInput{Layout: layoutCommands()}, "zz_generated_cli.rs", false},
	} {
		t.Run(name, func(t *testing.T) {
			test.input.Name, test.input.Kind, test.input.Language = "demo", "cli", "rust"

			output, err := NewHandlers().Generate(context.Background(), test.input)
			if err != nil {
				t.Fatalf("generating: %v", err)
			}

			if output.Manifest != test.manifest {
				t.Errorf("the answer says manifest %t, want %t", output.Manifest, test.manifest)
			}

			if !slices.ContainsFunc(output.Files, func(f GeneratedFile) bool { return f.Path == test.path }) {
				t.Errorf("the answer misses %s", test.path)
			}

			for _, f := range output.Files {
				if strings.Contains(f.Path, "/") {
					t.Errorf("%s stands below the cell, and a driver has no directory of its own", f.Path)
				}
			}
		})
	}
}

func TestAToolForAgentsThatOpensAnEditorIsRefusedOnItsLine(t *testing.T) {
	const program = `settings:
  shellProgram:
    type: string
    format: program
    default: sh
    description: Shell that starts the editor
  noteDir:
    type: string
    format: directory
    default: /notes
    description: Directory of the notes
controllers:
  Note:
    ports:
      - kind: editFile
        spec:
          directory: noteDir
          program: shellProgram
    methods:
      edit: {}
`

	const commands = `commands:
  edit:
    description: Edit a note
    calls: Note.edit
    mcp:
      readOnly: false
      enabled: true
`

	root := t.TempDir()
	programtest.Write(t, root, "Cargo.toml", "[package]\nname = \"demo\"\n\n[dependencies]\nclap = \"4\"\nthiserror = \"2\"\n")
	programtest.Write(t, root, "controllers.yaml", program)

	refusaltest.CheckInput(t, GenerateInput{Name: "demo", Kind: "cli", Language: "rust", WiringSpec: commands, SrcDir: filepath.Join(root, "src/driver/cli")},
		map[string]string{refusal.Wiring: commands}, generate, NewHandlers().Generate, func(o *GenerateOutput) []Refusal { return o.Refusals },
		`wiring:7: enabled is true, but the controller of Note.edit uses editFile, and an agent has no editor and no terminal. Write enabled: false, or move the method to a controller without editFile`)
}

func TestEachMistakeInTheDocumentsIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	const twoWrongCommands = `
parameters:
  name:
    type: string
    default: world
    description: Name to greet
commands:
  greet:
    description: Print a greeting
    parameters:
      - name
      - nam
    calls: Greeting.greet
    print: "{txt}"
  leave:
    description: Print a farewell
    calls: Greeting.leave
    loud: true
  wave:
    description: Print a greeting
    calls: Greeting.greet
    print: "{text}"
`

	const wrongParameter = `
parameters:
  loud:
    type: boolean
    description: Print large letters
  name:
    type: string
    format: folder
    description: Name to greet
commands:
  greet:
    description: Print a greeting
    calls: Greeting.wave
`

	const wrongEntries = `
parameters:
  apiToken:
    type: string
    x-secret: yess
    description: Token
  tags:
    type: strin
    description: Words
commands:
  greet:
    description: Print a greeting
    arguments:
      - apiToken
      - tags
    calls: Greeting.gret
    print: "{text}"
  look:
    description: Look first
    preview: writ
  say:
    description: Say a word
    parameters:
      - tags
`

	const missingValue = `
commands:
  greet:
    description: Print a greeting
    calls: Greeting.greet
    print: "{text}"
  leave:
    description: Print a farewell
    calls: Greeting.leave
`

	const wrongColumns = `
parameters:
  name:
    type: string
    description: Name to greet
commands:
  greet:
    description: Print a greeting
    parameters:
      - name
    calls: Greeting.greet
    formatting:
      default: table
      formats:
        - table
      columns:
        - name: TEXT
          value: txt
        - name: LETTER
          value: text.first
`

	const wrongLayout = `
name: demo
kind: cli
language: rust
layout:
  commands:
    - name: greet
      description: Print a greeting
    - description: Print a farewell
`

	for name, test := range map[string]struct {
		commands, config string
		want             []string
	}{
		"two commands, one of them with two mistakes": {twoWrongCommands, "", []string{
			`wiring:12: it lists the parameter "nam", the parameters are name`,
			`wiring:14: print names {txt}, the fields of Greeting are text`,
			`wiring:18: unknown key "loud", the keys are arguments, calls, description, disableFlagParsing, exitCode, exitCodeWhenPrinted, formatting, mcp, parameters, preview, print`,
		}},
		"two columns of a table with a wrong place": {wrongColumns, "", []string{
			`wiring:18: the column TEXT reads txt, and Greeting has no field "txt", the fields are text`,
			`wiring:20: the column LETTER reads text.first, and Greeting.text has the type string, which has no field "first"`,
		}},
		"a parameter and a command": {wrongParameter, "", []string{
			`wiring:8: format "folder" generates nothing, the formats are directory, duration, file, program`,
			`wiring:13: calls: controller Greeting has no method wave, the methods are greet`,
		}},
		"two parameters and three commands": {wrongEntries, "", []string{
			`wiring:5: key "x-secret" holds a text, it takes true`,
			`wiring:8: type "strin" is not a config type; string, integer, boolean, array or object`,
			`wiring:16: calls: controller Greeting has no method gret, the methods are greet`,
			`wiring:21: calls is missing, name the method that the command runs, such as calls: Controller.method`,
			`wiring:20: preview names "writ", which is no command that changes something`,
		}},
		"a missing value beside a wrong method": {missingValue, "", []string{
			`wiring:9: calls: controller Greeting has no method leave, the methods are greet`,
			`wiring:5: Guest.name gets no value, give the command a parameter with this name`,
		}},
		"two entries without a value beside a wrong method": {"parameters:\n  name:\ncommands:\n  greet:\n  leave:\n    description: a\n    parameters:\n      - name\n    calls: Greeting.leave\n", "", []string{
			`wiring:2: parameter "name": it has no value`,
			`wiring:4: command "greet": it has no value`,
			`wiring:9: calls: controller Greeting has no method leave, the methods are greet`,
		}},
		"a misspelled type beside keys that need the type": {"parameters:\n  tags:\n    type: aray\n    items:\n      type: string\n    description: a\n  token:\n    type: strin\n    x-secret: true\n    description: a\ncommands: {}\n", "", []string{
			`wiring:11: commands is empty, a tool has at least one command`,
			`wiring:3: type "aray" is not a config type; string, integer, boolean, array or object`,
			`wiring:8: type "strin" is not a config type; string, integer, boolean, array or object`,
		}},
		"no command beside a wrong parameter": {"parameters:\n  tags:\n    type: strin\n    description: a\ncommands: {}\n", "", []string{
			`wiring:5: commands is empty, a tool has at least one command`,
			`wiring:3: type "strin" is not a config type; string, integer, boolean, array or object`,
		}},
		"the layout": {"", wrongLayout, []string{"config:9: entry 1 has no name"}},
		"two places that declare commands": {greetingCommands, wrongLayout, []string{
			`config:6: emitting the cli cell of "demo": layout.commands and the file of wiring.specPath both declare commands, keep the file`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			programtest.Write(t, root, "Cargo.toml", "[package]\nname = \"demo\"\n\n[dependencies]\nclap = \"4\"\nthiserror = \"2\"\n")
			programtest.Write(t, root, "controllers.yaml", greetingController)

			input := GenerateInput{Name: "demo", Kind: "cli", Language: "rust", WiringSpec: test.commands, SrcDir: filepath.Join(root, "src/driver/cli")}
			if err := yaml.Unmarshal([]byte(test.config), &input); err != nil {
				t.Fatalf("reading the config: %v", err)
			}

			_, build := generate(input)

			answer, err := NewHandlers().Generate(context.Background(), input)
			if err != nil {
				t.Fatalf("the check answers no refusal: %v", err)
			}

			documents := map[string]string{refusal.Wiring: test.commands, refusal.Config: test.config}
			refusaltest.CheckAgainstTheBuild(t, documents, build, answer.Refusals, test.want...)
		})
	}
}
