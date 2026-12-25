// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package vectorcase_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	commandspec "github.com/alexandremahdhaoui/forge-dev-codegen/internal/commands"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

const story = `a_note_lives_and_ends:
  steps:
    - call: createNote
      input:
        text: bread
      expect:
        status: 201
        body:
          id: <uuid:note>
          size: <number>
    - call: getNote
      at: NOTES_ADDR
      input:
        id: "{note}"
      within: 5s
      expect:
        status: 200
    - run:
        - edit
        - "--text={note}"
      files:
        noteDir/a.txt: "{note}\n"
      expect:
        stdout: "<any:shown>\n"
    - program:
        - curl
        - "http://{NOTES_ADDR}/{shown}"
      expect:
        exit: 22
  cleanup:
    - call: deleteNote
      input:
        id: "{note}"
      expect:
        status: 204
`

func storyOf(t *testing.T, doc string) (vectorcase.Case, error) {
	t.Helper()

	cases, err := vectorcase.Read([]byte(doc), declared(t))
	if err != nil {
		return vectorcase.Case{}, err
	}

	return cases[0], nil
}

func TestAStoryHoldsItsStepsInTheirOrder(t *testing.T) {
	c, err := storyOf(t, story)
	if err != nil {
		t.Fatal(err)
	}

	titles, lines := []string{}, []int{}
	for _, step := range slices.Concat(c.Steps, c.Cleanup) {
		titles, lines = append(titles, step.Title()), append(lines, step.Line)
	}

	if want := []string{"call createNote", "call getNote", "run edit", "program curl", "call deleteNote"}; !slices.Equal(titles, want) {
		t.Fatalf("the steps are %q", titles)
	}

	if want := []int{3, 11, 18, 25, 31}; !slices.Equal(lines, want) {
		t.Fatalf("the lines are %v", lines)
	}

	create, get, run, program := c.Steps[0], c.Steps[1], c.Steps[2], c.Steps[3]

	if create.Call.Status != 201 || create.Call.Input["text"] != "bread" || create.Call.Body == nil || create.Call.Body.Line != 9 {
		t.Errorf("the first call is %+v", create.Call)
	}

	if get.Within != 5*time.Second || get.Call.At != "NOTES_ADDR" || get.Call.Body != nil {
		t.Errorf("the second step is %+v with the call %+v", get, get.Call)
	}

	if run.Run.Command != "edit" || run.Run.Files[0].Text != "{note}\n" || run.Run.Stdout != "<any:shown>\n" {
		t.Errorf("the run is %+v", run.Run)
	}

	if program.Program.Exit != 22 || !slices.Equal(program.Program.Run, []string{"curl", "http://{NOTES_ADDR}/{shown}"}) {
		t.Errorf("the program is %+v", program.Program)
	}

	if got := program.Values(); !slices.Equal(got, []string{"NOTES_ADDR", "shown"}) || !slices.Equal(create.Returned(), []string{"note"}) {
		t.Errorf("the program reads %q, and the first call returns %q", got, create.Returned())
	}
}

func TestTheRunsOfAStoryAreCasesThatFollowEachOther(t *testing.T) {
	doc := story + "an_edit:\n  run:\n    - edit\n  expect:\n    stdout: \"a\\n\"\n"

	cases, err := vectorcase.Read([]byte(doc), declared(t))
	if err != nil {
		t.Fatal(err)
	}

	runs := vectorcase.RunsOf(cases)
	if len(runs) != 2 || runs[0].Command != "edit" || runs[0].After != "" || runs[1].Name != "an_edit" {
		t.Fatalf("the runs are %+v", runs)
	}

	twice := strings.Replace(story, "    - program:\n        - curl\n        - \"http://{NOTES_ADDR}/{shown}\"\n      expect:\n        exit: 22\n",
		"    - run:\n        - edit\n      expect:\n        stdout: \"{shown}\"\n", 1)

	c, err := storyOf(t, twice)
	if err != nil {
		t.Fatal(err)
	}

	if runs := vectorcase.RunsOf([]vectorcase.Case{c}); len(runs) != 2 || runs[1].After != runs[0].Name || runs[0].Name == runs[1].Name {
		t.Fatalf("the runs are %+v", runs)
	}
}

func TestAStepThatNobodyCanPlayIsRefusedByName(t *testing.T) {
	for name, test := range map[string]struct{ find, replace, want string }{
		"no action":                       {"    - call: createNote\n      input:", "    - input:", `steps[0]: it has no action, the actions are call, program, run`},
		"two actions":                     {"    - call: createNote\n", "    - call: createNote\n      run:\n        - edit\n", "steps[0]: it has the actions call and run, a step has one action"},
		"an unknown key":                  {"      within: 5s\n", "      during: 5s\n", `line 15: case "a_note_lives_and_ends": steps[1]: unknown key "during"`},
		"a key of another action":         {"      within: 5s\n", "      stdin: a\n", "steps[1]: stdin does not belong to call, its keys are at, expect, input, within"},
		"an input of a run":               {"      files:\n        noteDir/a.txt: \"{note}\\n\"\n", "      input:\n        a: b\n", "steps[2]: input does not belong to run, its keys are expect, files, stdin, within"},
		"a call without expect":           {"      expect:\n        status: 200\n", "", "steps[1]: it has no expect, expect holds the status of the answer"},
		"a call without a status":         {"        status: 200\n", "        body:\n          id: a\n", "steps[1]: expect has no status"},
		"a status that no server gives":   {"status: 200", "status: 20", "steps[1]: expect.status is 20, a status is a number from 200 to 599"},
		"a key of expect for a run":       {"        status: 200\n", "        status: 200\n        exit: 1\n", `steps[1]: expect: unknown key "exit"`},
		"a time that is no duration":      {"within: 5s", "within: soon", `steps[1]: within is "soon", a time looks like 5s`},
		"no time":                         {"within: 5s", "within: 0s", `steps[1]: within is "0s", a time looks like 5s`},
		"a program that is repeated":      {"      expect:\n        exit: 22\n", "      within: 5s\n      expect:\n        exit: 22\n", "steps[3]: within repeats the step, and nobody knows what the program changes"},
		"a run that changes something":    {"      files:\n", "      within: 5s\n      files:\n", "steps[2]: within repeats the step, and the command edit changes something"},
		"an unknown command":              {"        - edit\n", "        - editt\n", `steps[2]: run starts with "editt", the commands are edit`},
		"a program without words":         {"        - curl\n        - \"http://{NOTES_ADDR}/{shown}\"\n", "", "steps[3]"},
		"a value before its step":         {"        text: bread\n", "        text: \"{note}\"\n", "steps[0]: {note} is a value of the step 1, and only a later step can read the value"},
		"a value that two steps return":   {"<any:shown>", "<any:note>", "steps[2]: the step 1 already returns a value with the name note"},
		"a value with the name of a file": {"<uuid:note>", "<uuid:noteDir>", "steps[0]: the value noteDir has the name of a directory or a program of the case"},
		"a mark that nobody knows":        {"<uuid:note>", "<uid:note>", "steps[0]: <uid:note> is no mark, the marks are <any>, <number> and <uuid>, and each one takes a name, such as <uuid:id>"},
		"a mark in an input":              {"text: bread", "text: <any>", "steps[0]: <any> stands outside of expect, and a mark only describes a result"},
		"an open part of an example":      {"text: bread", "text: <REPLACE text>", "still holds a part of an example, replace it"},
		"a story with a run":              {"  steps:\n", "  run:\n    - edit\n  steps:\n", "run stands beside steps, so write the run as a step"},
		"a story after another case":      {"  steps:\n", "  after: b\n  steps:\n", "after stands beside steps, so write the earlier steps into the same story"},
		"a cleanup without steps":         {story[strings.Index(story, "  steps:"):strings.Index(story, "  cleanup:")], "  run:\n    - edit\n  expect:\n    exit: 1\n", "cleanup stands without steps"},
		"an empty story":                  {story[strings.Index(story, "  steps:"):], "  steps: []\n", "steps lists no value"},
		"a mistake in the cleanup":        {"        status: 204\n", "        status: 1\n", "cleanup[0]: expect.status is 1"},
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(story, test.find) {
				t.Fatalf("the story holds no %q", test.find)
			}

			if _, err := storyOf(t, strings.Replace(story, test.find, test.replace, 1)); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}

func TestACaseCannotFollowAStory(t *testing.T) {
	doc := story + "an_edit:\n  after: a_note_lives_and_ends\n  run:\n    - edit\n  expect:\n    exit: 1\n"

	const want = `after names "a_note_lives_and_ends", which is a story, so write the step into the story`
	if _, err := storyOf(t, doc); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got  %v\nwant %s", err, want)
	}
}

func TestAStoryOfAServerNeedsNoCommands(t *testing.T) {
	doc := story[:strings.Index(story, "    - run:")]

	cases, err := vectorcase.Read([]byte(doc), commandspec.Declaration{})
	if err != nil || len(cases[0].Steps) != 2 {
		t.Fatalf("got %+v and %v", cases, err)
	}

	const want = "run starts a command, and the project of this file has no commands in src/driver/cli"
	if _, err := vectorcase.Read([]byte(story), commandspec.Declaration{}); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got  %v\nwant %s", err, want)
	}
}
