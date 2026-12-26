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
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

func questionAbout(t *testing.T, root, text string) LintInput {
	t.Helper()

	spec := specWith("build/a-program-that-nobody-built")
	spec["cases"] = "e2e/cases.yaml"

	return LintInput{Path: filepath.Join(root, "e2e", "cases.yaml"), Text: text, RootDir: root, Spec: spec}
}

func lintedBy(t *testing.T, input LintInput) []Finding {
	t.Helper()

	spec, err := FromMap(input.Spec)
	if err != nil {
		t.Fatal(err)
	}

	output, err := NewHandlers().Lint(context.Background(), input, spec)
	if err != nil {
		t.Fatalf("linting: %v", err)
	}

	return output.Findings
}

func toolInRust(t *testing.T) string {
	t.Helper()

	return programtest.CopyFiles(t, "../../demo/lsp-rust", "Cargo.toml", "controllers.yaml", "forge-dev.yaml", "api/menu.v1.yaml", "e2e/cases.yaml",
		"src/driver/cli/cli.yaml", "src/driver/cli/forge-dev.yaml", "src/driver/cli/zz_generated_cell.yaml",
		"src/driver/lsp/lsp.yaml", "src/driver/lsp/forge-dev.yaml", "src/driver/lsp/zz_generated_cell.yaml", "zz_generated_config_spec.yaml")
}

func TestLintFindsEachMistakeInTheUnsavedTextAndNeedsNoProgram(t *testing.T) {
	for command, root := range map[string]string{
		"menus":   toolInRust(t),
		"preview": programtest.CopyFiles(t, "../../demo/desk", "controllers.yaml", "e2e/cases.yaml", "internal/driver/clidriver/cli.yaml", "internal/driver/clidriver/forge-dev.yaml", "zz_generated_config_spec.yaml", "go.mod"),
	} {
		language := map[string]string{"menus": "Rust", "preview": "Go"}[command]

		if found := lintedBy(t, questionAbout(t, root, programtest.Read(t, root, "e2e/cases.yaml"))); found == nil || len(found) != 0 {
			t.Errorf("%s: correct cases give %+v", language, found)
		}

		input := questionAbout(t, root, "a_case:\n  run:\n    - "+command+"\n  expct: 1\nanother_case:\n  run:\n    - "+command+"\n  expect:\n    exit: 300\n")
		found := lintedBy(t, input)

		if len(found) != 2 || found[0].Path != input.Path || found[0].Line != 4 || found[0].Column != 3 || found[0].EndColumn != 8 || found[0].Rule != "refused" || found[1].Line != 9 {
			t.Errorf("%s: got %+v, want one mistake at 4:3 and one on line 9", language, found)
		}
	}
}

func TestASyntaxMistakeAppearsAtItsLine(t *testing.T) {
	root := toolInRust(t)

	for name, tc := range map[string]struct {
		text string
		line int
	}{
		"a line that is not complete": {"a_case:\n  run:\n    - menus\nx: [\n", 4},
		"a tab in the indentation":    {"a_case:\n  run:\n\t- menus\n", 3},
		"a key that appears twice":    {"a_case:\n  run:\n    - menus\n  stdin: a\n  stdin: b\n", 5},
	} {
		found := lintedBy(t, questionAbout(t, root, tc.text))
		if len(found) != 1 || found[0].Line != tc.line {
			t.Errorf("%s: got %+v, want one mistake on line %d", name, found, tc.line)
		}
	}
}

func TestASyntaxMistakeOfAnotherFileStandsOnTheFirstLineOfTheCases(t *testing.T) {
	root := toolInRust(t)
	programtest.Change(t, root, "src/driver/cli/cli.yaml", "commands:", "x: [\ncommands:")

	input := questionAbout(t, root, programtest.Read(t, root, "e2e/cases.yaml"))
	if found := lintedBy(t, input); len(found) != 1 || found[0].Path != input.Path || found[0].Line != 1 || !strings.Contains(found[0].Message, "cli.yaml") || !strings.Contains(found[0].Message, "line ") {
		t.Errorf("got %+v, want one mistake of cli.yaml at %s:1:1", found, input.Path)
	}
}

func TestASyntaxMistakeOfTheControllersAppearsInTheirFileAtItsLine(t *testing.T) {
	root := toolInRust(t)
	file := filepath.Join(root, "controllers.yaml")

	if err := os.WriteFile(file, []byte("types: {}\nx: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if found := lintedBy(t, questionAbout(t, root, programtest.Read(t, root, "e2e/cases.yaml"))); len(found) != 1 || found[0].Path != file || found[0].Line != 2 {
		t.Errorf("got %+v, want one mistake at %s:2:1", found, file)
	}
}

func TestLintFindsACallWithoutAnOperationAtItsStep(t *testing.T) {
	root := t.TempDir()
	programtest.Write(t, root, "api.yaml", "paths:\n  /ready:\n    get:\n      operationId: getReady\n      responses:\n        \"200\":\n          description: Ready\n")

	input := questionAbout(t, root, "a_story:\n  steps:\n    - call: getReady\n      expect:\n        status: 200\n    - call: getRedy\n      expect:\n        status: 200\n  cleanup:\n    - call: getRdy\n      expect:\n        status: 200\n")
	delete(input.Spec, "binary")
	input.Spec["targets"] = map[string]any{"ADDR": map[string]any{"document": "api.yaml", "tls": "none"}}

	lines := []int{}
	for _, finding := range lintedBy(t, input) {
		lines = append(lines, finding.Line)
	}

	if !reflect.DeepEqual(lines, []int{6, 10}) {
		t.Errorf("got the lines %v, want 6 and 10", lines)
	}
}

func TestAMistakeInTheControllersStandsInThatFile(t *testing.T) {
	root := toolInRust(t)
	file := filepath.Join(root, "controllers.yaml")

	if err := os.WriteFile(file, []byte("colour: red\n"+programtest.Read(t, root, "controllers.yaml")), 0o600); err != nil {
		t.Fatal(err)
	}

	found := lintedBy(t, questionAbout(t, root, programtest.Read(t, root, "e2e/cases.yaml")))
	if len(found) != 1 || found[0].Path != file || found[0].Line != 1 || found[0].EndColumn != 7 {
		t.Errorf("got %+v, want one mistake at %s:1:1", found, file)
	}
}

func TestAMistakeWithoutAPlaceStandsOnTheFirstLineOfTheCases(t *testing.T) {
	root := toolInRust(t)
	programtest.Change(t, root, "src/driver/cli/cli.yaml", "commands:", "comands:")

	input := questionAbout(t, root, programtest.Read(t, root, "e2e/cases.yaml"))
	if found := lintedBy(t, input); len(found) != 1 || found[0].Path != input.Path || found[0].Line != 1 {
		t.Errorf("got %+v, want one mistake at %s:1:1", found, input.Path)
	}
}
