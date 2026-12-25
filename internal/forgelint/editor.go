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

package forgelint

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/lsprust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

var rulesOfTheServer = []string{
	"bounds", "check-failed", "document", "duplicate-key", "missing-key", "pattern", "syntax",
	"unknown-engine", "unknown-key", "unknown-name", "unknown-value", "wrong-type",
}

func (c *coverage) checkServers() error {
	cells, err := filepath.Glob(filepath.Join(c.root, goldenpath.DriverDirectory, "*", "forge-dev.yaml"))
	if err != nil {
		return fmt.Errorf("listing the drivers of %q: %w", c.root, err)
	}

	for _, cell := range cells {
		if err := c.checkServer(cell); err != nil {
			return err
		}
	}

	return nil
}

func (c *coverage) checkServer(cell string) error {
	body, err := os.ReadFile(cell)
	if err != nil {
		return fmt.Errorf("reading the driver: %w", err)
	}

	var config struct {
		Kind   string `json:"kind"`
		Wiring struct {
			SpecPath string `json:"specPath"`
		} `json:"wiring"`
	}
	if err := yaml.Unmarshal(body, &config); err != nil {
		return fmt.Errorf("reading %s: %w", cell, err)
	}

	if config.Kind != lsprust.Kind {
		return nil
	}

	place := filepath.Join(filepath.Dir(cell), config.Wiring.SpecPath)

	source, err := os.ReadFile(place)
	if err != nil {
		return fmt.Errorf("reading the events of the editor: %w", err)
	}

	relative, err := filepath.Rel(c.root, place)
	if err != nil {
		return fmt.Errorf("naming %q: %w", place, err)
	}

	kinds, err := lsprust.KindsOf(source)
	if err != nil {
		return fmt.Errorf("reading %s: %w", relative, err)
	}

	sections, err := sectionsOf(filepath.ToSlash(relative), source)
	if err != nil {
		return err
	}

	for _, document := range sections["documents"].fields().inOrder() {
		kind := document.key.Value
		steps := c.stepsOn(kind, kinds)

		for _, event := range document.fields()["calls"].fields().inOrder() {
			if !slices.ContainsFunc(steps, func(s vectorcase.Step) bool { return provesEvent(event.key.Value, kinds[kind], s) }) {
				c.reportStep(event, "event "+event.key.Value+" of the document "+kind, whyOfEvent[event.key.Value], c.exampleOfEvent(event.key.Value, kind, kinds))
			}
		}

		for _, action := range document.fields()["actions"].fields().inOrder() {
			name := action.key.Value
			if !slices.ContainsFunc(steps, func(s vectorcase.Step) bool {
				return s.Action == vectorcase.ActionAct && s.Name == name && s.Opens != ""
			}) {
				c.reportStep(action, "action "+name+" of the document "+kind, "Only a step that opens a place shows that the action works.", c.exampleOfAction(name, kind, kinds))
			}
		}
	}

	return nil
}

func (c *coverage) stepsOn(kind string, kinds map[string]lsprust.FileKind) []vectorcase.Step {
	steps := []vectorcase.Step{}

	for _, o := range c.successful(cellmanifest.CommandLsp) {
		handled := map[string]bool{}

		for _, s := range o.Editor {
			handled[s.File] = handled[s.File] || s.Findings != nil

			if belongsTo(kind, s.File, kinds) && handled[s.File] {
				steps = append(steps, s)
			}
		}
	}

	return steps
}

func belongsTo(name, file string, kinds map[string]lsprust.FileKind) bool {
	for other, kind := range kinds {
		if fits(kind, file) {
			return other == name
		}
	}

	return kinds[name].Matches
}

func fits(kind lsprust.FileKind, file string) bool {
	return slices.ContainsFunc(kind.Files, func(pattern string) bool {
		names := strings.Split(file, "/")
		from := len(names) - strings.Count(pattern, "/") - 1
		matched, err := path.Match(pattern, strings.Join(names[max(from, 0):], "/"))

		return err == nil && matched
	})
}

func provesEvent(event string, kind lsprust.FileKind, s vectorcase.Step) bool {
	opens, saves := s.Action == vectorcase.ActionOpen, s.Action == vectorcase.ActionSave

	switch event {
	case lsprust.MatchEvent:
		return opens && !fits(kind, s.File)
	case lsprust.CheckEvent:
		return (opens || s.Action == vectorcase.ActionChange) && hasFindingOfTheTool(s)
	case lsprust.CheckOnSaveEvent:
		return saves && hasFindingOfTheTool(s)
	default:
		return len(s.Offers) > 0 || len(s.Targets) > 0 || slices.ContainsFunc(s.Findings, func(f string) bool { return ruleOf(f) == "unknown-name" })
	}
}

func hasFindingOfTheTool(s vectorcase.Step) bool {
	return slices.ContainsFunc(s.Findings, func(f string) bool { return !slices.Contains(rulesOfTheServer, ruleOf(f)) })
}

func ruleOf(finding string) string {
	_, text, _ := strings.Cut(finding, " ")
	rule, _, _ := strings.Cut(text, ":")

	return rule
}

var whyOfEvent = map[string]string{
	lsprust.MatchEvent:       "Only an opened file that fits no pattern in files shows that the method recognizes the file.",
	lsprust.CheckEvent:       "Only a step open or change with a finding of the method shows that the editor calls the method.",
	lsprust.CheckOnSaveEvent: "Only a step save with a finding of the method shows that the editor calls the method.",
	lsprust.NamesEvent:       "Only an unknown name, an offer or a jump shows that the server knows the names.",
}

func (c *coverage) reportStep(place field, what, why, text string) {
	c.missing(place.path, place.key, what, why+"\n", text)
}

func (c *coverage) exampleOfEvent(event, kind string, kinds map[string]lsprust.FileKind) string {
	finding := "      findings:\n        - '" + vectorcase.OpenPart("1:1-2 rule: message") + "'\n"

	switch event {
	case lsprust.CheckOnSaveEvent:
		finding += "    - save: true\n" + finding
	case lsprust.NamesEvent:
		finding = "      findings: []\n    - complete: '" + vectorcase.OpenPart("1:1") + "'\n      offers:\n        - '" + vectorcase.OpenPart(`1:1-2 "text" description`) + "'\n"
	case lsprust.MatchEvent:
		finding = "      findings: []\n"
	}

	return c.exampleOfSteps(event, kind, kinds, finding)
}

func (c *coverage) exampleOfAction(action, kind string, kinds map[string]lsprust.FileKind) string {
	return c.exampleOfSteps(action, kind, kinds, "      findings: []\n    - act: "+action+"\n      opens: '"+vectorcase.OpenPart("file:1:1-2")+"'\n")
}

func (c *coverage) exampleOfSteps(does, kind string, kinds map[string]lsprust.FileKind, steps string) string {
	file := fileIn(c.firstDirectory())
	if patterns := kinds[kind].Files; len(patterns) > 0 {
		file = c.firstDirectory() + "/" + strings.ReplaceAll(patterns[0], "*", "name")
	}

	return "the_editor_uses_" + rustname.Snake(does) + "_in_" + rustname.Snake(kind) + ":\n" +
		"  files:\n    " + file + ": |\n      " + vectorcase.OpenPart("text of the file") + "\n" +
		"  run:\n    - " + cellmanifest.CommandLsp + "\n" +
		"  editor:\n    - open: " + file + "\n" + steps
}
