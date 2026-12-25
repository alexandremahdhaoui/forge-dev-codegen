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

	if want := []string{"../../../controllers.yaml", "../../../go.mod"}; !slices.Equal(slices.Sorted(slices.Values(output.Reads)), want) {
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

func TestAToolBesideASecretThatEveryCommandTakesIsRefused(t *testing.T) {
	input := inputOfTheDemo(t)
	secret := "parameters:\n  code:\n    type: string\n    x-secret: true\n    description: Secret of the program\n"
	input.WiringSpec = strings.Replace(input.WiringSpec, "parameters:\n", secret, 1)

	want := `it carries tool, and an agent would have to know the secret "code", remove tool or declare the secret below settings`
	if _, err := generate(input); err == nil || strings.Count(err.Error(), want) != 2 {
		t.Errorf("got  %v\nwant for lines and show: %s", err, want)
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

func TestAWrongToolIsRefusedOnItsLine(t *testing.T) {
	for name, test := range map[string]struct{ line, added, wrong, want string }{
		"a tool that changes files": {
			"    calls: Note.open\n", "", "    tool: true\n",
			"it carries tool and shows a list of changes, and an agent cannot answer the question behind the list, remove tool",
		},
		"a tool with a secret parameter": {
			"    description: Print the facts of a note\n", "    parameters:\n", "      - pin\n",
			`it carries tool, and an agent would have to know the secret "pin", remove tool or declare the secret below settings`,
		},
		"a tool with a secret argument": {
			"    description: Print the facts of a note\n    arguments:\n", "", "      - pin\n",
			`it carries tool, and an agent would have to know the secret "pin", remove tool or declare the secret below settings`,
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
