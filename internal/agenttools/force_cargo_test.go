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

package agenttools_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	aboutForce   = "Go on without the part that is broken"
	withForce    = "parameters:\n  force:\n    type: boolean\n    default: false\n    description: " + aboutForce + "\n"
	linesCommand = "    description: Print each line of a note\n"
	writeCommand = "    description: Write a note\n    parameters:\n"

	emptyInGo       = "	if input.Text == \"\" {\n		return desktypes.NewNoteIsEmpty(input.Title)\n	}\n"
	forcedInGo      = "	if input.Text == \"\" {\n		if !input.Force {\n			return desktypes.NewNoteIsEmpty(input.Title)\n		}\n\n		changes.FailAfter(\"the note has no text\")\n	}\n"
	linesInGo       = "	for i, text := range texts {\n"
	forcedLinesInGo = linesInGo + "		if text == \"broken\" {\n			if !input.Force {\n				return nil, desktypes.NewNoteIsEmpty(text)\n			}\n\n			continue\n		}\n\n"

	emptyInRust       = "        if input.text.is_empty() {\n            return Err(ControllerError::note_is_empty(&input.title));\n        }\n"
	forcedInRust      = "        if input.text.is_empty() {\n            if !input.force {\n                return Err(ControllerError::note_is_empty(&input.title));\n            }\n\n            changes.fail_after(\"the note has no text\");\n        }\n"
	linesInRust       = "        let lines = lines_of(ports, &input.title)?.into_iter();\n\n        Ok(lines.zip(1..).map(|(text, line)| Line { line, text }).collect())\n"
	forcedLinesInRust = "        let lines = lines_of(ports, &input.title)?;\n\n        if !input.force && lines.iter().any(|line| line == \"broken\") {\n            return Err(ControllerError::note_is_empty(\"broken\"));\n        }\n\n        let whole = lines.into_iter().zip(1..).filter(|(text, _)| text != \"broken\");\n\n        Ok(whole.map(|(text, line)| Line { line, text }).collect())\n"
)

func desksWithForce(t *testing.T) []program {
	t.Helper()

	return buildDesks(t, func(inGo, inRust string) {
		for root, cli := range map[string]string{inGo: "internal/driver/clidriver/cli.yaml", inRust: "src/driver/cli/cli.yaml"} {
			programtest.Change(t, root, "controllers.yaml", "  Draft:\n", "  Lookup:\n    force: boolean\n    title: string\n  Draft:\n    force: boolean\n")
			programtest.Change(t, root, "controllers.yaml", "      lines:\n        input: Title\n", "      lines:\n        input: Lookup\n")
			programtest.Change(t, root, cli, "parameters:\n", withForce)
			programtest.Change(t, root, cli, linesCommand, linesCommand+"    parameters:\n      - force\n")
			programtest.Change(t, root, cli, writeCommand, writeCommand+"      - force\n")
		}

		note := "internal/controller/notecontroller/note.go"
		programtest.Change(t, inGo, note, emptyInGo, forcedInGo)
		programtest.Change(t, inGo, note, linesInGo, forcedLinesInGo)
		programtest.Change(t, inGo, note, ") Lines(ctx context.Context, ports ReadOnlyPorts, input desktypes.Title)", ") Lines(ctx context.Context, ports ReadOnlyPorts, input desktypes.Lookup)")

		note = "src/controller/note_controller.rs"
		programtest.Change(t, inRust, note, emptyInRust, forcedInRust)
		programtest.Change(t, inRust, note, linesInRust, forcedLinesInRust)
		programtest.Change(t, inRust, note, "fn lines(&self, ports: &NoteReadOnlyPorts, input: Title)", "fn lines(&self, ports: &NoteReadOnlyPorts, input: Lookup)")
		programtest.Change(t, inRust, note, "use crate::types::mood::Mood;\n", "use crate::types::lookup::Lookup;\nuse crate::types::mood::Mood;\n")
	})
}

type ended struct {
	stdout string
	stderr string
	code   int
}

func (p program) run(home string, environment []string, words ...string) ended {
	command := exec.Command(p.bin, words...)
	command.Dir = home
	command.Env = append(environment, "HOME="+home)

	var stdout, stderr strings.Builder
	command.Stdout, command.Stderr = &stdout, &stderr

	_ = command.Run()

	return ended{strings.ReplaceAll(stdout.String(), home, "HOME"), strings.ReplaceAll(stderr.String(), home, "HOME"), command.ProcessState.ExitCode()}
}

func TestTheFlagForceReachesTheMethodThatListsIt(t *testing.T) {
	t.Parallel()

	desks := desksWithForce(t)

	const (
		created = "create the directory HOME/notes\ncreate HOME/notes/a.txt\n  + written: " + fixedTime + "\n  + mood: calm\n  + importance: 1\n  + remind: 90000\n  + pin: hidden\n  + tags: \n  + \n"
		empty   = "desk: Nothing changed: the note \"a\" has no text in 100% of its lines\n"
		broken  = "desk: the note \"broken\" has no text in 100% of its lines\n"
	)

	withPin := []string{"DESK_PIN=" + secretPin, "DESK_CLOCK=clock_fixed", "DESK_FORCE=true"}

	t.Run("in a terminal", func(t *testing.T) {
		for _, p := range desks {
			home := t.TempDir()
			programtest.Write(t, home, "notes/b.txt", "one\nbroken\nthree\n")

			other := t.TempDir()

			for _, step := range []struct {
				home  string
				words string
				want  ended
			}{
				{home, "lines b", ended{"", broken, 1}},
				{home, "lines b --force", ended{"1: one\n3: three\n", "", 3}},
				{home, "--force lines b", ended{"", "desk: --force is a flag of the command lines, so put it after lines\n", 2}},
				{home, "--force preview a", ended{"", "desk: --force is a flag of the command preview, so put it after preview\n", 2}},
				{other, "preview a", ended{"", empty, 1}},
				{other, "write a", ended{"", empty, 1}},
				{other, "preview a --force", ended{created, "desk: the note has no text\n", 1}},
				{other, "write a --force", ended{created + "Done\n", "desk: the note has no text\n", 1}},
				{other, "write a --force", ended{"Nothing to do\n", "desk: the note has no text\n", 1}},
			} {
				if got := p.run(step.home, withPin, strings.Fields(step.words)...); got != step.want {
					t.Errorf("%s: desk %s gives %+v\nwant %+v", p.language, step.words, got, step.want)
				}
			}

			for command, want := range map[string]string{
				"lines": aboutForce, "preview": aboutForce, "open": "Perform the changes without the question",
				"write": "Perform the changes without the question. " + aboutForce,
			} {
				help := strings.Join(strings.Fields(p.run(home, nil, command, "--help").stdout), " ")
				if !strings.Contains(help+" ", "--force "+want+" ") {
					t.Errorf("%s: the help of %s holds no --force with %q\n%s", p.language, command, want, help)
				}
			}

			if help := p.run(home, nil, "show", "--help").stdout; strings.Contains(help, "--force") {
				t.Errorf("%s: show does not list force, and its help holds the flag\n%s", p.language, help)
			}
		}
	})

	t.Run("for an agent", func(t *testing.T) {
		compareTheListOfTheTools(t, desks)

		for _, p := range desks {
			home := t.TempDir()
			programtest.Write(t, home, "notes/b.txt", "one\nbroken\nthree\n")
			session := p.connect(t, home, withPin...)

			for _, call := range []struct {
				tool    string
				input   map[string]any
				want    string
				isError bool
			}{
				{"lines", map[string]any{"title": "b"}, `noteIsEmpty: the note "broken" has no text in 100% of its lines`, true},
				{"lines", map[string]any{"title": "b", "force": false}, `noteIsEmpty: the note "broken" has no text in 100% of its lines`, true},
				{"lines", map[string]any{"title": "b", "force": true}, `{"items":[{"line":1,"text":"one"},{"line":3,"text":"three"}]}`, false},
				{"lines", map[string]any{"title": "b", "force": "true"}, "reading the input of lines: the parameter force takes a value of the type boolean", true},
				{"write", map[string]any{"title": "a"}, `noteIsEmpty: Nothing changed: the note "a" has no text in 100% of its lines`, true},
				{"preview", map[string]any{"title": "a", "force": true}, "the note has no text\nThe command would make these changes:\n" + strings.TrimPrefix(strings.TrimSuffix(created, "\n"), "create the directory HOME/notes\n"), true},
				{"write", map[string]any{"title": "a", "force": true}, "the note has no text\nThe command made these changes:\n" + strings.TrimPrefix(strings.TrimSuffix(created, "\n"), "create the directory HOME/notes\n"), true},
				{"open", map[string]any{"title": "a", "force": true}, `reading the input of open: unknown parameter "force", the parameters are [title]`, true},
			} {
				result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: call.tool, Arguments: call.input})
				if err != nil {
					t.Fatalf("%s: %s %v: %v", p.language, call.tool, call.input, err)
				}

				text := strings.ReplaceAll(result.Content[0].(*mcp.TextContent).Text, home, "HOME")
				if text != call.want || result.IsError != call.isError {
					t.Errorf("%s: %s %v answers %q\nwant %q", p.language, call.tool, call.input, text, call.want)
				}
			}
		}
	})
}
