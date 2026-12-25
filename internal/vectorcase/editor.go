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

package vectorcase

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/commands"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const (
	ActionOpen     = "open"
	ActionChange   = "change"
	ActionSave     = "save"
	ActionComplete = "complete"
	ActionJump     = "jump"
	ActionAct      = "act"
)

type Step struct {
	Action        string
	File          string
	Text          string
	Line          int
	Column        int
	Name          string
	Findings      []string
	OtherFindings map[string][]string
	Offers        []string
	Targets       []string
	Opens         string
	Message       string
}

func (s Step) Title() string {
	switch s.Action {
	case ActionComplete, ActionJump:
		return fmt.Sprintf("%s %d:%d", s.Action, s.Line, s.Column)
	case ActionAct:
		return s.Action + " " + s.Name
	default:
		return s.Action
	}
}

func (s Step) Answer() []string {
	switch {
	case s.Opens != "":
		return []string{"opens " + s.Opens}
	case s.Message != "":
		return []string{"message " + s.Message}
	default:
		return slices.Concat(s.Offers, s.Targets)
	}
}

type declaredStep struct {
	Act           string              `json:"act"`
	Change        string              `json:"change"`
	Complete      string              `json:"complete"`
	Findings      []string            `json:"findings"`
	Jump          string              `json:"jump"`
	Message       string              `json:"message"`
	Offers        []string            `json:"offers"`
	Open          string              `json:"open"`
	Opens         string              `json:"opens"`
	OtherFindings map[string][]string `json:"otherFindings"`
	Save          bool                `json:"save"`
	Targets       []string            `json:"targets"`
}

var (
	actions    = []string{ActionOpen, ActionChange, ActionSave, ActionComplete, ActionJump, ActionAct}
	reportKeys = []string{"findings", "otherFindings"}
	answerKeys = map[string][]string{
		ActionOpen:     reportKeys,
		ActionChange:   reportKeys,
		ActionSave:     reportKeys,
		ActionComplete: {"offers"},
		ActionJump:     {"targets"},
		ActionAct:      {"opens", "message"},
	}
	listsThatCanBeEmpty = []string{"findings", "offers", "targets"}

	placeForm   = regexp.MustCompile(`^([1-9][0-9]*):([1-9][0-9]*)$`)
	findingForm = regexp.MustCompile(`^[1-9][0-9]*:[1-9][0-9]*-[1-9][0-9]* [^ ]+: (?s:.+)$`)
	offerForm   = regexp.MustCompile(`^[1-9][0-9]*:[1-9][0-9]*-[1-9][0-9]* ".*"( .+)?$`)
	targetForm  = regexp.MustCompile(`^(.+):[1-9][0-9]*:[1-9][0-9]*-[1-9][0-9]*$`)
)

func startsTheLanguageServer(command cellmanifest.Command) bool {
	return command.Name == cellmanifest.CommandLsp && command.Calls == "" && command.Preview == ""
}

func (c *Case) readEditor(d declaredCase, command cellmanifest.Command, tool commands.Declaration) error {
	switch {
	case !startsTheLanguageServer(command):
		return fmt.Errorf("editor holds steps, and the command %s starts no language server", command.Name)
	case c.Help:
		return fmt.Errorf("editor holds steps, and run asks only for the help")
	case d.Stdin != "":
		return fmt.Errorf("stdin stands beside editor, and only the editor writes to the server")
	}

	findings := map[string][]string{}
	file := ""

	for i, raw := range d.Editor {
		step, err := stepOf(raw, tool)
		if err == nil {
			err = c.follow(&step, &file, findings)
		}

		if err != nil {
			return below(fmt.Errorf("editor[%d]: %w", i, err), err, "editor", i)
		}

		c.Editor = append(c.Editor, step)
	}

	return nil
}

func stepOf(raw json.RawMessage, tool commands.Declaration) (Step, error) {
	d, given, err := decodeStep(raw)
	if err != nil {
		return Step{}, err
	}

	chosen := slices.DeleteFunc(slices.Clone(actions), func(name string) bool { return !given[name] })
	if len(chosen) == 0 {
		return Step{}, fmt.Errorf("it has no action, the actions are %s", strings.Join(actions, ", "))
	}

	if len(chosen) > 1 {
		return Step{}, fmt.Errorf("it has the actions %s, a step has one action", strings.Join(chosen, " and "))
	}

	action := chosen[0]
	if err := checkAnswerKeys(action, given); err != nil {
		return Step{}, err
	}

	s := Step{
		Action: action, File: d.Open, Text: d.Change, Name: d.Act, Findings: d.Findings, OtherFindings: d.OtherFindings,
		Offers: d.Offers, Targets: d.Targets, Opens: d.Opens, Message: d.Message,
	}

	if at := d.Complete + d.Jump; at != "" {
		found := placeForm.FindStringSubmatch(at)
		if found == nil {
			return Step{}, fmt.Errorf("%s holds %q, a place has the form LINE:COLUMN, such as \"4:7\"", action, at)
		}

		s.Line, _ = strconv.Atoi(found[1])
		s.Column, _ = strconv.Atoi(found[2])
	}

	return s, s.checkForms(tool)
}

func decodeStep(raw json.RawMessage) (declaredStep, map[string]bool, error) {
	var d declaredStep

	var held map[string]json.RawMessage
	if err := json.Unmarshal(raw, &held); err != nil {
		return d, nil, configgen.Decode(raw, &d)
	}

	given := map[string]bool{}
	empty := map[string]bool{}

	for name, value := range held {
		given[name] = true

		if slices.Contains(listsThatCanBeEmpty, name) && string(value) == "[]" {
			empty[name] = true

			delete(held, name)
		}
	}

	raw, err := json.Marshal(held)
	if err != nil {
		return d, nil, fmt.Errorf("reading the step: %w", err)
	}

	if err := configgen.Decode(raw, &d); err != nil {
		return d, nil, err
	}

	for name, list := range map[string]*[]string{"findings": &d.Findings, "offers": &d.Offers, "targets": &d.Targets} {
		if empty[name] {
			*list = []string{}
		}
	}

	return d, given, nil
}

func checkAnswerKeys(action string, given map[string]bool) error {
	for _, owner := range actions {
		for _, key := range answerKeys[owner] {
			if given[key] && !slices.Contains(answerKeys[action], key) {
				return fmt.Errorf("%s belongs to %s, the action %s takes %s", key, owner, action, strings.Join(answerKeys[action], ", "))
			}
		}
	}

	switch {
	case action == ActionComplete && !given["offers"]:
		return fmt.Errorf("it has no offers, write offers: [] when the server offers nothing")
	case action == ActionJump && !given["targets"]:
		return fmt.Errorf("it has no targets, write targets: [] when the server knows no definition")
	case action == ActionAct && !given["opens"] && !given["message"]:
		return fmt.Errorf("it has no opens and no message, opens holds the place that the editor shows, message holds the text that the editor shows")
	case given["opens"] && given["message"]:
		return fmt.Errorf("it has opens and message, and an action has one answer")
	default:
		return nil
	}
}

func (s Step) checkForms(tool commands.Declaration) error {
	if s.File != "" {
		if err := checkPath(s.File, tool); err != nil {
			return fmt.Errorf("open holds %q, %w", s.File, err)
		}
	}

	if err := checkFindings("findings", s.Findings); err != nil {
		return err
	}

	for _, path := range slices.Sorted(maps.Keys(s.OtherFindings)) {
		if err := checkFindings("otherFindings", s.OtherFindings[path]); err != nil {
			return err
		}
	}

	for _, offer := range s.Offers {
		if !offerForm.MatchString(offer) {
			return fmt.Errorf("offers holds %q, an offer has the form LINE:COLUMN-COLUMN \"TEXT\" DESCRIPTION, such as %q", offer, `4:5-7 "course: " Place in the meal`)
		}
	}

	for _, target := range s.Targets {
		if err := checkTarget("targets", target, tool); err != nil {
			return err
		}
	}

	if s.Opens != "" {
		return checkTarget("opens", s.Opens, tool)
	}

	return nil
}

func checkFindings(key string, findings []string) error {
	for _, finding := range findings {
		if !findingForm.MatchString(finding) {
			return fmt.Errorf("%s holds %q, a finding has the form LINE:COLUMN-COLUMN RULE: MESSAGE, such as %q", key, finding, `3:5-11 unknown-key: the key "minuts" is unknown`)
		}
	}

	return nil
}

func checkTarget(key, target string, tool commands.Declaration) error {
	found := targetForm.FindStringSubmatch(target)
	if found == nil {
		return fmt.Errorf("%s holds %q, a target has the form FILE:LINE:COLUMN-COLUMN, such as \"menuDir/menu.yaml:3:3-7\"", key, target)
	}

	if err := checkPath(found[1], tool); err != nil {
		return fmt.Errorf("%s holds %q, %w", key, found[1], err)
	}

	return nil
}

func (c *Case) follow(s *Step, file *string, findings map[string][]string) error {
	if s.Action == ActionOpen {
		*file = s.File

		if c.After == "" && !slices.ContainsFunc(c.Files, func(f File) bool { return f.Path == s.File }) {
			return fmt.Errorf("open holds %q, and files does not hold this file", s.File)
		}
	}

	if *file == "" {
		return fmt.Errorf("no file is open yet, the first action is open")
	}

	s.File = *file

	for _, path := range slices.Sorted(maps.Keys(s.OtherFindings)) {
		held, isOpen := findings[path]

		switch {
		case path == s.File:
			return fmt.Errorf("otherFindings holds %q, the file of this step, so findings holds its findings", path)
		case !isOpen:
			return fmt.Errorf("otherFindings holds %q, and no earlier step opens this file", path)
		case slices.Equal(held, s.OtherFindings[path]):
			return fmt.Errorf("otherFindings holds %q with the findings that it already had, so remove it", path)
		}

		findings[path] = s.OtherFindings[path]
	}

	if _, isOpen := findings[s.File]; !isOpen || s.Findings != nil {
		findings[s.File] = s.Findings
	}

	return nil
}
