package main

import (
	"context"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge/pkg/mcptypes"
)

func TestRunFailsAndNamesTheMissingFeatureForACrateWithoutLayers(t *testing.T) {
	report, err := Run(context.Background(), mcptypes.RunInput{Stage: "layers"}, &Spec{
		RootDir: "../../internal/forgelint/testdata/rust-clean",
	})
	if err != nil {
		t.Fatalf("running: %v", err)
	}

	if report.Status != "failed" || !strings.Contains(report.ErrorMessage, "names no feature layer-port") {
		t.Fatalf("got %q: %s", report.Status, report.ErrorMessage)
	}
}
