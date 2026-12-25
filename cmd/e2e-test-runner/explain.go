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
	"path"
	"path/filepath"
	"strings"

	"github.com/alexandremahdhaoui/forge/pkg/engineframework"
	"github.com/alexandremahdhaoui/forge/pkg/forge"
)

const (
	explain        = "explain"
	usageOfExplain = "usage: e2e-test-runner explain CASE, in the directory of forge.yaml"
)

func init() {
	if len(os.Args) < 2 || os.Args[1] != explain {
		return
	}

	if err := runExplain(os.Args[2:], ".", os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "e2e-test-runner: "+err.Error())
		os.Exit(1)
	}

	os.Exit(0)
}

func runExplain(names []string, rootDir string, out io.Writer) error {
	if len(names) != 1 {
		return errors.New(usageOfExplain)
	}

	config, err := forge.ReadSpecFromPath(filepath.Join(rootDir, forge.ConfigPath))
	if err != nil {
		return fmt.Errorf("reading the stages: %w", err)
	}

	files := []string{}

	for _, stage := range config.Test {
		if !playsCases(stage.Runner, config.Engines) {
			continue
		}

		text, isThere, err := explained(names[0], rootDir, stage)
		if err != nil {
			return fmt.Errorf("reading the stage %s: %w", stage.Name, err)
		}

		if isThere {
			_, err := io.WriteString(out, text)

			return err
		}

		files = append(files, fmt.Sprint(stage.Spec["cases"]))
	}

	if len(files) == 0 {
		return errors.New("no stage of forge.yaml uses the runner e2e-test-runner")
	}

	return fmt.Errorf("no case has the name %s in %s", names[0], strings.Join(files, " and "))
}

func explained(name, rootDir string, stage forge.TestSpec) (text string, isThere bool, err error) {
	if err := engineframework.RefuseSpec(openAPIDocument, stage.Spec); err != nil {
		return "", false, err
	}

	spec, err := FromMap(stage.Spec)
	if err != nil {
		return "", false, err
	}

	read, err := stageOf(rootDir, spec)
	if err != nil {
		return "", false, err
	}

	text, isThere, err = read.Explain(name)

	return spec.Cases + ": " + text, isThere, err
}

func playsCases(runner string, engines []forge.EngineConfig) bool {
	for _, engine := range engines {
		if runner == "alias://"+engine.Alias {
			runner = engine.Engine
		}
	}

	return path.Base(runner) == Name
}
