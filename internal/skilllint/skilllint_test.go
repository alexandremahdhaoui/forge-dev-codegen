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

package skilllint_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/skilllint"
)

const theSkill = "skills/code/SKILL.md"

func tree() string {
	lines := []string{"```"}

	for _, file := range goldenpath.SpecFiles {
		lines = append(lines, file+"   a declaration")
	}

	for _, directory := range goldenpath.Directories {
		lines = append(lines, directory.Path+"   "+directory.Holds)
	}

	return strings.Join(append(lines, "```"), "\n") + "\n"
}

func check(t *testing.T, text string, others ...string) []skilllint.Finding {
	t.Helper()

	root := t.TempDir()
	path := filepath.Join(root, theSkill)

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}

	findings, err := skilllint.Check(skilllint.Options{RootDir: root, NamesOfOtherRepositories: others})
	if err != nil {
		t.Fatal(err)
	}

	return findings
}

func TestASkillThatNamesOnlyThingsThatExistPasses(t *testing.T) {
	text := tree() + "The factory writes `go.work`, `go.mod` and `Cargo.toml`. Run `goldenpath-lint` and `forge test-all`. The kind `readFile` needs `controllers.yaml`.\n" +
		"The key `layout.cells` lists `driver/rest`. A person writes `src/controller/friend_controller.rs` and `src/adapter/<name>/read.rs`.\n" +
		"The feature `layer-types` stands before `is_blocked`, `mockall::automock` and `Arc<dyn Port + Send + Sync>`.\n" +
		"The finding `rust-driver-uses-driver` names a driver. See `forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/rest-rust`.\n" +
		"```yaml\n# controllers.yaml\ntypes:\n  Name:\n    text: string\ncontrollers:\n  Greeting:\n    methods:\n      greet:\n        input: Name\n        answer: Name\n```\n" +
		"```rust\nlet unknownName = 1;\n```\n"

	if findings := check(t, text, "test-all"); len(findings) != 0 {
		t.Fatalf("a right skill was refused: %+v", findings)
	}
}

func TestANameThatDoesNotExistIsRefusedWithItsLine(t *testing.T) {
	lines := strings.Count(tree(), "\n")

	for name, test := range map[string]struct {
		text string
		want string
	}{
		"a generator": {
			text: "The generator `rest-rusty` writes the driver.",
			want: "rest-rusty is no engine, no feature and no finding of forge-dev-codegen, correct the name or list it under namesOfOtherRepositories",
		},
		"a generator in an address": {
			text: "Write forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/hexagonal-ruby in the file.",
			want: "forge-dev-codegen has no engine hexagonal-ruby",
		},
		"a port kind": {
			text: "The kind `readFiles` reads a file.",
			want: "readFiles is no port kind and no key of a generator, correct the name or list it under namesOfOtherRepositories",
		},
		"a key": {
			text: "The key `layout.cellz` lists the cells.",
			want: "cellz is no port kind and no key of a generator, correct the name or list it under namesOfOtherRepositories",
		},
		"an old directory": {
			text: "Write `src/cli/controller/greet_controller.rs`.",
			want: "src/cli/controller is not a directory of the layout, move its files to src/controller",
		},
		"an old directory in a list of files": {
			text: "```\nsrc/core/greeting.rs\n```",
			want: "src/core is not a directory of the layout, move each file to its layer, src holds only adapter, bin, config, controller, driver, port, types and util",
		},
		"a spec file in an old place": {
			text: "The commands stand in `src/driver/lsp/cli.yaml`.",
			want: "src/driver/lsp/cli.yaml is in the wrong place, move the file to src/driver/cli/cli.yaml",
		},
		"a wrong key in an example": {
			text: "```yaml\n# controllers.yaml\ncontrollerz: {}\n```",
			want: `the example does not fit the reader of controllers.yaml: reading controllers.yaml:`,
		},
		"an example of a file without a reader": {
			text: "```yaml\n# other.yaml\na: 1\n```",
			want: "no reader checks an example of other.yaml, the readers know cli.yaml, controllers.yaml, lsp.yaml and wiring.yaml",
		},
		"an unknown event of a language server": {
			text: "```yaml\n# lsp.yaml\ndocuments:\n  menu:\n    calls:\n      chek: Menu.check\n```",
			want: "the example does not fit the reader of lsp.yaml: documents.menu.calls names the unknown event chek, the events are match, check, checkOnSave, names",
		},
		"an example without the name of its file": {
			text: "```yaml\ncontrollers: {}\n```",
			want: "the example names no file, write the name as a comment in its first line",
		},
	} {
		t.Run(name, func(t *testing.T) {
			findings := check(t, tree()+test.text+"\n")

			if len(findings) != 1 || !strings.HasPrefix(findings[0].Message, test.want) {
				t.Fatalf("want %q, got %+v", test.want, findings)
			}

			line := lines + 1
			if strings.HasPrefix(test.text, "```") && !strings.HasPrefix(test.text, "```yaml") {
				line++
			}

			if findings[0].Path != theSkill || findings[0].Line != line {
				t.Fatalf("want line %d, got %+v", line, findings[0])
			}
		})
	}
}

func TestTheTreeOfTheSkillAndTheListOfTheLinterAreEqual(t *testing.T) {
	for name, test := range map[string]struct{ text, want string }{
		"a tree without a directory": {
			text: strings.Replace(tree(), "src/util   ", "other   ", 1),
			want: "the tree leaves out src/util, pure functions for several places",
		},
		"a tree without a spec file": {
			text: strings.Replace(tree(), "controllers.yaml   ", "other   ", 1),
			want: "the tree leaves out controllers.yaml",
		},
		"no tree": {
			text: "# Code\n",
			want: "no skill shows the tree of the layout, one block needs a line for each directory and each spec file",
		},
	} {
		t.Run(name, func(t *testing.T) {
			findings := check(t, test.text)
			if !slices.ContainsFunc(findings, func(f skilllint.Finding) bool { return f.Message == test.want }) {
				t.Fatalf("want %q, got %+v", test.want, findings)
			}
		})
	}
}

func TestADirectoryWithoutSkillsIsAnError(t *testing.T) {
	if _, err := skilllint.Check(skilllint.Options{RootDir: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "holds no skills/NAME/SKILL.md") {
		t.Fatalf("got %v", err)
	}
}
