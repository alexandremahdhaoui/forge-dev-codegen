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
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargocrate"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/enginealias"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/gomodule"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
)

type Finding struct {
	Rule    string
	Path    string
	Message string
}

type Options struct {
	RootDir string
}

type entry struct {
	Name   string                 `json:"name"`
	Engine string                 `json:"engine"`
	Runner string                 `json:"runner"`
	Spec   map[string]interface{} `json:"spec"`
}

type forgeConfig struct {
	Name              string                 `json:"name"`
	ArtifactStorePath string                 `json:"artifactStorePath"`
	Build             []entry                `json:"build"`
	Test              []entry                `json:"test"`
	Engines           []enginealias.Alias    `json:"engines"`
	Factory           map[string]interface{} `json:"factory"`
}

func Check(opts Options) ([]Finding, error) {
	rootDir := opts.RootDir
	if rootDir == "" {
		rootDir = "."
	}

	forgeYAMLPath := filepath.Join(rootDir, "forge.yaml")
	raw, err := os.ReadFile(forgeYAMLPath)
	if err != nil {
		return nil, fmt.Errorf("reading %q: %w", forgeYAMLPath, err)
	}

	var cfg forgeConfig
	if err := yaml12.Decode(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parsing %q: %w", forgeYAMLPath, err)
	}

	var findings []Finding

	findings = append(findings, checkEngineURIs(cfg.Build, "build")...)
	findings = append(findings, checkEngineURIs(cfg.Test, "test")...)

	findings = append(findings, checkHackScripts(rootDir, cfg.Build, "build")...)
	findings = append(findings, checkHackScripts(rootDir, cfg.Test, "test")...)

	findings = append(findings, checkUnitStageHasRunner(cfg.Test)...)

	if strings.TrimSpace(cfg.ArtifactStorePath) == "" {
		findings = append(findings, Finding{
			Rule:    "forge-lint-missing-artifact-store-path",
			Path:    "forge.yaml",
			Message: "missing required field artifactStorePath",
		})
	}

	reconcilerFindings, err := checkReconcilers(rootDir, cfg)
	if err != nil {
		return nil, err
	}
	findings = append(findings, reconcilerFindings...)

	answerFindings, err := checkAnswers(rootDir, cfg)
	if err != nil {
		return nil, err
	}
	findings = append(findings, answerFindings...)

	if isRustRepo(rootDir, cfg) {
		findings = append(findings, checkRustUsesGoBuild(cfg.Build)...)

		layerFindings, err := checkLayersAreChecked(rootDir, cfg)
		if err != nil {
			return nil, err
		}
		findings = append(findings, layerFindings...)
	}

	isGo := isGeneratedGoProgram(rootDir)
	if isGo {
		findings = append(findings, checkStageOf("goldenpath-lint", "forge-lint-missing-goldenpath", "nothing keeps the layers of this program apart", cfg)...)
	}

	if isGo || isRustRepo(rootDir, cfg) {
		caseFindings, err := checkPlayedCases(rootDir, cfg)
		if err != nil {
			return nil, err
		}
		findings = append(findings, caseFindings...)
	}

	return findings, nil
}

func isGeneratedGoProgram(rootDir string) bool {
	for _, file := range []string{gomodule.File, "wiring.yaml"} {
		if _, err := os.Stat(filepath.Join(rootDir, file)); err != nil {
			return false
		}
	}

	return true
}

func checkPlayedCases(rootDir string, cfg forgeConfig) ([]Finding, error) {
	sources, err := casesOfTheRunner(cfg)
	if err != nil {
		return nil, err
	}

	findings := []Finding{}

	if !playsTheGeneratedCases(sources) {
		findings = checkCasesRunInTheSandbox(rootDir, cfg.Test)

		if len(sources) == 0 || isThere(rootDir, generatedCases) {
			sources = append(sources, generatedCases)
		}
	}

	missing, err := checkCasesOf(rootDir, sources)

	return append(findings, missing...), err
}

func checkStageOf(engine, rule, without string, cfg forgeConfig) []Finding {
	if slices.ContainsFunc(cfg.Test, func(stage entry) bool { return enginealias.Runs(engine, stage.Runner, cfg.Engines) }) {
		return nil
	}

	return []Finding{{Rule: rule, Path: "forge.yaml", Message: fmt.Sprintf("no test stage runs the engine %s, so %s", engine, without)}}
}

func checkLayersAreChecked(rootDir string, cfg forgeConfig) ([]Finding, error) {
	if _, err := os.Stat(filepath.Join(rootDir, "Cargo.toml")); os.IsNotExist(err) {
		return nil, nil
	}

	crate, err := cargocrate.Read(context.Background(), rootDir)
	if err != nil || !crate.HasLayers() {
		return nil, err
	}

	return slices.Concat(
		checkStageOf("layer-check", "forge-lint-missing-layer-check", "nothing keeps the layers of this crate apart", cfg),
		checkStageOf("goldenpath-lint", "forge-lint-missing-goldenpath", "nothing keeps the files of this crate in the directories of the layout", cfg),
	), nil
}

func checkEngineURIs(entries []entry, section string) []Finding {
	var findings []Finding
	for _, e := range entries {
		uri := e.Engine
		if uri == "" {
			uri = e.Runner
		}
		if uri == "" {
			continue
		}
		if strings.HasPrefix(uri, "go://") {
			findings = append(findings, Finding{
				Rule:    "forge-lint-go-uri",
				Path:    fmt.Sprintf("%s[%s]", section, e.Name),
				Message: fmt.Sprintf("engine URI %q uses the stale go:// scheme", uri),
			})
			continue
		}
		if !strings.HasPrefix(uri, "forge://") && !strings.HasPrefix(uri, "alias://") {
			findings = append(findings, Finding{
				Rule:    "forge-lint-unknown-scheme",
				Path:    fmt.Sprintf("%s[%s]", section, e.Name),
				Message: fmt.Sprintf("engine URI %q must start with forge:// or alias://", uri),
			})
		}
	}
	return findings
}

func checkHackScripts(rootDir string, entries []entry, section string) []Finding {
	var findings []Finding
	for _, e := range entries {
		command, _ := e.Spec["command"].(string)
		if command != "sh" && command != "bash" {
			continue
		}

		rawArgs, ok := e.Spec["args"]
		if !ok {
			continue
		}
		args, ok := rawArgs.([]interface{})
		if !ok {
			continue
		}

		for _, rawArg := range args {
			arg, ok := rawArg.(string)
			if !ok {
				continue
			}
			for _, token := range strings.Fields(arg) {
				if !strings.Contains(token, "hack/") {
					continue
				}

				var scriptPath string
				if strings.HasPrefix(token, "../") {
					scriptPath = token
				} else {
					idx := strings.Index(token, "hack/")
					scriptPath = token[idx:]
				}

				fullPath := filepath.Join(rootDir, scriptPath)
				if _, err := os.Stat(fullPath); os.IsNotExist(err) {
					findings = append(findings, Finding{
						Rule:    "forge-lint-missing-hack-script",
						Path:    fmt.Sprintf("%s[%s]", section, e.Name),
						Message: fmt.Sprintf("references %q which does not exist", scriptPath),
					})
				}
			}
		}
	}
	return findings
}

func checkUnitStageHasRunner(testEntries []entry) []Finding {
	var findings []Finding
	for _, e := range testEntries {
		if e.Name == "unit" && e.Runner == "" {
			findings = append(findings, Finding{
				Rule:    "forge-lint-unit-stage-missing-runner",
				Path:    "test[unit]",
				Message: "test stage named unit has no runner",
			})
		}
	}
	return findings
}

func checkRustUsesGoBuild(buildEntries []entry) []Finding {
	var findings []Finding
	for _, e := range buildEntries {
		if e.Engine == "forge://go-build" {
			findings = append(findings, Finding{
				Rule:    "forge-lint-rust-uses-go-build",
				Path:    fmt.Sprintf("build[%s]", e.Name),
				Message: "a Rust repo must never use forge://go-build; use forge://generic-builder",
			})
		}
	}
	return findings
}

func isRustRepo(rootDir string, cfg forgeConfig) bool {
	if _, ok := cfg.Factory["crate"]; ok {
		return true
	}
	if _, err := os.Stat(filepath.Join(rootDir, "Cargo.toml")); err == nil {
		return true
	}
	return false
}
