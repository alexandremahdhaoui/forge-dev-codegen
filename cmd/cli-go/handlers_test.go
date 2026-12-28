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

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cligo"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const demo = "../../demo/desk"

func inputOfTheDemo(t *testing.T) GenerateInput {
	t.Helper()

	directory, err := filepath.Abs(filepath.Join(demo, cligo.Place))
	if err != nil {
		t.Fatal(err)
	}

	commands, err := os.ReadFile(filepath.Join(directory, "cli.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	return GenerateInput{Name: "desk", Kind: "cli", Language: "go", Description: "Keep notes in files", WiringSpec: string(commands), SrcDir: directory}
}

func TestTheAnswerHoldsTheDriverAndItsManifestAndNamesTheFilesItRead(t *testing.T) {
	output, err := NewHandlers().Generate(context.Background(), inputOfTheDemo(t))
	if err != nil || len(output.Refusals) > 0 {
		t.Fatalf("generating: %v %v", err, output)
	}

	paths := []string{}
	for _, file := range output.Files {
		paths = append(paths, file.Path)
	}

	if !output.Manifest || !slices.Contains(paths, cellmanifest.FileName) || !slices.Contains(paths, "zz_generated.tools.go") {
		t.Errorf("the answer says manifest %t and holds %q", output.Manifest, paths)
	}

	if want := []string{"../../../controllers.yaml", "../../../forge-dev.yaml", "../../../go.mod", "../../../wiring.yaml", "forge-dev.yaml"}; !slices.Equal(slices.Sorted(slices.Values(output.Reads)), want) {
		t.Errorf("the answer reads %q, want %q", output.Reads, want)
	}
}

func TestAnotherCellIsRefusedByName(t *testing.T) {
	for want, change := range map[string]func(*GenerateInput){
		"cli-go fills the cli cell only":                            func(i *GenerateInput) { i.Kind = "tui" },
		"cli-go generates go only":                                  func(i *GenerateInput) { i.Language = "rust" },
		`unknown key "cell", cli-go reads no key of layout`:         func(i *GenerateInput) { i.Layout = map[string]any{"cell": "cli"} },
		"a Go program needs a command of its own":                   func(i *GenerateInput) { i.WiringSpec = "" },
		"this generator fills the directory " + cligo.Place + " of": func(i *GenerateInput) { i.SrcDir = filepath.Dir(i.SrcDir) },
	} {
		input := inputOfTheDemo(t)
		change(&input)

		if _, err := generate(input); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}

func TestNoInputOfAToolNamesASecret(t *testing.T) {
	output, err := generate(inputOfTheDemo(t))
	if err != nil {
		t.Fatal(err)
	}

	const secret, open = `\"pin\"`, `\"remindAfter\"`

	for _, file := range output.Files {
		if file.Path == "zz_generated.tools.go" && (strings.Contains(file.Content, secret) || !strings.Contains(file.Content, open)) {
			t.Errorf("the input of a tool names the secret pin or misses remindAfter\n%s", file.Content)
		}
	}
}

func TestACommandThatFormatsItsAnswerIsRefusedOnItsLine(t *testing.T) {
	input := inputOfTheDemo(t)

	before, after, isThere := strings.Cut(input.WiringSpec, "    print: \"{text}\"\n")
	if !isThere {
		t.Fatal("cli.yaml misses the printed line of ask")
	}

	input.WiringSpec = before + "    formatting:\n      default: json\n      formats:\n        - json\n" + after
	want := `command "ask": it carries formatting, and only cli-rust-clap writes the controller that formats an answer, use print`

	refusaltest.CheckInput(t, input, map[string]string{refusal.Wiring: input.WiringSpec}, generate, NewHandlers().Generate,
		func(o *GenerateOutput) []Refusal { return o.Refusals }, fmt.Sprintf("wiring:%d: %s", strings.Count(before, "\n")+1, want))
}

func TestAPromiseThatTheMethodBreaksIsRefusedOnItsLine(t *testing.T) {
	input := inputOfTheDemo(t)

	above, below, _ := strings.Cut(input.WiringSpec, "    calls: Note.open\n    mcp:\n      enabled: true\n")
	above += "    calls: Note.open\n    mcp:\n      enabled: true\n"
	input.WiringSpec = above + strings.Replace(below, "readOnly: false", "readOnly: true", 1)

	refusaltest.CheckInput(t, input, map[string]string{refusal.Wiring: input.WiringSpec}, generate, NewHandlers().Generate,
		func(o *GenerateOutput) []Refusal { return o.Refusals },
		fmt.Sprintf(`wiring:%d: readOnly is true, but Note.open changes files. Write readOnly: false`, strings.Count(above, "\n")+1))
}

func TestAWrongToolIsRefusedOnItsLine(t *testing.T) {
	for name, test := range map[string]struct{ line, added, wrong, want string }{
		"a block without readOnly": {
			"    calls: Neighbor.borrow\n    print: \"{line}: {text}\"\n", "", "    mcp:\n      enabled: true\n",
			"mcp has no readOnly, write true when the command changes nothing and false otherwise",
		},
		"a block without enabled": {
			"    calls: Neighbor.borrow\n    print: \"{line}: {text}\"\n", "", "    mcp:\n      readOnly: true\n",
			"mcp has no enabled, write true when an agent may call the command and false otherwise",
		},
		"a third key": {
			"    calls: Neighbor.borrow\n    print: \"{line}: {text}\"\n", "    mcp:\n      enabled: true\n      readOnly: true\n", "      openWorld: false\n",
			`unknown key "openWorld", the keys are enabled, readOnly`,
		},
		"a text in place of true": {
			"    calls: Neighbor.borrow\n    print: \"{line}: {text}\"\n", "    mcp:\n      readOnly: true\n", "      enabled: \"true\"\n",
			`enabled is "true", and only true or false is right`,
		},
		"a block that is no map": {
			"    calls: Neighbor.borrow\n    print: \"{line}: {text}\"\n", "", "    mcp: true\n",
			"mcp is true, and mcp takes the keys enabled and readOnly",
		},
		"the old key": {
			"    calls: Neighbor.borrow\n    print: \"{line}: {text}\"\n", "", "    tool: true\n",
			`unknown key "tool", the keys are arguments, calls, description, exitCodeWhenPrinted, formatting, mcp, parameters, preview, print`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			input := inputOfTheDemo(t)

			before, after, isThere := strings.Cut(input.WiringSpec, test.line)
			if !isThere {
				t.Fatalf("cli.yaml misses %q", test.line)
			}

			above := before + test.line + test.added
			input.WiringSpec = above + test.wrong + after
			line := strings.Count(above, "\n") + 1

			refusaltest.CheckInput(t, input, map[string]string{refusal.Wiring: input.WiringSpec}, generate, NewHandlers().Generate,
				func(o *GenerateOutput) []Refusal { return o.Refusals }, fmt.Sprintf("wiring:%d: %s", line, test.want))
		})
	}
}
