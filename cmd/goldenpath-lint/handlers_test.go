package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge/pkg/mcptypes"
)

func TestRunFailsAndReportsTheFindingTextForADriverThatImportsAnAdapter(t *testing.T) {
	report, err := Run(context.Background(), mcptypes.RunInput{Stage: "unit"}, &Spec{
		Layout:  "go",
		RootDir: "../../internal/goldenpath/testdata/go-driver-imports-adapter",
	})
	if err != nil {
		t.Fatalf("running: %v", err)
	}
	if report.Status != "failed" {
		t.Fatalf("expected status failed, got %q", report.Status)
	}
	if !strings.Contains(report.ErrorMessage, "go-driver-imports-adapter") {
		t.Fatalf("expected the error message to name the finding, got %q", report.ErrorMessage)
	}
}

func TestRunHandsTheCratesOfEveryLayerToTheCheck(t *testing.T) {
	root := filepath.Join(t.TempDir(), "hello")
	if err := os.CopyFS(root, os.DirFS("../../internal/goldenpath/testdata/rust-clean")); err != nil {
		t.Fatal(err)
	}

	manifest := filepath.Join(root, "Cargo.toml")

	content, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}

	changed := strings.Replace(string(content), "[dependencies]\n", "[dependencies]\nregex = \"1\"\n", 1)
	if err := os.WriteFile(manifest, []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}

	for want, crates := range map[string][]string{"failed": nil, "passed": {"regex"}} {
		report, err := Run(context.Background(), mcptypes.RunInput{Stage: "goldenpath"}, &Spec{
			Layout:             "rust",
			RootDir:            root,
			CratesOfEveryLayer: crates,
		})
		if err != nil {
			t.Fatalf("running: %v", err)
		}

		if report.Status != want {
			t.Errorf("with the crates %q the status must be %s, got %s: %s", crates, want, report.Status, report.ErrorMessage)
		}
	}
}

func TestRunPassesOnACleanGoLayout(t *testing.T) {
	report, err := Run(context.Background(), mcptypes.RunInput{Stage: "unit"}, &Spec{
		Layout:  "go",
		RootDir: "../../internal/goldenpath/testdata/go-clean",
	})
	if err != nil {
		t.Fatalf("running: %v", err)
	}
	if report.Status != "passed" {
		t.Fatalf("expected status passed, got %q: %s", report.Status, report.ErrorMessage)
	}
}
