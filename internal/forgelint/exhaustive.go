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

package forgelint

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/enginealias"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
)

const (
	exhaustive       = "exhaustive"
	exhaustiveRepair = "Repair: add a stage with the runner forge://go-lint, and write exhaustive under linters.enable and generated: disable under linters.exclusions"
)

type golangciLint struct {
	Linters struct {
		Default    string   `json:"default"`
		Enable     []string `json:"enable"`
		Disable    []string `json:"disable"`
		Exclusions struct {
			Generated   string          `json:"generated"`
			Paths       []string        `json:"paths"`
			PathsExcept []string        `json:"paths-except"`
			Rules       []exclusionRule `json:"rules"`
		} `json:"exclusions"`
		Settings struct {
			Exhaustive struct {
				Check             []string `json:"check"`
				DefaultIsEnough   bool     `json:"default-signifies-exhaustive"`
				OnlyMarked        bool     `json:"explicit-exhaustive-switch"`
				IgnoreEnumMembers string   `json:"ignore-enum-members"`
				IgnoreEnumTypes   string   `json:"ignore-enum-types"`
			} `json:"exhaustive"`
		} `json:"settings"`
	} `json:"linters"`
	Issues struct {
		New              bool   `json:"new"`
		NewFromMergeBase string `json:"new-from-merge-base"`
		NewFromPatch     string `json:"new-from-patch"`
		NewFromRev       string `json:"new-from-rev"`
	} `json:"issues"`
	Run struct {
		IssuesExitCode *int `json:"issues-exit-code"`
	} `json:"run"`
}

type exclusionRule struct {
	Linters    []string `json:"linters"`
	Path       string   `json:"path"`
	PathExcept string   `json:"path-except"`
}

func checkForgottenCasesAreFound(rootDir string, cfg forgeConfig, reconcilers []string) []Finding {
	reason := "no test stage runs golangci-lint"

	for _, stage := range cfg.Test {
		config, wrong, runs := stageOfGolangciLint(rootDir, stage, cfg.Engines)
		if !runs {
			continue
		}

		if reason = wrong; reason == "" {
			reason = whyACaseStaysForgotten(rootDir, config, reconcilers)
		}

		if reason == "" {
			return nil
		}
	}

	return []Finding{{
		Rule:    "forge-lint-missing-exhaustive",
		Path:    "forge.yaml",
		Message: reason + ", so nothing finds a state that a reconciler forgets. " + exhaustiveRepair,
	}}
}

func stageOfGolangciLint(rootDir string, stage entry, aliases []enginealias.Alias) (config, wrong string, runs bool) {
	config = ".golangci.yaml"
	if _, err := os.Stat(filepath.Join(rootDir, ".golangci.yml")); err == nil {
		config = ".golangci.yml"
	}

	if enginealias.Runs("go-lint", stage.Runner, aliases) {
		return config, "", true
	}

	words := wordsOf(stage)

	at := slices.IndexFunc(words, func(word string) bool {
		program, _, _ := strings.Cut(path.Base(word), "@")
		return program == "golangci-lint"
	})
	if at < 0 {
		return "", "", false
	}

	arguments := words[at+1:]
	if len(arguments) == 0 {
		return "", fmt.Sprintf("the stage %s runs golangci-lint without run", stage.Name), true
	}

	if arguments[0] != "run" {
		return "", fmt.Sprintf("the stage %s runs golangci-lint %s", stage.Name, arguments[0]), true
	}

	for i := 1; i < len(arguments); i++ {
		value, named := strings.CutPrefix(arguments[i], "--config=")

		switch {
		case named:
			config = value
		case (arguments[i] == "--config" || arguments[i] == "-c") && i+1 < len(arguments):
			i++
			config = arguments[i]
		case arguments[i] != "./...":
			return "", fmt.Sprintf("the stage %s runs golangci-lint with %s and may only name --config", stage.Name, arguments[i]), true
		}
	}

	return config, "", true
}

func wordsOf(stage entry) []string {
	command, _ := stage.Spec["command"].(string)
	args, _ := stage.Spec["args"].([]any)
	words := []string{command}

	for _, arg := range args {
		if text, isText := arg.(string); isText {
			words = append(words, strings.Fields(text)...)
		}
	}

	return words
}

func whyACaseStaysForgotten(rootDir, config string, reconcilers []string) string {
	content, err := os.ReadFile(filepath.Join(rootDir, config))
	if errors.Is(err, fs.ErrNotExist) {
		return config + " is missing"
	}

	if err != nil {
		return err.Error()
	}

	lint := golangciLint{}
	if err := yaml12.Decode(content, &lint); err != nil {
		return fmt.Sprintf("%s is no YAML of golangci-lint, %v", config, err)
	}

	linters, settings := lint.Linters, lint.Linters.Settings.Exhaustive
	enabled := linters.Default == "all" || slices.Contains(linters.Enable, exhaustive)

	for _, one := range []struct {
		hides  bool
		reason string
	}{
		{!enabled || slices.Contains(linters.Disable, exhaustive), "does not enable the linter exhaustive"},
		{linters.Exclusions.Generated != "disable", "leaves out generated code"},
		{settings.DefaultIsEnough, "accepts the branch default in place of a forgotten case"},
		{settings.OnlyMarked, "sets explicit-exhaustive-switch, and no generated switch has the mark"},
		{settings.IgnoreEnumMembers != "", "ignores states with ignore-enum-members"},
		{settings.IgnoreEnumTypes != "", "ignores types with ignore-enum-types"},
		{len(settings.Check) > 0 && !slices.Contains(settings.Check, "switch"), "checks no switch"},
		{lint.Issues.New, "shows only new findings with issues.new"},
		{lint.Issues.NewFromMergeBase != "", "shows only new findings with issues.new-from-merge-base"},
		{lint.Issues.NewFromPatch != "", "shows only new findings with issues.new-from-patch"},
		{lint.Issues.NewFromRev != "", "shows only new findings with issues.new-from-rev"},
		{lint.Run.IssuesExitCode != nil && *lint.Run.IssuesExitCode == 0, "accepts every finding with run.issues-exit-code"},
	} {
		if one.hides {
			return config + " " + one.reason
		}
	}

	for _, file := range reconcilers {
		if reason := lint.whyAFileIsLeftOut(file); reason != "" {
			return config + ": " + reason
		}
	}

	return ""
}

func (lint golangciLint) whyAFileIsLeftOut(file string) string {
	exclusions := lint.Linters.Exclusions

	patterns := slices.Concat(exclusions.Paths, exclusions.PathsExcept)
	for _, rule := range exclusions.Rules {
		patterns = append(patterns, rule.Path, rule.PathExcept)
	}

	for _, pattern := range patterns {
		if _, err := regexp.Compile(pattern); err != nil {
			return pattern + " is no regular expression"
		}
	}

	matches := func(pattern string) bool { return regexp.MustCompile(pattern).MatchString(file) }

	if i := slices.IndexFunc(exclusions.Paths, matches); i >= 0 {
		return fmt.Sprintf("exclusions.paths leaves out %s with %s", file, exclusions.Paths[i])
	}

	if len(exclusions.PathsExcept) > 0 && !slices.ContainsFunc(exclusions.PathsExcept, matches) {
		return "exclusions.paths-except leaves out " + file
	}

	for _, rule := range exclusions.Rules {
		ofExhaustive := len(rule.Linters) == 0 || slices.Contains(rule.Linters, exhaustive)
		ofTheFile := matches(rule.Path) && (rule.PathExcept == "" || !matches(rule.PathExcept))

		if ofExhaustive && ofTheFile {
			return "a rule of exclusions.rules leaves out the findings of exhaustive in " + file
		}
	}

	return ""
}
