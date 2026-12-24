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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge/pkg/mcptypes"
)

func TestRunReportsTheFileTheLineAndTheWrongName(t *testing.T) {
	root := t.TempDir()
	skill := filepath.Join(root, "skills", "code", "SKILL.md")

	if err := os.MkdirAll(filepath.Dir(skill), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(skill, []byte("# Code\n\nThe engine `rest-rusty` and the engine `other-tool`.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	report, err := Run(context.Background(), mcptypes.RunInput{Stage: "skills"}, &Spec{RootDir: root, NamesOfOtherRepositories: []string{"other-tool"}})
	if err != nil {
		t.Fatal(err)
	}

	if report.Status != "failed" || !strings.Contains(report.ErrorMessage, "skills/code/SKILL.md:3: rest-rusty is no engine") || strings.Contains(report.ErrorMessage, "other-tool") {
		t.Fatalf("got %s: %s", report.Status, report.ErrorMessage)
	}
}

func TestRunFailsForADirectoryWithoutSkills(t *testing.T) {
	report, err := Run(context.Background(), mcptypes.RunInput{Stage: "skills"}, &Spec{RootDir: t.TempDir()})
	if err != nil || report.Status != "failed" || !strings.Contains(report.ErrorMessage, "holds no skills/NAME/SKILL.md") {
		t.Fatalf("got %+v, %v", report, err)
	}
}
