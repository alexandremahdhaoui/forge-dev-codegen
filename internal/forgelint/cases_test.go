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

package forgelint_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/forgelint"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

var openPart = regexp.MustCompile(`<REPLACE [^>]*>`)

const (
	demoTool = "../../demo/memo"
	commands = "src/driver/cli/cli.yaml"
	cases    = "e2e/cases.yaml"
	loader   = "zz_generated_config_spec.yaml"
	writer   = "src/controller/write_controller.rs"
	shower   = "src/controller/show_controller.rs"
	program  = "controllers.yaml"

	readsTheDirectory = "      - { kind: readFile, spec: { directory: memoDir } }\n"
	writes            = "      - { kind: writeFile, spec: { directory: memoDir } }\n"
	withTheProgram    = "      - { kind: gitFetch, spec: { program: gitPath, repository: memoDir } }\n"
)

var filesOfTheDemo = []string{program, commands, cases, "src/driver/cli/forge-dev.yaml", loader, writer, shower}

type edit struct{ file, before, after string }

var withoutTheArgument = edit{cases, "  run: [show, friday]\n  expect: { stdout: \"call the bank\\n\" }", "  run: [show, friday]\n  expect: { exit: 1 }"}

func toolWith(t *testing.T, edits ...edit) string {
	t.Helper()

	root := t.TempDir()

	for _, file := range filesOfTheDemo {
		content, err := os.ReadFile(filepath.Join(demoTool, file))
		if err != nil {
			t.Fatalf("reading %s: %v", file, err)
		}

		text := string(content)

		for _, e := range edits {
			if e.file != file {
				continue
			}

			if !strings.Contains(text, e.before) {
				t.Fatalf("%s holds no %q, so this test changes nothing", file, e.before)
			}

			text = strings.Replace(text, e.before, e.after, 1)
		}

		path := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("creating the directory of %s: %v", file, err)
		}

		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatalf("writing %s: %v", file, err)
		}
	}

	return root
}

func gapsOf(t *testing.T, root string) []forgelint.Finding {
	t.Helper()

	findings, err := forgelint.CheckCases(root)
	if err != nil {
		t.Fatalf("checking the cases: %v", err)
	}

	return findings
}

func TestTheDemoToolHasACaseForEverything(t *testing.T) {
	if findings := gapsOf(t, toolWith(t)); len(findings) != 0 {
		t.Fatalf("the demo tool has gaps: %+v", findings)
	}
}

func TestEachKindOfGapIsReportedWithItsPlaceAndAnExampleThatClosesIt(t *testing.T) {
	const noText = `  run: [write, --api-token=blue-key, --text=]
  expect: { exit: 1, stderr: "memo: Nothing changed: the memo \"today\" has no text\n" }
`

	for name, test := range map[string]struct {
		edits []edit
		path  string
		want  string
	}{
		"a command": {
			[]edit{{commands, "  show:\n", "  hello:\n    description: Print one word\n    arguments: [title]\n    calls: Show.find\n    print: \"{text}\"\n  show:\n"}},
			commands + ":11:3", "no case proves the command hello\n",
		},
		"a parameter that only appears with its default": {
			[]edit{withoutTheArgument, {cases, "\\ntitle: friday\\n", "\\ntitle: today\\n"}, {cases, "memoDir/friday.txt: \"call the bank\\n\"", "memoDir/today.txt: \"call the bank\\n\""}},
			commands + ":6:3", "no case proves the parameter title of the command show\n",
		},
		"a parameter that only a refusal reads": {
			[]edit{withoutTheArgument, {cases, "\\ntitle: friday\\n", "\\n"}, {cases, "memoDir/friday.txt: \"call the bank\\n\"", "memoDir/today.txt: \"call the bank\\n\""}},
			commands + ":6:3", "no case proves the parameter title of the command show\n",
		},
		"a parameter of a run that only prints the help": {
			[]edit{withoutTheArgument, {cases, "\\ntitle: friday\\n", "\\n"}, {cases, "run: [show]", "run: [show, friday, --help]"}},
			commands + ":6:3", "no case proves the parameter title of the command show\n",
		},
		"a parameter in a config file that the run itself writes": {
			[]edit{
				withoutTheArgument,
				{cases, "homeDir/.config/memo/config.yaml: \"memoStore: memo_memory\\ntitle: friday\\n\", ", ""},
				{cases, "{ stdout: \"call the bank\\n\" }", "{ stdout: \"call the bank\\n\", files: { homeDir/.config/memo/config.yaml: \"title: friday\\n\" } }"},
			},
			commands + ":6:3", "no case proves the parameter title of the command show\n",
		},
		"a parameter that is the value of another parameter": {
			[]edit{{cases, "--text=call the bank, --title=friday, --force]", "--text, --title=friday, --force]"}},
			commands + ":6:3", "no case proves the parameter title of the command write\n",
		},
		"a parameter that only another command reads": {
			[]edit{{cases, ", --title=friday, --force]", ", --force]"}},
			commands + ":6:3", "no case proves the parameter title of the command write\n",
		},
		"a new parameter": {
			[]edit{{commands, "  title: {", "  short: { type: boolean, default: false, description: Print less }\n  title: {"}, {commands, "arguments: [title]", "arguments: [title]\n    parameters: [short]"}, {program, "Title: {", "Title: { short: boolean,"}},
			commands + ":6:3", "no case proves the parameter short of the command show\n",
		},
		"a duration that is the default in other words": {
			[]edit{
				{commands, "  tags: {", "  pause: { type: string, format: duration, default: 1h, description: Time to wait }\n  tags: {"},
				{commands, "arguments: [title]", "arguments: [title]\n    parameters: [pause]"},
				{cases, "run: [show]", "run: [show, --pause=60m]"},
				{program, "Title: {", "Title: { pause: integer,"},
			},
			commands + ":4:3", "no case proves the parameter pause of the command show\n",
		},
		"a number that is the default in other words": {
			[]edit{
				{commands, "  tags: {", "  most: { type: integer, default: 2000000, description: Longest text }\n  tags: {"},
				{commands, "arguments: [title]", "arguments: [title]\n    parameters: [most]"},
				{cases, "\\ntitle: friday\\n", "\\ntitle: friday\\nmost: 2000000\\n"},
				{program, "Title: {", "Title: { most: integer,"},
			},
			commands + ":4:3", "no case proves the parameter most of the command show\n",
		},
		"a parameter of a program": {
			[]edit{
				{program, "  homeDir: {", "  gitPath: { type: string, format: program, default: git, description: Path of git }\n  homeDir: {"},
				{program, readsTheDirectory, withTheProgram + readsTheDirectory},
			},
			program + ":2:3", "no case proves the parameter gitPath of the command show\n",
		},
		"a program that only a text names": {
			[]edit{
				{program, "  homeDir: {", "  gitPath: { type: string, format: program, default: git, description: Path of git }\n  homeDir: {"},
				{program, readsTheDirectory, withTheProgram + readsTheDirectory},
				{cases, "run: [show]", "run: [show, \"{gitPath}\"]"},
				{cases, "stdout: \"call the bank\\n\"", "stdout: \"{gitPath}\\n\""},
			},
			program + ":2:3", "no case proves the parameter gitPath of the command show\n",
		},
		"the config file": {
			[]edit{
				{program, "  homeDir: {", "  configFile: { default: \"{homeDir}/.config/memo/config.yaml\" }\n  homeDir: {"},
				{cases, "homeDir/.config/memo/config.yaml: \"memoStore: memo_memory\\ntitle", "homeDir/other.yaml: \"memoStore: memo_memory\\ntitle"},
				{cases, "homeDir/.config/memo/config.yaml: \"memoSqlitePath", "homeDir/other.yaml: \"memoSqlitePath"},
				{cases, "run: [show]", "run: [show, friday]"},
			},
			program + ":2:3", "no case proves the parameter configFile\n",
		},
		"a value of an enum": {
			[]edit{{commands, "enum: [calm, loud]", "enum: [calm, loud, sad]"}, {program, "enum: [calm, loud]", "enum: [calm, loud, sad]"}},
			commands + ":3:44", "no case proves the value sad of the parameter mood of the command write\n",
		},
		"a value of an enum that no command prints any more": {
			[]edit{{cases, ", --mood=loud", ""}},
			commands + ":3:38", "no case proves the value loud of the parameter mood of the command write\n",
		},
		"an error": {
			[]edit{{cases, "write_refuses_a_memo_without_a_text:\n" + noText, ""}},
			program + ":34:3", "no case proves the error memoHasNoText\n",
		},
		"a change": {
			[]edit{{program, writes, writes + "      - { kind: writeFile, spec: { directory: homeDir } }\n"}},
			program + ":31:9", "no case proves the change writeFile in homeDir of the command write\n",
		},
		"a change that only the content of a file names": {
			[]edit{
				{program, writes, writes + "      - { kind: writeFile, spec: { directory: homeDir } }\n"},
				{cases, "  + buy bread", "  + create {homeDir}/"},
			},
			program + ":31:9", "no case proves the change writeFile in homeDir of the command write\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			findings := gapsOf(t, toolWith(t, test.edits...))

			at := -1

			for i, finding := range findings {
				if finding.Path == test.path && strings.HasPrefix(finding.Message, test.want) {
					at = i
				}
			}

			if at == -1 {
				t.Fatalf("no finding has the place %s and the text %q, the findings are %+v", test.path, test.want, findings)
			}

			gap := findings[at]
			if gap.Rule != "forge-lint-case-missing" {
				t.Errorf("the rule is %s", gap.Rule)
			}

			_, example, found := strings.Cut(gap.Message, "and replace every <REPLACE ...>:\n\n")
			if !found {
				t.Fatalf("the message holds no example\n%s", gap.Message)
			}

			t.Logf("%s: %s", gap.Path, gap.Message)

			first := strings.SplitN(string(read(t, filepath.Join(demoTool, cases))), "\n", 2)[0]
			with := func(example string) string {
				return toolWith(t, append(slices.Clone(test.edits), edit{cases, first + "\n", example + first + "\n"})...)
			}

			if _, err := forgelint.CheckCases(with(example)); err == nil || !strings.Contains(err.Error(), "still holds a part of an example, replace it") {
				t.Fatalf("the open example gives %v", err)
			}

			example = strings.NewReplacer("<REPLACE number>", "7", "<REPLACE duration>", "7s", "<REPLACE mode of the file, or remove modes when it is 644>", "600").Replace(example)
			example = openPart.ReplaceAllString(example, "x")

			for _, finding := range gapsOf(t, with(example)) {
				if finding.Path == gap.Path && finding.Message == gap.Message {
					t.Errorf("the example does not close the gap\n%s", example)
				}
			}
		})
	}
}

func TestTheExampleNamesTheServerTheModesAndACommandThatReallyRefuses(t *testing.T) {
	const (
		managed = writes + "      - { kind: writeManagedFile, spec: { directory: homeDir } }\n"
		removes = writes + "      - { kind: removeManagedFile, spec: { directory: homeDir } }\n"
		unknown = "  expect: { exit: 1, stderr: \"memo: running show: no memo has the title \\\"friday\\\"\\n\" }\n"
		noText  = "  expect: { exit: 1, stderr: \"memo: Nothing changed: the memo \\\"today\\\" has no text\\n\" }\n"
		silent  = "  expect: { exit: 1 }\n"
	)

	for name, test := range map[string]struct {
		edits []edit
		gap   string
		want  string
	}{
		"a command that reads the store of the server": {
			[]edit{withoutTheArgument, {cases, "\\ntitle: friday\\n", "\\n"}, {cases, "memoDir/friday.txt: \"call the bank\\n\"", "memoDir/today.txt: \"call the bank\\n\""}},
			"parameter title of the command show",
			`    The command show also reads MemoStore of the server, and these flags choose and fill it:
      --memo-memory-capacity: How many memo rows the memory store holds before it refuses a new one
      --memo-sqlite-path: `,
		},
		"an argument": {
			[]edit{withoutTheArgument, {cases, "\\ntitle: friday\\n", "\\n"}, {cases, "memoDir/friday.txt: \"call the bank\\n\"", "memoDir/today.txt: \"call the bank\\n\""}},
			"parameter title of the command show", "show_reads_title:\n  run: [\"show\", \"<REPLACE text>\"]\n",
		},
		"an argument behind another argument": {
			[]edit{{commands, "arguments: [title]", "arguments: [title, mood]"}, {program, "Title: {", "Title: { mood: Mood,"}},
			"value loud of the parameter mood of the command show", "show_reads_mood_loud:\n  run: [\"show\", \"<REPLACE text>\", \"loud\"]\n",
		},
		"a managed file": {
			[]edit{{program, writes, managed}},
			"change writeManagedFile in homeDir",
			"    files:\n      homeDir/<REPLACE name of a file>: \"<REPLACE text of the file>\\n\"\n    modes:\n      homeDir/<REPLACE name of a file>: \"<REPLACE mode of the file, or remove modes when it is 644>\"\n",
		},
		"a managed file that goes away": {
			[]edit{{program, writes, removes}},
			"change removeManagedFile in homeDir",
			"  after: <REPLACE the case that writes the file>\n  run: [\"write\", \"--api-token=<REPLACE text with at least 8 characters>\", \"--text=<REPLACE text>\", \"--force\"]\n  expect:\n    stdout: \"remove managed {homeDir}/<REPLACE the rest of the list>\\nDone\\n\"\n    files:\n      homeDir/<REPLACE name of a file>:\n",
		},
		"an error of the command show": {
			[]edit{{cases, unknown, silent}}, "error memoIsUnknown", "show_refuses_memo_is_unknown:\n  run: [\"show\"]\n",
		},
		"an error of the command write": {
			[]edit{{cases, noText, silent}}, "error memoHasNoText", "write_refuses_memo_has_no_text:\n  run: [\"write\", ",
		},
		"an error that no controller returns": {
			[]edit{{cases, unknown, silent}, {shower, "ControllerError::memo_is_unknown(", "other("}},
			"error memoIsUnknown",
			"    No controller names ControllerError::memo_is_unknown, so no command refuses with this error yet.\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			for _, finding := range gapsOf(t, toolWith(t, test.edits...)) {
				if strings.HasPrefix(finding.Message, "no case proves the "+test.gap) {
					if !strings.Contains(finding.Message, test.want) {
						t.Fatalf("the message is\n%s\nand holds no\n%s", finding.Message, test.want)
					}

					return
				}
			}

			t.Fatalf("no finding is about the %s", test.gap)
		})
	}
}

func read(t *testing.T, path string) []byte {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}

	return content
}

func TestAToolWithoutCasesHasOneFindingForEverythingThatItDeclares(t *testing.T) {
	root := toolWith(t)
	if err := os.Remove(filepath.Join(root, cases)); err != nil {
		t.Fatalf("removing the cases: %v", err)
	}

	const commandsParametersValuesErrorsAndChanges = 3 + 7 + 2 + 2 + 1

	if findings := gapsOf(t, root); len(findings) != commandsParametersValuesErrorsAndChanges {
		t.Fatalf("got %d findings, want %d\n%+v", len(findings), commandsParametersValuesErrorsAndChanges, findings)
	}
}

func TestABrokenFileOfCasesIsAnErrorThatNamesTheFile(t *testing.T) {
	_, err := forgelint.CheckCases(toolWith(t, edit{cases, "  run: [show]", "  walk: [show]"}))

	const want = `reading e2e/cases.yaml: line 46: case "show_reads_the_title_from_the_config_file": unknown key "walk"`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got  %v\nwant %s", err, want)
	}
}

func TestCasesThatNoStageRunsInsideBubblewrapAreReported(t *testing.T) {
	documented := vectorcase.StageArguments("", "target")
	with := func(before, after string) []string {
		return []string{documented[0], strings.Replace(documented[1], before, after, 1)}
	}

	for name, test := range map[string]struct {
		command  string
		words    []string
		reported bool
	}{
		"the documented stage":                {"sh", documented, false},
		"another build directory":             {"sh", vectorcase.StageArguments("", "../target"), false},
		"another program":                     {"env", documented, true},
		"a program that only prints the path": {"bwrap", []string{"--bind", "/", "/", "/bin/echo", "/nowhere/examples/cases"}, true},
		"the cases of another tool":           {"sh", vectorcase.StageArguments("other/Cargo.toml", "target"), true},
		"no build":                            {"sh", with("cargo build", "true"), true},
		"an open network":                     {"sh", with("--unshare-all", "--unshare-all --share-net"), true},
		"a writable home directory":           {"sh", with("--remount-ro /home ", ""), true},
		"an exit code that nobody sees":       {"sh", []string{documented[0], documented[1] + " || true"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			root := toolWith(t)

			forge, err := yaml.Marshal(map[string]any{
				"name":              "memo",
				"artifactStorePath": ".forge/artifact-store.yaml",
				"test": []any{map[string]any{
					"name":   "e2e",
					"runner": "forge://generic-test-runner",
					"spec":   map[string]any{"command": test.command, "args": test.words},
				}},
			})
			if err != nil {
				t.Fatalf("writing forge.yaml: %v", err)
			}

			for path, content := range map[string]string{"forge.yaml": string(forge), "Cargo.toml": "[workspace]\n"} {
				if err := os.WriteFile(filepath.Join(root, path), []byte(content), 0o644); err != nil {
					t.Fatalf("writing %s: %v", path, err)
				}
			}

			findings, err := forgelint.Check(forgelint.Options{RootDir: root})
			if err != nil {
				t.Fatalf("checking: %v", err)
			}

			if hasRule(findings, "forge-lint-cases-outside-of-the-sandbox") != test.reported {
				t.Errorf("the stage gives %+v", findings)
			}
		})
	}
}
