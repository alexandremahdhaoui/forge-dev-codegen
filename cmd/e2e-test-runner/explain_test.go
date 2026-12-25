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
	"path/filepath"
	"strings"
	"testing"
)

func TestExplainPrintsTheCaseOfAnyStage(t *testing.T) {
	for name, want := range map[string]string{
		"write_creates_the_memo_and_the_list":  "demo/memo/e2e/cases.yaml: write_creates_the_memo_and_the_list\n\n1. the run of the case write_creates_the_memo_and_the_list\n",
		"a_no_keeps_the_first_memo":            "\n2. the run of the case a_no_keeps_the_first_memo\n   keeps the files of the run before it\n",
		"guests_prints_each_guest_of_the_file": "demo/lsp-rust/e2e/cases.yaml: guests_prints_each_guest_of_the_file\n",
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

func TestExplainNamesWhatIsMissing(t *testing.T) {
	withoutARunner := t.TempDir()
	if err := os.WriteFile(filepath.Join(withoutARunner, "forge.yaml"), []byte("name: a\nartifactStorePath: .forge/store.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for want, test := range map[string]struct {
		root  string
		names []string
	}{
		usageOfExplain: {"../..", nil},
		"no case has the name nobody in demo/lsp-rust/e2e/cases.yaml and demo/memo/e2e/cases.yaml": {"../..", []string{"nobody"}},
		"no stage of forge.yaml uses the runner e2e-test-runner":                                   {withoutARunner, []string{"nobody"}},
		"reading the stages: ": {"docs", []string{"nobody"}},
	} {
		err := runExplain(test.names, test.root, &strings.Builder{})
		if err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}
