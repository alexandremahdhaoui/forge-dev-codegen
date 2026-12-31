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
	"encoding/json"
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
	pickCommand  = `  pick:
    description: Print the lines that a person picks
    parameters:
      - force
    arguments:
      - tags
    calls: Note.pick
    formatting:
      default: json
      selectedBy: tags
      formats:
        - json
`
	typesWithForce = `  Lookup:
    force: boolean
    title: string
  Choice:
    force: boolean
    tags:
      list: string
  Draft:
    force: boolean
`
	pickAndLines = `      pick:
        input: Choice
        answer:
          list: Line
        failAfter: true
      lines:
        input: Lookup
        failAfter: true
`

	emptyInGo       = "	if input.Text == \"\" {\n		return desktypes.NewNoteIsEmpty(input.Title)\n	}\n"
	forcedInGo      = "	if input.Text == \"\" {\n		if !input.Force {\n			return desktypes.NewNoteIsEmpty(input.Title)\n		}\n\n		changes.FailAfter(\"the note has no text\")\n	}\n"
	linesInGo       = "	for i, text := range texts {\n"
	forcedLinesInGo = linesInGo + "		if text == \"broken\" {\n			if !input.Force {\n				return nil, desktypes.NewNoteIsEmpty(text)\n			}\n\n			failures.FailAfter(\"a line of \" + input.Title + \" is broken\")\n			continue\n		}\n\n"
	signatureInGo   = ") Lines(ctx context.Context, ports ReadOnlyPorts, input desktypes."
	pickInGo        = `
func (c *controller) Pick(_ context.Context, _ Ports, input desktypes.Choice, failures *failuretypes.Failures) ([]desktypes.Line, error) {
	lines := []desktypes.Line{}

	for i, tag := range input.Tags {
		if tag == "broken" && input.Force {
			failures.FailAfter("the tag is broken\nremove the tag")
			continue
		}

		lines = append(lines, desktypes.Line{Line: int64(i + 1), Text: tag})
	}

	return lines, nil
}
`

	emptyInRust       = "        if input.text.is_empty() {\n            return Err(ControllerError::note_is_empty(&input.title));\n        }\n"
	forcedInRust      = "        if input.text.is_empty() {\n            if !input.force {\n                return Err(ControllerError::note_is_empty(&input.title));\n            }\n\n            changes.fail_after(\"the note has no text\");\n        }\n"
	linesInRust       = "        let lines = lines_of(ports, &input.title)?.into_iter();\n\n        Ok(lines.zip(1..).map(|(text, line)| Line { line, text }).collect())\n    }\n"
	forcedLinesInRust = `        let mut lines = Vec::new();

        for (text, line) in lines_of(ports, &input.title)?.into_iter().zip(1..) {
            if text != "broken" {
                lines.push(Line { line, text });
                continue;
            }

            if !input.force {
                return Err(ControllerError::note_is_empty(&text));
            }

            failures.fail_after(format!("a line of {} is broken", input.title));
        }

        Ok(lines)
    }

    fn pick(&self, _: &NotePorts, input: Choice, failures: &mut Failures) -> Result<Vec<Line>, ControllerError> {
        let mut lines = Vec::new();

        for (text, line) in input.tags.into_iter().zip(1..) {
            if text == "broken" && input.force {
                failures.fail_after("the tag is broken\nremove the tag");
            } else {
                lines.push(Line { line, text });
            }
        }

        Ok(lines)
    }
`
	signatureInRust = "fn lines(&self, ports: &NoteReadOnlyPorts, input: "
)

func desksWithForce(t *testing.T) []program {
	t.Helper()

	return buildDesks(t, func(inGo, inRust string) {
		for root, cli := range map[string]string{inGo: "internal/driver/clidriver/cli.yaml", inRust: "src/driver/cli/cli.yaml"} {
			programtest.Change(t, root, "controllers.yaml", "  Draft:\n", typesWithForce)
			programtest.Change(t, root, "controllers.yaml", "      lines:\n        input: Title\n", pickAndLines)
			programtest.Change(t, root, cli, "parameters:\n", withForce)
			programtest.Change(t, root, cli, linesCommand, linesCommand+"    parameters:\n      - force\n")
			programtest.Change(t, root, cli, writeCommand, writeCommand+"      - force\n")
			programtest.Change(t, root, cli, "  preview:\n", pickCommand+"  preview:\n")
			programtest.Change(t, root, "controllers.yaml", "  Draft:\n", typesOfASource+"  Draft:\n")
			programtest.Change(t, root, "controllers.yaml", "      write:\n", takeMethod+"      write:\n")
			programtest.Change(t, root, cli, "  tags:\n    type: array\n", sourceParameter+"  tags:\n    type: array\n")
			programtest.Change(t, root, cli, "  write:\n", takeCommands+"  write:\n")
		}

		note := "internal/controller/notecontroller/note.go"
		programtest.Change(t, inGo, note, emptyInGo, forcedInGo)
		programtest.Change(t, inGo, note, linesInGo, forcedLinesInGo)
		programtest.Change(t, inGo, note, signatureInGo+"Title)", signatureInGo+"Lookup, failures *failuretypes.Failures)")
		programtest.Change(t, inGo, note, "	\"example.org/desk/internal/types/runtypes\"\n", "	\"example.org/desk/internal/types/failuretypes\"\n	\"example.org/desk/internal/types/runtypes\"\n")
		programtest.Write(t, inGo, note, programtest.Read(t, inGo, note)+pickInGo+takeInGo)

		note = "src/controller/note_controller.rs"
		programtest.Change(t, inRust, note, "    fn write(", takeInRust+"    fn write(")
		programtest.Change(t, inRust, note, "use crate::types::title::Title;\n", "use crate::types::taken::Taken;\nuse crate::types::title::Title;\n")
		programtest.Change(t, inRust, note, emptyInRust, forcedInRust)
		programtest.Change(t, inRust, note, linesInRust, forcedLinesInRust)
		programtest.Change(t, inRust, note, signatureInRust+"Title)", signatureInRust+"Lookup, failures: &mut Failures)")
		programtest.Change(t, inRust, note, "use crate::types::draft::Draft;\nuse crate::types::line::Line;\n",
			"use crate::types::choice::Choice;\nuse crate::types::draft::Draft;\nuse crate::types::failures::Failures;\nuse crate::types::line::Line;\nuse crate::types::lookup::Lookup;\n")
	})
}

type ended struct {
	stdout string
	stderr string
	code   int
}

func (p program) run(home string, environment []string, words ...string) ended {
	return p.runWith("", home, environment, words...)
}

func (p program) runWith(stdin, home string, environment []string, words ...string) ended {
	command := exec.Command(p.bin, words...)
	command.Stdin = strings.NewReader(stdin)
	command.Dir = home
	command.Env = append(environment, "HOME="+home)

	var stdout, stderr strings.Builder
	command.Stdout, command.Stderr = &stdout, &stderr

	_ = command.Run()

	return ended{strings.ReplaceAll(stdout.String(), home, "HOME"), strings.ReplaceAll(stderr.String(), home, "HOME"), command.ProcessState.ExitCode()}
}

func TestTheFlagForceReachesTheMethodThatListsItAndAnAnswerStandsBesideAFailure(t *testing.T) {
	t.Parallel()

	desks := desksWithForce(t)

	const (
		createdA = "create HOME/notes/a.txt\n  + written: " + fixedTime + "\n  + mood: calm\n  + importance: 1\n  + remind: 90000\n  + pin: hidden\n  + tags: \n  + "
		created  = "create the directory HOME/notes\n" + createdA + "\n"
		empty    = "desk: Nothing changed: the note \"a\" has no text in 100% of its lines\n"
		broken   = "desk: the note \"broken\" has no text in 100% of its lines\n"
		picked   = "desk: the tag is broken\nremove the tag\n"
		noText   = "desk: the note has no text\n"

		brokenForAnAgent = `noteIsEmpty: the note "broken" has no text in 100% of its lines`
	)

	withPin := []string{"DESK_PIN=" + secretPin, "DESK_CLOCK=clock_fixed", "DESK_FORCE=true"}

	t.Run("in a terminal", func(t *testing.T) {
		for _, p := range desks {
			home, other := t.TempDir(), t.TempDir()
			programtest.Write(t, home, "notes/b.txt", "one\nbroken\nthree\n")
			programtest.Write(t, home, "notes/c.txt", "one\n")

			for _, step := range []struct {
				home  string
				words string
				want  ended
			}{
				{home, "lines b", ended{"", broken, 1}},
				{home, "lines b --force", ended{"1: one\n3: three\n", "desk: a line of b is broken\n", 1}},
				{home, "lines c --force", ended{"1: one\n", "", 3}},
				{home, "--force lines b", ended{"", "desk: --force is a flag of the command lines, so put it after lines\n", 2}},
				{home, "--force preview a", ended{"", "desk: --force is a flag of the command preview, so put it after preview\n", 2}},
				{home, "pick one broken --force", ended{"[\n  {\n    \"line\": 1,\n    \"text\": \"one\"\n  }\n]\n", picked, 1}},
				{home, "pick broken --force", ended{"", picked, 1}},
				{home, "pick broken", ended{"{\n  \"line\": 1,\n  \"text\": \"broken\"\n}\n", "", 0}},
				{other, "preview a", ended{"", empty, 1}},
				{other, "write a", ended{"", empty, 1}},
				{other, "preview a --force", ended{created, noText, 1}},
				{other, "write a --force", ended{created + "Done\n", noText, 1}},
				{other, "write a --force", ended{"Nothing to do\n", noText, 1}},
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

	t.Run("a command that changes something reads a file", func(t *testing.T) { checkTheCommandThatReadsAFile(t, desks) })

	t.Run("for an agent", func(t *testing.T) {
		compareTheListOfTheTools(t, desks, []string{"lines", "preview", "preview-take", "show"}, []string{"open", "take", "write"})

		for _, p := range desks {
			home := t.TempDir()
			programtest.Write(t, home, "notes/b.txt", "one\nbroken\nthree\n")
			programtest.Write(t, home, "notes/c.txt", "one\n")
			session := p.connect(t, home, withPin...)

			for _, call := range []struct {
				tool    string
				input   map[string]any
				failure string
				answer  string
			}{
				{"lines", map[string]any{"title": "b"}, brokenForAnAgent, ""},
				{"lines", map[string]any{"title": "b", "force": false}, brokenForAnAgent, ""},
				{"lines", map[string]any{"title": "b", "force": true}, "a line of b is broken", `{"items":[{"line":1,"text":"one"},{"line":3,"text":"three"}]}`},
				{"lines", map[string]any{"title": "c", "force": true}, "", `{"items":[{"line":1,"text":"one"}]}`},
				{"lines", map[string]any{"title": "b", "force": "true"}, "reading the input of lines: the parameter force takes a value of the type boolean", ""},
				{"write", map[string]any{"title": "a"}, `noteIsEmpty: Nothing changed: the note "a" has no text in 100% of its lines`, ""},
				{"preview", map[string]any{"title": "a", "force": true}, "the note has no text\nThe command would make these changes:\n" + createdA, ""},
				{"write", map[string]any{"title": "a", "force": true}, "the note has no text\nThe command made these changes:\n" + createdA, ""},
				{"open", map[string]any{"title": "a", "force": true}, `reading the input of open: unknown parameter "force", the parameters are [title]`, ""},
			} {
				result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: call.tool, Arguments: call.input})
				if err != nil {
					t.Fatalf("%s: %s %v: %v", p.language, call.tool, call.input, err)
				}

				want := call.failure + call.answer
				if call.failure != "" && call.answer != "" {
					want = call.failure + "\nThe command gave this answer:\n" + call.answer
				}

				text := strings.ReplaceAll(result.Content[0].(*mcp.TextContent).Text, home, "HOME")
				if text != want || result.IsError != (call.failure != "") {
					t.Errorf("%s: %s %v answers %q\nwant %q", p.language, call.tool, call.input, text, want)
				}

				structured := ""

				if result.StructuredContent != nil {
					written, err := json.Marshal(result.StructuredContent)
					if err != nil {
						t.Fatal(err)
					}

					structured = string(written)
				}

				if structured != call.answer {
					t.Errorf("%s: %s %v holds the answer %s\nwant %s", p.language, call.tool, call.input, structured, call.answer)
				}
			}
		}
	})
}
