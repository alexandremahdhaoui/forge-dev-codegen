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

package hexrust_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	commandspec "github.com/alexandremahdhaoui/forge-dev-codegen/internal/commands"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/forgelint"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const onlyAServer = "testdata/server"

func TestALanguageServerNeedsNoCommandOfItsOwn(t *testing.T) {
	t.Parallel()

	root := copyOf(t, onlyAServer)
	programtest.Build(t, root)

	if out, err := cargo(t, root, "clippy", "--all-targets", "--", "-D", "warnings"); err != nil {
		t.Fatalf("cargo clippy: %v\n%s", err, out)
	}

	programtest.CheckLayers(t, root)

	tool, declared, err := commandspec.ReadCell(root, "src/driver/cli")
	if err != nil || !declared || len(tool.Tool.Commands) != 2 || tool.Path != "src/driver/cli/forge-dev.yaml" {
		t.Fatalf("the cell declares commands: %t, %+v, %v", declared, tool.Tool.Commands, err)
	}

	if program := "forge_program_system_forge"; !tool.IsPlace(program) || tool.IsDirectory(program) || tool.IsPlace("forge_program") {
		t.Fatalf("a case cannot hold the program %s in place of the real one", program)
	} else if !slices.ContainsFunc(tool.Keys, func(key configgen.Key) bool { return key.Name == program }) {
		t.Fatalf("an expected text cannot name the program %s, the names are %+v", program, tool.Keys)
	}

	findings, err := forgelint.CheckCases(root)
	if err != nil || len(findings) != 1 || !strings.Contains(findings[0].Message, "lintOnSave") {
		t.Fatalf("the missing cases of the server are %+v, %v", findings, err)
	}

	for rule, left := range map[string]int{"unknown-key": 0, "lint-failed": 1} {
		programtest.Write(t, root, "e2e/cases.yaml", "a:\n  files:\n    forge_program_system_forge: a\n    homeDir/forge.yaml: a\n  run:\n    - lsp\n  editor:\n    - open: homeDir/forge.yaml\n      findings: []\n    - save: true\n      findings:\n        - '1:1-2 "+rule+": a'\n")

		if findings, err := forgelint.CheckCases(root); err != nil || len(findings) != left {
			t.Fatalf("a finding with the rule %s leaves the gaps %+v, %v", rule, findings, err)
		}
	}

	project := t.TempDir()
	programtest.Write(t, project, "forge.yaml", "name: a\n")
	programtest.Write(t, project, "helper", "#!/bin/sh\nread -r _\necho '{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"protocolVersion\":\"2025-06-18\",\"capabilities\":{},\"serverInfo\":{\"name\":\"helper\",\"version\":\"1\"}}}'\n"+
		"read -r _\nread -r _\necho '{\"jsonrpc\":\"2.0\",\"id\":2,\"result\":{\"structuredContent\":{\"findings\":[{\"path\":\"'\"$(dirname \"$0\")\"'/forge.yaml\",\"line\":1,\"column\":7,\"endColumn\":8,\"rule\":\"a\",\"message\":\"the name is short\"}]}}}'\n")

	if err := os.Chmod(filepath.Join(project, "helper"), 0o755); err != nil {
		t.Fatal(err)
	}

	out, err := cargo(t, root, "run", "--quiet", "--", "lint", "--forge-program-system-forge="+filepath.Join(project, "helper"), project)
	if err == nil || !strings.Contains(out, "forge.yaml:1:7: the name is short\n") {
		t.Fatalf("lint gives %v\n%s", err, out)
	}

	if out, err := cargo(t, root, "run", "--quiet", "--", "--help"); err != nil || !strings.Contains(out, "\n  lint ") || !strings.Contains(out, "\n  lsp ") {
		t.Fatalf("the help is wrong: %v\n%s", err, out)
	}
}

func TestAProgramWithoutAnyCommandIsRefused(t *testing.T) {
	root := copyOf(t, onlyAServer)
	change(t, root, "forge-dev.yaml", "    - driver/lsp\n", "")
	programtest.Write(t, root, "src/driver/cli/zz_generated_cell.yaml", cellWithoutCommands(t, root))

	const want = "no driver calls Forge.lint, remove the method from controllers.yaml or call it in a driver"
	if _, err := programtest.GenerateRoot(t, root); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got  %v\nwant %s", err, want)
	}
}

func TestAFileForCommandsThatGivesNoCommandIsRefused(t *testing.T) {
	const (
		file   = "src/driver/cli/cli.yaml"
		unused = "cli.yaml stands in the cell and gives no command, name the file in wiring.specPath and declare a command in it, or delete the file"
	)

	refuse := func(name string, err error, want string) {
		if err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%s: got  %v\nwant %s", name, err, want)
		}
	}

	root := copyOf(t, onlyAServer)
	programtest.Write(t, root, file, "commands: {}\n")

	_, err := programtest.GenerateCell(t, root, "driver/cli")
	refuse("the generator for a file without wiring", err, unused)

	_, _, err = commandspec.ReadCell(root, "src/driver/cli")
	refuse("the lint for a file without wiring", err, unused)

	programtest.Write(t, root, file, "")
	programtest.Write(t, root, "src/driver/cli/forge-dev.yaml", programtest.Read(t, root, "src/driver/cli/forge-dev.yaml")+"wiring:\n  specPath: cli.yaml\n")

	_, err = programtest.GenerateCell(t, root, "driver/cli")
	refuse("the generator for an empty file", err, unused)

	_, _, err = commandspec.ReadCell(root, "src/driver/cli")
	refuse("the lint for an empty file", err, file+" is empty, declare a command in the file, or delete the file and the key wiring")
}

func cellWithoutCommands(t *testing.T, root string) string {
	t.Helper()

	files, err := programtest.GenerateCell(t, root, "driver/cli")
	if err != nil {
		t.Fatal(err)
	}

	return files["src/driver/cli/zz_generated_cell.yaml"]
}
