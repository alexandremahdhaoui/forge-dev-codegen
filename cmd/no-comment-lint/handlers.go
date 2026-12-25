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

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/nocomment"
	"github.com/alexandremahdhaoui/forge/pkg/forge"
	"github.com/alexandremahdhaoui/forge/pkg/mcptypes"
	"github.com/google/uuid"
)

func Run(_ context.Context, input mcptypes.RunInput, spec *Spec) (*forge.TestReport, error) {
	startTime := time.Now()

	rootDir := "."
	if spec != nil && spec.RootDir != "" {
		rootDir = spec.RootDir
	} else if input.RootDir != "" {
		rootDir = input.RootDir
	}

	opts := nocomment.Options{RootDir: rootDir}
	if spec != nil {
		opts.Languages = spec.Languages
		opts.Exclude = spec.Exclude
	}

	findings, err := nocomment.Scan(opts)
	duration := time.Since(startTime).Seconds()

	report := &forge.TestReport{
		ID:        uuid.New().String(),
		Stage:     input.Stage,
		StartTime: startTime,
		Duration:  duration,
	}

	if err != nil {
		report.Status = "failed"
		report.ErrorMessage = fmt.Sprintf("scanning %q for comments: %v", rootDir, err)
		return report, nil
	}

	report.TestStats = forge.TestStats{
		Total:  1,
		Passed: 1,
	}

	if len(findings) > 0 {
		report.Status = "failed"
		report.TestStats = forge.TestStats{Total: 1, Failed: 1}

		var details strings.Builder
		fmt.Fprintf(&details, "Found %d comment(s) outside their allowed exemptions\n\n", len(findings))
		for _, f := range findings {
			fmt.Fprintf(&details, "  - %s:%d: %s\n", f.File, f.Line, f.Text)
		}
		report.ErrorMessage = details.String()
		return report, nil
	}

	report.Status = "passed"
	return report, nil
}
