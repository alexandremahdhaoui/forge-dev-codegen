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
			`wiring:18: unknown key "loud", the keys are arguments, calls, description, exitCodeWhenPrinted, parameters, preview, print`,
		}},
		"a parameter": {wrongParameter, "", []string{
			`wiring:8: format "folder" generates nothing, the formats are directory, duration, program`,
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
