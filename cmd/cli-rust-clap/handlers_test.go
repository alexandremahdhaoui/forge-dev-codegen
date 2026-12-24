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
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const greetingCommands = `
parameters:
  name: { type: string, default: world, description: Name to greet }
commands:
  greet: { description: Print a greeting, parameters: [name] }
`

func layoutCommands() map[string]interface{} {
	return map[string]interface{}{
		"commands": []interface{}{map[string]interface{}{"name": "greet", "description": "Print a greeting"}},
	}
}

func TestAFileWithCommandsFillsTheWholeCellAndLayoutCommandsFillOneDispatcher(t *testing.T) {
	for name, test := range map[string]struct {
		input    GenerateInput
		path     string
		manifest bool
	}{
		"the file of wiring.specPath": {
			GenerateInput{WiringSpec: greetingCommands, Layout: map[string]interface{}{"cell": "terminal"}},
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
				if strings.Contains(f.Content, "crate::cli::") {
					t.Errorf("%s names the cell cli and layout.cell names terminal", f.Path)
				}
			}
		})
	}
}

func TestTwoPlacesThatDeclareCommandsAreRefused(t *testing.T) {
	_, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Name: "demo", Kind: "cli", Language: "rust", WiringSpec: greetingCommands, Layout: layoutCommands(),
	})

	const want = `emitting the cli cell of "demo": layout.commands and the file of wiring.specPath both declare commands, keep the file`
	if err == nil || err.Error() != want {
		t.Fatalf("got  %v\nwant %s", err, want)
	}
}
