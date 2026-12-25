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

func hasRule(findings []forgelint.Finding, rule string) bool {
	for _, f := range findings {
		if f.Rule == rule {
			return true
		}
	}
	return false
}

func TestCheckReturnsZeroFindingsOnACleanForgeYAML(t *testing.T) {
	findings, err := forgelint.Check(forgelint.Options{RootDir: "testdata/clean"})
	if err != nil {
		t.Fatalf("checking: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("expected zero findings, got %+v", findings)
	}
}

func TestCheckFlagsAGoSchemeEngineURI(t *testing.T) {
	findings, err := forgelint.Check(forgelint.Options{RootDir: "testdata/go-uri"})
	if err != nil {
		t.Fatalf("checking: %v", err)
	}
	if !hasRule(findings, "forge-lint-go-uri") {
		t.Fatalf("expected a forge-lint-go-uri finding, got %+v", findings)
	}
}

func TestCheckFlagsAShCommandReferencingAMissingHackScript(t *testing.T) {
	findings, err := forgelint.Check(forgelint.Options{RootDir: "testdata/missing-hack-script"})
	if err != nil {
		t.Fatalf("checking: %v", err)
	}
	if !hasRule(findings, "forge-lint-missing-hack-script") {
		t.Fatalf("expected a forge-lint-missing-hack-script finding, got %+v", findings)
	}
}

func TestCheckFlagsATestStageNamedUnitWithNoRunner(t *testing.T) {
	findings, err := forgelint.Check(forgelint.Options{RootDir: "testdata/unit-no-runner"})
	if err != nil {
		t.Fatalf("checking: %v", err)
	}
	if !hasRule(findings, "forge-lint-unit-stage-missing-runner") {
		t.Fatalf("expected a forge-lint-unit-stage-missing-runner finding, got %+v", findings)
	}
}

func TestCheckFlagsAMissingArtifactStorePath(t *testing.T) {
	findings, err := forgelint.Check(forgelint.Options{RootDir: "testdata/missing-artifact-store"})
	if err != nil {
		t.Fatalf("checking: %v", err)
	}
	if !hasRule(findings, "forge-lint-missing-artifact-store-path") {
		t.Fatalf("expected a forge-lint-missing-artifact-store-path finding, got %+v", findings)
	}
}

func TestCheckFlagsARustRepoUsingGoBuild(t *testing.T) {
	findings, err := forgelint.Check(forgelint.Options{RootDir: "testdata/rust-go-build"})
	if err != nil {
		t.Fatalf("checking: %v", err)
	}
	if !hasRule(findings, "forge-lint-rust-uses-go-build") {
		t.Fatalf("expected a forge-lint-rust-uses-go-build finding, got %+v", findings)
	}
}

func TestCheckFlagsAnEngineURIWithoutForgeOrAliasScheme(t *testing.T) {
	findings, err := forgelint.Check(forgelint.Options{RootDir: "testdata/unknown-scheme"})
	if err != nil {
		t.Fatalf("checking: %v", err)
	}
	if !hasRule(findings, "forge-lint-unknown-scheme") {
		t.Fatalf("expected a forge-lint-unknown-scheme finding, got %+v", findings)
	}
}

func TestCheckResolvesASingleHackTokenInsideAShDashCArgumentAgainstASiblingRepo(t *testing.T) {
	findings, err := forgelint.Check(forgelint.Options{RootDir: "testdata/resolve-spec-sibling/rootDir"})
	if err != nil {
		t.Fatalf("checking: %v", err)
	}
	if hasRule(findings, "forge-lint-missing-hack-script") {
		t.Fatalf("expected the sibling hack/resolve-spec.sh to resolve and pass, got %+v", findings)
	}
}

func TestACrateWithLayersNeedsAStageThatRunsTheLayerCheckAndAStageThatRunsGoldenpathLint(t *testing.T) {
	for engine, rule := range map[string]string{
		"layer-check":     "forge-lint-missing-layer-check",
		"goldenpath-lint": "forge-lint-missing-goldenpath",
	} {
		t.Run(engine, func(t *testing.T) { checkThatACrateNeedsAStageWith(t, engine, rule) })
	}
}

func checkThatACrateNeedsAStageWith(t *testing.T, engine, rule string) {
	t.Helper()

	const (
		layerless = "[package]\nname = \"hello\"\nversion = \"0.1.0\"\nedition = \"2021\"\n"
		layered   = layerless + "\n[features]\nlayer-port = []\n"
		compact   = layerless + "\n[features]\nlayer-port=[]\n"
		commented = layerless + "\ndescription = \"\"\"\nlayer-port = []\n\"\"\"\n"
		stageless = "name: hello\nartifactStorePath: .forge/artifact-store.yaml\n"
		staged    = stageless + "test:\n  - name: layers\n    runner: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/"
		aliased   = stageless + "test:\n  - name: layers\n    runner: alias://layers\nengines:\n  - alias: layers\n"
		composed  = aliased + "    type: test-runner\n    testRunner:\n      - engine: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/"
	)

	tests := []struct {
		name     string
		manifest string
		forge    string
		refused  bool
	}{
		{name: "a crate with layers and no stage is refused", manifest: layered, forge: stageless, refused: true},
		{name: "a crate with layers and the stage passes", manifest: layered, forge: staged + engine + "\n"},
		{name: "a crate with layers and a stage of another engine is refused", manifest: layered, forge: staged + "no-comment-lint\n", refused: true},
		{name: "a crate without layers needs no stage", manifest: layerless, forge: stageless},
		{name: "a crate that writes its features without spaces is refused", manifest: compact, forge: stageless, refused: true},
		{name: "a crate that names a feature inside a string has no layers", manifest: commented, forge: stageless},
		{name: "a stage behind an alias that composes the engine passes", manifest: layered, forge: composed + engine + "\n"},
		{name: "a stage behind an alias that composes another engine is refused", manifest: layered, forge: composed + "no-comment-lint\n", refused: true},
		{name: "a stage behind an alias that names the engine passes", manifest: layered, forge: strings.Replace(aliased, "alias://", "forge://", 1) + "    engine: ../forge-dev-codegen/cmd/" + engine + "\n"},
		{name: "a stage behind an alias that no engine declares is refused", manifest: layered, forge: stageless + "test:\n  - name: layers\n    runner: alias://" + engine + "\n", refused: true},
		{name: "a stage behind an alias that names itself is refused", manifest: layered, forge: aliased + "    engine: alias://layers\n", refused: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.Mkdir(filepath.Join(root, "src"), 0o755); err != nil {
				t.Fatal(err)
			}

			for name, content := range map[string]string{"Cargo.toml": test.manifest, "forge.yaml": test.forge, "src/lib.rs": ""} {
				if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			findings, err := forgelint.Check(forgelint.Options{RootDir: root})
			if err != nil {
				t.Fatalf("checking: %v", err)
			}
			if hasRule(findings, rule) != test.refused {
				t.Fatalf("refused must be %v, got %+v", test.refused, findings)
			}
		})
	}
}

func TestACleanRustRepoCarriesNoFinding(t *testing.T) {
	findings, err := forgelint.Check(forgelint.Options{RootDir: "testdata/rust-clean"})
	if err != nil {
		t.Fatalf("checking: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("expected zero findings, got %+v", findings)
	}
}

func TestCheckReturnsAnErrorWhenForgeYAMLIsMissing(t *testing.T) {
	_, err := forgelint.Check(forgelint.Options{RootDir: "testdata/does-not-exist"})
	if err == nil {
		t.Fatalf("expected an error for a missing forge.yaml")
	}
}
