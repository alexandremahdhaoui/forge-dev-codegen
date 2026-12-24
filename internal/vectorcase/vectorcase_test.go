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

package vectorcase_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clirust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

const commands = `
parameters:
  configFile: { type: string, format: config-file, default: "{homeDir}/config.yaml", description: Values }
  editor: { type: string, format: program, default: vi, description: Editor }
  homeDir: { type: string, format: directory, x-env: HOME, description: Home directory }
  noteDir: { type: string, format: directory, default: "{homeDir}/notes", description: Notes }
  text: { type: string, default: a, description: Text }
commands:
  edit:
    description: Edit a note
    parameters: [text]
    ports:
      - { kind: runProgram, spec: { program: editor } }
      - { kind: writeFile, spec: { directory: noteDir } }
`

const sample = `edit_starts_the_editor:
  files:
    editor: "#!/bin/sh\n"
    noteDir/a.txt: "old\n"
  run: [edit, --text=b]
  stdin: "y\n"
  expect:
    stdout: "Done\n"
    files:
      noteDir/a.txt:
      noteDir/deep/b.txt: "new\n"
edit_again:
  after: edit_starts_the_editor
  run: [edit]
  expect: { stderr: "no\n", exit: 1 }
`

func declared(t *testing.T) clirust.Declaration {
	t.Helper()

	d, err := clirust.Read([]byte(commands), "note")
	if err != nil {
		t.Fatalf("reading the commands: %v", err)
	}

	return d
}

func TestACaseHoldsTheDirectoryTheCommandAndTheExpectation(t *testing.T) {
	got, err := vectorcase.Read([]byte(sample), declared(t))
	if err != nil {
		t.Fatalf("reading the cases: %v", err)
	}

	text := "new\n"
	want := []vectorcase.Case{
		{
			Name: "edit_starts_the_editor", Line: 1, Run: []string{"edit", "--text=b"}, Stdin: "y\n", Stdout: "Done\n",
			Files:   []vectorcase.File{{Path: "editor", Text: "#!/bin/sh\n"}, {Path: "noteDir/a.txt", Text: "old\n"}},
			Changed: []vectorcase.Change{{Path: "noteDir/a.txt"}, {Path: "noteDir/deep/b.txt", Text: &text}},
		},
		{Name: "edit_again", Line: 12, After: "edit_starts_the_editor", Run: []string{"edit"}, Stderr: "no\n", Exit: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestACaseThatGeneratesNothingIsRefusedByNameAndLine(t *testing.T) {
	const caseKeys = "the keys are after, expect, files, run, stdin"

	for name, test := range map[string]struct{ old, new, want string }{
		"no case":                             {sample, "{}", "the document holds no case"},
		"a list of cases":                     {sample, "- a", "the document holds a list, it takes a map from the name of a case to the case"},
		"a case without a value":              {"edit_again:\n  after: edit_starts_the_editor\n  run: [edit]\n  expect: { stderr: \"no\\n\", exit: 1 }\n", "edit_again:\n", `line 12: case "edit_again": it holds nothing`},
		"a name with a space":                 {"edit_again:", "edit again:", `line 12: case "edit again": a name is lowercase letters, digits and underscores`},
		"a name that appears twice":           {"edit_again:", "edit_starts_the_editor:", `key "edit_starts_the_editor" already set`},
		"an unknown key":                      {"  stdin:", "  setup: a\n  stdin:", `1: case "edit_starts_the_editor": unknown key "setup", ` + caseKeys},
		"an unknown key of expect":            {"{ stderr:", "{ errors: [a], stderr:", `expect: unknown key "errors", the keys are exit, files, stderr, stdout`},
		"no command":                          {"  run: [edit]\n", "", `line 12: case "edit_again": it has no run, run holds the command and its words`},
		"an unknown command":                  {"run: [edit]", "run: [edti]", `run starts with "edti", the commands are edit`},
		"a word that is a number":             {"run: [edit]", "run: [edit, 1]", `key "run[1]" holds a number, it takes a text, so put it in quotes`},
		"no expectation":                      {"  expect: { stderr: \"no\\n\", exit: 1 }\n", "", `case "edit_again": it has no expect, expect holds what the command prints and changes`},
		"an empty expectation":                {"{ stderr: \"no\\n\", exit: 1 }", "{}", `case "edit_again": expect is empty`},
		"an exit code that is the default":    {"exit: 1", "exit: 0", "expect: exit is 0, a missing key means the same, so remove it"},
		"an exit code that no program has":    {"exit: 1", "exit: 256", "expect: exit is 256, an exit code is a number from 1 to 255"},
		"an unknown earlier case":             {"after: edit_starts_the_editor", "after: edit_start", `after names "edit_start", which is no case`},
		"a case after itself":                 {"after: edit_starts_the_editor", "after: edit_again", `after leads back to the case itself: edit_again, edit_again`},
		"a file in an unknown place":          {"    noteDir/a.txt: \"old\\n\"", "    notes/a.txt: \"old\\n\"", `files holds "notes/a.txt", a path starts with one of homeDir, noteDir or is one of editor`},
		"a file below a program":              {"    editor:", "    editor/a:", `files holds "editor/a", and editor is a program, so the path ends after the name`},
		"a directory as a file":               {"    noteDir/a.txt: \"old\\n\"", "    noteDir: \"old\\n\"", `files holds "noteDir", and noteDir is a directory, so the name of a file follows`},
		"a file outside of its place":         {"    noteDir/a.txt: \"old\\n\"", "    noteDir/../a.txt: \"old\\n\"", `files holds "noteDir/../a.txt", a path holds no empty part and no . or .. as a part`},
		"a file of the generator":             {"      noteDir/a.txt:\n", "      stateDir/lock:\n", `expect.files holds "stateDir/lock", the generated code owns stateDir and no case compares it`},
		"a file without a text":               {"    noteDir/a.txt: \"old\\n\"", "    noteDir/a.txt:", `files holds "noteDir/a.txt" without a text`},
		"a file that holds a number":          {"    noteDir/a.txt: \"old\\n\"", "    noteDir/a.txt: 5", `files holds "noteDir/a.txt" with a value that is no text, so put it in quotes`},
		"a changed file with the text it had": {"      noteDir/a.txt:\n", "      noteDir/a.txt: \"old\\n\"\n", `expect.files holds "noteDir/a.txt" with the text that files gives it, expect.files lists only what the command changes`},
	} {
		t.Run(name, func(t *testing.T) {
			doc := strings.Replace(sample, test.old, test.new, 1)
			if doc == sample {
				t.Fatalf("the case changes nothing, %q is missing", test.old)
			}

			_, err := vectorcase.Read([]byte(doc), declared(t))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}
