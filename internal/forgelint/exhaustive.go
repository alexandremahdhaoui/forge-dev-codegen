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
	"slices"
	"strings"

	"sigs.k8s.io/yaml"
)

const exhaustiveRepair = "Repair: add a stage with the runner forge://go-lint, and write exhaustive under linters.enable and generated: disable under linters.exclusions"

func checkForgottenCasesAreFound(rootDir string, cfg forgeConfig) []Finding {
	reason := "no test stage runs golangci-lint"

	for _, stage := range cfg.Test {
		config, runs := configOfGolangciLint(rootDir, stage, cfg.Engines)
		if !runs {
			continue
		}

		if reason = whyACaseStaysForgotten(rootDir, config); reason == "" {
			return nil
		}
	}

	return []Finding{{
		Rule:    "forge-lint-missing-exhaustive",
		Path:    "forge.yaml",
		Message: reason + ", so nothing finds a state that a reconciler forgets. " + exhaustiveRepair,
	}}
}

func configOfGolangciLint(rootDir string, stage entry, aliases []alias) (config string, runs bool) {
	config = ".golangci.yaml"
	if _, err := os.Stat(filepath.Join(rootDir, ".golangci.yml")); err == nil {
		config = ".golangci.yml"
	}

	if runsEngine("go-lint", stage.Runner, aliases) {
		return config, true
	}

	words := wordsOf(stage)
	runs = slices.ContainsFunc(words, func(word string) bool {
		program, _, _ := strings.Cut(path.Base(word), "@")
		return program == "golangci-lint"
	})

	for i, word := range words {
		if value, named := strings.CutPrefix(word, "--config="); named {
			config = value
		}

		if (word == "--config" || word == "-c") && i+1 < len(words) {
			config = words[i+1]
		}
	}

	return config, runs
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

func whyACaseStaysForgotten(rootDir, config string) string {
	content, err := os.ReadFile(filepath.Join(rootDir, config))
	if errors.Is(err, fs.ErrNotExist) {
		return config + " is missing"
	}

	if err != nil {
		return err.Error()
	}

	lint := struct {
		Linters struct {
			Default    string   `json:"default"`
			Enable     []string `json:"enable"`
			Disable    []string `json:"disable"`
			Exclusions struct {
				Generated string `json:"generated"`
			} `json:"exclusions"`
			Settings struct {
				Exhaustive struct {
					DefaultIsEnough bool `json:"default-signifies-exhaustive"`
				} `json:"exhaustive"`
			} `json:"settings"`
		} `json:"linters"`
	}{}
	if err := yaml.Unmarshal(content, &lint); err != nil {
		return fmt.Sprintf("%s is no YAML of golangci-lint, %v", config, err)
	}

	enabled := lint.Linters.Default == "all" || slices.Contains(lint.Linters.Enable, "exhaustive")

	switch {
	case !enabled || slices.Contains(lint.Linters.Disable, "exhaustive"):
		return config + " does not enable the linter exhaustive"
	case lint.Linters.Exclusions.Generated != "disable":
		return config + " leaves out generated code"
	case lint.Linters.Settings.Exhaustive.DefaultIsEnough:
		return config + " accepts the branch default in place of a forgotten case"
	}

	return ""
}
