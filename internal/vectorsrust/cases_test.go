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

package vectorsrust_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorsrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yamltest"
)

func TestTheCommittedCasesOfTheDemoToolAreTheGeneratedOnes(t *testing.T) {
	source := filepath.Join(repository, "demo", "memo", "e2e")

	doc, err := os.ReadFile(filepath.Join(source, "cases.yaml"))
	if err != nil {
		t.Fatalf("reading the cases: %v", err)
	}

	file, err := vectorsrust.GenerateCases(doc, vectorsrust.Options{SrcDir: source})
	if err != nil {
		t.Fatalf("generating the cases: %v", err)
	}

	committed, err := os.ReadFile(filepath.Join(source, file.Path))
	if err != nil {
		t.Fatalf("reading the generated cases: %v", err)
	}

	if !programtest.SameWithoutTheLicense(file.Content, string(committed)) {
		t.Fatalf("%s is stale, run forge build gen-e2e inside demo/memo", file.Path)
	}
}

const (
	pingCases = `ping_answers:
  run:
    - ping
  expect:
    stdout: "pong\n"
`
	pingCell = `name: pinger
kind: cli
wiring:
  specPath: ./cli.yaml
`
	pingCommand = `commands:
  ping:
    description: Print one word
    calls: Ping.ping
    print: "{text}"
`
	pingProgram = `types:
  Word:
    text: string
controllers:
  Ping:
    methods:
      ping:
        answer: Word
`
	pingConfig = `components:
  schemas:
    Spec:
      x-commands:
        - ping
      properties: {}
`
)

func casesOf(t *testing.T, cases string, changed map[string]string) (string, vectorsrust.File, error) {
	t.Helper()

	root := t.TempDir()

	for path, content := range map[string]string{
		"src/driver/cli/forge-dev.yaml": pingCell,
		"src/driver/cli/cli.yaml":       pingCommand,
		"controllers.yaml":              pingProgram,
		"e2e/cases.yaml":                cases,
		"e2e/forge-dev.yaml":            "wiring:\n  specPath: ./cases.yaml\n",
		"zz_generated_config_spec.yaml": pingConfig,
		"Cargo.toml":                    "[[example]]\nname = \"cases\"\npath = \"e2e/zz_generated_cases.rs\"\n",
	} {
		if replacement, isChanged := changed[path]; isChanged {
			content = replacement
		}

		programtest.Write(t, root, path, content)
	}

	source := filepath.Join(root, "e2e")
	file, err := vectorsrust.GenerateCases([]byte(cases), vectorsrust.Options{SrcDir: source})

	return source, file, err
}

func TestAVariableThatTheToolDeclaresGetsNoMarkedValue(t *testing.T) {
	_, file, err := casesOf(t, pingCases, map[string]string{
		"zz_generated_config_spec.yaml": yamltest.Change(t, pingConfig, "components/schemas/Spec/properties/name", "type: string\ndefault: me\nx-env: USER\nx-commands:\n  - ping"),
	})
	if err != nil {
		t.Fatalf("generating the cases: %v", err)
	}

	if want := "const UNDECLARED: &[&str] = &[\"LOGNAME\"];"; !strings.Contains(file.Content, want) {
		t.Fatalf("the cases hold no %q", want)
	}
}

func TestACaseSetsTheVariableThatTheConfigOfTheProgramReads(t *testing.T) {
	const notes = "type: string\nformat: directory\ndefault: /notes\ndescription: Notes"

	command := yamltest.Change(t, pingCommand, "parameters", "notesDir:\n  "+strings.ReplaceAll(notes, "\n", "\n  "))
	command = yamltest.Change(t, command, "commands/ping/parameters", "- notesDir")

	program := yamltest.Change(t, pingProgram, "types/Notes", "notesDir: string")
	program = yamltest.Change(t, program, "controllers/Ping/methods/ping/input", "Notes")

	config := yamltest.Change(t, pingConfig, "components/schemas/Spec/properties/notesDir", "type: string\ndefault: /notes\nminLength: 1\nx-env: GOLDEN_NOTES_DIR\nx-commands:\n  - ping")

	_, file, err := casesOf(t, pingCases, map[string]string{
		"src/driver/cli/cli.yaml": command, "controllers.yaml": program, "zz_generated_config_spec.yaml": config,
	})
	if err != nil {
		t.Fatalf("generating the cases: %v", err)
	}

	if !strings.Contains(file.Content, `"GOLDEN_NOTES_DIR"`) || strings.Contains(file.Content, "PINGER_NOTES_DIR") {
		t.Errorf("the cases set another variable than GOLDEN_NOTES_DIR:\n%s", file.Content)
	}
}

func TestAFileOfACaseKeepsEachOfItsBytesInTheGeneratedCode(t *testing.T) {
	cases := strings.Replace(pingCases, "  run:", "  files:\n    homeDir/a: !!binary /wCAIlxh\n  run:", 1)

	command := yamltest.Change(t, pingCommand, "parameters", "homeDir:\n  type: string\n  format: directory\n  x-env: HOME\n  description: Home")
	command = yamltest.Change(t, command, "commands/ping/parameters", "- homeDir")

	program := yamltest.Change(t, pingProgram, "types/Home", "homeDir: string")
	program = yamltest.Change(t, program, "controllers/Ping/methods/ping/input", "Home")

	_, file, err := casesOf(t, cases, map[string]string{"src/driver/cli/cli.yaml": command, "controllers.yaml": program})
	if err != nil {
		t.Fatalf("generating the cases: %v", err)
	}

	if want := `files: &[("homeDir/a", b"\xff\x00\x80\"\\a")],`; !strings.Contains(file.Content, want) {
		t.Fatalf("the cases hold no %s\n%s", want, file.Content)
	}
}

func TestCasesThatNothingWouldRunAreRefusedByName(t *testing.T) {
	for name, test := range map[string]struct{ file, content, want string }{
		"a cell without commands":   {"src/driver/cli/forge-dev.yaml", "name: pinger\nkind: rest\n", "src/driver/cli declares no commands, its forge-dev.yaml needs kind: cli and wiring.specPath"},
		"an example without a path": {"Cargo.toml", "[[example]]\nname = \"cases\"\n", "add these lines to Cargo.toml:\n[[example]]\nname = \"cases\"\npath = \"e2e/zz_generated_cases.rs\""},
		"cases in another file":     {"e2e/forge-dev.yaml", "wiring:\n  specPath: ../cases.yaml\n", "wiring.specPath names ../cases.yaml, and the coverage linter reads only e2e/cases.yaml, so name this file"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := casesOf(t, pingCases, map[string]string{test.file: test.content})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}

func TestAStoryIsRefusedByTheGeneratedProgramAndNamesTheRunner(t *testing.T) {
	const story = "ping_twice:\n  steps:\n    - run:\n        - ping\n      expect:\n        stdout: \"a\\n\"\n"

	const want = `line 1: case "ping_twice": only the runner e2e-test-runner plays steps, so use this runner for the stage and remove the cell e2e`
	if _, _, err := casesOf(t, story, nil); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got  %v\nwant %s", err, want)
	}
}

func TestTheCasesOfAToolWithoutARecordCompileWithoutTheAdapterOfARun(t *testing.T) {
	rustc, err := exec.LookPath("rustc")
	if err != nil {
		t.Skip("rustc is not on PATH")
	}

	const pushes = `settings:
  gitPath:
    type: string
    format: program
    default: git
    description: Path of git
controllers:
  Ping:
    ports:
      - kind: gitPush
        spec:
          program: gitPath
          repository: homeDir
    methods:
      ping:
        changes: true
`

	for name, test := range map[string]struct {
		changed map[string]string
		want    string
	}{
		"a tool that changes nothing": {nil, "const UNDECLARED: &[&str] = &[\"LOGNAME\", \"USER\"];"},
		"a tool that only pushes": {map[string]string{
			"controllers.yaml":        pushes,
			"src/driver/cli/cli.yaml": "commands:\n  ping:\n    description: Push one word\n    calls: Ping.ping\n",
		}, "variable: \"HOME\""},
	} {
		t.Run(name, func(t *testing.T) {
			source, file, err := casesOf(t, pingCases, test.changed)
			if err != nil {
				t.Fatalf("generating the cases: %v", err)
			}

			if !strings.Contains(file.Content, test.want) {
				t.Fatalf("the cases hold no %q\n%s", test.want, file.Content)
			}

			programtest.Write(t, source, file.Path, file.Content)

			cmd := exec.Command(rustc, "--edition=2021", "--emit=metadata", "-Dwarnings", "--out-dir", source, filepath.Join(source, file.Path))
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("compiling the cases: %v\n%s", err, out)
			}
		})
	}
}
