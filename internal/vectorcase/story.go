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

package vectorcase

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	document "gopkg.in/yaml.v3"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/commands"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
)

const (
	actionCall    = "call"
	actionProgram = "program"
	actionRun     = "run"

	smallestStatus = 200
	largestStatus  = 599
)

type StoryStep struct {
	Line    int
	Within  time.Duration
	Call    *Call
	Run     *Case
	Program *Case

	node *document.Node
}

type Call struct {
	Operation string
	At        string
	Input     map[string]any
	Status    int
	Body      *document.Node
}

type declaredStoryStep struct {
	At      string          `json:"at"`
	Call    string          `json:"call"`
	Expect  json.RawMessage `json:"expect"`
	Files   map[string]any  `json:"files"`
	Input   json.RawMessage `json:"input"`
	Program []string        `json:"program"`
	Run     []string        `json:"run"`
	Stdin   string          `json:"stdin"`
	Within  string          `json:"within"`
}

type answerOfACall struct {
	Body   json.RawMessage `json:"body"`
	Status *int            `json:"status"`
}

var (
	keysOfAnAction = map[string][]string{
		actionCall:    {"at", "expect", "input", "within"},
		actionProgram: {"expect", "stdin", "within"},
		actionRun:     {"expect", "files", "stdin", "within"},
	}

	Value = regexp.MustCompile(`\{([A-Za-z][A-Za-z0-9_]*)\}`)
	Mark  = regexp.MustCompile(`<(uuid|number|any)(?::([a-z][A-Za-z0-9]*))?>`)

	looksLikeAMark = regexp.MustCompile(`<[a-z]+:[^<>/\s][^<>\s]*>`)
)

func (s StoryStep) Title() string {
	switch {
	case s.Call != nil:
		return actionCall + " " + s.Call.Operation
	case s.Run != nil:
		return actionRun + " " + s.Run.Command
	default:
		return actionProgram + " " + s.Program.Run[0]
	}
}

func (s StoryStep) Values() []string {
	names := []string{}

	for _, held := range scalarsOf(s.node, "", place{}) {
		for _, found := range Value.FindAllStringSubmatch(held.text, -1) {
			names = append(names, found[1])
		}
	}

	slices.Sort(names)

	return slices.Compact(names)
}

func (s StoryStep) Returned() []string {
	names := []string{}

	for _, held := range scalarsOf(s.node, "", place{}) {
		for _, found := range Mark.FindAllStringSubmatch(held.text, -1) {
			if found[2] != "" {
				names = append(names, found[2])
			}
		}
	}

	return names
}

func RunsOf(cases []Case) []Case {
	runs := []Case{}

	for _, c := range cases {
		if !c.IsAStory() {
			runs = append(runs, c)
			continue
		}

		earlier := ""

		for i, step := range slices.Concat(c.Steps, c.Cleanup) {
			if step.Run == nil {
				continue
			}

			run := *step.Run
			run.Name, run.Line, run.After = fmt.Sprintf("%s, step %d", c.Name, i+1), step.Line, earlier
			earlier = run.Name
			runs = append(runs, run)
		}
	}

	return runs
}

func (c Case) IsAStory() bool { return len(c.Steps) > 0 }

func (defaults Defaults) storyOf(name string, d declaredCase, node *document.Node, tool commands.Declaration) (Case, error) {
	c := Case{Name: name}

	if d.Steps == nil {
		return c, errors.New("cleanup stands without steps, and only a story has something to clean up")
	}

	for _, key := range []string{"after", "editor", "expect", "files", "run", "stdin"} {
		if held, _ := entryOf(node, key); held != nil {
			advice := "write the " + key + " as a step"

			switch key {
			case "after":
				advice = "write the earlier steps into the same story"
			case "editor", "expect", "files", "stdin":
				advice = "write " + key + " into the step that needs it"
			}

			return c, fmt.Errorf("%s stands beside steps, so %s", key, advice)
		}
	}

	var err error
	if c.Steps, err = defaults.stepsIn("steps", d.Steps, node, tool); err != nil {
		return c, err
	}

	if c.Cleanup, err = defaults.stepsIn("cleanup", d.Cleanup, node, tool); err != nil {
		return c, err
	}

	return c, c.checkValues(tool)
}

func (defaults Defaults) stepsIn(list string, declared []json.RawMessage, node *document.Node, tool commands.Declaration) ([]StoryStep, error) {
	steps := []StoryStep{}
	_, nodes := entryOf(node, list)

	for i, raw := range declared {
		step, err := defaults.storyStepOf(raw, nodes.Content[i], tool)
		if err != nil {
			return nil, below(fmt.Errorf("%s[%d]: %w", list, i, err), err, list, i)
		}

		steps = append(steps, step)
	}

	return steps, nil
}

func (defaults Defaults) storyStepOf(raw json.RawMessage, node *document.Node, tool commands.Declaration) (StoryStep, error) {
	step := StoryStep{Line: node.Line, node: node}

	var d declaredStoryStep
	if err := configgen.Decode(raw, &d); err != nil {
		return step, err
	}

	var given map[string]json.RawMessage
	if err := json.Unmarshal(raw, &given); err != nil {
		return step, fmt.Errorf("reading the keys: %w", err)
	}

	action, err := actionIn(given)
	if err != nil {
		return step, err
	}

	switch action {
	case actionCall:
		step.Call, err = callOf(d, node)
	case actionRun:
		var run Case
		run, err = defaults.runOf("", declaredCase{Expect: d.Expect, Files: d.Files, Run: d.Run, Stdin: d.Stdin}, node, tool)
		step.Run = &run
	case actionProgram:
		step.Program, err = defaults.programOf(d, tool)
	}

	if err != nil {
		return step, err
	}

	if d.Within != "" {
		step.Within, err = step.repeatable(d.Within, tool)
	}

	return step, err
}

func actionIn(given map[string]json.RawMessage) (string, error) {
	actions := slices.Sorted(maps.Keys(keysOfAnAction))
	chosen := slices.DeleteFunc(slices.Clone(actions), func(name string) bool { return given[name] == nil })

	switch len(chosen) {
	case 0:
		return "", fmt.Errorf("it has no action, the actions are %s", strings.Join(actions, ", "))
	case 1:
	default:
		return "", fmt.Errorf("it has the actions %s, a step has one action", strings.Join(chosen, " and "))
	}

	keys := keysOfAnAction[chosen[0]]

	for _, key := range slices.Sorted(maps.Keys(given)) {
		if key != chosen[0] && !slices.Contains(keys, key) {
			return "", fmt.Errorf("%s does not belong to %s, its keys are %s", key, chosen[0], strings.Join(keys, ", "))
		}
	}

	return chosen[0], nil
}

func callOf(d declaredStoryStep, node *document.Node) (*Call, error) {
	call := Call{Operation: d.Call, At: d.At, Input: map[string]any{}}

	if d.Input != nil {
		decoder := json.NewDecoder(bytes.NewReader(d.Input))
		decoder.UseNumber()

		if err := decoder.Decode(&call.Input); err != nil {
			return nil, errors.New("input holds no map from the name of a field to its value")
		}
	}

	if d.Expect == nil {
		return nil, errors.New("it has no expect, expect holds the status of the answer")
	}

	var answer answerOfACall
	if err := configgen.Decode(d.Expect, &answer); err != nil {
		return nil, below(fmt.Errorf("expect: %w", err), err, "expect")
	}

	if answer.Status == nil {
		return nil, errors.New("expect has no status")
	}

	if call.Status = *answer.Status; call.Status < smallestStatus || call.Status > largestStatus {
		return nil, fmt.Errorf("expect.status is %d, a status is a number from %d to %d", call.Status, smallestStatus, largestStatus)
	}

	_, expect := entryOf(node, "expect")
	_, call.Body = entryOf(expect, "body")

	return &call, nil
}

func (defaults Defaults) programOf(d declaredStoryStep, tool commands.Declaration) (*Case, error) {
	if len(d.Program) == 0 || d.Program[0] == "" {
		return nil, errors.New("program names no program, the list holds the program and its words")
	}

	if d.Expect == nil {
		return nil, errors.New("it has no expect, expect holds what the program prints")
	}

	c := defaults.expecting("", d.Program, d.Stdin)

	return &c, c.expect(d.Expect, nil, tool, defaults)
}

func (s StoryStep) repeatable(within string, tool commands.Declaration) (time.Duration, error) {
	limit, err := time.ParseDuration(within)
	if err != nil || limit <= 0 {
		return 0, fmt.Errorf("within is %q, a time looks like 5s", within)
	}

	if s.Program != nil {
		return 0, errors.New("within repeats the step, and nobody knows what the program changes")
	}

	if s.Run != nil {
		if command, _ := tool.Tool.Command(s.Run.Command); command.Changes {
			return 0, fmt.Errorf("within repeats the step, and the command %s changes something", s.Run.Command)
		}
	}

	return limit, nil
}

func (c Case) checkValues(tool commands.Declaration) error {
	returnedBy := map[string]int{}
	later := map[string]int{}

	steps := slices.Concat(c.Steps, c.Cleanup)
	for i, step := range steps {
		for _, name := range step.Returned() {
			if _, isKnown := later[name]; !isKnown {
				later[name] = i + 1
			}
		}
	}

	for i, step := range steps {
		if err := step.check(i+1, returnedBy, later, tool); err != nil {
			list, at := "steps", i
			if i >= len(c.Steps) {
				list, at = "cleanup", i-len(c.Steps)
			}

			return fmt.Errorf("%s[%d]: %w", list, at, err)
		}
	}

	return nil
}

func (s StoryStep) check(number int, returnedBy, later map[string]int, tool commands.Declaration) error {
	for _, held := range scalarsOf(s.node, "", place{}) {
		for _, found := range looksLikeAMark.FindAllString(held.text, -1) {
			if Mark.FindString(found) != found {
				return fmt.Errorf("%s is no mark, the marks are <any>, <number> and <uuid>, and each one takes a name, such as <uuid:id>", found)
			}
		}

		if found := Mark.FindString(held.text); found != "" && !strings.HasPrefix(held.path, "expect.") {
			return fmt.Errorf("%s stands outside of expect, and a mark only describes a result", found)
		}
	}

	for _, name := range s.Values() {
		if by, isReturned := later[name]; isReturned && returnedBy[name] == 0 {
			return fmt.Errorf("{%s} is a value of the step %d, and only a later step can read the value", name, by)
		}
	}

	for _, name := range s.Returned() {
		if tool.IsPlace(name) {
			return fmt.Errorf("the value %s has the name of a directory or a program of the case", name)
		}

		if by := returnedBy[name]; by != 0 {
			return fmt.Errorf("the step %d already returns a value with the name %s", by, name)
		}

		returnedBy[name] = number
	}

	return nil
}
