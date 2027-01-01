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
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	sourceParameter = `  source:
    type: string
    format: file
    shortFlag: f
    description: File with the note
`
	takeCommands = `  preview-take:
    description: Print the changes of take and change nothing
    preview: take
    mcp:
      enabled: true
      readOnly: true
  take:
    description: Write a note with the content of a file
    parameters:
      - source
    calls: Note.take
    mcp:
      enabled: true
      readOnly: false
`
	typesOfASource = `  Source:
    content: bytes
    path: string
  Taken:
    source: Source
`
	takeMethod = `      take:
        input: Taken
        changes: true
`
	takeInGo = `
func (c *controller) Take(ctx context.Context, ports Ports, input desktypes.Taken, changes *runtypes.NoteChanges) error {
	known, err := ports.Reads.ReadFileInNoteDir(ctx, runtypes.ReadFile{Path: "taken.txt"})
	if err != nil {
		return fmt.Errorf("reading the old note: %w", err)
	}

	changes.WriteFileInNoteDir(runtypes.WriteFile{
		Path: "taken.txt", Mode: mode, Content: append([]byte("from "+input.Source.Path+"\n"), input.Source.Content...), Known: known,
	})

	return nil
}
`
	takeInRust = `    fn take(&self, ports: &NotePorts, input: Taken, changes: &mut NoteChanges) -> Result<(), ControllerError> {
        let path = "taken.txt".to_string();
        let known = ports.reads.read_file_in_note_dir(ReadFile { path: path.clone() })?;

        changes.write_file_in_note_dir(WriteFile {
            path,
            mode: MODE,
            content: [format!("from {}\n", input.source.path).into_bytes(), input.source.content].concat(),
            known,
        });

        Ok(())
    }

`
)

func stopAfterTheFirstNote(t *testing.T, home, language string) {
	t.Helper()

	log := `{"version":1,"run":"desk-1","directories":[],"files":[{"place":{"root":%q,"name":"first.txt"},"old":"","new":"0600 %x"}]}`
	if language == "Rust" {
		log = `{"version":1,"run":"desk-1","directories":[],"keeps":[],"files":[{"place":{"root":%q,"name":"first.txt"},"old":null,"new":"0600 %x"}],"states":[]}`
	}

	programtest.Write(t, home, "notes/first.txt", "first")
	programtest.Write(t, home, ".local/state/desk/run.swap", fmt.Sprintf(log, filepath.Join(home, "notes"), sha256.Sum256([]byte("first"))))

	if err := os.Chmod(filepath.Join(home, "notes", "first.txt"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func checkTheCommandThatReadsAFile(t *testing.T, desks []program) {
	t.Helper()

	const (
		theDirectory = "create the directory HOME/notes\n"
		ofTheFile    = theDirectory + "create HOME/notes/taken.txt\n  + from a.yaml\n  + a: 1\n"
		ofTheTyped   = theDirectory + "create HOME/notes/taken.txt\n  + from standard input\n  + b: 2\n"
		question     = "Perform these changes? [y/N] "

		createdNote = "create HOME/notes/taken.txt\n"
		repaired    = "The last command stopped before its end. Undone changes: 1. Completed changes: 0.\n"

		needsForce    = "desk: cannot read standard input: the question of this command needs the standard input too, start the command with --force\n"
		typed         = "b: 2\n"
		refusesAgents = "cannot read standard input: the agent uses the standard input, give the path of a file"
	)

	home := func(t *testing.T) string {
		t.Helper()

		created := t.TempDir()
		programtest.Write(t, created, "a.yaml", "a: 1\n")
		programtest.Write(t, created, "locked.yaml", "a: 1\n")

		if err := os.Chmod(filepath.Join(created, "locked.yaml"), 0); err != nil {
			t.Fatal(err)
		}

		return created
	}

	for _, p := range desks {
		for _, step := range []struct {
			words, stdin string
			want         ended
			isWritten    bool
		}{
			{"take -f a.yaml", "y\n", ended{ofTheFile + question + "Done\n", "", 0}, true},
			{"take -f a.yaml --force", "", ended{ofTheFile + "Done\n", "", 0}, true},
			{"take -f - --force", typed, ended{ofTheTyped + "Done\n", "", 0}, true},
			{"take --force --source=-", typed, ended{ofTheTyped + "Done\n", "", 0}, true},
			{"preview-take -f -", typed, ended{ofTheTyped, "", 0}, false},
			{"take -f -", typed, ended{"", needsForce, 1}, false},
			{"take -f -", "y\n", ended{"", needsForce, 1}, false},
			{"take -f b.yaml --force", "", ended{"", "desk: cannot read b.yaml: No such file or directory\n", 1}, false},
			{"take -f . --force", "", ended{"", "desk: cannot read .: Is a directory\n", 1}, false},
			{"take -f locked.yaml", "y\n", ended{"", "desk: cannot read locked.yaml: Permission denied\n", 1}, false},
		} {
			at := home(t)
			if got := p.runWith(step.stdin, at, nil, strings.Fields(step.words)...); got != step.want {
				t.Errorf("%s: desk %s gives %+v\nwant %+v", p.language, step.words, got, step.want)
			}

			if _, missing := os.Stat(filepath.Join(at, "notes", "taken.txt")); (missing == nil) != step.isWritten {
				t.Errorf("%s: after desk %s the note has the state %v", p.language, step.words, missing)
			}
		}

		for _, step := range []struct{ words, stdin, stdout string }{
			{"take -f - --force", typed, createdNote + "  + from standard input\n  + b: 2\nDone\n"},
			{"take -f /dev/stdin --force", typed, createdNote + "  + from /dev/stdin\n  + b: 2\nDone\n"},
			{"take -f a.yaml", "y\n", createdNote + "  + from a.yaml\n  + a: 1\nPerform this change? [y/N] Done\n"},
			{"take -f a.yaml", "n\n", createdNote + "  + from a.yaml\n  + a: 1\nPerform this change? [y/N] "},
		} {
			stopped := home(t)
			stopAfterTheFirstNote(t, stopped, p.language)

			want := ended{step.stdout, repaired, 0}
			if step.stdin == "n\n" {
				want = ended{step.stdout, repaired + "desk: Canceled, this change was not made\n", 1}
			}

			if got := p.runWith(step.stdin, stopped, nil, strings.Fields(step.words)...); got != want {
				t.Errorf("%s: after a stopped command, desk %s with the input %q gives %+v\nwant %+v", p.language, step.words, step.stdin, got, want)
			}
		}

		at := home(t)
		session := p.connect(t, at)

		for _, call := range []struct{ tool, source, want string }{
			{"preview-take", "-", refusesAgents},
			{"take", "-", refusesAgents},
			{"take", "b.yaml", "cannot read b.yaml: No such file or directory"},
			{"take", "a.yaml", ""},
		} {
			result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: call.tool, Arguments: map[string]any{"source": call.source}})
			if err != nil {
				t.Fatalf("%s: %s %s: %v", p.language, call.tool, call.source, err)
			}

			text := result.Content[0].(*mcp.TextContent).Text
			if result.IsError != (call.want != "") || !strings.Contains(text, call.want) {
				t.Errorf("%s: %s %s answers %s\nwant %s", p.language, call.tool, call.source, text, call.want)
			}
		}

		if content := programtest.Read(t, at, "notes/taken.txt"); content != "from a.yaml\na: 1\n" {
			t.Errorf("%s: the agent wrote %q", p.language, content)
		}

		programtest.Write(t, at, "a.yaml", "a: 2\n")

		if _, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "take", Arguments: map[string]any{"source": "a.yaml"}}); err != nil {
			t.Fatal(err)
		}

		if content := programtest.Read(t, at, "notes/taken.txt"); content != "from a.yaml\na: 2\n" {
			t.Errorf("%s: the second call of the agent reads the old file and writes %q", p.language, content)
		}
	}
}
