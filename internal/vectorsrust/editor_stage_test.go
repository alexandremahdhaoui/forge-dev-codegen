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
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorsrust"
)

const (
	soupInTheMenu = `  files:
    menuDir/menu.yaml: |
      dishes:
        soup:
          minutes: 20
    menuDir/weeks/one.yaml: |
      monday: soup
  run:
    - lsp
  editor:
    - open: menuDir/weeks/one.yaml
      findings: []
    - open: menuDir/menu.yaml
      findings: []
`
	wrongSteps = `another_finding:
` + soupInTheMenu + `    - change: |
        dishes:
          soup:
            minuts: 20
      findings: []
a_finding_that_never_arrives:
` + soupInTheMenu + `    - save: true
      findings:
        - '1:1-7 price: soup has no price'
a_finding_in_another_file:
` + soupInTheMenu + `    - change: |
        dishes: {}
      findings: []
a_file_that_the_server_handles:
  files:
    menuDir/menu.yaml: |
      dishes: {}
  run:
    - lsp
  editor:
    - open: menuDir/menu.yaml
a_file_that_the_server_ignores:
  files:
    menuDir/other.yaml: |
      dishes: {}
  run:
    - lsp
  editor:
    - open: menuDir/other.yaml
      findings: []
another_offer:
` + soupInTheMenu + `    - complete: '3:5'
      offers: []
another_target:
` + soupInTheMenu + `    - open: menuDir/weeks/one.yaml
    - jump: '1:9'
      targets:
        - menuDir/menu.yaml:1:1-7
a_place_outside_of_the_file:
` + soupInTheMenu + `    - jump: '1:90'
      targets: []
an_action_that_nobody_offers:
` + soupInTheMenu + `    - act: openSource
      message: a
a_saved_file_with_another_text:
` + soupInTheMenu + `    - change: |
        dishes:
          soup: {}
      findings: []
    - save: true
  expect:
    files:
      menuDir/menu.yaml: |
        dishes: {}
a_check_of_three_seconds_finds_a_mistake:
` + soupInTheMenu + `    - change: |
        dishes:
          soup: {}
          caviar: {}
      findings: []
    - save: true
      findings: []
an_action_that_shows_a_message:
  files:
    menuDir/menu.yaml.copy: |
      dishes: {}
    menuDir/guests.txt/a: |
      a file below the name of the list of guests
  run:
    - lsp
  editor:
    - open: menuDir/menu.yaml.copy
      findings:
        - '1:1-1 copy: this file is a copy, change menu.yaml'
    - act: openSource
      message: '{menuDir}/guests.txt is a directory, and a file is needed there, move the directory away and start the command again'
`
)

func exampleOfTheGuide(t *testing.T) string {
	t.Helper()

	guide := programtest.Read(t, repository, "cmd/vectors-rust/docs/usage.md")
	_, section, _ := strings.Cut(guide, "### Steps in the editor")
	_, block, _ := strings.Cut(section, "```yaml\n")
	example, _, _ := strings.Cut(block, "```")

	return example
}

func TestAWrongStepOfTheEditorFailsItsCaseWithTheReason(t *testing.T) {
	d := copyOfTheDemo(t, "lsp-rust")

	t.Run("every step of the demo passes", func(t *testing.T) {
		if out, code := d.stage(t); code != 0 || !strings.HasSuffix(out, " cases, 0 failed\n") {
			t.Fatalf("the stage gives the exit code %d\n%s", code, out)
		}
	})

	steps := wrongSteps + exampleOfTheGuide(t)
	programtest.Write(t, d.crate, "e2e/cases.yaml", steps)

	file, err := vectorsrust.GenerateCases([]byte(steps), vectorsrust.Options{SrcDir: filepath.Join(d.crate, "e2e")})
	if err != nil {
		t.Fatalf("generating the cases: %v", err)
	}

	programtest.Write(t, d.crate, "e2e/"+file.Path, file.Content)
	d.replace(t, "src/controller/menu_controller.rs", "fn source_of_copy(&self, _:", "fn source_of_copy(&self, ports:")
	d.replace(t, "src/controller/menu_controller.rs", "        Ok(Target {", "        self.list_guests(ports)?;\n\n        Ok(Target {")
	d.replace(t, "src/controller/menu_controller.rs", "        let prices = [", `        if input.text.contains("caviar") {
            std::thread::sleep(std::time::Duration::from_secs(3));
        }

        let prices = [`)

	out, code := d.stage(t)
	if code != 1 || !strings.HasSuffix(out, "13 cases, 11 failed\n") {
		t.Fatalf("the stage gives the exit code %d", code)
	}

	played := d.playedByTheRunner(t, "menu", "60s")
	if !slices.Equal(resultsIn(played), resultsIn(out)) {
		t.Errorf("the runner and the generated program disagree\n%s\n%s", played, out)
	}

	if hurried := d.playedByTheRunner(t, "menu", "1s"); !strings.Contains(hurried, "FAILED  a_check_of_three_seconds_finds_a_mistake\n  step 4 of editor, save in menuDir/menu.yaml: the server still checks after 1s\n") {
		t.Errorf("the runner with a short limit gives\n%s", hurried)
	}

	for _, want := range []string{
		"ok      an_action_that_shows_a_message\n",
		"ok      a_week_knows_the_dishes\n",
		"FAILED  a_check_of_three_seconds_finds_a_mistake\n  step 4 of editor, save in menuDir/menu.yaml: the findings of menuDir/menu.yaml are:\n    3:3-9 price: caviar has no price\n  the case expects: []\n",
		"FAILED  another_finding\n  step 3 of editor, change in menuDir/menu.yaml: the findings of menuDir/menu.yaml are:\n    3:5-11 unknown-key: unknown key \"minuts\", did you mean \"minutes\"?\n",
		"FAILED  a_finding_that_never_arrives\n  step 3 of editor, save in menuDir/menu.yaml: the findings of menuDir/menu.yaml are: []\n  the case expects:\n    1:1-7 price: soup has no price\n",
		"FAILED  a_finding_in_another_file\n  step 3 of editor, change in menuDir/menu.yaml: the server sends new findings of menuDir/weeks/one.yaml, and the step does not list them:\n    1:9-13 ",
		"FAILED  a_file_that_the_server_handles\n  step 1 of editor, open in menuDir/menu.yaml: the server sends new findings of menuDir/menu.yaml, and the step does not list them: []\n",
		"FAILED  a_file_that_the_server_ignores\n  step 1 of editor, open in menuDir/other.yaml: the server sends no findings of menuDir/other.yaml\n  the case expects: []\n",
		"FAILED  another_offer\n  step 3 of editor, complete 3:5 in menuDir/menu.yaml: the answer is:\n    3:5-12 \"course\" Place in the meal\n",
		"FAILED  another_target\n  step 4 of editor, jump 1:9 in menuDir/weeks/one.yaml: the answer is:\n    menuDir/menu.yaml:2:3-7\n  the case expects:\n    menuDir/menu.yaml:1:1-7\n",
		"FAILED  a_place_outside_of_the_file\n  step 3 of editor, jump 1:90 in menuDir/menu.yaml: line 1 ends before column 90, its last column is 8\n",
		"FAILED  an_action_that_nobody_offers\n  step 3 of editor, act openSource in menuDir/menu.yaml: the server does not offer this action for the file, it offers: []\n",
		"FAILED  a_saved_file_with_another_text\n  menuDir/menu.yaml ",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the output holds no\n%s", want)
		}

		if !strings.Contains(played, want) {
			t.Errorf("the output of the runner holds no\n%s", want)
		}
	}
}

func TestACaseWithAnEditorNeedsTheCrateForItsMessages(t *testing.T) {
	d := copyOfTheDemo(t, "lsp-rust")
	programtest.Write(t, d.crate, "e2e/cases.yaml", wrongSteps)
	d.replace(t, "Cargo.toml", "serde_json = { version = \"1\", features = [\"float_roundtrip\"] }\n", "")

	_, err := vectorsrust.GenerateCases([]byte(wrongSteps), vectorsrust.Options{SrcDir: filepath.Join(d.crate, "e2e")})
	if want := "a case with the key editor needs the crates serde_json"; err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got  %v\nwant %s", err, want)
	}
}
