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
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/drift"
)

func renderFindings(findings []drift.Finding) string {
	return render(drift.Comparison{Findings: findings})
}

func TestTheReportNamesTheForgeThatRanTheBuildWithItsPathAndItsVersion(t *testing.T) {
	rendered := render(drift.Comparison{
		Findings: []drift.Finding{{Path: "docs/list.yaml", Change: drift.Rewritten}},
		Forge:    drift.Forge{Argv: []string{"/opt/bin/forge"}, Source: "path", Version: "v0.62.0"},
	})

	if !strings.Contains(rendered, `the path forge "/opt/bin/forge" v0.62.0 ran this build`) {
		t.Fatalf("expected the forge, its path and its version, got %q", rendered)
	}
}

func TestTheReportSaysTheRunAlreadyWroteTheFilesItNames(t *testing.T) {
	rendered := renderFindings([]drift.Finding{{Path: "src/zz_generated.rs", Change: drift.Rewritten}})

	if !strings.Contains(rendered, "src/zz_generated.rs: rewritten") {
		t.Fatalf("expected the path and the change, got %q", rendered)
	}

	if !strings.Contains(rendered, "sit in the tree now") {
		t.Fatalf("expected the report to say the files are already written, got %q", rendered)
	}
}

func TestTheReportTellsAWrittenFileToGoIntoGitignoreAndNotIntoACommitAlone(t *testing.T) {
	rendered := renderFindings([]drift.Finding{{Path: "build/probe", Change: drift.Written}})

	if !strings.Contains(rendered, "add it to .gitignore") {
		t.Fatalf("expected the gitignore remedy, got %q", rendered)
	}

	if strings.Contains(rendered, "the generators write other bytes now") {
		t.Fatalf("expected no rewritten remedy for a written file, got %q", rendered)
	}

	if strings.Contains(rendered, "drop it from git") {
		t.Fatalf("expected no removed remedy for a written file, got %q", rendered)
	}
}

func TestTheReportGivesEachChangeItsOwnRemedyInOneOrder(t *testing.T) {
	rendered := renderFindings([]drift.Finding{
		{Path: "a", Change: drift.Written},
		{Path: "b", Change: drift.Removed},
		{Path: "c", Change: drift.Rewritten},
	})

	order := []string{
		"the generators write other bytes now",
		"add it to .gitignore",
		"drop it from git",
	}

	at := 0

	for _, want := range order {
		found := strings.Index(rendered[at:], want)
		if found < 0 {
			t.Fatalf("expected %q after position %d, got %q", want, at, rendered)
		}

		at += found
	}
}
