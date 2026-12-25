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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge/pkg/mcptypes"
)

func specWith(binary string) map[string]any {
	return map[string]any{
		"cases":     "demo/memo/e2e/cases.yaml",
		"binary":    binary,
		"stepLimit": map[string]any{"default": "60s"},
		"expect":    map[string]any{"default": map[string]any{"exit": 0, "stdout": "", "stderr": "", "mode": "644"}},
	}
}

func inputWith(spec map[string]any) mcptypes.RunInput {
	input := mcptypes.RunInput{Stage: "e2e", Spec: spec}
	input.RootDir = "../.."

	return input
}

func TestTheReportCountsTheCasesAndNamesEachFailedOne(t *testing.T) {
	tool := filepath.Join(t.TempDir(), "memo")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\necho 'water the plants'\n"), 0o755); err != nil {
		t.Fatalf("writing the tool: %v", err)
	}

	spec, err := FromMap(specWith(tool))
	if err != nil {
		t.Fatalf("reading the spec: %v", err)
	}

	report, err := Run(context.Background(), inputWith(specWith(tool)), spec)
	if err != nil {
		t.Fatalf("running the cases: %v", err)
	}

	stats := report.TestStats
	if report.Status != "failed" || stats.Passed != 1 || stats.Failed != stats.Total-1 {
		t.Errorf("the report is %+v", report)
	}

	if !strings.Contains(report.ErrorMessage, "FAILED  show_refuses_an_unknown_title\n  the exit code is 0, the case expects 1\n") {
		t.Errorf("the report names no reason\n%s", report.ErrorMessage)
	}

	if strings.Contains(report.ErrorMessage, "show_takes_a_flag_of_the_whole_tool_before_the_command") {
		t.Errorf("the report names a case that passed\n%s", report.ErrorMessage)
	}
}

func TestAStageWithoutItsProgramFailsWithTheReason(t *testing.T) {
	spec, err := FromMap(specWith("build/nowhere"))
	if err != nil {
		t.Fatalf("reading the spec: %v", err)
	}

	report, err := Run(context.Background(), inputWith(specWith("build/nowhere")), spec)
	if err != nil {
		t.Fatalf("running the cases: %v", err)
	}

	if report.Status != "failed" || !strings.HasSuffix(report.ErrorMessage, "build/nowhere is missing, build the tool first") {
		t.Errorf("the report is %+v", report)
	}
}

func TestAMissingDefaultIsRefusedByName(t *testing.T) {
	for _, key := range []string{"exit", "stdout", "stderr", "mode"} {
		spec := specWith("memo")
		expected, _ := spec["expect"].(map[string]any)["default"].(map[string]any)
		delete(expected, key)

		if _, err := wrapTestRunnerFunc(Run)(context.Background(), inputWith(spec)); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("a stage without %s gives %v", key, err)
		}
	}
}
