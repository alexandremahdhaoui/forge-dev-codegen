package forgelint_test

import (
	"os"
	"path/filepath"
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

func TestACrateWithLayersNeedsAStageThatRunsTheLayerCheck(t *testing.T) {
	const (
		layered   = "[features]\nlayer-port = []\n"
		stageless = "name: hello\nartifactStorePath: .forge/artifact-store.yaml\n"
		staged    = stageless + "test:\n  - name: layers\n    runner: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/layer-check\n"
	)

	tests := []struct {
		name     string
		manifest string
		forge    string
		refused  bool
	}{
		{name: "a crate with layers and no stage is refused", manifest: layered, forge: stageless, refused: true},
		{name: "a crate with layers and the stage passes", manifest: layered, forge: staged},
		{name: "a crate without layers needs no stage", manifest: "[package]\n", forge: stageless},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			for name, content := range map[string]string{"Cargo.toml": test.manifest, "forge.yaml": test.forge} {
				if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			findings, err := forgelint.Check(forgelint.Options{RootDir: root})
			if err != nil {
				t.Fatalf("checking: %v", err)
			}
			if hasRule(findings, "forge-lint-missing-layer-check") != test.refused {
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
