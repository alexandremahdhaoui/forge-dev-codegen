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
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/reconcilergo"
)

const (
	reconcilerCell = "kind: reconciler\nlanguage: go\nwiring:\n  specPath: ../../../controllers.yaml\n"

	exhaustiveOnGeneratedCode = `version: "2"
linters:
  default: none
  enable:
    - exhaustive
  exclusions:
    generated: disable
`

	wrongReconcilers = `reconcilers:
  - name: Parking
    watch:
      - name: sensor
        type: Reading
    manages:
      - kind: value
        type: Display
`
)

func goProgram(t *testing.T, cell, controllers string) string {
	t.Helper()

	root := t.TempDir()

	for name, content := range map[string]string{
		"forge.yaml":       "name: parking\nartifactStorePath: .forge/artifact-store.yaml\ntest:\n  - name: lint\n    runner: forge://go-lint\n",
		".golangci.yaml":   exhaustiveOnGeneratedCode,
		"go.mod":           "module example.org/parking\n",
		"controllers.yaml": controllers,

		"internal/controller/parkingcontroller/forge-dev.yaml": cell,
	} {
		if content == "" {
			continue
		}

		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	return root
}

func TestCheckAndTheGeneratorSayTheSameAboutTheReconcilers(t *testing.T) {
	root := goProgram(t, reconcilerCell, wrongReconcilers)

	findings, err := forgelint.Check(forgelint.Options{RootDir: root})
	if err != nil {
		t.Fatal(err)
	}

	_, refused := reconcilergo.Generate([]byte(wrongReconcilers), reconcilergo.Options{SrcDir: filepath.Join(root, "internal", "controller", "parkingcontroller")})
	if refused == nil {
		t.Fatal("the generator accepts the wrong declaration")
	}

	lines := make([]string, 0, len(findings))

	for _, finding := range findings {
		if finding.Rule != "forge-lint-reconcilers" {
			t.Errorf("unexpected finding %+v", finding)
		}

		lines = append(lines, finding.Path+": "+finding.Message)
	}

	if got := strings.Join(lines, "\n"); got != refused.Error() {
		t.Errorf("forge-lint says\n%s\nand the generator says\n%s", got, refused)
	}
}

func TestCheckReadsTheReconcilersOnlyInACellOfReconcilerGo(t *testing.T) {
	right := strings.ReplaceAll(wrongReconcilers, "watch:", "watches:")

	for name, root := range map[string]string{
		"right declaration": goProgram(t, reconcilerCell, right),
		"another cell":      goProgram(t, "kind: hexagonal\nlanguage: rust\n", wrongReconcilers),
		"no cell":           goProgram(t, "", wrongReconcilers),
	} {
		findings, err := forgelint.Check(forgelint.Options{RootDir: root})
		if err != nil || len(findings) > 0 {
			t.Errorf("%s: %v %v", name, findings, err)
		}
	}
}

func excluding(lines string) string { return exhaustiveOnGeneratedCode + "    " + lines + "\n" }

func golangciLint(arguments ...string) string {
	text := "name: parking\nartifactStorePath: .forge/artifact-store.yaml\ntest:\n  - name: lint\n    runner: forge://generic-test-runner\n    spec:\n      command: golangci-lint\n"
	if len(arguments) > 0 {
		text += "      args:\n        - " + strings.Join(arguments, "\n        - ") + "\n"
	}

	return text
}

func TestAProgramWithAReconcilerNeedsAStageThatFindsAForgottenCase(t *testing.T) {
	right := strings.ReplaceAll(wrongReconcilers, "watch:", "watches:")
	stage := func(lines string) string {
		return "name: parking\nartifactStorePath: .forge/artifact-store.yaml\ntest:\n  - name: lint\n" + lines
	}
	program := func(argument string) string {
		return stage("    runner: forge://generic-test-runner\n    spec:\n      command: go\n      args:\n        - run\n        - github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.6.0\n        - run\n" + argument)
	}

	for name, tc := range map[string]struct {
		file, content, reason string
	}{
		"the program golangci-lint":       {"forge.yaml", program(""), ""},
		"a file of its own":               {"forge.yaml", program("        - --config=own.yaml\n"), "own.yaml"},
		"a file in the next argument":     {"forge.yaml", program("        - -c\n        - own.yaml\n"), "own.yaml"},
		"every linter":                    {".golangci.yaml", strings.ReplaceAll(exhaustiveOnGeneratedCode, "default: none\n  enable:\n    - exhaustive", "default: all"), ""},
		"no stage":                        {"forge.yaml", stage("    runner: forge://go-test\n"), "no test stage runs golangci-lint"},
		"no file":                         {".golangci.yaml", "", ".golangci.yaml is missing"},
		"another linter":                  {".golangci.yaml", strings.ReplaceAll(exhaustiveOnGeneratedCode, "- exhaustive", "- errcheck"), "does not enable the linter exhaustive"},
		"exhaustive is disabled":          {".golangci.yaml", strings.ReplaceAll(exhaustiveOnGeneratedCode, "default: none\n  enable:", "default: all\n  disable:"), "does not enable the linter exhaustive"},
		"generated code is left out":      {".golangci.yaml", strings.ReplaceAll(exhaustiveOnGeneratedCode, "  exclusions:\n    generated: disable\n", ""), "leaves out generated code"},
		"the branch default is a case":    {".golangci.yaml", exhaustiveOnGeneratedCode + "  settings:\n    exhaustive:\n      default-signifies-exhaustive: true\n", "accepts the branch default in place of a forgotten case"},
		"a file that nobody can read yet": {".golangci.yaml", "linters: [", "is no YAML"},

		"generated files are an excluded path":    {".golangci.yaml", excluding("paths:\n      - zz_generated"), "exclusions.paths leaves out internal/controller/parkingcontroller/zz_generated.parking_reconciler.go with zz_generated"},
		"the controllers are an excluded path":    {".golangci.yaml", excluding("paths:\n      - ^internal/"), "exclusions.paths leaves out"},
		"another path is excluded":                {".golangci.yaml", excluding("paths:\n      - ^third_party/"), ""},
		"only another path is included":           {".golangci.yaml", excluding("paths-except:\n      - ^cmd/"), "exclusions.paths-except leaves out"},
		"the controllers are an included path":    {".golangci.yaml", excluding("paths-except:\n      - ^internal/"), ""},
		"a path that is no regular expression":    {".golangci.yaml", excluding("paths:\n      - '('"), "is no regular expression"},
		"a rule for exhaustive":                   {".golangci.yaml", excluding("rules:\n      - path: zz_generated\n        linters:\n          - exhaustive"), "a rule of exclusions.rules leaves out the findings of exhaustive in internal/controller/parkingcontroller/zz_generated.parking_reconciler.go"},
		"a rule for exhaustive with a text":       {".golangci.yaml", excluding("rules:\n      - text: missing cases\n        linters:\n          - exhaustive"), "a rule of exclusions.rules"},
		"a rule for every linter":                 {".golangci.yaml", excluding("rules:\n      - path: controller\n        text: missing"), "a rule of exclusions.rules"},
		"a rule for all paths except one":         {".golangci.yaml", excluding("rules:\n      - path-except: ^cmd/\n        linters:\n          - exhaustive"), "a rule of exclusions.rules"},
		"a rule for another linter":               {".golangci.yaml", excluding("rules:\n      - path: zz_generated\n        linters:\n          - errcheck"), ""},
		"a rule for exhaustive in another path":   {".golangci.yaml", excluding("rules:\n      - path: ^cmd/\n        linters:\n          - exhaustive"), ""},
		"a rule that spares the controllers":      {".golangci.yaml", excluding("rules:\n      - path-except: ^internal/\n        linters:\n          - exhaustive"), ""},
		"an ignored state":                        {".golangci.yaml", exhaustiveOnGeneratedCode + "  settings:\n    exhaustive:\n      ignore-enum-members: Waiting\n", "ignore-enum-members"},
		"an ignored type":                         {".golangci.yaml", exhaustiveOnGeneratedCode + "  settings:\n    exhaustive:\n      ignore-enum-types: State\n", "ignore-enum-types"},
		"only a marked switch":                    {".golangci.yaml", exhaustiveOnGeneratedCode + "  settings:\n    exhaustive:\n      explicit-exhaustive-switch: true\n", "explicit-exhaustive-switch"},
		"only maps":                               {".golangci.yaml", exhaustiveOnGeneratedCode + "  settings:\n    exhaustive:\n      check:\n        - map\n", "checks no switch"},
		"switches and maps":                       {".golangci.yaml", exhaustiveOnGeneratedCode + "  settings:\n    exhaustive:\n      check:\n        - switch\n        - map\n", ""},
		"only new findings":                       {".golangci.yaml", exhaustiveOnGeneratedCode + "issues:\n  new-from-rev: HEAD\n", "issues.new-from-rev"},
		"a finding is no failure":                 {".golangci.yaml", exhaustiveOnGeneratedCode + "run:\n  issues-exit-code: 0\n", "run.issues-exit-code"},
		"a stage that formats":                    {"forge.yaml", golangciLint("fmt"), "the stage lint runs golangci-lint fmt"},
		"a stage without a command":               {"forge.yaml", golangciLint(), "the stage lint runs golangci-lint without run"},
		"a stage that switches the linter off":    {"forge.yaml", golangciLint("run", "--disable=exhaustive"), "the stage lint runs golangci-lint with --disable=exhaustive"},
		"a stage that checks another directory":   {"forge.yaml", golangciLint("run", "./cmd/..."), "the stage lint runs golangci-lint with ./cmd/..."},
		"a stage that names the complete program": {"forge.yaml", golangciLint("run", "./..."), ""},
	} {
		root := goProgram(t, reconcilerCell, right)
		if err := os.WriteFile(filepath.Join(root, tc.file), []byte(tc.content), 0o644); err != nil {
			t.Fatal(err)
		}

		if tc.content == "" {
			if err := os.Remove(filepath.Join(root, tc.file)); err != nil {
				t.Fatal(err)
			}
		}

		findings, err := forgelint.Check(forgelint.Options{RootDir: root})
		if err != nil {
			t.Fatal(err)
		}

		if tc.reason == "" && len(findings) > 0 {
			t.Errorf("%s: %+v", name, findings)
		}

		if tc.reason != "" && (len(findings) != 1 || findings[0].Rule != "forge-lint-missing-exhaustive" || !strings.Contains(findings[0].Message, tc.reason)) {
			t.Errorf("%s: want %q, got %+v", name, tc.reason, findings)
		}
	}
}

func TestCheckNamesAControllersFileThatIsMissing(t *testing.T) {
	_, err := forgelint.Check(forgelint.Options{RootDir: goProgram(t, reconcilerCell, "")})
	if err == nil || !strings.Contains(err.Error(), "controllers.yaml") {
		t.Fatal(err)
	}
}
