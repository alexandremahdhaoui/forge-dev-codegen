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

package vectorsrust_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorsrust"
)

func TestTheCommittedCasesOfTheDemoToolAreTheGeneratedOnes(t *testing.T) {
	source := filepath.Join(repository, "demo", "memo", "cases")

	doc, err := os.ReadFile(filepath.Join(source, "cases.yaml"))
	if err != nil {
		t.Fatalf("reading the cases: %v", err)
	}

	file, err := vectorsrust.GenerateCases(doc, vectorsrust.CasesOptions{SrcDir: source})
	if err != nil {
		t.Fatalf("generating the cases: %v", err)
	}

	committed, err := os.ReadFile(filepath.Join(source, file.Path))
	if err != nil {
		t.Fatalf("reading the generated cases: %v", err)
	}

	if string(committed) != file.Content {
		t.Fatalf("%s is stale, run forge build gen-demo-memo-cases", file.Path)
	}
}

const pingCases = "ping_answers:\n  run: [ping]\n  expect: { stdout: \"pong\\n\" }\n"

func TestCasesThatNothingWouldRunAreRefusedByName(t *testing.T) {
	for name, test := range map[string]struct{ file, before, after, want string }{
		"a cell without commands":   {"src/cli/forge-dev.yaml", "kind: cli", "kind: rest", "src/cli declares no commands, its forge-dev.yaml needs kind: cli and wiring.specPath"},
		"an example without a path": {"Cargo.toml", "cases/zz_generated_cases.rs", "other.rs", "add these lines to Cargo.toml:\n[[example]]\nname = \"cases\"\npath = \"cases/zz_generated_cases.rs\""},
		"cases in another file":     {"cases/cases.yaml", "ping_answers", "other_case", "wiring.specPath names another file than cases/cases.yaml, and the coverage linter reads only this file"},
	} {
		t.Run(name, func(t *testing.T) {
			source := pingerWith(t, test.file, test.before, test.after)

			_, err := vectorsrust.GenerateCases([]byte(pingCases), vectorsrust.CasesOptions{SrcDir: source})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}

func pingerWith(t *testing.T, edited, before, after string) string {
	t.Helper()

	root := t.TempDir()

	for path, content := range map[string]string{
		"src/cli/forge-dev.yaml": "name: pinger\nkind: cli\nwiring: { specPath: ./cli.yaml }\n",
		"src/cli/cli.yaml":       "commands:\n  ping: { description: Print one word }\n",
		"cases/cases.yaml":       pingCases,
		"Cargo.toml":             "[[example]]\nname = \"cases\"\npath = \"cases/zz_generated_cases.rs\"\n",
	} {
		if path == edited {
			content = strings.Replace(content, before, after, 1)
		}

		file := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatalf("creating the directory of %s: %v", path, err)
		}

		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatalf("writing %s: %v", path, err)
		}
	}

	return filepath.Join(root, "cases")
}

func TestTheCasesOfAToolWithoutARecordCompileWithoutTheAdapterOfARun(t *testing.T) {
	rustc, err := exec.LookPath("rustc")
	if err != nil {
		t.Skip("rustc is not on PATH")
	}

	const pushes = `parameters:
  gitPath: { type: string, format: program, default: git, description: Path of git }
  homeDir: { type: string, format: directory, x-env: HOME, description: Home directory of the user }
commands:
  ping:
    description: Print one word
    ports:
      - { kind: gitPush, spec: { program: gitPath, repository: homeDir } }
`

	for name, commands := range map[string]string{
		"a tool that changes nothing": "",
		"a tool that only pushes":     pushes,
	} {
		t.Run(name, func(t *testing.T) {
			source := pingerWith(t, "", "", "")
			if commands != "" {
				source = pingerWith(t, "src/cli/cli.yaml", "commands:\n  ping: { description: Print one word }\n", commands)
			}

			file, err := vectorsrust.GenerateCases([]byte(pingCases), vectorsrust.CasesOptions{SrcDir: source})
			if err != nil {
				t.Fatalf("generating the cases: %v", err)
			}

			path := filepath.Join(source, file.Path)
			if err := os.WriteFile(path, []byte(file.Content), 0o644); err != nil {
				t.Fatalf("writing %s: %v", path, err)
			}

			cmd := exec.Command(rustc, "--edition=2021", "--emit=metadata", "-Dwarnings", "--out-dir", source, path)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("compiling the cases: %v\n%s", err, out)
			}
		})
	}
}
