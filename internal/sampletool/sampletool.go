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

package sampletool

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargotest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

func Cell() portkinds.CommandCell {
	home := map[string]string{"directory": "homeDir"}
	crontab := map[string]string{"program": "crontabProgram"}
	repositories := map[string]string{"directory": "dataDir", "program": "gitProgram"}
	checked := map[string]string{"directory": "dataDir", "program": "gitProgram", "signersDirectory": "homeDir"}

	return portkinds.CommandCell{
		Tool: "sample-tool",
		Parameters: []portkinds.Parameter{
			{Name: "dataDir", Format: cellmanifest.FormatDirectory},
			{Name: "homeDir", Format: cellmanifest.FormatDirectory},
			{Name: "crontabProgram", Format: cellmanifest.FormatProgram},
			{Name: "gitProgram", Format: cellmanifest.FormatProgram},
			{Name: "shellProgram", Format: cellmanifest.FormatProgram},
		},
		Commands: []portkinds.Command{{Name: "sample", Ports: []portkinds.CommandPort{
			{Kind: "editFile", Settings: map[string]string{"directory": "homeDir", "program": "shellProgram"}},
			{Kind: "readDirectoryNames", Settings: home},
			{Kind: "readFile", Settings: home},
			{Kind: "readFiles", Settings: home},
			{Kind: "readReadableFiles", Settings: home},
			{Kind: "readTypedDocuments", Settings: map[string]string{"directory": "homeDir", "schema": Schema}},
			{Kind: "readCronTable", Settings: crontab},
			{Kind: "readProgramOutput", Settings: map[string]string{"program": "shellProgram"}},
			{Kind: "writeFile", Settings: home},
			{Kind: "writeManagedFile", Settings: home},
			{Kind: "removeFile", Settings: home},
			{Kind: "removeManagedFile", Settings: home},
			{Kind: "removeOtherManagedFiles", Settings: home},
			{Kind: "gitClone", Settings: map[string]string{"directory": "homeDir", "program": "gitProgram"}},
			{Kind: "writeCronTable", Settings: crontab},
			{Kind: "gitReadBranch", Settings: repositories},
			{Kind: "gitReadSkippedFiles", Settings: repositories},
			{Kind: "gitFetch", Settings: checked},
			{Kind: "gitVerifyCommit", Settings: checked},
			{Kind: "gitBuildCommit", Settings: repositories},
			{Kind: "gitBuildMerge", Settings: repositories},
			{Kind: "gitMoveBranch", Settings: repositories},
			{Kind: "gitPush", Settings: repositories},
			{Kind: "runProgram", Settings: map[string]string{"program": "shellProgram"}},
		}}},
	}
}

func Ports(t testing.TB) portkinds.CommandPorts {
	t.Helper()

	table, err := portkinds.Embedded()
	if err != nil {
		t.Fatalf("reading the embedded table: %v", err)
	}

	ports, err := table.ResolveCommands(portkinds.Rust, Cell())
	if err != nil {
		t.Fatalf("resolving the ports: %v", err)
	}

	ports, err = ports.Described([]byte(Documents))
	if err != nil {
		t.Fatalf("reading the schemas of the ports: %v", err)
	}

	return ports
}

func WriteFile(t testing.TB, file, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatalf("making the directory of %s: %v", file, err)
	}

	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", file, err)
	}
}

func RunCargo(t testing.TB, root string, args ...string) string {
	t.Helper()

	cargotest.ShareLibraries(t, root, args[0])

	return Run(t, root, append([]string{"cargo"}, args...)...)
}

func Run(t testing.TB, root string, words ...string) string {
	t.Helper()

	cmd := exec.Command(words[0], words[1:]...)
	cmd.Dir = root

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", strings.Join(words, " "), err, out)
	}

	return string(out)
}
