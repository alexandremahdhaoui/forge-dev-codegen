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

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/enginealias"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
	"github.com/alexandremahdhaoui/forge/pkg/engineframework"
	"github.com/alexandremahdhaoui/forge/pkg/forge"
)

const help = `e2e-test-runner plays the end to end cases of a command line tool.
forge starts this program for a test stage with the runner e2e-test-runner.

  e2e-test-runner explain CASE    print what the runner does for one case, in the directory of forge.yaml
  e2e-test-runner docs list       list the documents of this engine
  e2e-test-runner version         print the version
  e2e-test-runner --mcp           serve forge
`

func init() {
	if len(os.Args) < 2 {
		return
	}

	switch os.Args[1] {
	case "help", "--help", "-h":
		fmt.Print(help)
	case "explain":
		if err := runExplain(os.Args[2:], ".", os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "e2e-test-runner: "+err.Error())
			os.Exit(1)
		}
	default:
		return
	}

	os.Exit(0)
}

type stageOfForge struct {
	Name   string         `json:"name"`
	Runner string         `json:"runner"`
	Spec   map[string]any `json:"spec"`
}

func runExplain(names []string, rootDir string, out io.Writer) error {
	if len(names) != 1 {
		return errors.New("explain takes the name of one case")
	}

	project, err := os.ReadFile(filepath.Join(rootDir, forge.ConfigPath))
	if err != nil {
		return fmt.Errorf("reading the stages: %w", err)
	}

	var config struct {
		Engines []enginealias.Alias `json:"engines"`
		Test    []stageOfForge      `json:"test"`
	}

	if err := yaml12.Decode(project, &config); err != nil {
		return fmt.Errorf("reading the stages: %w", err)
	}

	files, texts := []string{}, []string{}

	for _, stage := range config.Test {
		if !enginealias.Runs(Name, stage.Runner, config.Engines) {
			continue
		}

		text, isThere, err := explained(names[0], rootDir, stage)
		if err != nil {
			return fmt.Errorf("reading the stage %s: %w", stage.Name, err)
		}

		if isThere {
			texts = append(texts, text)
		}

		files = append(files, fmt.Sprint(stage.Spec["cases"]))
	}

	if len(files) == 0 {
		return errors.New("no stage of forge.yaml uses the runner e2e-test-runner")
	}

	if len(texts) == 0 {
		return fmt.Errorf("no case has the name %s in %s", names[0], strings.Join(files, " and "))
	}

	_, err = io.WriteString(out, strings.Join(texts, "\n"))

	return err
}

func explained(name, rootDir string, stage stageOfForge) (text string, isThere bool, err error) {
	if err := engineframework.RefuseSpec(openAPIDocument, stage.Spec); err != nil {
		return "", false, err
	}

	spec, err := FromMap(stage.Spec)
	if err != nil {
		return "", false, err
	}

	read, err := stageOf(rootDir, spec, nil)
	if err != nil {
		return "", false, err
	}

	text, isThere, err = read.Explain(name)

	return fmt.Sprintf("the stage %s plays a case of %s: %s", stage.Name, spec.Cases, text), isThere, err
}
