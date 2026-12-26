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

package goldenpath

import (
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/gomodule"
)

const (
	GoDriverDirectory = "internal/driver"

	goWiring   = "wiring.yaml"
	goDeciders = "internal/controller"
)

var goSpecFiles = []string{"controllers.yaml", goWiring, CommandsOfGo + "/cli.yaml", "e2e/cases.yaml"}

func checkGo(rootDir string) ([]Finding, error) {
	program, err := readGoProgram(rootDir)
	if err != nil {
		return nil, fmt.Errorf("reading the program: %w", err)
	}

	findings, err := checkGoSpecPlaces(rootDir)
	if err != nil {
		return nil, err
	}

	for _, directory := range []string{goDeciders, GoDriverDirectory} {
		if !dirExists(filepath.Join(rootDir, directory)) {
			findings = append(findings, Finding{Rule: "go-layout", Path: directory, Message: "the directory is missing, every program has controllers and a driver"})
		}
	}

	findings = slices.Concat(
		findings, program.checkPlaces(), program.checkDirections(), program.checkConstructors(), program.checkOutside(),
		program.checkEnvironment(), program.checkHiddenUses(), program.checkTypes(),
	)

	if fileExists(filepath.Join(rootDir, goWiring)) {
		findings = append(findings, program.checkWrittenAdapters()...)
	}

	return findings, nil
}

func (p goProgram) checkPlaces() []Finding {
	findings := []Finding{}

	report := func(f goFile, message string) {
		findings = append(findings, Finding{Rule: "go-layout", Path: f.path, Message: message})
	}

	for _, f := range p.files {
		layer, isALayer := goLayers[f.layer]
		packageName := strings.TrimSuffix(f.tree.Name.Name, "_test")

		switch {
		case !isALayer && !f.isGenerated && strings.HasPrefix(f.path, "internal/"):
			report(f, "the file stands outside of the layers, move it to internal/adapter, internal/controller, internal/driver, internal/types or internal/util")
		case !isALayer:
		case f.name == "" || strings.Contains(f.name, "/"):
			report(f, fmt.Sprintf("each package stands directly below its layer, move the file to internal/%s/NAME%s", f.layer, layer.suffix))
		case !strings.HasSuffix(f.name, layer.suffix) || f.name == layer.suffix:
			report(f, fmt.Sprintf("the name of the directory ends with %s, rename it to internal/%s/%s%s", layer.suffix, f.layer, f.name, layer.suffix))
		case packageName != f.name:
			report(f, fmt.Sprintf("the package is named %s and its directory %s, use one name", packageName, path.Base(f.name)))
		}
	}

	return findings
}

func checkGoSpecPlaces(rootDir string) ([]Finding, error) {
	findings := []Finding{}

	err := filepath.WalkDir(rootDir, func(full string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.IsDir() {
			if full != rootDir && isOutsideOfTheGoProgram(full, entry.Name()) {
				return filepath.SkipDir
			}

			return nil
		}

		relative, err := filepath.Rel(rootDir, full)
		if err != nil {
			return err
		}

		place := filepath.ToSlash(relative)
		if fault := faultOfASpecFile(place, goSpecFiles, gomodule.File); fault != "" {
			findings = append(findings, Finding{Rule: "go-spec-place", Path: place, Message: fault})
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("looking for spec files in %q: %w", rootDir, err)
	}

	return findings, nil
}

func isOutsideOfTheGoProgram(directory, name string) bool {
	return isOutsideOfTheProject(directory, name) || name == "testdata" || fileExists(filepath.Join(directory, gomodule.File))
}
