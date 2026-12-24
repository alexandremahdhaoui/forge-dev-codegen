// Copyright 2024 Alexandre Mahdhaoui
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

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/skilllint"
	"github.com/alexandremahdhaoui/forge/pkg/forge"
	"github.com/alexandremahdhaoui/forge/pkg/mcptypes"
	"github.com/google/uuid"
)

func Run(_ context.Context, input mcptypes.RunInput, spec *Spec) (*forge.TestReport, error) {
	startTime := time.Now()
	options := skilllint.Options{RootDir: "."}

	if input.RootDir != "" {
		options.RootDir = input.RootDir
	}

	if spec != nil {
		options.NamesOfOtherRepositories = spec.NamesOfOtherRepositories

		if spec.RootDir != "" {
			options.RootDir = spec.RootDir
		}
	}

	findings, err := skilllint.Check(options)

	report := &forge.TestReport{
		ID:        uuid.New().String(),
		Stage:     input.Stage,
		Status:    "passed",
		StartTime: startTime,
		Duration:  time.Since(startTime).Seconds(),
		TestStats: forge.TestStats{Total: 1, Passed: 1},
	}

	if err == nil && len(findings) == 0 {
		return report, nil
	}

	report.Status = "failed"
	report.TestStats = forge.TestStats{Total: 1, Failed: 1}

	if err != nil {
		report.ErrorMessage = fmt.Sprintf("checking the skills of %q: %v", options.RootDir, err)

		return report, nil
	}

	var details strings.Builder

	fmt.Fprintf(&details, "%d names of the skills do not exist or are missing\n\n", len(findings))

	for _, finding := range findings {
		fmt.Fprintf(&details, "%s:%d: %s\n", finding.Path, finding.Line, finding.Message)
	}

	report.ErrorMessage = details.String()

	return report, nil
}
