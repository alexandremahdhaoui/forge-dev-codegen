package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layercheck"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
	"github.com/alexandremahdhaoui/forge/pkg/forge"
	"github.com/alexandremahdhaoui/forge/pkg/mcptypes"
	"github.com/google/uuid"
)

func Run(ctx context.Context, input mcptypes.RunInput, spec *Spec) (*forge.TestReport, error) {
	startTime := time.Now()

	rootDir := "."
	if input.RootDir != "" {
		rootDir = input.RootDir
	}

	if spec != nil && spec.RootDir != "" {
		rootDir = spec.RootDir
	}

	failures, err := layercheck.Check(ctx, rootDir)
	total := len(rustlayers.Runs)

	report := &forge.TestReport{
		ID:        uuid.New().String(),
		Stage:     input.Stage,
		Status:    "passed",
		StartTime: startTime,
		Duration:  time.Since(startTime).Seconds(),
		TestStats: forge.TestStats{Total: total, Passed: total - len(failures), Failed: len(failures)},
	}

	if err != nil {
		report.Status = "failed"
		report.TestStats = forge.TestStats{Total: total, Failed: total}
		report.ErrorMessage = fmt.Sprintf("checking the layers of %q: %v", rootDir, err)

		return report, nil
	}

	if len(failures) > 0 {
		var details strings.Builder
		for _, failure := range failures {
			fmt.Fprintf(&details, "the crate does not compile with %s\n\n%s\n", failure.Run, failure.Output)
		}

		report.Status = "failed"
		report.ErrorMessage = details.String()
	}

	return report, nil
}
