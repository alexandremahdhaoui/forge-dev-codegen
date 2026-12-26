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

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestExplainPrintsTheCaseOfAnyStage(t *testing.T) {
	for name, want := range map[string]string{
		"write_creates_the_memo_and_the_list":  "the stage demo-memo-e2e-runner plays a case of demo/memo/e2e/cases.yaml: write_creates_the_memo_and_the_list\n\n1. the run of the case write_creates_the_memo_and_the_list\n",
		"a_no_keeps_the_first_memo":            "\n2. the run of the case a_no_keeps_the_first_memo\n   keeps the files of the run before it\n",
		"guests_prints_each_guest_of_the_file": "the stage demo-lsp-rust-e2e-runner plays a case of demo/lsp-rust/e2e/cases.yaml: guests_prints_each_guest_of_the_file\n",
	} {
		var out strings.Builder

		if err := runExplain([]string{name}, "../..", &out); err != nil {
			t.Fatalf("explaining %s: %v", name, err)
		}

		if !strings.Contains(out.String(), want) {
			t.Errorf("got\n%s\nwant\n%s", out.String(), want)
		}
	}
}

func projectWith(t *testing.T, forgeYAML string) string {
	t.Helper()

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "forge.yaml"), []byte("name: a\nartifactStorePath: .forge/store.yaml\n"+forgeYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	demo, err := filepath.Abs("../../demo")
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(demo, filepath.Join(root, "demo")); err != nil {
		t.Fatal(err)
	}

	return root
}

func stageWith(name, runner, stepLimit string) string {
	return "  - name: " + name + `
    runner: ` + runner + `
    spec:
      cases: demo/memo/e2e/cases.yaml
      binary: ./demo/memo/target/debug/memo
      stepLimit:
        default: ` + stepLimit + `
      expect:
        default:
          exit: 0
          stdout: ""
          stderr: ""
          mode: "644"
`
}

func TestExplainPrintsEveryStageThatPlaysTheCase(t *testing.T) {
	root := projectWith(t, `engines:
  - alias: cases
    engine: forge://github.com/a/b/cmd/e2e-test-runner@v0.58.1
test:
`+stageWith("slow", "alias://cases", "60s")+stageWith("fast", "forge://e2e-test-runner@v0.58.1", "5s"))

	var out strings.Builder

	if err := runExplain([]string{"write_creates_the_memo_and_the_list"}, root, &out); err != nil {
		t.Fatal(err)
	}

	slow, fast, _ := strings.Cut(out.String(), "\nthe stage fast plays")
	if !strings.HasPrefix(slow, "the stage slow plays") || !strings.Contains(slow, "stops after 1m0s") || !strings.Contains(fast, "stops after 5s") {
		t.Errorf("got\n%s", out.String())
	}
}

func TestExplainIgnoresAKeyOfForgeYamlThatOnlyANewerForgeKnows(t *testing.T) {
	root := projectWith(t, "brandNew: true\ntest:\n"+stageWith("fast", "forge://e2e-test-runner@v0.58.1", "5s")+"    brandNew: true\n")

	var out strings.Builder

	if err := runExplain([]string{"write_creates_the_memo_and_the_list"}, root, &out); err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(out.String(), "the stage fast plays") {
		t.Errorf("got\n%s", out.String())
	}
}

func TestExplainNamesWhatIsMissing(t *testing.T) {
	for want, test := range map[string]struct {
		root  string
		names []string
	}{
		"explain takes the name of one case": {"../..", nil},
		"no case has the name nobody in demo/lsp-rust/e2e/cases.yaml and demo/desk/e2e/cases.yaml and demo/memo/e2e/cases.yaml": {"../..", []string{"nobody"}},
		"no stage of forge.yaml uses the runner e2e-test-runner":                                                                {projectWith(t, ""), []string{"nobody"}},
		"reading the stages: ": {"docs", []string{"nobody"}},
	} {
		err := runExplain(test.names, test.root, &strings.Builder{})
		if err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}

func TestTheHelpNamesTheCommandExplain(t *testing.T) {
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	for _, word := range []string{"help", "--help", "-h"} {
		output, err := exec.Command(program, word).Output()
		if err != nil || !strings.Contains(string(output), "e2e-test-runner explain CASE") {
			t.Errorf("%s gives %v and\n%s", word, err, output)
		}
	}
}
