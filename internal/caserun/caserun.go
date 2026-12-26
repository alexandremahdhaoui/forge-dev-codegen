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

package caserun

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/livecall"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

const baseOfAMode = 8

type Options struct {
	RootDir     string
	Cases       string
	Unsaved     []byte
	Binary      string
	StepLimit   string
	RepeatPause string
	Targets     map[string]livecall.Declared
	Defaults    vectorcase.Defaults
}

type Stage struct {
	RootDir        string
	Targets        livecall.Targets
	RepeatPause    time.Duration
	Tool           string
	Places         []vectorcase.Place
	StateDir       string
	KeepsRecord    bool
	Undeclared     []string
	StepLimit      time.Duration
	ModeOfANewFile string
	Cases          []vectorcase.Case
}

type Result struct {
	Case    string
	Reasons []string
}

func Read(o Options) (Stage, error) {
	limit, err := time.ParseDuration(o.StepLimit)
	if err != nil {
		return Stage{}, fmt.Errorf("reading stepLimit.default: %w", err)
	}

	if limit <= 0 {
		return Stage{}, fmt.Errorf("stepLimit.default is %s, a step needs more than no time, such as 60s", o.StepLimit)
	}

	if err := o.Defaults.Check(); err != nil {
		return Stage{}, fmt.Errorf("reading expect.default: %w", err)
	}

	path := inside(o.RootDir, o.Cases)

	doc := o.Unsaved
	if doc == nil {
		if doc, err = os.ReadFile(path); err != nil {
			return Stage{}, fmt.Errorf("reading the cases: %w", err)
		}
	}

	tool, err := vectorcase.ToolOfAStage(filepath.Dir(filepath.Dir(path)))
	if err != nil {
		return Stage{}, refusal.InAnotherFile(err)
	}

	cases, err := o.Defaults.Read(doc, tool)
	if err != nil {
		return Stage{}, fmt.Errorf("reading %s: %w", o.Cases, err)
	}

	places, stateDir := vectorcase.PlacesOf(tool)

	s := Stage{
		RootDir: o.RootDir, Places: places, StateDir: stateDir, KeepsRecord: tool.KeepsRecord, Undeclared: vectorcase.UndeclaredBy(tool),
		StepLimit: limit, ModeOfANewFile: o.Defaults.Mode, Cases: cases,
	}

	if s.Targets, err = livecall.Read(o.RootDir, o.Targets); err != nil {
		return Stage{}, err
	}

	if err := s.Targets.Check(cases); err != nil {
		return Stage{}, fmt.Errorf("reading %s: %w", o.Cases, err)
	}

	if s.Tool, err = binaryOf(o, cases); err != nil {
		return Stage{}, err
	}

	s.RepeatPause, err = pauseOf(o, cases)

	return s, err
}

func binaryOf(o Options, cases []vectorcase.Case) (string, error) {
	runs := vectorcase.RunsOf(cases)

	switch {
	case len(runs) == 0 && o.Binary == "":
		return "", nil
	case len(runs) == 0:
		return "", fmt.Errorf("binary names %s, and no case of %s has a run, so remove binary", o.Binary, o.Cases)
	case o.Binary == "":
		return "", fmt.Errorf("binary is missing, and the run at line %d of %s starts the program", runs[0].Line, o.Cases)
	}

	binary, err := filepath.Abs(inside(o.RootDir, o.Binary))
	if err != nil {
		return "", fmt.Errorf("resolving the binary %s: %w", o.Binary, err)
	}

	return binary, nil
}

func pauseOf(o Options, cases []vectorcase.Case) (time.Duration, error) {
	for _, c := range cases {
		for _, step := range slices.Concat(c.Steps, c.Cleanup) {
			if step.Within == 0 {
				continue
			}

			pause, err := time.ParseDuration(o.RepeatPause)
			if err != nil || pause <= 0 {
				return 0, fmt.Errorf("repeatPause.default is %q, and the step at line %d of %s repeats itself with within, so write the pause between two tries, such as 500ms", o.RepeatPause, step.Line, o.Cases)
			}

			return pause, nil
		}
	}

	if o.RepeatPause != "" {
		return 0, fmt.Errorf("repeatPause.default is %s, and no step of %s has within, so remove repeatPause", o.RepeatPause, o.Cases)
	}

	return 0, nil
}

func inside(rootDir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}

	return filepath.Join(rootDir, path)
}

func (s Stage) Play(ctx context.Context, env map[string]string) ([]Result, error) {
	if err := s.check(env); err != nil {
		return nil, err
	}

	results := make([]Result, 0, len(s.Cases))

	for _, c := range s.Cases {
		if c.IsAStory() {
			results = append(results, Result{Case: c.Name, Reasons: s.playStory(ctx, c, env)})
			continue
		}

		reasons, err := s.playRuns(ctx, c)
		if err != nil {
			return nil, fmt.Errorf("playing the case %s: %w", c.Name, err)
		}

		results = append(results, Result{Case: c.Name, Reasons: reasons})
	}

	return results, nil
}

func (s Stage) check(env map[string]string) error {
	if len(vectorcase.RunsOf(s.Cases)) > 0 {
		if found, err := os.Stat(s.Tool); err != nil || !found.Mode().IsRegular() {
			return fmt.Errorf("the binary %s is missing, build the tool first", s.Tool)
		}
	}

	provided := "the test environment of the stage provides no value"
	if len(env) > 0 {
		provided = "the names are " + strings.Join(slices.Sorted(maps.Keys(env)), ", ")
	}

	mistakes := []error{}

	for _, target := range s.Targets {
		if _, isThere := env[target.Name]; !isThere {
			mistakes = append(mistakes, fmt.Errorf("targets.%s: nothing provides {%s}, %s", target.Name, target.Name, provided))
		}
	}

	for _, c := range s.Cases {
		for _, step := range slices.Concat(c.Steps, c.Cleanup) {
			for _, name := range s.namesFromOutside(c, step) {
				if _, isThere := env[name]; !isThere {
					mistakes = append(mistakes, fmt.Errorf("line %d: case %q: nothing provides {%s}, %s", step.Line, c.Name, name, provided))
				}
			}

			for _, name := range step.Returned() {
				if _, isThere := env[name]; isThere {
					mistakes = append(mistakes, fmt.Errorf("line %d: case %q: the test environment already provides {%s}, give the value of the step another name", step.Line, c.Name, name))
				}
			}

			if step.Program != nil {
				if _, err := s.programAt(step.Program.Run[0]); err != nil {
					mistakes = append(mistakes, fmt.Errorf("line %d: case %q: %w", step.Line, c.Name, err))
				}
			}
		}
	}

	return errors.Join(mistakes...)
}

func (s Stage) namesFromOutside(c vectorcase.Case, step vectorcase.StoryStep) []string {
	return slices.DeleteFunc(step.Values(), func(name string) bool {
		return slices.ContainsFunc(s.Places, func(place vectorcase.Place) bool { return place.Name == name }) ||
			slices.ContainsFunc(slices.Concat(c.Steps, c.Cleanup), func(other vectorcase.StoryStep) bool { return slices.Contains(other.Returned(), name) })
	})
}

func (s Stage) playRuns(ctx context.Context, c vectorcase.Case) ([]string, error) {
	runs, err := s.runsOf(c)
	if err != nil {
		return nil, err
	}

	opened, err := s.openSandbox(ctx, c.Name)
	if err != nil {
		return nil, err
	}
	defer opened.close()

	for i, r := range runs {
		tried, err := opened.play(r)
		if err != nil {
			return nil, err
		}

		if len(tried.reasons) == 0 {
			continue
		}

		if i < len(runs)-1 {
			tried.reasons = append([]string{fmt.Sprintf("  the case %s runs first and fails", r.Case)}, tried.reasons...)
		}

		return tried.reasons, nil
	}

	return nil, nil
}

func (s Stage) jobOf(name string) (job, error) {
	mode, err := modeOf(s.ModeOfANewFile)
	if err != nil {
		return job{}, err
	}

	j := job{
		Case: name, Places: s.Places, StateDir: s.StateDir, KeepsRecord: s.KeepsRecord, Undeclared: s.Undeclared,
		StepLimit: s.StepLimit, ModeOfANewFile: mode,
	}

	if s.Tool != "" {
		j.Tool = filepath.Join(placeOfTheTool, filepath.Base(s.Tool))
	}

	return j, nil
}

func (s Stage) runsOf(c vectorcase.Case) ([]run, error) {
	runs := []run{}

	for next := c.Name; next != ""; {
		at := slices.IndexFunc(s.Cases, func(o vectorcase.Case) bool { return o.Name == next })
		if at == -1 {
			return nil, fmt.Errorf("no case has the name %s", next)
		}

		r, err := runOf(s.Cases[at])
		if err != nil {
			return nil, err
		}

		runs = append(runs, r)
		next = s.Cases[at].After
	}

	slices.Reverse(runs)

	return runs, nil
}

func runOf(c vectorcase.Case) (run, error) {
	r := run{Case: c.Name, Words: c.Run, Stdin: c.Stdin, Stdout: c.Stdout, Stderr: c.Stderr, Exit: c.Exit, Modes: map[string]uint32{}, Editor: c.Editor}

	for _, given := range c.Files {
		r.Files = append(r.Files, file{Path: given.Path, Text: []byte(given.Text)})
	}

	for _, expected := range c.Changed {
		if expected.Text == nil {
			r.Changed = append(r.Changed, change{Path: expected.Path, Gone: true})
			continue
		}

		r.Changed = append(r.Changed, change{Path: expected.Path, Text: []byte(*expected.Text)})
	}

	for path, text := range c.Modes {
		mode, err := modeOf(text)
		if err != nil {
			return run{}, err
		}

		r.Modes[path] = mode
	}

	return r, nil
}

func modeOf(text string) (uint32, error) {
	mode, err := strconv.ParseUint(text, baseOfAMode, 32)
	if err != nil {
		return 0, fmt.Errorf("reading the mode %q: %w", text, err)
	}

	return uint32(mode), nil
}
