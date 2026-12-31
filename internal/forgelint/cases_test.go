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

	readsTheDirectory = "      - kind: readFile\n        spec:\n          directory: memoDir\n"
	writes            = "      - kind: writeFile\n        spec:\n          directory: memoDir\n"
	writesAtHome      = "      - kind: writeFile\n        spec:\n          directory: homeDir\n"
	withTheProgram    = "      - kind: gitFetch\n        spec:\n          directory: memoDir\n          program: gitPath\n          signersDirectory: memoDir\n"

	settings       = "settings:\n"
	gitPath        = "  gitPath:\n    type: string\n    format: program\n    default: git\n    description: Path of git\n"
	configFile     = "  configFile:\n    default: \"{homeDir}/.config/memo/config.yaml\"\n"
	typeTitle      = "  Title:\n"
	parameterTags  = "  tags:\n    type: array\n"
	parameterTitle = "  title:\n    type: string\n"
	argumentTitle  = "    arguments:\n      - title\n"
	moods          = "    enum:\n      - calm\n      - loud\n"

	showAlone      = "    - show\n  expect:\n"
	titleFriday    = "    - --title=friday\n"
	printsTheBank  = "    stdout: \"call the bank\\n\"\n"
	refuses        = "    exit: 1\n"
	unknownTitle   = refuses + "    stderr: \"memo: no memo has the title \\\"friday\\\"\\n\"\n"
	quotedTitle    = refuses + "    stderr: \"memo: no memo has the title \\\"it's \\\"new\\\"\\\\u{1b}[31m\\\"\\n\"\n"
	noText         = refuses + "    stderr: \"memo: Nothing changed: the memo \\\"today\\\" has no text\\n\"\n"
	refusesNoText  = "write_refuses_a_memo_without_a_text:\n  run:\n    - write\n    - --api-token=blue-key\n    - --text=\n  expect:\n" + noText
	fridayInMemory = "    - friday\n    - --memos-storage=memory\n  expect:\n"
	configOfFriday = "    homeDir/.config/memo/config.yaml: \"memosStorage: memory\\ntitle: friday\\n\"\n"
)

var filesOfTheDemo = []string{program, commands, cases, "src/driver/cli/forge-dev.yaml", "src/driver/rest/forge-dev.yaml", loader, writer, shower}

type edit struct{ file, before, after string }

var withoutTheArgument = edit{cases, fridayInMemory + printsTheBank, fridayInMemory + refuses}

func toolWith(t *testing.T, edits ...edit) string {
	t.Helper()

	root := t.TempDir()

	for _, file := range filesOfTheDemo {
		content, err := os.ReadFile(filepath.Join(demoTool, file))
		if err != nil {
			t.Fatalf("reading %s: %v", file, err)
		}

		text := string(content)
		if _, withoutTheLicense, licensed := strings.Cut(text, "\n# limitations under the License.\n\n"); licensed {
			text = withoutTheLicense
		}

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

func TestARunInsideOfAStoryProvesTheSameAsACase(t *testing.T) {
	name, run, _ := strings.Cut(refusesNoText, "\n")
	story := name + "\n  steps:\n    - " + strings.ReplaceAll(strings.TrimSpace(run), "\n  ", "\n      ") + "\n"

	if findings := gapsOf(t, toolWith(t, edit{cases, refusesNoText, ""})); len(findings) != 1 {
		t.Fatalf("without the case the demo tool has the gaps %+v", findings)
	}

	if findings := gapsOf(t, toolWith(t, edit{cases, refusesNoText, story})); len(findings) != 0 {
		t.Fatalf("the story leaves gaps: %+v", findings)
	}
}

func TestAControllerThatWritesAFileCanDeclareAPortOfConcreteFunctions(t *testing.T) {
	functions := "      - kind: runConcreteFunctions\n        name: MemoNames\n        adapters:\n          - system\n        spec:\n          methods:\n            - name: names\n              answers:\n                list: string\n"

	if findings := gapsOf(t, toolWith(t, edit{program, writes, functions + writes})); len(findings) != 0 {
		t.Fatalf("the port of concrete functions gives gaps: %+v", findings)
	}
}

func TestEachKindOfGapIsReportedWithItsPlaceAndAnExampleThatClosesIt(t *testing.T) {
	for name, test := range map[string]struct {
		edits []edit
		path  string
		want  string
	}{
		"a command": {
			[]edit{{commands, "  show:\n", "  hello:\n    description: Print one word\n" + argumentTitle + "    calls: Show.find\n    print: \"{text}\"\n  show:\n"}},
			commands + ":30:3", "no case proves the command hello\n",
		},
		"a parameter that only appears with its default": {
			[]edit{withoutTheArgument, {cases, "\\ntitle: friday\\n", "\\ntitle: today\\n"}, {cases, "memoDir/friday.txt: \"call the bank\\n\"", "memoDir/today.txt: \"call the bank\\n\""}},
			commands + ":22:3", "no case proves the parameter title of the command show\n",
		},
		"a parameter that only a refusal reads": {
			[]edit{withoutTheArgument, {cases, "\\ntitle: friday\\n", "\\n"}, {cases, "memoDir/friday.txt: \"call the bank\\n\"", "memoDir/today.txt: \"call the bank\\n\""}},
			commands + ":22:3", "no case proves the parameter title of the command show\n",
		},
		"a parameter of a run that only prints the help": {
			[]edit{withoutTheArgument, {cases, "\\ntitle: friday\\n", "\\n"}, {cases, showAlone, "    - show\n    - friday\n    - --help\n  expect:\n"}},
			commands + ":22:3", "no case proves the parameter title of the command show\n",
		},
		"a parameter in a config file that the run itself writes": {
			[]edit{
				withoutTheArgument,
				{cases, configOfFriday, ""},
				{cases, printsTheBank, printsTheBank + "    files:\n      homeDir/.config/memo/config.yaml: \"title: friday\\n\"\n"},
			},
			commands + ":22:3", "no case proves the parameter title of the command show\n",
		},
		"a parameter that is the value of another parameter": {
			[]edit{{cases, "    - --text=call the bank\n" + titleFriday, "    - --text\n" + titleFriday}},
			commands + ":22:3", "no case proves the parameter title of the command write\n",
		},
		"a parameter that only another command reads": {
			[]edit{{cases, titleFriday, ""}},
			commands + ":22:3", "no case proves the parameter title of the command write\n",
		},
		"a new parameter": {
			[]edit{
				{commands, parameterTitle, "  short:\n    type: boolean\n    default: false\n    description: Print less\n" + parameterTitle},
				{commands, argumentTitle, argumentTitle + "    parameters:\n      - short\n"},
				{program, typeTitle, typeTitle + "    short: boolean\n"},
			},
			commands + ":22:3", "no case proves the parameter short of the command show\n",
		},
		"a new parameter that is a file": {
			[]edit{
				{commands, parameterTitle, "  source:\n    type: string\n    format: file\n    description: File with the memos\n" + parameterTitle},
				{commands, argumentTitle, argumentTitle + "    parameters:\n      - source\n"},
				{program, typeTitle, "  Source:\n    content: bytes\n    path: string\n" + typeTitle + "    source: Source\n"},
			},
			commands + ":22:3", "no case proves the parameter source of the command show\n",
		},
		"the flag --force of a command that only reads": {
			[]edit{
				{commands, parameterTitle, "  force:\n    type: boolean\n    default: false\n    description: Go on without a broken memo\n" + parameterTitle},
				{commands, argumentTitle, argumentTitle + "    parameters:\n      - force\n"},
				{program, typeTitle, typeTitle + "    force: boolean\n"},
			},
			commands + ":22:3", "no case proves the parameter force of the command show\n",
		},
		"a list of objects that only the config file can set": {
			[]edit{
				{commands, parameterTitle, "  rooms:\n    type: array\n    default: []\n    items:\n      type: object\n      required:\n        - door\n      properties:\n        door:\n          type: string\n    description: Rooms\n" + parameterTitle},
				{commands, argumentTitle, argumentTitle + "    parameters:\n      - rooms\n"},
				{program, typeTitle, "  Place:\n    door: string\n" + typeTitle + "    rooms:\n      list: Place\n"},
			},
			commands + ":22:3", "no case proves the parameter rooms of the command show\n",
		},
		"a duration that is the default in other words": {
			[]edit{
				{commands, parameterTags, "  pause:\n    type: string\n    format: duration\n    default: 1h\n    description: Time to wait\n" + parameterTags},
				{commands, argumentTitle, argumentTitle + "    parameters:\n      - pause\n"},
				{cases, showAlone, "    - show\n    - --pause=60m\n  expect:\n"},
				{program, typeTitle, typeTitle + "    pause: integer\n"},
			},
			commands + ":13:3", "no case proves the parameter pause of the command show\n",
		},
		"a number that is the default in other words": {
			[]edit{
				{commands, parameterTags, "  most:\n    type: integer\n    default: 2000000\n    description: Longest text\n" + parameterTags},
				{commands, argumentTitle, argumentTitle + "    parameters:\n      - most\n"},
				{cases, "\\ntitle: friday\\n", "\\ntitle: friday\\nmost: 2000000\\n"},
				{program, typeTitle, typeTitle + "    most: integer\n"},
			},
			commands + ":13:3", "no case proves the parameter most of the command show\n",
		},
		"a parameter of a program": {
			[]edit{
				{program, settings, settings + gitPath},
				{program, readsTheDirectory, withTheProgram + readsTheDirectory},
			},
			program + ":2:3", "no case proves the parameter gitPath of the command show\n",
		},
		"a program that only a text names": {
			[]edit{
				{program, settings, settings + gitPath},
				{program, readsTheDirectory, withTheProgram + readsTheDirectory},
				{cases, showAlone, "    - show\n    - \"{gitPath}\"\n  expect:\n"},
				{cases, printsTheBank, "    stdout: \"{gitPath}\\n\"\n"},
			},
			program + ":2:3", "no case proves the parameter gitPath of the command show\n",
		},
		"the config file": {
			[]edit{
				{program, settings, settings + configFile},
				{cases, "homeDir/.config/memo/config.yaml: \"memosStorage: memory\\ntitle", "homeDir/other.yaml: \"memosStorage: memory\\ntitle"},
				{cases, "homeDir/.config/memo/config.yaml: \"memosStorageSqlitePath", "homeDir/other.yaml: \"memosStorageSqlitePath"},
				{cases, showAlone, "    - show\n    - friday\n  expect:\n"},
			},
			program + ":2:3", "no case proves the parameter configFile\n",
		},
		"a value of an enum": {
			[]edit{{commands, moods, moods + "      - sad\n"}, {program, moods, moods + "      - sad\n"}},
			commands + ":11:9", "no case proves the value sad of the parameter mood of the command write\n",
		},
		"a value of an enum that no command prints any more": {
			[]edit{{cases, "    - --mood=loud\n", ""}},
			commands + ":10:9", "no case proves the value loud of the parameter mood of the command write\n",
		},
		"an error": {
			[]edit{{cases, refusesNoText, ""}},
			program + ":66:3", "no case proves the error memoHasNoText\n",
		},
		"a change": {
			[]edit{{program, writes, writes + writesAtHome}},
			program + ":61:9", "no case proves the change writeFile in homeDir of the command write\n",
		},
		"a change that only the content of a file names": {
			[]edit{
				{program, writes, writes + writesAtHome},
				{cases, "  + buy bread", "  + create {homeDir}/"},
			},
			program + ":61:9", "no case proves the change writeFile in homeDir of the command write\n",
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

			first := strings.SplitN(string(read(t, filepath.Join(toolWith(t), cases))), "\n", 2)[0]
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
		managed = writes + "      - kind: writeManagedFile\n        spec:\n          directory: homeDir\n"
		removes = writes + "      - kind: removeManagedFile\n        spec:\n          directory: homeDir\n"
	)

	for name, test := range map[string]struct {
		edits []edit
		gap   string
		want  string
	}{
		"a command that reads the store of the server": {
			[]edit{withoutTheArgument, {cases, "\\ntitle: friday\\n", "\\n"}, {cases, "memoDir/friday.txt: \"call the bank\\n\"", "memoDir/today.txt: \"call the bank\\n\""}},
			"parameter title of the command show",
			`    The command show also reads MemoStore of the server, and the wiring adds these flags to the command:
      --inject-errors: Whether a test can make a port fail, only a test environment sets true
      --memos-storage: `,
		},
		"an argument": {
			[]edit{withoutTheArgument, {cases, "\\ntitle: friday\\n", "\\n"}, {cases, "memoDir/friday.txt: \"call the bank\\n\"", "memoDir/today.txt: \"call the bank\\n\""}},
			"parameter title of the command show", "show_reads_title:\n  run:\n    - \"show\"\n    - \"<REPLACE text>\"\n",
		},
		"a command with two words": {
			[]edit{{commands, "  show:\n", "  list all:\n    description: Print a memo\n    arguments:\n      - title\n    calls: Show.find\n    print: \"{text}\"\n  show:\n"}},
			"command list all", "  run:\n    - \"list\"\n    - \"all\"\n",
		},
		"an argument behind another argument": {
			[]edit{{commands, argumentTitle, argumentTitle + "      - mood\n"}, {program, typeTitle, typeTitle + "    mood: Mood\n"}},
			"value loud of the parameter mood of the command show", "show_reads_mood_loud:\n  run:\n    - \"show\"\n    - \"<REPLACE text>\"\n    - \"loud\"\n",
		},
		"a managed file": {
			[]edit{{program, writes, managed}},
			"change writeManagedFile in homeDir",
			"    files:\n      homeDir/<REPLACE name of a file>: \"<REPLACE text of the file>\\n\"\n    modes:\n      homeDir/<REPLACE name of a file>: \"<REPLACE mode of the file, or remove modes when it is 644>\"\n",
		},
		"a managed file that goes away": {
			[]edit{{program, writes, removes}},
			"change removeManagedFile in homeDir",
			"  after: <REPLACE the case that writes the file>\n  run:\n    - \"write\"\n    - \"--api-token=<REPLACE text with at least 8 characters>\"\n    - \"--text=<REPLACE text>\"\n    - \"--force\"\n  expect:\n    stdout: \"remove managed {homeDir}/<REPLACE the rest of the list>\\nDone\\n\"\n    files:\n      homeDir/<REPLACE name of a file>:\n",
		},
		"an error of the command show": {
			[]edit{{cases, unknownTitle, refuses}, {cases, quotedTitle, refuses}}, "error memoIsUnknown", "show_refuses_memo_is_unknown:\n  run:\n    - \"show\"\n  expect:\n",
		},
		"an error of the command write": {
			[]edit{{cases, noText, refuses}}, "error memoHasNoText", "write_refuses_memo_has_no_text:\n  run:\n    - \"write\"\n    - ",
		},
		"an error that no controller returns": {
			[]edit{{cases, unknownTitle, refuses}, {cases, quotedTitle, refuses}, {shower, "ControllerError::memo_is_unknown(", "other("}},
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
	_, err := forgelint.CheckCases(toolWith(t, edit{cases, "  run:\n" + showAlone, "  walk:\n" + showAlone}))

	const want = `reading e2e/cases.yaml: line 96: case "show_reads_the_title_from_the_config_file": unknown key "walk"`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got  %v\nwant %s", err, want)
	}
}

func forgeWith(t *testing.T, root, stage string) {
	t.Helper()

	for path, content := range map[string]string{
		"forge.yaml": "name: memo\nartifactStorePath: .forge/artifact-store.yaml\ntest:\n" + stage,
		"Cargo.toml": "[workspace]\n",
	} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(content), 0o644); err != nil {
			t.Fatalf("writing %s: %v", path, err)
		}
	}
}

func stageOfTheRunner(path, exit string) string {
	return `  - name: e2e
    runner: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/e2e-test-runner
    spec:
      cases: ` + path + `
      expect:
        default:
          exit: ` + exit + `
          stdout: ""
          stderr: ""
          mode: "644"
`
}

func TestTheStageOfTheRunnerNamesTheCasesOfTheCoverage(t *testing.T) {
	root := toolWith(t)
	forgeWith(t, root, stageOfTheRunner("e2e/cases.yaml", "0"))

	findings, err := forgelint.Check(forgelint.Options{RootDir: root})
	if err != nil || len(findings) != 0 {
		t.Fatalf("the demo tool has the error %v and the gaps %+v", err, findings)
	}

	forgeWith(t, root, strings.Replace(stageOfTheRunner("e2e/cases.yaml", "0"), "/e2e-test-runner\n", "/e2e-test-runner@v0.58.1\n", 1))

	findings, err = forgelint.Check(forgelint.Options{RootDir: root})
	if err != nil || len(findings) != 0 {
		t.Fatalf("a runner with a version gives the error %v and the gaps %+v", err, findings)
	}

	withOneCase := toolWith(t)
	moveCases(t, withOneCase, "e2e/other.yaml")
	forgeWith(t, withOneCase, stageOfTheRunner("e2e/none.yaml", "0"))

	findings, err = forgelint.Check(forgelint.Options{RootDir: withOneCase})
	if err != nil {
		t.Fatalf("checking: %v", err)
	}

	if !hasRule(findings, "forge-lint-case-missing") || !strings.Contains(findings[0].Message, "Add this case to e2e/none.yaml") {
		t.Errorf("a file without a case gives %+v", findings)
	}

	forgeWith(t, root, stageOfTheRunner("other/e2e/cases.yaml", "0"))

	findings, err = forgelint.Check(forgelint.Options{RootDir: root})
	if err != nil || !hasRule(findings, "forge-lint-cases-outside-of-the-sandbox") {
		t.Errorf("the cases of another project give the error %v and %+v", err, findings)
	}
}

func moveCases(t *testing.T, root, path string) {
	t.Helper()

	if err := os.Rename(filepath.Join(root, cases), filepath.Join(root, path)); err != nil {
		t.Fatalf("moving the cases: %v", err)
	}
}

func TestEachStageOfTheRunnerCountsForTheCoverage(t *testing.T) {
	root := toolWith(t)
	moveCases(t, root, "e2e/other.yaml")

	if err := os.WriteFile(filepath.Join(root, "e2e/more.yaml"), []byte(refusesNoText), 0o644); err != nil {
		t.Fatalf("writing the second file: %v", err)
	}

	forgeWith(t, root, stageOfTheRunner("e2e/more.yaml", "0")+stageOfTheRunner("./e2e/other.yaml", "0"))

	findings, err := forgelint.Check(forgelint.Options{RootDir: root})
	if err != nil || len(findings) != 0 {
		t.Fatalf("two files of cases give the error %v and the gaps %+v", err, findings)
	}

	if err := os.WriteFile(filepath.Join(root, "e2e/other.yaml"), []byte("a: [\n"), 0o644); err != nil {
		t.Fatalf("damaging the second file: %v", err)
	}

	if _, err := forgelint.Check(forgelint.Options{RootDir: root}); err == nil || !strings.Contains(err.Error(), "reading e2e/other.yaml: ") {
		t.Errorf("a damaged file of the second stage gives %v", err)
	}
}

func TestCasesThatNoStageOfTheRunnerPlaysAreReported(t *testing.T) {
	root := toolWith(t)

	if err := os.WriteFile(filepath.Join(root, "e2e/other.yaml"), []byte(refusesNoText), 0o644); err != nil {
		t.Fatalf("writing the other file: %v", err)
	}

	forgeWith(t, root, stageOfTheRunner("e2e/other.yaml", "0"))

	findings, err := forgelint.Check(forgelint.Options{RootDir: root})
	if err != nil || !hasRule(findings, "forge-lint-cases-outside-of-the-sandbox") {
		t.Errorf("cases without a stage give the error %v and %+v", err, findings)
	}

	if err := os.WriteFile(filepath.Join(root, cases), []byte("a: [\n"), 0o644); err != nil {
		t.Fatalf("damaging the cases: %v", err)
	}

	if _, err := forgelint.Check(forgelint.Options{RootDir: root}); err == nil || !strings.Contains(err.Error(), "reading e2e/cases.yaml: ") {
		t.Errorf("damaged cases without a stage give %v", err)
	}
}

func TestTheCoverageReadsTheDefaultsOfTheStage(t *testing.T) {
	root := toolWith(t)

	for exit, want := range map[string]string{
		"1":   "expect.exit is 1, a missing key means the same, so remove it",
		"300": "reading expect.default of the stage e2e: exit is 300, an exit code is a number from 0 to 255",
	} {
		forgeWith(t, root, stageOfTheRunner("e2e/cases.yaml", exit))

		if _, err := forgelint.Check(forgelint.Options{RootDir: root}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got  %v\nwant %s", err, want)
		}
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
