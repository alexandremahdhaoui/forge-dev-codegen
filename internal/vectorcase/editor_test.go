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

package vectorcase_test

import (
	"reflect"
	"strings"
	"testing"

	commandspec "github.com/alexandremahdhaoui/forge-dev-codegen/internal/commands"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const editorSample = `notes_are_repaired:
  files:
    noteDir/a.yaml: |
      titel: a
    noteDir/b.yaml: |
      title: b
  run:
    - lsp
  editor:
    - open: noteDir/b.yaml
      findings: []
    - open: noteDir/a.yaml
      findings:
        - '1:1-6 unknown-key: the key "titel" is unknown'
      otherFindings:
        noteDir/b.yaml:
          - '1:8-9 unknown-name: the note "b" is unknown'
    - change: |
        title: a
      findings: []
    - save: true
    - complete: '1:8'
      offers:
        - '1:8-9 "a" First note'
        - '1:8-9 "b: "'
    - jump: '1:9'
      targets:
        - noteDir/b.yaml:1:8-9
    - act: openSource
      opens: noteDir/b.yaml:1:1-6
    - act: openSource
      message: the note has no source
`

func withLanguageServer(t *testing.T) commandspec.Declaration {
	t.Helper()

	d := declared(t)
	d.Tool.Commands = append(d.Tool.Commands, cellmanifest.Command{Name: cellmanifest.CommandLsp})

	return d
}

func TestTheKeyEditorHoldsTheStepsOfAPersonInTheEditor(t *testing.T) {
	cases, err := vectorcase.Read([]byte(editorSample), withLanguageServer(t))
	if err != nil {
		t.Fatalf("reading the cases: %v", err)
	}

	const a, b = "noteDir/a.yaml", "noteDir/b.yaml"

	want := []vectorcase.Step{
		{Action: vectorcase.ActionOpen, File: b, Findings: []string{}},
		{
			Action: vectorcase.ActionOpen, File: a, Findings: []string{`1:1-6 unknown-key: the key "titel" is unknown`},
			OtherFindings: map[string][]string{b: {`1:8-9 unknown-name: the note "b" is unknown`}},
		},
		{Action: vectorcase.ActionChange, File: a, Text: "title: a\n", Findings: []string{}},
		{Action: vectorcase.ActionSave, File: a},
		{Action: vectorcase.ActionComplete, File: a, Line: 1, Column: 8, Offers: []string{`1:8-9 "a" First note`, `1:8-9 "b: "`}},
		{Action: vectorcase.ActionJump, File: a, Line: 1, Column: 9, Targets: []string{"noteDir/b.yaml:1:8-9"}},
		{Action: vectorcase.ActionAct, File: a, Name: "openSource", Opens: "noteDir/b.yaml:1:1-6"},
		{Action: vectorcase.ActionAct, File: a, Name: "openSource", Message: "the note has no source"},
	}
	if got := cases[0].Editor; !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestACaseWithAnEditorCanExpectTheWordsOfTheServerAndNewFiles(t *testing.T) {
	cases, err := vectorcase.Read([]byte(editorSample+"  expect:\n    stderr: |\n      ready\n    files:\n      noteDir/c.yaml: c\n"), withLanguageServer(t))
	if err != nil {
		t.Fatalf("reading the cases: %v", err)
	}

	if c := cases[0]; c.Stderr != "ready\n" || len(c.Changed) != 1 {
		t.Fatalf("got %+v", c)
	}
}

func TestAStepThatProvesNothingIsRefusedByNameAndLine(t *testing.T) {
	const at = `case "notes_are_repaired": `

	for name, test := range map[string]struct{ old, new, want string }{
		"another command": {"- lsp", "- edit", "line 9: " + at + "editor holds steps, and the command edit starts no language server"},
		"the help":        {"- lsp", "- lsp\n    - --help", "line 10: " + at + "editor holds steps, and run asks only for the help"},
		"no step":         {editorSample[strings.Index(editorSample, "    - open: noteDir/b.yaml"):], "    []\n", at + "editor lists no value"},
		"a typed text":    {"  editor:", "  stdin: a\n  editor:", "line 9: " + at + "stdin stands beside editor, and only the editor writes to the server"},
		"an expected output": {
			"  editor:", "  expect:\n    stdout: a\n  editor:",
			"line 10: " + at + "expect.stdout stands beside editor, and the steps hold every answer of the server",
		},
		"an exit code": {
			"  editor:", "  expect:\n    exit: 1\n  editor:",
			"line 10: " + at + "expect.exit stands beside editor, and the editor ends the server with the exit code 0",
		},
		"an unknown key": {
			"      findings: []\n    - open", "      errors: []\n    - open",
			"line 11: " + at + `editor[0]: unknown key "errors", the keys are act, change, complete, findings, jump, message, offers, open, opens, otherFindings, save, targets`,
		},
		"no action":   {"    - save: true\n", "    - findings: []\n", "line 21: " + at + "editor[3]: it has no action, the actions are open, change, save, complete, jump, act"},
		"two actions": {"    - save: true\n", "    - save: true\n      act: openSource\n", "line 21: " + at + "editor[3]: it has the actions save and act, a step has one action"},
		"an answer of another action": {
			"    - save: true\n", "    - save: true\n      offers: []\n",
			"line 21: " + at + "editor[3]: offers belongs to complete, the action save takes findings, otherFindings",
		},
		"a save that is no save": {"- save: true", "- save: false", at + `editor[3]: key "save" is false`},
		"no file yet": {
			"    - open: noteDir/b.yaml\n      findings: []\n    - open: noteDir/a.yaml\n", "    - save: true\n",
			"line 10: " + at + "editor[0]: no file is open yet, the first action is open",
		},
		"a file in an unknown place": {"- open: noteDir/b.yaml", "- open: notes/b.yaml", `editor[0]: open holds "notes/b.yaml", a path starts with one of`},
		"a file that nobody writes": {
			"- open: noteDir/b.yaml", "- open: noteDir/c.yaml",
			"line 10: " + at + `editor[0]: open holds "noteDir/c.yaml", and files does not hold this file`,
		},
		"a finding without a place": {
			"'1:1-6 unknown-key: ", "'unknown-key: ",
			`editor[1]: findings holds "unknown-key: the key \"titel\" is unknown", a finding has the form LINE:COLUMN-COLUMN RULE: MESSAGE, such as "3:5-11 unknown-key: the key \"minuts\" is unknown"`,
		},
		"a line that no editor shows": {"'1:1-6 unknown-key: ", "'0:1-6 unknown-key: ", "a finding has the form LINE:COLUMN-COLUMN RULE: MESSAGE"},
		"a finding of a closed file": {
			"        noteDir/b.yaml:\n", "        noteDir/c.yaml:\n",
			`editor[1]: otherFindings holds "noteDir/c.yaml", and no earlier step opens this file`,
		},
		"a finding of the file of the step": {
			"        noteDir/b.yaml:\n", "        noteDir/a.yaml:\n",
			`editor[1]: otherFindings holds "noteDir/a.yaml", the file of this step, so findings holds its findings`,
		},
		"a finding that did not change": {
			"        noteDir/b.yaml:\n          - '1:8-9 unknown-name: the note \"b\" is unknown'", "        noteDir/b.yaml: []",
			`editor[1]: otherFindings holds "noteDir/b.yaml" with the findings that it already had, so remove it`,
		},
		"a place that is no place":  {"complete: '1:8'", "complete: '1'", `editor[4]: complete holds "1", a place has the form LINE:COLUMN, such as "4:7"`},
		"no offers":                 {"      offers:\n        - '1:8-9 \"a\" First note'\n        - '1:8-9 \"b: \"'\n", "", "line 22: " + at + "editor[4]: it has no offers, write offers: [] when the server offers nothing"},
		"an offer without quotes":   {`'1:8-9 "b: "'`, "'1:8-9 b'", `editor[4]: offers holds "1:8-9 b", an offer has the form LINE:COLUMN-COLUMN "TEXT" DESCRIPTION, such as "4:5-7 \"course: \" Place in the meal"`},
		"no targets":                {"      targets:\n        - noteDir/b.yaml:1:8-9\n", "", "editor[5]: it has no targets, write targets: [] when the server knows no definition"},
		"a target without a file":   {"- noteDir/b.yaml:1:8-9", "- '1:8-9'", `editor[5]: targets holds "1:8-9", a target has the form FILE:LINE:COLUMN-COLUMN, such as "menuDir/menu.yaml:3:3-7"`},
		"a target in a wrong place": {"- noteDir/b.yaml:1:8-9", "- notes/b.yaml:1:8-9", `editor[5]: targets holds "notes/b.yaml", a path starts with one of`},
		"no answer of an action":    {"      opens: noteDir/b.yaml:1:1-6\n", "", "editor[6]: it has no opens and no message, opens holds the place that the editor shows, message holds the text that the editor shows"},
		"two answers of an action": {
			"      opens: noteDir/b.yaml:1:1-6\n", "      opens: noteDir/b.yaml:1:1-6\n      message: a\n",
			"editor[6]: it has opens and message, and an action has one answer",
		},
		"a case that proves nothing": {"  editor:", "  steps:", `unknown key "steps", the keys are after, editor, expect, files, run, stdin`},
	} {
		t.Run(name, func(t *testing.T) {
			doc := strings.Replace(editorSample, test.old, test.new, 1)
			if doc == editorSample {
				t.Fatalf("the case changes nothing, %q is missing", test.old)
			}

			_, err := vectorcase.Read([]byte(doc), withLanguageServer(t))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}

func TestAStepCanOpenAFileOfAnEarlierCase(t *testing.T) {
	doc := editorSample + "again:\n  after: notes_are_repaired\n  run:\n    - lsp\n  editor:\n    - open: noteDir/a.yaml\n      findings: []\n"

	if _, err := vectorcase.Read([]byte(doc), withLanguageServer(t)); err != nil {
		t.Fatalf("reading the cases: %v", err)
	}
}
