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
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

const baseOfAMode = 8

type Options struct {
	RootDir   string
	Cases     string
	Binary    string
	StepLimit string
	Defaults  vectorcase.Defaults
}

type Stage struct {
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

	doc, err := os.ReadFile(path)
	if err != nil {
		return Stage{}, fmt.Errorf("reading the cases: %w", err)
	}

	project, place := filepath.Dir(filepath.Dir(path)), goldenpath.CommandsOfRust
	if _, err := os.Stat(filepath.Join(project, goldenpath.CommandsOfGo)); err == nil {
		place = goldenpath.CommandsOfGo
	}

	tool, err := vectorcase.ToolOf(project, place)
	if err != nil {
		return Stage{}, err
	}

	cases, err := o.Defaults.Read(doc, tool)
	if err != nil {
		return Stage{}, fmt.Errorf("reading %s: %w", o.Cases, err)
	}

	binary, err := filepath.Abs(inside(o.RootDir, o.Binary))
	if err != nil {
		return Stage{}, fmt.Errorf("resolving the binary %s: %w", o.Binary, err)
	}

	places, stateDir := vectorcase.PlacesOf(tool)

	return Stage{
		Tool: binary, Places: places, StateDir: stateDir, KeepsRecord: tool.KeepsRecord, Undeclared: vectorcase.UndeclaredBy(tool),
		StepLimit: limit, ModeOfANewFile: o.Defaults.Mode, Cases: cases,
	}, nil
}

func inside(rootDir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}

	return filepath.Join(rootDir, path)
}

func (s Stage) Play(ctx context.Context) ([]Result, error) {
	if found, err := os.Stat(s.Tool); err != nil || !found.Mode().IsRegular() {
		return nil, fmt.Errorf("the binary %s is missing, build the tool first", s.Tool)
	}

	results := make([]Result, 0, len(s.Cases))

	for _, c := range s.Cases {
		j, err := s.jobOf(c)
		if err != nil {
			return nil, err
		}

		reasons, err := playInANewSandbox(ctx, s.Tool, j)
		if err != nil {
			return nil, fmt.Errorf("playing the case %s: %w", c.Name, err)
		}

		results = append(results, Result{Case: c.Name, Reasons: reasons})
	}

	return results, nil
}

func (s Stage) jobOf(c vectorcase.Case) (job, error) {
	mode, err := modeOf(s.ModeOfANewFile)
	if err != nil {
		return job{}, err
	}

	j := job{
		Places: s.Places, StateDir: s.StateDir, KeepsRecord: s.KeepsRecord, Undeclared: s.Undeclared,
		StepLimit: s.StepLimit, ModeOfANewFile: mode,
	}

	for next := c.Name; next != ""; {
		at := slices.IndexFunc(s.Cases, func(o vectorcase.Case) bool { return o.Name == next })
		if at == -1 {
			return job{}, fmt.Errorf("no case has the name %s", next)
		}

		r, err := runOf(s.Cases[at])
		if err != nil {
			return job{}, err
		}

		j.Runs = append(j.Runs, r)
		next = s.Cases[at].After
	}

	slices.Reverse(j.Runs)

	return j, nil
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
