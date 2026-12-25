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

package caserun

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

const placeOfThePrograms = "/run/programs"

type story struct {
	Stage

	name     string
	values   values
	programs map[string]string
	sandbox  *sandbox
	doors    string
	secrets  secrets
}

type failure struct {
	title   string
	reasons []string
}

type attempt struct {
	reasons  []string
	returned values
}

func (s Stage) playStory(ctx context.Context, c vectorcase.Case, env map[string]string) []string {
	t := &story{Stage: s, name: c.Name, values: values{}, programs: map[string]string{}}
	for name, value := range env {
		t.values[name] = value
	}

	defer t.close()

	failures := []failure{}

	for i, step := range c.Steps {
		if found := t.play(ctx, step); len(found) > 0 {
			failures = append(failures, failure{title: titled(fmt.Sprintf("step %d", i+1), step, s.targetOf(step)), reasons: found})
			failures = append(failures, laterSteps(i+2, len(c.Steps))...)

			break
		}
	}

	ctx = context.WithoutCancel(ctx)

	for i, step := range c.Cleanup {
		title := fmt.Sprintf("step %d of cleanup", i+1)

		if missing := t.missing(step); len(missing) > 0 {
			failures = append(failures, failure{title: titled(title, step, "") + fmt.Sprintf(" did not run, because no step returned {%s}", strings.Join(missing, "} and {"))})
			continue
		}

		if found := t.play(ctx, step); len(found) > 0 {
			failures = append(failures, failure{title: titled(title, step, s.targetOf(step)), reasons: found})
		}
	}

	return t.report(failures)
}

func (t *story) report(failures []failure) []string {
	lines := []string{}

	for _, f := range failures {
		lines = append(lines, f.title)

		for _, reason := range f.reasons {
			for line := range strings.SplitSeq(t.secrets.hide(reason), "\n") {
				lines = append(lines, "    "+strings.TrimPrefix(line, "  "))
			}
		}
	}

	return lines
}

func titled(title string, step vectorcase.StoryStep, target string) string {
	text := fmt.Sprintf("  %s at line %d: %s", title, step.Line, step.Title())
	if target != "" {
		text += " at " + target
	}

	return text
}

func laterSteps(first, last int) []failure {
	switch {
	case first > last:
		return nil
	case first == last:
		return []failure{{title: fmt.Sprintf("  step %d did not run", first)}}
	default:
		return []failure{{title: fmt.Sprintf("  the steps %d to %d did not run", first, last)}}
	}
}

func (s Stage) targetOf(step vectorcase.StoryStep) string {
	if step.Call == nil {
		return ""
	}

	target, _, _ := s.Targets.Of(step.Call)

	return target.Name
}

func (t *story) missing(step vectorcase.StoryStep) []string {
	return slices.DeleteFunc(step.Values(), func(name string) bool {
		_, isKnown := t.values[name]
		isAPlace := slices.ContainsFunc(t.Places, func(place vectorcase.Place) bool { return place.Name == name })

		return isKnown || isAPlace
	})
}

func (t *story) play(ctx context.Context, step vectorcase.StoryStep) []string {
	end := time.Now().Add(step.Within)

	for tries := 1; ; tries++ {
		tried := t.try(ctx, step)

		if len(tried.reasons) > 0 && step.Within != 0 && time.Now().Before(end) && ctx.Err() == nil {
			time.Sleep(t.RepeatPause)
			continue
		}

		maps.Copy(t.values, tried.returned)

		if len(tried.reasons) == 0 {
			return nil
		}

		if step.Within != 0 {
			tried.reasons = append([]string{fmt.Sprintf("%d tries within %s, and the last one gives", tries, step.Within)}, tried.reasons...)
		}

		return tried.reasons
	}
}

func (t *story) try(ctx context.Context, step vectorcase.StoryStep) attempt {
	if step.Call != nil {
		return t.call(ctx, step.Call)
	}

	tried, err := t.start(ctx, step)
	if err != nil {
		tried.reasons = append(tried.reasons, err.Error())
	}

	return tried
}

func (t *story) start(ctx context.Context, step vectorcase.StoryStep) (attempt, error) {
	if err := t.open(ctx); err != nil {
		return attempt{}, err
	}

	r, names, err := t.runOfAStep(step)
	if err != nil {
		return attempt{}, err
	}

	opened, err := openDoors(t.doors, t.values, names)
	if err != nil {
		return attempt{}, err
	}

	defer opened.close()

	r.Ports = opened.ports

	return t.sandbox.play(r)
}

func (t *story) runOfAStep(step vectorcase.StoryStep) (r run, given []string, err error) {
	declared := step.Run
	if declared == nil {
		declared = step.Program
	}

	if r, err = runOf(*declared); err != nil {
		return run{}, nil, err
	}

	r.Case, r.Values = t.name, t.values

	if step.Program != nil {
		r.Binary, r.Words = t.programs[r.Words[0]], r.Words[1:]
	}

	fill := func(text string) string {
		for _, found := range vectorcase.Value.FindAllStringSubmatch(text, -1) {
			given = append(given, found[1])
		}

		return t.values.fill(text)
	}

	words := make([]string, 0, len(r.Words))
	for _, word := range r.Words {
		words = append(words, fill(word))
	}

	r.Words, r.Stdin = words, fill(r.Stdin)

	for i := range r.Files {
		r.Files[i].Text = []byte(fill(string(r.Files[i].Text)))
	}

	return r, given, nil
}

func (t *story) open(ctx context.Context) error {
	if t.sandbox != nil {
		return nil
	}

	doors, err := os.MkdirTemp(directoryOfTheDoors, "doors")
	if err != nil {
		return fmt.Errorf("creating the directory of the doors: %w", err)
	}

	t.doors = doors

	mounts, err := t.mounts()
	if err != nil {
		return err
	}

	t.sandbox, err = t.openSandbox(ctx, t.name, append(mounts, "--ro-bind", doors, placeOfTheDoors)...)

	return err
}

func (t *story) close() {
	if t.sandbox != nil {
		t.sandbox.close()
	}

	if t.doors != "" {
		_ = os.RemoveAll(t.doors)
	}
}

func (t *story) mounts() ([]string, error) {
	at := slices.IndexFunc(t.Cases, func(c vectorcase.Case) bool { return c.Name == t.name })
	mounts := []string{}

	for _, step := range slices.Concat(t.Cases[at].Steps, t.Cases[at].Cleanup) {
		if step.Program == nil || t.programs[step.Program.Run[0]] != "" {
			continue
		}

		word := step.Program.Run[0]

		path, err := t.programAt(word)
		if err != nil {
			return nil, err
		}

		t.programs[word] = path

		if strings.Contains(word, "/") {
			t.programs[word] = filepath.Join(placeOfThePrograms, fmt.Sprint(len(t.programs)), filepath.Base(path))
			mounts = append(mounts, "--ro-bind", path, t.programs[word])
		}
	}

	return mounts, nil
}

func (s Stage) programAt(word string) (string, error) {
	candidates := []string{inside(s.RootDir, word)}

	if !strings.Contains(word, "/") {
		candidates = nil
		for _, directory := range strings.Split(searchPath, ":") {
			candidates = append(candidates, filepath.Join(directory, word))
		}
	}

	for _, candidate := range candidates {
		if found, err := os.Stat(candidate); err == nil && found.Mode().IsRegular() {
			return filepath.Abs(candidate)
		}
	}

	return "", fmt.Errorf("the program %s is missing, the runner looked for %s", word, strings.Join(candidates, " and "))
}
