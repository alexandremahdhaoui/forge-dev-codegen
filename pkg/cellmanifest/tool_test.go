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

package cellmanifest_test

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const toolCellExample = `version: "1"
cell: cli
generator: cli-rust-clap
provides:
  tool:
    name: demo
    description: Demo of a tool
    parameters:
      greeting:
        type: string
      homeDir:
        type: string
        x-env: HOME
    commands:
      - name: diff
        description: Print what write would change
        parameters:
          - greeting
          - homeDir
        preview: write
      - name: write
        description: Write the greeting
        parameters:
          - greeting
          - homeDir
        arguments:
          - greeting
        input:
          - greeting
        calls: Greeting.write
        changes: true
`

func TestAToolSurvivesParseMarshalAndTheSchema(t *testing.T) {
	t.Parallel()

	m, err := cellmanifest.Parse([]byte(toolCellExample))
	if err != nil {
		t.Fatalf("parsing the tool: %v", err)
	}

	written, err := cellmanifest.Marshal(m)
	if err != nil {
		t.Fatalf("writing the tool: %v", err)
	}

	if err := resolvedSchema(t).Validate(instanceOf(t, string(written))); err != nil {
		t.Fatalf("the schema refuses the written tool: %v", err)
	}

	merged, err := cellmanifest.Merge([]cellmanifest.Manifest{m})
	if err != nil {
		t.Fatalf("merging the tool: %v", err)
	}

	write, found := merged.Tool.Tool.Command("write")
	if !found || merged.Tool.Cell != "cli" || !merged.Tool.Tool.Changes() || write.Calls != "Greeting.write" {
		t.Fatalf("the merged tool lost a part: %+v", merged.Tool)
	}
}

func TestAWrongToolIsRefusedByName(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct{ old, new, want string }{
		"no name":            {"name: demo", `name: ""`, `cell "cli" provides a tool with no name`},
		"a parameter name":   {"homeDir:", "home_dir:", `parameter "home_dir" of tool "demo" is not camel case`},
		"a command name":     {"name: write", "name: Write", `command name "Write" of tool "demo" is not one or two words in kebab case`},
		"two commands":       {"name: diff", "name: write", `tool "demo" has command "write" twice`},
		"an open argument":   {"arguments:\n          - greeting", "arguments:\n          - name", `command "write" uses parameter "name" and does not list it under parameters`},
		"an open parameter":  {"          - homeDir\n        arguments", "          - home\n        arguments", `command "write" names parameter "home", which tool "demo" does not declare`},
		"a hidden parameter": {"          - greeting\n          - homeDir\n        arguments", "          - homeDir\n        arguments", `command "write" uses parameter "greeting" and does not list it under parameters`},
		"an open general":    {"    commands:", "    general:\n      - home\n    commands:", `general names parameter "home", which tool "demo" does not declare`},
		"a call":             {"calls: Greeting.write", "calls: write", `command "write" calls "write", a call is written Controller.method`},
		"a missing call":     {"        calls: Greeting.write\n", "", `command "write" calls "", a call is written Controller.method`},
		"a preview":          {"preview: write", "preview: read", `command "diff" previews "read", which is no command that changes something`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := cellmanifest.Parse([]byte(strings.Replace(toolCellExample, test.old, test.new, 1)))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}

func TestTwoCellsWithAToolAreRefusedByName(t *testing.T) {
	t.Parallel()

	first, err := cellmanifest.Parse([]byte(toolCellExample))
	if err != nil {
		t.Fatalf("parsing the tool: %v", err)
	}

	second := first
	second.Cell = "admin"

	_, err = cellmanifest.Merge([]cellmanifest.Manifest{first, second})
	if want := `the cells "cli" and "admin" both provide a tool, one crate holds one tool`; err == nil || err.Error() != want {
		t.Fatalf("got  %v\nwant %s", err, want)
	}
}
