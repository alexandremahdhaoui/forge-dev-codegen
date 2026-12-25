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
		"forge.yaml":       "name: parking\nartifactStorePath: .forge/artifact-store.yaml\n",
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

func TestCheckNamesAControllersFileThatIsMissing(t *testing.T) {
	_, err := forgelint.Check(forgelint.Options{RootDir: goProgram(t, reconcilerCell, "")})
	if err == nil || !strings.Contains(err.Error(), "controllers.yaml") {
		t.Fatal(err)
	}
}
