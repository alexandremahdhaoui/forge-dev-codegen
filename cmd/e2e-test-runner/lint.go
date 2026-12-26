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
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge/pkg/documentcontroller"
	"github.com/alexandremahdhaoui/forge/pkg/documenttypes"
)

type mistake struct {
	Document string        `json:"document"`
	Message  string        `json:"message"`
	Path     []interface{} `json:"path,omitempty"`
}

type cellOfTheCases struct{ SrcDir string }

var lineOfMessage = regexp.MustCompile(`\bline ([1-9]\d{0,8})\b`)

func NewHandlers() Handlers { return Handlers{Lint: lint} }

func isSameFile(one, other string) bool {
	if filepath.Clean(one) == filepath.Clean(other) {
		return true
	}

	first, errOfOne := os.Stat(one)
	second, errOfOther := os.Stat(other)

	return errOfOne == nil && errOfOther == nil && os.SameFile(first, second)
}

func lint(ctx context.Context, input LintInput, spec *Spec) (*LintOutput, error) {
	cases := spec.Cases
	if !filepath.IsAbs(cases) {
		cases = filepath.Join(input.RootDir, cases)
	}

	text := []byte(input.Text)

	var err error
	if !isSameFile(input.Path, cases) {
		if text, err = os.ReadFile(cases); err != nil {
			return nil, fmt.Errorf("reading the cases: %w", err)
		}
	}

	var mistakes []mistake

	read := func(cellOfTheCases) (*[]mistake, error) {
		_, err := stageOf(input.RootDir, spec, text)

		return nil, err
	}
	keep := func(found []mistake) *[]mistake {
		mistakes = found

		return nil
	}

	directory := filepath.Dir(cases)
	if _, err := refusal.Handler(refusal.Wiring, read, keep)(ctx, cellOfTheCases{SrcDir: directory}); err != nil {
		mistakes = []mistake{{Document: refusal.Wiring, Message: err.Error()}}
	}

	output := &LintOutput{Findings: []Finding{}}

	for _, m := range mistakes {
		file, content, name := cases, text, spec.Cases

		if m.Document != refusal.Wiring {
			file, name = filepath.Join(directory, m.Document), filepath.Base(m.Document)
			if content, err = os.ReadFile(file); err != nil {
				return nil, fmt.Errorf("reading the file of a mistake: %w", err)
			}
		}

		found := documentcontroller.FindingAt(file, string(content), documenttypes.RuleRefused, m.Message, m.Path...)
		isAboutThisFile := len(m.Path) == 0 && strings.HasPrefix(m.Message, "reading "+name+": ")
		if line := lineOfMessage.FindStringSubmatch(m.Message); isAboutThisFile && line != nil {
			found.Line, _ = strconv.Atoi(line[1])
			found.Column, found.EndColumn = 1, 1
		}

		output.Findings = append(output.Findings, Finding{
			Path: found.Path, Line: found.Line, Column: found.Column, EndColumn: found.EndColumn, Rule: string(found.Rule), Message: found.Message,
		})
	}

	return output, nil
}
