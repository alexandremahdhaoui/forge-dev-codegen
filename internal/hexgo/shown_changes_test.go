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
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/changecases"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
)

func TestADriverReportsTheSameTextsInGoAsInRust(t *testing.T) {
	t.Parallel()

	root := goprogramtest.Copy(t, desk)
	goprogramtest.Build(t, root)
	goprogramtest.Write(t, root, "cmd/changes/main.go", goprogramtest.Read(t, "testdata/changes", "main.go"))

	program := filepath.Join(t.TempDir(), "changes")
	goprogramtest.Go(t, root, "build", "-o", program, "./cmd/changes")

	changecases.Check(t, program, slices.DeleteFunc(changecases.Cases(), changecases.Case.IsFromHistory))
}

const (
	writeWithoutAWarning = "	changes.WriteFileInNoteDir("
	writeWithAWarning    = "	changes.Announce(\"the pin \" + input.Pin + \"\\nis \\x1b[31mshort\")\n" + writeWithoutAWarning
)

func TestAnAgentReadsAnAnnouncementAsAWarningAndNotAsAChange(t *testing.T) {
	t.Parallel()

	root := goprogramtest.Copy(t, desk)
	goprogramtest.Change(t, root, "internal/controller/notecontroller/note.go", writeWithoutAWarning, writeWithAWarning)
	goprogramtest.Build(t, root)

	program := filepath.Join(t.TempDir(), "desk")
	goprogramtest.Go(t, root, "build", "-o", program, "./cmd/desk")

	const announced = `the pin hidden\nis \u{1b}[31mshort` + "\ncreate the directory "

	stdout, stderr, code := play(t, program, t.TempDir(), "", "preview", "a", "--text=hello", "--pin="+secretPin)
	if code != 0 || stderr != "" || !strings.HasPrefix(stdout, announced) {
		t.Errorf("the preview ends with %d and prints\n%s\n%s", code, stdout, stderr)
	}

	session := connect(t, program, t.TempDir(), []string{"DESK_PIN=" + secretPin, "DESK_CLOCK=clock_fixed"})

	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "preview", Arguments: map[string]any{"title": "a", "text": "hello"}})
	if err != nil {
		t.Fatal(err)
	}

	text := textOf(result)
	if result.IsError || !strings.HasPrefix(text, `{"changes":["create the directory `) || !strings.HasSuffix(text, `"],"warnings":["the pin hidden\\nis \\u{1b}[31mshort"]}`) {
		t.Errorf("the preview answers %s", text)
	}
}

func TestAProgramRemovesOnlyItsOwnFilesAndPrintsTheirNumber(t *testing.T) {
	t.Parallel()

	const controller = "internal/controller/notecontroller/note.go"

	root := goprogramtest.Copy(t, desk)
	goprogramtest.Change(t, root, "controllers.yaml", "      - kind: writeFile\n", "      - kind: removeOtherManagedFiles\n        spec:\n          directory: noteDir\n      - kind: writeManagedFile\n")
	goprogramtest.Change(t, root, controller, "known, err := ports.Reads.", "_, err = ports.Reads.")
	goprogramtest.Change(t, root, controller, ", Known: known,", ", Owner: \"desk\",")
	goprogramtest.Change(t, root, controller, "changes.WriteFileInNoteDir(runtypes.WriteFile{",
		"changes.RemoveOtherManagedFilesInNoteDir(runtypes.RemoveOtherManagedFiles{Keep: []string{fileOf(input.Title)}, Owners: []string{\"desk\"}})\n"+
			"\tchanges.WriteManagedFileInNoteDir(runtypes.WriteManagedFile{")
	goprogramtest.Build(t, root)

	program, home := filepath.Join(t.TempDir(), "desk"), t.TempDir()
	goprogramtest.Go(t, root, "build", "-o", program, "./cmd/desk")

	notes := filepath.Join(home, "notes")
	goprogramtest.Write(t, notes, "mine.txt", "a note of a person")

	expect := func(title, stdout, stderr string, files ...string) {
		t.Helper()

		out, errs, _ := play(t, program, home, "", "write", title, "--force", "--text=hello", "--clock=clock_fixed", "--pin="+secretPin)
		if !strings.HasSuffix(out, stdout) || !strings.Contains(errs, stderr) || (stderr == "" && errs != "") {
			t.Errorf("write %s prints\n%s\n%s", title, out, errs)
		}

		found := []string{}

		entries, err := os.ReadDir(notes)
		if err != nil {
			t.Fatal(err)
		}

		for _, entry := range entries {
			found = append(found, entry.Name())
		}

		if !slices.Equal(found, files) {
			t.Errorf("after write %s the directory contains %q, want %q", title, found, files)
		}
	}

	expect("a", "+ hello\nDone\n", "", "a.txt", "mine.txt")
	expect("a", "Nothing to do\n", "", "a.txt", "mine.txt")
	expect("b", "1 file will be removed\nDone\n", "", "b.txt", "mine.txt")
	expect("mine", "", "desk did not write "+notes+"/mine.txt", "b.txt", "mine.txt")
	goprogramtest.Write(t, notes, "b.txt", "an edit of a person")
	expect("c", "", notes+"/b.txt was edited after desk wrote it", "b.txt", "mine.txt")
}
