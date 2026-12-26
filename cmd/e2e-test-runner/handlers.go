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
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/caserun"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/livecall"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
	"github.com/alexandremahdhaoui/forge/pkg/forge"
	"github.com/alexandremahdhaoui/forge/pkg/mcptypes"
)

func Run(ctx context.Context, input mcptypes.RunInput, spec *Spec) (*forge.TestReport, error) {
	started := time.Now()
	results, err := play(ctx, input, spec)

	report := &forge.TestReport{
		ID:        uuid.New().String(),
		Stage:     input.Stage,
		StartTime: started,
		Duration:  time.Since(started).Seconds(),
		Status:    "passed",
	}

	if err != nil {
		report.Status = "failed"
		report.TestStats = forge.TestStats{Total: 1, Failed: 1}
		report.ErrorMessage = fmt.Sprintf("no result of the cases: %v", err)

		return report, nil
	}

	report.TestStats = statsOf(results)

	if report.TestStats.Failed > 0 {
		report.Status = "failed"
		report.ErrorMessage = rendered(results)
	}

	return report, nil
}

func play(ctx context.Context, input mcptypes.RunInput, spec *Spec) ([]caserun.Result, error) {
	stage, err := stageOf(input.RootDir, spec, nil)
	if err != nil {
		return nil, err
	}

	return stage.Play(ctx, input.TestenvEnv)
}

func stageOf(rootDir string, spec *Spec, unsaved []byte) (caserun.Stage, error) {
	targets := map[string]livecall.Declared{}
	for name, target := range spec.Targets {
		targets[name] = livecall.Declared{Document: target.Document, TLS: target.Tls}
	}

	return caserun.Read(caserun.Options{
		RootDir:     rootDir,
		Cases:       spec.Cases,
		Unsaved:     unsaved,
		Binary:      spec.Binary,
		StepLimit:   spec.StepLimit.Default,
		RepeatPause: spec.RepeatPause.Default,
		Targets:     targets,
		Defaults: vectorcase.Defaults{
			Exit:   spec.Expect.Default.Exit,
			Stdout: spec.Expect.Default.Stdout,
			Stderr: spec.Expect.Default.Stderr,
			Mode:   spec.Expect.Default.Mode,
		},
	})
}

func statsOf(results []caserun.Result) forge.TestStats {
	stats := forge.TestStats{Total: len(results)}

	for _, result := range results {
		if len(result.Reasons) > 0 {
			stats.Failed++
		} else {
			stats.Passed++
		}
	}

	return stats
}

func rendered(results []caserun.Result) string {
	var text strings.Builder

	for _, result := range results {
		if len(result.Reasons) == 0 {
			continue
		}

		fmt.Fprintf(&text, "FAILED  %s\n%s\n", result.Case, strings.Join(result.Reasons, "\n"))
	}

	fmt.Fprintf(&text, "%d cases, %d failed\n", len(results), statsOf(results).Failed)

	return text.String()
}
