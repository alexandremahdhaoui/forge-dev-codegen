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

package hexgo_test

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	desk      = "../../demo/desk"
	secretPin = "4711-secret-4711"
	fixedTime = "2026-01-02T03:04:05Z"
)

type step struct {
	words, input string
	stdout       string
	stderr       string
	code         int
}

func TestTheDemoDeskChangesFilesOnlyAfterAYes(t *testing.T) {
	t.Parallel()

	_, bin := buildProgram(t, desk)
	home := t.TempDir()
	note := filepath.Join(home, "notes", "a.txt")
	write := "write a --clock=clock_fixed --text=hello --pin=" + secretPin + " --tags=x --tags=y --labels=b=2 --labels=a=1 --mood=Very-Loud --importance=7"

	const created = "create the directory HOME/notes\ncreate HOME/notes/a.txt\n" +
		"  + written: " + fixedTime + "\n  + mood: very-loud\n  + importance: 7\n  + remind: 90000\n  + pin: hidden\n  + tags: x y\n  + a=1\n  + b=2\n  + hello\n"

	for _, s := range []step{
		{words: "write a --pin=" + secretPin, stderr: "desk: Nothing changed: the note \"a\" has no text in 100% of its lines\n", code: 1},
		{words: "write a --pin=short", stderr: "desk: loading the configuration: resolving pin: the secret is shorter than", code: 1},
		{words: "show a", stderr: "desk: running show: no note has the title \"a\"\n", code: 1},
		{words: "preview" + strings.TrimPrefix(write, "write"), stdout: created},
		{words: write, input: "n\n", stdout: created + "Perform these changes? [y/N] ", stderr: "desk: Nothing changed: the answer was no\n", code: 1},
		{words: write, stdout: created + "Perform these changes? [y/N] ", stderr: "desk: Nothing changed: the question got no answer, --force skips the question\n", code: 1},
		{words: "show a", stderr: "desk: running show: no note has the title \"a\"\n", code: 1},
		{words: write, input: "y\n", stdout: created + "Perform these changes? [y/N] Done\n"},
		{words: write, stdout: "Nothing to do\n"},
		{
			words:  "write a --force --clock=clock_fixed --text=bye --pin=" + secretPin,
			stdout: "change HOME/notes/a.txt\n  - 6 lines are hidden, because the command reads a secret\n  + 4 lines are hidden, because the command reads a secret\nDone\n",
		},
		{words: "show a", stdout: "a is calm with 1\n"},
		{words: "lines a", stdout: "1: written: " + fixedTime + "\n2: mood: calm\n3: importance: 1\n4: remind: 90000\n5: pin: " + secretPin + "\n6: tags: \n7: bye\n", code: 3},
		{
			words:  "open a --force",
			stdout: "start cat -n notes/a.txt, with the variables DESK_NOTE\n     1\twritten: " + fixedTime,
		},
		{words: "open a --force --editor-program=missing-program", stderr: "desk: Nothing changed: refusing the changes: missing-program is no program in the directories of PATH\n", code: 1},
		{words: "write ../a --force --text=b --pin=" + secretPin, stderr: `"../a.txt" does not name a file below HOME/notes`, code: 1},
		{words: "--force write a", stderr: "desk: --force is a flag of the command write, so put it after write\n", code: 2},
		{words: "wave", stderr: "desk: an unknown command is hidden, because the program reads a secret, --help lists the commands\n", code: 2},
		{words: "ask a --engine=" + bin, stdout: `"tags":[],"title":"a"`},
	} {
		stdout, stderr, code := play(t, bin, home, s.input, strings.Fields(s.words)...)
		stdout, stderr = strings.ReplaceAll(stdout, home, "HOME"), strings.ReplaceAll(stderr, home, "HOME")

		isRight := code == s.code && strings.Contains(stdout, s.stdout) && strings.Contains(stderr, s.stderr) &&
			(s.stdout != "" || stdout == "") && (s.stderr != "" || stderr == "")
		if !isRight {
			t.Errorf("desk %s gives the exit code %d\nstdout\n%s\nstderr\n%s\nwant   %d\n%s\n%s", s.words, code, stdout, stderr, s.code, s.stdout, s.stderr)
		}
	}

	if facts, err := os.Stat(note); err != nil || facts.Mode().Perm() != 0o644 {
		t.Errorf("the note has the facts %v with the error %v", facts, err)
	}

	left, err := filepath.Glob(filepath.Join(home, "notes", ".*"))
	if err != nil || len(left) != 0 {
		t.Errorf("a finished run leaves %v with the error %v", left, err)
	}

	inAnotherDirectory := connect(t, bin, t.TempDir(), nil, "--note-dir="+filepath.Join(home, "notes"))

	result, err := inAnotherDirectory.CallTool(context.Background(), &mcp.CallToolParams{Name: "show", Arguments: map[string]any{"title": "a"}})
	if err != nil || result.IsError {
		t.Errorf("the flag in front of --mcp does not reach the tool: %v and %+v", err, result)
	}

	session := connect(t, bin, home, nil)

	for tool, want := range map[string]string{
		"show":  `{"byMood":{"now":"calm"},"hint":"bye","importance":1,"mood":"calm","pin":"hidden","related":[{"title":"other"}],"tags":[],"title":"a","writtenAt":"` + fixedTime + `"}`,
		"lines": `{"items":[{"line":1,"text":"written: ` + fixedTime + `"},`,
	} {
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: map[string]any{"title": "a"}})
		if err != nil {
			t.Fatal(err)
		}

		if text := textOf(result); result.IsError || !strings.HasPrefix(text, want) {
			t.Errorf("the tool %s answers %s\nwant %s", tool, text, want)
		}
	}
}

func TestAToolThatChangesFilesWritesAtOnceAndAnswersItsListOfChanges(t *testing.T) {
	t.Parallel()

	_, bin := buildProgram(t, desk)
	home := t.TempDir()
	note := home + "/notes/a.txt"

	const created = `{"changes":["create the directory HOME/notes","create HOME/notes/a.txt\n  + written: ` + fixedTime +
		`\n  + mood: calm\n  + importance: 1\n  + remind: 90000\n  + pin: hidden\n  + tags: \n  + hello"],"warnings":[]}`

	const notComplete = "The run is not complete: the files are written and start false -n notes/a.txt, with the variables DESK_NOTE failed, " +
		"start the command again: false ended with exit status: 1\nThe run stopped inside of this list of changes:\nstart false -n notes/a.txt, with the variables DESK_NOTE"

	withPin, withoutPin := connect(t, bin, home, []string{"DESK_PIN=" + secretPin, "DESK_CLOCK=clock_fixed"}), connect(t, bin, home, nil)
	withAWrongEditor := connect(t, bin, home, []string{"DESK_EDITOR_PROGRAM=false"})

	for _, call := range []struct {
		session *mcp.ClientSession
		tool    string
		input   map[string]any
		want    string
		isError bool
		written bool
	}{
		{withoutPin, "write", map[string]any{"title": "a", "text": "hello"}, "loading the configuration: resolving pin: set it with", true, false},
		{withoutPin, "write", map[string]any{"title": "a", "text": "hello", "pin": secretPin}, `unknown parameter "pin", the parameters are`, true, false},
		{withPin, "write", map[string]any{"title": "a"}, `Nothing changed: the note "a" has no text`, true, false},
		{withPin, "preview", map[string]any{"title": "a", "text": "hello"}, created, false, false},
		{withPin, "write", map[string]any{"title": "a", "text": "hello"}, created, false, true},
		{withPin, "write", map[string]any{"title": "a", "text": "hello"}, `{"changes":[],"warnings":[]}`, false, true},
		{withPin, "open", map[string]any{"title": "a"}, `{"changes":["start cat -n notes/a.txt, with the variables DESK_NOTE"],"warnings":[]}`, false, true},
		{withAWrongEditor, "open", map[string]any{"title": "a"}, notComplete, true, true},
		{withPin, "show", map[string]any{"title": "a"}, `"title":"a"`, false, true},
	} {
		result, err := call.session.CallTool(context.Background(), &mcp.CallToolParams{Name: call.tool, Arguments: call.input})
		if err != nil {
			t.Fatalf("%s %v: %v", call.tool, call.input, err)
		}

		if text := strings.ReplaceAll(textOf(result), home, "HOME"); result.IsError != call.isError || !strings.Contains(text, call.want) || strings.Contains(text, secretPin) {
			t.Errorf("%s %v answers %s\nwant %s", call.tool, call.input, text, call.want)
		}

		if _, missing := os.Stat(note); (missing == nil) != call.written {
			t.Errorf("after %s %v the note has the state %v", call.tool, call.input, missing)
		}
	}
}

func TestAnAgentReadsWhatEachToolDoes(t *testing.T) {
	t.Parallel()

	_, bin := buildProgram(t, desk)

	offered, err := connect(t, bin, t.TempDir(), nil).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}

	hints := map[string]string{}

	for _, tool := range offered.Tools {
		text, err := json.Marshal(tool.Annotations)
		if err != nil {
			t.Fatal(err)
		}

		hints[tool.Name] = string(text)
	}

	const (
		reads   = `{"destructiveHint":false,"idempotentHint":true,"openWorldHint":true,"readOnlyHint":true}`
		changes = `{"destructiveHint":true,"idempotentHint":false,"openWorldHint":true,"readOnlyHint":false}`
	)

	if want := map[string]string{"lines": reads, "open": changes, "preview": reads, "show": reads, "write": changes}; !maps.Equal(hints, want) {
		t.Errorf("the agent reads %v\nwant %v", hints, want)
	}
}
