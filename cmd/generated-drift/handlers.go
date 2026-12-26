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
	"log"
	"slices"
	"strings"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/drift"
	"github.com/alexandremahdhaoui/forge/pkg/forge"
	"github.com/alexandremahdhaoui/forge/pkg/mcptypes"
	"github.com/google/uuid"
)

func Run(_ context.Context, input mcptypes.RunInput, spec *Spec) (*forge.TestReport, error) {
	startTime := time.Now()

	rootDir := "."
	if input.RootDir != "" {
		rootDir = input.RootDir
	}

	if spec != nil && spec.RootDir != "" {
		rootDir = spec.RootDir
	}

	comparison, err := buildAgain(rootDir)

	report := &forge.TestReport{
		ID:        uuid.New().String(),
		Stage:     input.Stage,
		StartTime: startTime,
		Duration:  time.Since(startTime).Seconds(),
		TestStats: forge.TestStats{Total: 1, Failed: 1},
		Status:    "failed",
	}

	if err != nil {
		report.ErrorMessage = fmt.Sprintf("checking %q for generated drift: %v", rootDir, err)

		return report, nil
	}

	log.Printf("The %s built %q again", comparison.Forge, rootDir)

	if len(comparison.Findings) > 0 {
		report.ErrorMessage = render(comparison)

		return report, nil
	}

	report.Status = "passed"
	report.TestStats = forge.TestStats{Total: 1, Passed: 1}

	return report, nil
}

func buildAgain(rootDir string) (drift.Comparison, error) {
	rebuilder, err := drift.ForgeThatRebuilds()
	if err != nil {
		return drift.Comparison{}, err
	}

	return drift.Check(drift.Options{RootDir: rootDir, Forge: rebuilder})
}

var remedies = []struct {
	Change string
	Remedy string
}{
	{drift.Rewritten, "rewritten: the generators write other bytes now. read the new ones and commit them."},
	{drift.Written, "written: the repo neither tracks nor ignores this path. add it to .gitignore, or commit it."},
	{drift.Removed, "removed: the generators no longer write this path. drop it from git."},
}

func render(comparison drift.Comparison) string {
	var details strings.Builder

	findings := comparison.Findings

	fmt.Fprintf(&details, "a build changed %d file(s) git tracks or does not ignore. the %s ran this build\n\n",
		len(findings), comparison.Forge)

	for _, finding := range findings {
		fmt.Fprintf(&details, "  - %s: %s\n", finding.Path, finding.Change)
	}

	details.WriteString("\nthis run already wrote them, so they sit in the tree now.\n")

	for _, one := range remedies {
		if !slices.ContainsFunc(findings, func(f drift.Finding) bool { return f.Change == one.Change }) {
			continue
		}

		fmt.Fprintf(&details, "  %s\n", one.Remedy)
	}

	return details.String()
}
