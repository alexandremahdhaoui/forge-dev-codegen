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

package vectorsrust

import (
	_ "embed"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

//go:embed editor.rs.tmpl
var editorText string

func hasAnEditor(cases []vectorcase.Case) bool {
	return slices.ContainsFunc(cases, func(c vectorcase.Case) bool { return len(c.Editor) > 0 })
}

func checkCratesOfTheEditor(crateDir string, cases []vectorcase.Case) error {
	if !hasAnEditor(cases) {
		return nil
	}

	return portkinds.CheckCratesOf(crateDir, "a case with the key editor", []string{"serde_json"})
}

func titleOf(s vectorcase.Step) string {
	switch s.Action {
	case vectorcase.ActionComplete, vectorcase.ActionJump:
		return configgen.Quote(fmt.Sprintf("%s %d:%d", s.Action, s.Line, s.Column))
	case vectorcase.ActionAct:
		return configgen.Quote(s.Action + " " + s.Name)
	default:
		return configgen.Quote(s.Action)
	}
}

func actionOf(s vectorcase.Step) string {
	switch s.Action {
	case vectorcase.ActionOpen:
		return "Action::Open"
	case vectorcase.ActionChange:
		return "Action::Change(" + configgen.Quote(s.Text) + ")"
	case vectorcase.ActionSave:
		return "Action::Save"
	case vectorcase.ActionComplete:
		return fmt.Sprintf("Action::Complete(%d, %d)", s.Line, s.Column)
	case vectorcase.ActionJump:
		return fmt.Sprintf("Action::Jump(%d, %d)", s.Line, s.Column)
	default:
		return "Action::Act(" + configgen.Quote(s.Name) + ")"
	}
}

func answerOf(s vectorcase.Step) []string {
	switch {
	case s.Opens != "":
		return []string{"opens " + s.Opens}
	case s.Message != "":
		return []string{"message " + s.Message}
	default:
		return slices.Concat(s.Offers, s.Targets)
	}
}

func textsOf(texts []string) string {
	quoted := make([]string, 0, len(texts))
	for _, text := range texts {
		quoted = append(quoted, configgen.Quote(text))
	}

	return "&[" + strings.Join(quoted, ", ") + "]"
}

func findingsOf(s vectorcase.Step) string {
	if s.Findings == nil {
		return "None"
	}

	return "Some(" + textsOf(s.Findings) + ")"
}

func otherFindingsOf(s vectorcase.Step) string {
	entries := make([]string, 0, len(s.OtherFindings))
	for _, path := range slices.Sorted(maps.Keys(s.OtherFindings)) {
		entries = append(entries, "("+configgen.Quote(path)+", "+textsOf(s.OtherFindings[path])+")")
	}

	return "&[" + strings.Join(entries, ", ") + "]"
}
