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

func TestCasesThatNothingWouldRunAreRefusedByName(t *testing.T) {
	const cases = "ping_answers:\n  run: [ping]\n  expect: { stdout: \"pong\\n\" }\n"

	for name, test := range map[string]struct{ file, before, after, want string }{
		"a cell without commands":   {"src/cli/forge-dev.yaml", "kind: cli", "kind: rest", "src/cli declares no commands, its forge-dev.yaml needs kind: cli and wiring.specPath"},
		"an example without a path": {"Cargo.toml", "cases/zz_generated_cases.rs", "other.rs", "add these lines to Cargo.toml:\n[[example]]\nname = \"cases\"\npath = \"cases/zz_generated_cases.rs\""},
		"cases in another file":     {"cases/cases.yaml", "ping_answers", "other_case", "wiring.specPath names another file than cases/cases.yaml, and the coverage linter reads only this file"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()

			for path, content := range map[string]string{
				"src/cli/forge-dev.yaml": "name: pinger\nkind: cli\nwiring: { specPath: ./cli.yaml }\n",
				"src/cli/cli.yaml":       "commands:\n  ping: { description: Print one word }\n",
				"cases/cases.yaml":       cases,
				"Cargo.toml":             "[[example]]\nname = \"cases\"\npath = \"cases/zz_generated_cases.rs\"\n",
			} {
				if path == test.file {
					content = strings.Replace(content, test.before, test.after, 1)
				}

				file := filepath.Join(root, path)
				if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
					t.Fatalf("creating the directory of %s: %v", path, err)
				}

				if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
					t.Fatalf("writing %s: %v", path, err)
				}
			}

			_, err := vectorsrust.GenerateCases([]byte(cases), vectorsrust.CasesOptions{SrcDir: filepath.Join(root, "cases")})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}
