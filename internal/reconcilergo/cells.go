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

package reconcilergo

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/gomodule"
)

const (
	cellDirectories = "internal/controller/*controller"
	cellFile        = "forge-dev.yaml"
)

type cellOnDisk struct {
	directory   string
	file        string
	reconcilers []reconciler
	findings    []Finding
}

func CheckProgram(root string) (reconcilers []string, findings []Finding, err error) {
	all, err := cellsOf(root)
	if err != nil {
		return nil, nil, err
	}

	for i, one := range all {
		for _, r := range one.reconcilers {
			reconcilers = append(reconcilers, one.directory+"/"+filePrefix+strings.ToLower(r.Object+r.Name)+reconcilerSuffix)
		}

		for _, found := range slices.Concat(one.findings, sharedWith(all[:i], one.file, one.reconcilers)) {
			if !slices.Contains(findings, found) {
				findings = append(findings, found)
			}
		}
	}

	return reconcilers, findings, nil
}

func FilesOf(srcDir string) ([]string, error) {
	place, err := cellOf(srcDir)
	if err != nil {
		return nil, err
	}

	definitions, err := definitionFiles(place.root)
	if err != nil {
		return nil, err
	}

	cells, err := cellsOf(place.root)
	if err != nil {
		return nil, err
	}

	files := append([]string{filepath.Join(place.root, gomodule.File)}, definitions...)

	for _, one := range cells {
		files = append(files, filepath.Join(place.root, one.directory, cellFile), filepath.Join(place.root, one.file))
	}

	slices.Sort(files)

	return slices.Compact(files), nil
}

func cellsOf(root string) ([]cellOnDisk, error) {
	declarations, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(cellDirectories), cellFile))
	if err != nil {
		return nil, fmt.Errorf("listing the controllers of %q: %w", root, err)
	}

	var all []cellOnDisk

	for _, declaration := range declarations {
		one, found, err := readCell(root, declaration)
		if err != nil {
			return nil, fmt.Errorf("reading the reconcilers of %s: %w", declaration, err)
		}

		if found {
			all = append(all, one)
		}
	}

	return all, nil
}

func readCell(root, declaration string) (one cellOnDisk, found bool, err error) {
	declared, err := os.ReadFile(declaration)
	if err != nil {
		return cellOnDisk{}, false, fmt.Errorf("reading the cell: %w", err)
	}

	config := struct {
		Kind   string `json:"kind"`
		Wiring struct {
			SpecPath string `json:"specPath"`
		} `json:"wiring"`
	}{}
	if err := yaml.Unmarshal(declared, &config); err != nil {
		return cellOnDisk{}, false, fmt.Errorf("parsing the cell: %w", err)
	}

	if config.Kind != CellKind {
		return cellOnDisk{}, false, nil
	}

	directory := filepath.Dir(declaration)
	file := filepath.Join(directory, filepath.FromSlash(config.Wiring.SpecPath))

	document, err := os.ReadFile(file)
	if err != nil {
		return cellOnDisk{}, false, fmt.Errorf("reading the declaration: %w", err)
	}

	if one.directory, err = inside(root, directory); err != nil {
		return cellOnDisk{}, false, err
	}

	if one.file, err = inside(root, file); err != nil {
		return cellOnDisk{}, false, err
	}

	one.reconcilers, one.findings = Check(one.file, document)

	return one, true, nil
}

func inside(root, path string) (string, error) {
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return "", fmt.Errorf("finding the place of %q: %w", path, err)
	}

	return filepath.ToSlash(relative), nil
}

func sharedWith(others []cellOnDisk, file string, reconcilers []reconciler) []Finding {
	c := &checker{file: file}

	for _, r := range reconcilers {
		for _, other := range others {
			for _, theirs := range other.reconcilers {
				if strings.EqualFold(theirs.Object+theirs.Name, r.Object+r.Name) {
					c.report(r.node, fmt.Sprintf("the cell %s already has a reconciler for %s in %s:%d", other.directory, r.Object+r.Name, other.file, theirs.node.Line), "keep one of the two reconcilers")
				}
			}
		}
	}

	return c.findings
}
