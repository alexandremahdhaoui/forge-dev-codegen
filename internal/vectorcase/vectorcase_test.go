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

	commandspec "github.com/alexandremahdhaoui/forge-dev-codegen/internal/commands"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

const commands = `
parameters:
  text:
    type: string
    default: a
    shortFlag: t
    description: Text
commands:
  edit:
    description: Edit a note
    parameters:
      - text
    calls: Note.edit
`

const program = `
settings:
  configFile:
    default: "{homeDir}/config.yaml"
  editor:
    type: string
    format: program
    default: vi
    description: Editor
  homeDir:
    type: string
    format: directory
    x-env: HOME
    description: Home directory
  noteDir:
    type: string
    format: directory
    default: "{homeDir}/notes"
    description: Notes
types:
  Edit:
    text: string
controllers:
  Note:
    ports:
      - kind: runProgram
        spec:
          program: editor
      - kind: writeFile
        spec:
          directory: noteDir
    methods:
      edit:
        input: Edit
        changes: true
`

const sample = `edit_starts_the_editor:
  files:
    editor: "#!/bin/sh\n"
    noteDir/a.txt: "old\n"
  run:
    - edit
    - --text=b
  stdin: "y\n"
  expect:
    stdout: "Done\n"
    files:
      noteDir/a.txt:
      noteDir/deep/b.txt: "new\n"
    modes:
      noteDir/deep/b.txt: "600"
edit_again:
  after: edit_starts_the_editor
  run:
    - edit
  expect:
    stderr: "no\n"
    exit: 1
`

const (
	fails   = "  expect:\n    exit: 1\n"
	refuses = "  expect:\n    stderr: \"no\\n\"\n    exit: 1\n"
)

func runOf(words string) string {
	return "  run:\n    - " + strings.ReplaceAll(words, ", ", "\n    - ") + "\n"
}

func editAgainWith(words string) []byte {
	return []byte(strings.Replace(sample, runOf("edit")+refuses, runOf(words)+refuses, 1))
}

func declared(t *testing.T) commandspec.Declaration {
	t.Helper()

	return toolOf(t, commands, program)
}

func toolOf(t *testing.T, doc, declared string) commandspec.Declaration {
	t.Helper()

	spec, err := controllers.Parse([]byte(declared))
	if err != nil {
		t.Fatalf("reading the controllers: %v", err)
	}

	d, err := commandspec.Read([]byte(doc), "note", spec)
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
			Name: "edit_starts_the_editor", Line: 1, Command: "edit", Run: []string{"edit", "--text=b"}, Stdin: "y\n", Stdout: "Done\n",
			Given:   map[string][]string{"text": {"b"}},
			Files:   []vectorcase.File{{Path: "editor", Text: "#!/bin/sh\n"}, {Path: "noteDir/a.txt", Text: "old\n"}},
			Changed: []vectorcase.Change{{Path: "noteDir/a.txt"}, {Path: "noteDir/deep/b.txt", Text: &text}},
			Modes:   map[string]string{"noteDir/deep/b.txt": "600"},
		},
		{Name: "edit_again", Line: 16, After: "edit_starts_the_editor", Command: "edit", Run: []string{"edit"}, Given: map[string][]string{}, Stderr: "no\n", Exit: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestTheDefaultsOfTheStageFillEachMissingExpectation(t *testing.T) {
	defaults := vectorcase.Defaults{Exit: 1, Stdout: "Bye\n", Stderr: "note: \n", Mode: "600"}
	doc := strings.Replace(sample, "    stderr: \"no\\n\"\n    exit: 1\n", "    exit: 0\n", 1)
	doc = strings.Replace(doc, "    modes:\n      noteDir/deep/b.txt: \"600\"\n", "", 1)

	cases, err := defaults.Read([]byte(doc), declared(t))
	if err != nil {
		t.Fatalf("reading the cases: %v", err)
	}

	if first := cases[0]; first.Exit != 1 || first.Stdout != "Done\n" || first.Stderr != "note: \n" {
		t.Errorf("the first case expects %d, %q and %q", first.Exit, first.Stdout, first.Stderr)
	}

	if second := cases[1]; second.Exit != 0 || second.Stdout != "Bye\n" || second.Stderr != "note: \n" {
		t.Errorf("the second case expects %d, %q and %q", second.Exit, second.Stdout, second.Stderr)
	}

	for text, want := range map[string]string{
		strings.Replace(doc, "exit: 0", "exit: 1", 1):               "expect.exit is 1, a missing key means the same, so remove it",
		sample[:strings.Index(sample, "edit_again")]:                `with "600", a missing entry means the same, so remove it`,
		strings.Replace(doc, "    exit: 0\n", "    exit: 256\n", 1): "expect.exit is 256, an exit code is a number from 0 to 255",
	} {
		if _, err := defaults.Read([]byte(text), declared(t)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}

func TestADefaultThatNoProgramCanGiveIsRefused(t *testing.T) {
	for want, defaults := range map[string]vectorcase.Defaults{
		"exit is 256, an exit code is a number from 0 to 255":              {Exit: 256, Mode: "644"},
		`mode is "", a mode is three digits from 0 to 7, such as "644"`:    {},
		`mode is "rw-", a mode is three digits from 0 to 7, such as "644"`: {Mode: "rw-"},
	} {
		if err := defaults.Check(); err == nil || err.Error() != want {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}

func TestTheWordsOfARunAreReadLikeTheGeneratedParserReadsThem(t *testing.T) {
	for name, test := range map[string]struct {
		run   string
		given map[string][]string
		help  bool
	}{
		"a value after the flag":             {"--text, b", map[string][]string{"text": {"b"}}, false},
		"a value after the short flag":       {"-t, b", map[string][]string{"text": {"b"}}, false},
		"a value in the short flag":          {"-tb", map[string][]string{"text": {"b"}}, false},
		"a value behind an equals sign":      {"-t=b, --force", map[string][]string{"text": {"b"}, "force": {"true"}}, false},
		"a value that looks like a flag":     {"--text, --editor=vim", map[string][]string{"text": {"--editor=vim"}}, false},
		"a value that looks like help":       {"--text, --help", map[string][]string{"text": {"--help"}}, false},
		"a flag that appears twice":          {"--text=a, --text, b", map[string][]string{"text": {"a", "b"}}, false},
		"a switch that takes no next word":   {"--force, --text=b", map[string][]string{"force": {"true"}, "text": {"b"}}, false},
		"a switch with a value":              {"--force=false", map[string][]string{"force": {"false"}}, false},
		"the long flag of the help":          {"--text=b, --help", map[string][]string{"text": {"b"}}, true},
		"the short flag of the help":         {"-h", map[string][]string{}, true},
		"the short flag before another word": {"-hx", map[string][]string{}, true},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := vectorcase.Read(editAgainWith("edit, "+test.run), declared(t))
			if err != nil {
				t.Fatalf("reading the cases: %v", err)
			}

			if c := got[1]; !reflect.DeepEqual(c.Given, test.given) || c.Help != test.help {
				t.Fatalf("got %q with help %t, want %q with help %t", c.Given, c.Help, test.given, test.help)
			}
		})
	}
}

func TestARunNamesACommandWithTwoWords(t *testing.T) {
	tool := toolOf(t, strings.Replace(commands, "  edit:\n", "  note edit:\n", 1), program)

	got, err := vectorcase.Read([]byte("edit:\n"+runOf("--home-dir=/a, note, edit, --text=b")+refuses), tool)
	if err != nil {
		t.Fatalf("reading the cases: %v", err)
	}

	if c := got[0]; c.Command != "note edit" || !reflect.DeepEqual(c.Given["text"], []string{"b"}) {
		t.Errorf("the case holds the command %q with %v", c.Command, c.Given)
	}

	_, err = vectorcase.Read([]byte("edit:\n"+runOf("note, dance")+refuses), tool)
	if err == nil || !strings.Contains(err.Error(), `run starts with "note", the commands are note edit`) {
		t.Errorf("an unknown second word gives %v", err)
	}
}

func TestARunHandsEveryWordOnWhenTheCommandReadsNoFlag(t *testing.T) {
	const (
		hands = "parameters:\n  words:\n    type: array\n    items:\n      type: string\n    default: []\n    description: Words\ncommands:\n  ci:\n    description: Hand on\n    disableFlagParsing: true\n    arguments:\n      - words\n    calls: Companion.ci\n"
		ci    = "types:\n  Words:\n    words:\n      list: string\ncontrollers:\n  Companion:\n    methods:\n      ci:\n        input: Words\n"
	)

	got, err := vectorcase.Read([]byte("hand_on:\n"+runOf("ci, --help, --, -x")+refuses), toolOf(t, hands, ci))
	if err != nil {
		t.Fatalf("reading the cases: %v", err)
	}

	if c := got[0]; c.Help || !reflect.DeepEqual(c.Given, map[string][]string{"words": {"--help", "--", "-x"}}) {
		t.Errorf("the case holds %v with help %t", c.Given, c.Help)
	}
}

func TestTheFlagOfTheWholeToolStandsBeforeOrAfterTheCommand(t *testing.T) {
	for run, test := range map[string]struct {
		given map[string][]string
		want  string
	}{
		"--note-dir, edit, edit, --text=b": {map[string][]string{"note-dir": {"edit"}, "text": {"b"}}, ""},
		"--note-dir=a, edit, --editor=vim": {map[string][]string{"note-dir": {"a"}, "editor": {"vim"}}, ""},
		"--text=b, edit":                   {nil, `run holds "--text=b" before the command, the flags of the whole tool are --config-file, --editor, --home-dir, --note-dir, --state-dir`},
		"--note-dir=a, edit, --note-dir=a": {nil, "run holds --note-dir before and after the command, and the program refuses a flag in both places"},
		"--note-dir, edit":                 {nil, "run names no command, the commands are edit"},
	} {
		t.Run(run, func(t *testing.T) {
			got, err := vectorcase.Read(editAgainWith(run), declared(t))

			switch {
			case test.want != "":
				if err == nil || !strings.HasSuffix(err.Error(), test.want) {
					t.Fatalf("got %v, want %s", err, test.want)
				}
			case err != nil:
				t.Fatalf("reading the cases: %v", err)
			case got[1].Command != "edit" || !reflect.DeepEqual(got[1].Given, test.given):
				t.Fatalf("got the command %q with %q, want %q", got[1].Command, got[1].Given, test.given)
			}
		})
	}
}

func TestAWordWithoutAFlagIsTheNextArgumentOfTheCommand(t *testing.T) {
	const parameterText, argumentText = "    parameters:\n      - text\n", "    arguments:\n      - text\n"

	commands := strings.Replace(commands, "    shortFlag: t\n", "", 1)
	doc := strings.Replace(commands, parameterText, argumentText+"      - tags\n", 1)
	doc = strings.Replace(doc, "commands:\n", "  tags:\n    type: array\n    items:\n      type: string\n    default: []\n    description: Tags\ncommands:\n", 1)

	many := toolOf(t, doc, strings.Replace(program, "  Edit:\n", "  Edit:\n    tags:\n      list: string\n", 1))

	for name, test := range map[string]struct {
		run   string
		tool  commandspec.Declaration
		given map[string][]string
		want  string
	}{
		"the words in their order":       {"a, --editor=vim, b, c", many, map[string][]string{"editor": {"vim"}, "tags": {"b", "c"}, "text": {"a"}}, ""},
		"a word that looks like a flag":  {"--, --editor=vim, -h", many, map[string][]string{"tags": {"-h"}, "text": {"--editor=vim"}}, ""},
		"a word without an argument":     {"b", declared(t), nil, `run holds "b", the command edit takes no word without a flag`},
		"a flag that is an argument now": {"--text=b", many, nil, `run holds "--text=b", the flags of the command edit are --config-file, --editor, --force, --home-dir, --note-dir, --state-dir, its arguments are text, tags`},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := vectorcase.Read([]byte("again:\n"+runOf("edit, "+test.run)+fails), test.tool)

			switch {
			case test.want != "":
				if err == nil || !strings.HasSuffix(err.Error(), test.want) {
					t.Fatalf("got %v, want %s", err, test.want)
				}
			case err != nil:
				t.Fatalf("reading the cases: %v", err)
			case !reflect.DeepEqual(got[0].Given, test.given):
				t.Fatalf("got %q, want %q", got[0].Given, test.given)
			}
		})
	}

	one := strings.Replace(commands, parameterText, argumentText, 1)

	single := toolOf(t, one, program)

	const want = `run holds "b", the command edit takes only the arguments text`
	if _, err := vectorcase.Read([]byte("again:\n"+runOf("edit, a, b")+fails), single); err == nil || !strings.HasSuffix(err.Error(), want) {
		t.Fatalf("got %v, want %s", err, want)
	}
}

func TestARunTakesEveryFlagOfTheGeneratedLoader(t *testing.T) {
	tool, _, err := commandspec.ReadCell("../../demo/memo", "src/driver/cli")
	if err != nil {
		t.Fatalf("reading the demo tool: %v", err)
	}

	for flag, want := range map[string]string{
		"--memos-storage-sqlite-path={homeDir}/server.db": "",
		"--memos-storage=memory":                          "",
		"--memos-storage-memory-capacity=3":               "",
		"--driver-rest=false":                             `run holds "--driver-rest=false", the flags of the command show are --config-file, --home-dir, --inject-errors, --memo-dir, --memos-storage, --memos-storage-memory-capacity, --memos-storage-sqlite-create-missing-tables, --memos-storage-sqlite-path, --state-dir, its arguments are title`,
		"friday":                                          "",
		"--title=today":                                   `run holds "--title=today", the flags of the command show are --config-file, --home-dir, --inject-errors, --memo-dir, --memos-storage, --memos-storage-memory-capacity, --memos-storage-sqlite-create-missing-tables, --memos-storage-sqlite-path, --state-dir, its arguments are title`,
		"-x":                                              `run holds "-x", the flags of the command show are --config-file, --home-dir, --inject-errors, --memo-dir, --memos-storage, --memos-storage-memory-capacity, --memos-storage-sqlite-create-missing-tables, --memos-storage-sqlite-path, --state-dir, its arguments are title`,
	} {
		_, err := vectorcase.Read([]byte("a:\n"+runOf("show, \""+flag+"\"")+fails), tool)
		if (want == "" && err != nil) || (want != "" && (err == nil || !strings.HasSuffix(err.Error(), want))) {
			t.Errorf("%s gives %v, want %q", flag, err, want)
		}
	}
}

func TestAFileKeepsEachOfItsBytes(t *testing.T) {
	const every = "/wCAYUZG"

	doc := strings.Replace(sample, `"old\n"`, "!!binary "+every, 1)
	doc = strings.Replace(doc, `"new\n"`, "!!binary "+every, 1)

	got, err := vectorcase.Read([]byte(doc), declared(t))
	if err != nil {
		t.Fatalf("reading the cases: %v", err)
	}

	const want = "\xff\x00\x80aFF"
	if got[0].Files[1].Text != want || *got[0].Changed[1].Text != want {
		t.Fatalf("got %q and %q, want %q", got[0].Files[1].Text, *got[0].Changed[1].Text, want)
	}
}

func TestATextWithBracesThatNamesNoPlaceIsAccepted(t *testing.T) {
	doc := strings.Replace(sample, `stdin: "y\n"`, `stdin: "{\"name\": \"{user}\", \"at\": \"{noteDir}\"}\n"`, 1)

	if _, err := vectorcase.Read([]byte(doc), declared(t)); err != nil {
		t.Fatalf("reading the cases: %v", err)
	}
}

func TestACaseThatGeneratesNothingIsRefusedByNameAndLine(t *testing.T) {
	const caseKeys = "the keys are after, cleanup, editor, expect, files, run, stdin, steps"

	edits := runOf("edit") + refuses

	for name, test := range map[string]struct{ old, new, want string }{
		"no case":                             {sample, "{}", "the document holds no case"},
		"a list of cases":                     {sample, "- a", "the document holds a list, it takes a map from the name of a case to the case"},
		"a second document":                   {"edit_again:", "---\nedit_again:", "the file holds a second document after ---, one file is one document"},
		"a case without a value":              {"edit_again:\n  after: edit_starts_the_editor\n" + edits, "edit_again:\n", `line 16: case "edit_again": it holds nothing`},
		"a name with a space":                 {"edit_again:", "edit again:", `line 16: case "edit again": a name is lowercase letters, digits and underscores`},
		"a name that appears twice":           {"edit_again:", "edit_starts_the_editor:", `mapping key "edit_starts_the_editor" already defined at line`},
		"an unknown key":                      {"  stdin:", "  setup: a\n  stdin:", `line 8: case "edit_starts_the_editor": unknown key "setup", ` + caseKeys},
		"an unknown key of expect":            {"    stdout:", "    errors:\n      - a\n    stdout:", `line 10: case "edit_starts_the_editor": expect: unknown key "errors", the keys are exit, files, modes, stderr, stdout`},
		"no command":                          {edits, refuses, `line 16: case "edit_again": it has no run and no steps, run holds the command and its words`},
		"an unknown command":                  {edits, runOf("edti") + refuses, `line 19: case "edit_again": run starts with "edti", the commands are edit`},
		"a word that is a number":             {edits, runOf("edit, 1") + refuses, `line 20: case "edit_again": key "run[1]" holds a number, it takes a text, so put it in quotes`},
		"an unknown flag":                     {edits, runOf("edit, --colour=red") + refuses, `line 20: case "edit_again": run holds "--colour=red", the flags of the command edit are --config-file, --editor, --force, --home-dir, --note-dir, --state-dir, --text`},
		"an unknown flag before its value":    {edits, runOf("edit, --colour, red") + refuses, `line 20: case "edit_again": run holds "--colour", the flags of the command edit are`},
		"a misspelled place in a word":        {edits, runOf(`edit, "--text={noteDri}/a"`) + refuses, `line 20: case "edit_again": "--text={noteDri}/a" holds {noteDri}, which is no place, the places are {editor}, {homeDir}, {noteDir}, {stateDir}`},
		"a misspelled place in an output":     {`stdout: "Done\n"`, `stdout: "{notedir}/a\n"`, `line 10: case "edit_starts_the_editor": "{notedir}/a\n" holds {notedir}, which is no place`},
		"an example that nobody finished":     {`stdout: "Done\n"`, `stdout: "<REPLACE the output of the command>\n"`, `line 10: case "edit_starts_the_editor": "<REPLACE the output of the command>\n" still holds a part of an example, replace it`},
		"an example of a path":                {"    noteDir/a.txt: \"old\\n\"", "    noteDir/<REPLACE name of a file>: \"old\\n\"", `line 4: case "edit_starts_the_editor": "noteDir/<REPLACE name of a file>" still holds a part of an example, replace it`},
		"bytes in an output":                  {`stdout: "Done\n"`, "stdout: !!binary /w==", `line 10: case "edit_starts_the_editor": expect.stdout holds !!binary, only files and expect.files hold bytes`},
		"no expectation":                      {refuses, "", `case "edit_again": it has no expect, expect holds what the command prints and changes`},
		"an empty expectation":                {refuses, "  expect: {}\n", `line 20: case "edit_again": expect is empty`},
		"an exit code that is the default":    {"exit: 1", "exit: 0", `line 22: case "edit_again": expect.exit is 0, a missing key means the same, so remove it`},
		"an exit code that no program has":    {"exit: 1", "exit: 256", "expect.exit is 256, an exit code is a number from 0 to 255"},
		"a mode that is a number":             {`"600"`, "600", `line 15: case "edit_starts_the_editor": expect.modes holds "noteDir/deep/b.txt" with a value that is no text, so put it in quotes`},
		"a mode that is no mode":              {`"600"`, `"rw"`, `expect.modes holds "noteDir/deep/b.txt" with "rw", a mode is three digits from 0 to 7, such as "600"`},
		"a mode without a value":              {`"600"`, "", `expect.modes holds "noteDir/deep/b.txt" without a mode`},
		"a mode that is the default":          {`"600"`, `"644"`, `expect.modes holds "noteDir/deep/b.txt" with "644", a missing entry means the same, so remove it`},
		"a mode of a file that is gone":       {`noteDir/deep/b.txt: "600"`, `noteDir/a.txt: "600"`, `expect.modes holds "noteDir/a.txt", and expect.files expects that the file is gone`},
		"a mode of an unknown place":          {`noteDir/deep/b.txt: "600"`, `notes/a.txt: "600"`, `expect.modes holds "notes/a.txt", a path starts with one of homeDir, noteDir`},
		"an unknown earlier case":             {"after: edit_starts_the_editor", "after: edit_start", `line 17: case "edit_again": after names "edit_start", which is no case`},
		"a case after itself":                 {"after: edit_starts_the_editor", "after: edit_again", `after leads back to the case itself: edit_again, edit_again`},
		"a file in an unknown place":          {"    noteDir/a.txt: \"old\\n\"", "    notes/a.txt: \"old\\n\"", `line 4: case "edit_starts_the_editor": files holds "notes/a.txt", a path starts with one of homeDir, noteDir or is one of editor`},
		"a file below a program":              {"    editor:", "    editor/a:", `files holds "editor/a", and editor is a program, so the path ends after the name`},
		"a directory as a file":               {"    noteDir/a.txt: \"old\\n\"", "    noteDir: \"old\\n\"", `files holds "noteDir", and noteDir is a directory, so the name of a file follows`},
		"a file outside of its place":         {"    noteDir/a.txt: \"old\\n\"", "    noteDir/../a.txt: \"old\\n\"", `files holds "noteDir/../a.txt", a path holds no empty part and no . or .. as a part`},
		"a file of git":                       {"      noteDir/a.txt:\n", "      noteDir/set/.git/HEAD:\n", `expect.files holds "noteDir/set/.git/HEAD", the runner never compares the content of a directory .git, check it with a step that starts git`},
		"a file of the generator":             {"      noteDir/a.txt:\n", "      stateDir/lock:\n", `expect.files holds "stateDir/lock", the generated code owns stateDir and no case compares it`},
		"a file without a text":               {"    noteDir/a.txt: \"old\\n\"", "    noteDir/a.txt:", `files holds "noteDir/a.txt" without a text`},
		"a file that holds a number":          {"    noteDir/a.txt: \"old\\n\"", "    noteDir/a.txt: 5", `files holds "noteDir/a.txt" with a value that is no text, so put it in quotes`},
		"a changed file with the text it had": {"      noteDir/a.txt:\n", "      noteDir/a.txt: \"old\\n\"\n", `line 12: case "edit_starts_the_editor": expect.files holds "noteDir/a.txt" with the text that files gives it, expect.files lists only what the command changes`},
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
