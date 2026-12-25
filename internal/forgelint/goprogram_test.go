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

package forgelint_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/forgelint"
)

func deskWith(t *testing.T, file, before, after string) []forgelint.Finding {
	t.Helper()

	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../demo/desk")); err != nil {
		t.Fatalf("copying the demo: %v", err)
	}

	path := filepath.Join(root, file)

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", file, err)
	}

	if !strings.Contains(string(content), before) {
		t.Fatalf("%s holds no %q, so this test changes nothing", file, before)
	}

	if err := os.WriteFile(path, []byte(strings.Replace(string(content), before, after, 1)), 0o644); err != nil {
		t.Fatalf("writing %s: %v", file, err)
	}

	findings, err := forgelint.Check(forgelint.Options{RootDir: root})
	if err != nil {
		t.Fatalf("checking: %v", err)
	}

	return findings
}

func TestTheGoDemoHasEachStageAndACaseForEverything(t *testing.T) {
	if findings := deskWith(t, "forge.yaml", "", ""); len(findings) > 0 {
		t.Errorf("the demo has the findings %+v", findings)
	}
}

func TestAGoProgramNeedsItsStagesAndItsCases(t *testing.T) {
	for name, test := range map[string]struct{ file, before, after, rule string }{
		"a program without the check of its layers": {"forge.yaml", "/cmd/goldenpath-lint", "/cmd/no-comment-lint", "forge-lint-missing-goldenpath"},
		"a program that plays no case":              {"forge.yaml", "/cmd/e2e-test-runner", "/cmd/no-comment-lint", "forge-lint-cases-outside-of-the-sandbox"},
		"an error without a case":                   {"e2e/cases.yaml", `no note has the title`, "no other text", "forge-lint-case-missing"},
		"an error that stands only beside a printed answer": {
			"e2e/cases.yaml",
			"    - show\n    - mail\n  expect:\n    exit: 1\n",
			"    - lines\n    - mail\n  expect:\n    exit: 3\n    stdout: \"1: calm\\n\"\n",
			"forge-lint-case-missing",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if findings := deskWith(t, test.file, test.before, test.after); len(findings) != 1 || findings[0].Rule != test.rule {
				t.Errorf("want one finding of the rule %s, got %+v", test.rule, findings)
			}
		})
	}
}
