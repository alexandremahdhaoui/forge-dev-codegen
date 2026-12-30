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
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
)

const (
	bookMethod  = "      book:\n        input: Booking\n        answer: Stay\n"
	bookCommand = "    calls: FrontDesk.book\n    print: \"{guestId} stays in {room}\"\n"
	findCommand = `  find:
    description: Print the stay of Ada
    calls: FrontDesk.find
    print: "{guestId} stays in {room}"
    mcp:
      enabled: false
      readOnly: true
`
	findStay = `package frontdeskcontroller

import (
	"context"

	"example.org/stores/internal/types/storestypes"
)

func (c *controller) Find(ctx context.Context, ports ReadOnlyPorts) (storestypes.Stay, error) {
	if _, err := ports.StaySubscribe.Subscribe(ctx, "101"); err != nil {
		return storestypes.Stay{}, err
	}

	stay, err := ports.StayStore.Get(ctx, "ada-101")
	if err != nil || stay == nil {
		return storestypes.Stay{}, err
	}

	return *stay, nil
}
`
)

func refusedByTheCompiler(t *testing.T, root, want string) {
	t.Helper()

	command := exec.Command("go", "build", "./...")
	command.Dir, command.Env = root, append(os.Environ(), "GOWORK=off")

	if out, err := command.CombinedOutput(); err == nil || !strings.Contains(string(out), want) {
		t.Errorf("the compiler gives %v and does not print %q\n%s", err, want, out)
	}
}

func TestAMethodOfACommandWithReadOnlyGetsPortsThatOnlyRead(t *testing.T) {
	t.Parallel()

	root := copyOfTheStores(t)
	goprogramtest.Change(t, root, "controllers.yaml", bookMethod, bookMethod+"      find:\n        answer: Stay\n")
	goprogramtest.Change(t, root, "internal/driver/clidriver/cli.yaml", bookCommand, bookCommand+findCommand)

	file := "internal/controller/frontdeskcontroller/find.go"
	goprogramtest.Write(t, root, file, findStay)
	goprogramtest.Build(t, root)

	bin, home := filepath.Join(t.TempDir(), "stores"), t.TempDir()
	goprogramtest.Go(t, root, "build", "-o", bin, "./cmd/stores")

	for _, words := range [][]string{{"book", "ada", "Ada", "101", "ada-101"}, {"find"}} {
		if stdout, stderr, code := play(t, bin, home, "", append(words, "--hotel-storage-sqlite-path="+home+"/hotel.db")...); code != 0 || stdout != "ada stays in 101\n" {
			t.Errorf("%v gives %d\n%s%s", words, code, stdout, stderr)
		}
	}

	for call, want := range map[string]string{
		`ports.StayStore.Put(ctx, storestypes.Stay{})`:                "ports.StayStore.Put undefined",
		`ports.StayStore.Delete(ctx, "ada-101")`:                      "ports.StayStore.Delete undefined",
		`ports.StaySubscribe.Publish(ctx, "101", storestypes.Stay{})`: "ports.StaySubscribe.Publish undefined",
	} {
		goprogramtest.Write(t, root, file, strings.Replace(findStay, "\tstay, err :=", "\t_ = "+call+"\n\n\tstay, err :=", 1))
		refusedByTheCompiler(t, root, want)
	}
}

func TestAMethodThatOnlyReadsReadsADirectoryAndCannotOpenAnEditorOrFetchABranch(t *testing.T) {
	t.Parallel()

	const (
		commands    = "internal/driver/clidriver/cli.yaml"
		note        = "internal/controller/notecontroller/note.go"
		readingFile = "ports.Reads.ReadFileInNoteDir(ctx, runtypes.ReadFile{Path: fileOf(title)})\n\tif err != nil {\n\t\treturn nil, fmt.Errorf(\"reading the note: %w\", err)\n\t}\n"
		firstOfAll  = "firstOf(ports.Reads.ReadFilesInNoteDir(ctx, runtypes.ReadFiles{Path: \"all\"}))\n\tif err != nil {\n\t\treturn nil, fmt.Errorf(\"reading the notes: %w\", err)\n\t}\n"
		firstOf     = "\nfunc firstOf(files []runtypes.NamedFile, err error) (*runtypes.FileContent, error) {\n\tif len(files) == 0 {\n\t\treturn nil, err\n\t}\n\n\treturn &runtypes.FileContent{Mode: files[0].Mode, Content: files[0].Content}, err\n}\n"
		moreKinds   = "      - kind: readFiles\n        spec:\n          directory: noteDir\n" +
			"      - kind: editFile\n        spec:\n          directory: noteDir\n          program: editorProgram\n" +
			"      - kind: gitFetch\n        spec:\n          directory: noteDir\n          program: editorProgram\n" +
			"      - kind: gitPush\n        spec:\n          directory: noteDir\n          program: editorProgram\n"
	)

	root := goprogramtest.Copy(t, desk)
	goprogramtest.Change(t, root, "controllers.yaml", "      - kind: writeFile\n", moreKinds+"      - kind: writeFile\n")
	goprogramtest.Write(t, root, commands, strings.ReplaceAll(goprogramtest.Read(t, root, commands), "enabled: true", "enabled: false"))
	goprogramtest.Change(t, root, note, readingFile, firstOfAll)
	goprogramtest.Write(t, root, note, goprogramtest.Read(t, root, note)+firstOf)
	goprogramtest.Build(t, root)

	bin, home := filepath.Join(t.TempDir(), "desk"), t.TempDir()
	goprogramtest.Go(t, root, "build", "-o", bin, "./cmd/desk")
	goprogramtest.Write(t, home, "notes/all/deep/a.txt", "hello\n")

	if stdout, stderr, _ := play(t, bin, home, "", "lines", "a"); stdout != "1: hello\n" {
		t.Errorf("a command that reads the directory prints\n%s%s", stdout, stderr)
	}

	written := goprogramtest.Read(t, root, note)

	for _, function := range []string{"EditFileInNoteDir", "GitFetchInNoteDir"} {
		goprogramtest.Write(t, root, note, strings.Replace(written, "ReadFilesInNoteDir", function, 1))
		refusedByTheCompiler(t, root, "ports.Reads."+function+" undefined")
	}

	goprogramtest.Write(t, root, note, written)
	goprogramtest.Change(t, root, note, "return desktypes.NewNoteIsEmpty(input.Title)", "_ = ports.Reads.EditFileInNoteDir\n\t\t_ = ports.Reads.GitFetchInNoteDir\n\n\t\treturn desktypes.NewNoteIsEmpty(input.Title)")
	goprogramtest.Go(t, root, "build", "./...")
}

func TestAMethodThatOnlyReadsCallsNoHandwrittenFunction(t *testing.T) {
	t.Parallel()

	root := goprogramtest.Copy(t, vault)
	goprogramtest.Change(t, root, "internal/driver/clidriver/cli.yaml", "with {number}\"\n    mcp:\n      enabled: true\n      readOnly: false", "with {number}\"\n    mcp:\n      enabled: true\n      readOnly: true")
	goprogramtest.Change(t, root, "internal/controller/vaultcontroller/vault.go", "Find(ctx context.Context, ports Ports,", "Find(ctx context.Context, ports ReadOnlyPorts,")
	goprogramtest.Build(t, root)

	refusedByTheCompiler(t, root, "ports.Safe undefined")
}
