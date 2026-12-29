// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package forgelint

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/apidocument"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/enginealias"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/livecall"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type liveStage struct {
	path    string
	targets livecall.Targets
	cases   []vectorcase.Case
}

func checkAnswers(rootDir string, cfg forgeConfig) ([]Finding, error) {
	stages, documents := []liveStage{}, []livecall.Target{}

	for _, stage := range cfg.Test {
		if !enginealias.Runs(engineOfTheCases, stage.Runner, cfg.Engines) || stage.Spec["targets"] == nil {
			continue
		}

		live, err := liveStageOf(rootDir, stage)
		if err != nil {
			return nil, fmt.Errorf("the stage %s: %w", stage.Name, err)
		}

		stages = append(stages, live)

		for _, target := range live.targets {
			if !slices.ContainsFunc(documents, func(known livecall.Target) bool { return known.Document == target.Document }) {
				documents = append(documents, target)
			}
		}
	}

	findings := []Finding{}

	for _, document := range documents {
		for _, o := range document.Operations() {
			findings = append(findings, missingAnswers(document.Document, o, stages)...)
		}
	}

	return findings, nil
}

func liveStageOf(rootDir string, stage entry) (liveStage, error) {
	raw, err := yaml.Marshal(stage.Spec)
	if err != nil {
		return liveStage{}, fmt.Errorf("reading spec: %w", err)
	}

	var spec struct {
		Cases   string                       `json:"cases"`
		Targets map[string]livecall.Declared `json:"targets"`
	}
	if err := yaml12.Decode(raw, &spec); err != nil {
		return liveStage{}, fmt.Errorf("reading spec: %w", err)
	}

	defaults, err := defaultsOfAStage(stage)
	if err != nil {
		return liveStage{}, err
	}

	path := filepath.Join(rootDir, spec.Cases)

	tool, err := vectorcase.ToolOfAStage(filepath.Dir(filepath.Dir(path)))
	if err != nil {
		return liveStage{}, err
	}

	doc, err := os.ReadFile(path)
	if err != nil {
		return liveStage{}, fmt.Errorf("reading the cases: %w", err)
	}

	live := liveStage{path: spec.Cases}

	if live.cases, err = defaults.Read(doc, tool); err != nil {
		return liveStage{}, fmt.Errorf("reading %s: %w", spec.Cases, err)
	}

	if live.targets, err = livecall.Read(rootDir, spec.Targets); err != nil {
		return liveStage{}, err
	}

	if err := live.targets.Check(live.cases); err != nil {
		return liveStage{}, fmt.Errorf("reading %s: %w", spec.Cases, err)
	}

	return live, nil
}

type use struct {
	stage liveStage
	story string
	step  vectorcase.StoryStep
}

func usesOf(document string, o apidocument.Operation, stages []liveStage) []use {
	uses := []use{}

	for _, stage := range stages {
		for _, c := range stage.cases {
			for _, step := range slices.Concat(c.Steps, c.Cleanup) {
				if step.Call == nil || step.Call.Operation != o.Name {
					continue
				}

				if target, _, err := stage.targets.Of(step.Call); err == nil && target.Document == document {
					uses = append(uses, use{stage: stage, story: c.Name, step: step})
				}
			}
		}
	}

	return uses
}

func missingAnswers(document string, o apidocument.Operation, stages []liveStage) []Finding {
	uses := usesOf(document, o, stages)
	findings := []Finding{}

	for _, answer := range o.Answers {
		proves := func(u use) bool {
			given, _ := o.AnswerOf(u.step.Call.Status)

			return given.Status == answer.Status
		}

		if slices.ContainsFunc(uses, proves) {
			continue
		}

		findings = append(findings, Finding{
			Rule: "forge-lint-answer-missing",
			Path: fmt.Sprintf("%s:%d:%d", document, answer.Line, answer.Column),
			Message: fmt.Sprintf("no step proves the answer %s of the operation %s\n    Only a call to the real server shows that the server gives this answer.\n    %s",
				answer.Status, o.Name, proposal(document, o, answer, uses, stages)),
		})
	}

	return findings
}

func proposal(document string, o apidocument.Operation, answer apidocument.Answer, uses []use, stages []liveStage) string {
	marks := "replace every " + vectorcase.OpenPart("...")

	if len(uses) > 0 {
		last := uses[0]

		for _, u := range uses {
			if u.story == last.story && u.stage.path == last.stage.path {
				last = u
			}
		}

		return fmt.Sprintf("Add this step to the story %s in %s after the step at line %d, and %s:\n\n%s",
			last.story, last.stage.path, last.step.Line, marks, exampleStep(document, o, answer, last.stage))
	}

	at := slices.IndexFunc(stages, func(stage liveStage) bool {
		return slices.ContainsFunc(stage.targets, func(target livecall.Target) bool { return target.Document == document })
	})

	return fmt.Sprintf("No story uses the operation. Add this case to %s, and %s:\n\n%s_answers_%s:\n  steps:\n%s",
		stages[at].path, marks, rustname.Snake(o.Name), strings.ToLower(answer.Status), exampleStep(document, o, answer, stages[at]))
}

func exampleStep(document string, o apidocument.Operation, answer apidocument.Answer, stage liveStage) string {
	lines := []string{"    - call: " + o.Name}

	if _, _, err := stage.targets.Of(&vectorcase.Call{Operation: o.Name}); err != nil {
		at := slices.IndexFunc(stage.targets, func(target livecall.Target) bool { return target.Document == document })
		lines = append(lines, "      at: "+stage.targets[at].Name)
	}

	inputs := []string{}

	for _, parameter := range o.Parameters {
		if parameter.In == "path" {
			inputs = append(inputs, parameter.Name)
		}
	}

	if o.Body != nil {
		for _, name := range o.Body.Required() {
			if !slices.Contains(inputs, name) {
				inputs = append(inputs, name)
			}
		}
	}

	if len(inputs) > 0 {
		lines = append(lines, "      input:")
	}

	for _, name := range inputs {
		lines = append(lines, "        "+name+": "+configgen.Quote(vectorcase.OpenPart(name)))
	}

	lines = append(lines, "      expect:", "        status: "+statusOf(answer, o))

	if fields := fieldsOf(answer); len(fields) > 0 {
		lines = append(lines, "        body:")

		for _, name := range fields {
			lines = append(lines, "          "+name+": <any>")
		}
	}

	return strings.Join(lines, "\n") + "\n"
}

func statusOf(answer apidocument.Answer, o apidocument.Operation) string {
	if strings.Trim(answer.Status, "0123456789") == "" {
		return answer.Status
	}

	if first, isRange := strings.CutSuffix(answer.Status, "XX"); isRange {
		return vectorcase.OpenPart("a status that starts with " + first)
	}

	others := []string{}

	for _, other := range o.Answers {
		if other.Status != answer.Status {
			others = append(others, other.Status)
		}
	}

	return vectorcase.OpenPart("a status other than " + strings.Join(others, " and "))
}

func fieldsOf(answer apidocument.Answer) []string {
	if answer.Body == nil {
		return nil
	}

	if required := answer.Body.Required(); len(required) > 0 {
		return required
	}

	fields, _ := answer.Body.Fields()

	return fields
}
