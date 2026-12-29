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

package cellreads

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/gomodule"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexgo"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/reconcilergo"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const cargoFile = "Cargo.toml"

func OfCell(srcDir string) ([]string, error) {
	return ofCellBelow(cargoFile, goldenpath.DriverDirectory, srcDir)
}

func OfGoCell(srcDir string) ([]string, error) {
	return ofCellBelow(gomodule.File, goldenpath.GoDriverDirectory, srcDir)
}

func configsOfDrivers(root, driverDirectory string) ([]string, error) {
	configs, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(driverDirectory), "*", program.CellConfigFile))
	if err != nil {
		return nil, fmt.Errorf("listing the drivers below %q: %w", root, err)
	}

	return configs, nil
}

func ofCellBelow(fileAtTheRoot, driverDirectory, srcDir string) ([]string, error) {
	absolute, err := filepath.Abs(srcDir)
	if err != nil {
		return nil, fmt.Errorf("listing the files that the cell %q reads: %w", srcDir, err)
	}

	for root := absolute; ; root = filepath.Dir(root) {
		if exists(filepath.Join(root, fileAtTheRoot)) {
			config := filepath.Join(root, program.CellConfigFile)

			drivers, err := configsOfDrivers(root, driverDirectory)
			if err != nil {
				return nil, err
			}

			files := append(drivers, filepath.Join(root, fileAtTheRoot), filepath.Join(root, controllers.File), config)

			if exists(config) {
				documents, err := documentsOf(config)
				if err != nil {
					return nil, err
				}

				files = append(files, documents...)
			}

			return existing(absolute, files...)
		}

		if root == filepath.Dir(root) {
			return []string{}, nil
		}
	}
}

func OfReconcilers(srcDir string) ([]string, error) {
	absolute, err := filepath.Abs(srcDir)
	if err != nil {
		return nil, fmt.Errorf("listing the files that the cell %q reads: %w", srcDir, err)
	}

	files, err := reconcilergo.FilesOf(absolute)
	if err != nil {
		return nil, fmt.Errorf("listing the files that the cell %q reads: %w", srcDir, err)
	}

	return existing(absolute, files...)
}

func OfRoot(srcDir string, cells []string) ([]string, error) {
	files := []string{
		filepath.Join(srcDir, cargoFile),
		filepath.Join(srcDir, controllers.File),
		filepath.Join(srcDir, goldenpath.UtilDirectory),
	}
	for _, cell := range cells {
		files = append(files, filepath.Join(srcDir, "src", cell, cellmanifest.FileName))
	}

	spec, err := controllers.Read(srcDir)
	if err != nil {
		return nil, fmt.Errorf("listing the directories of concrete functions: %w", err)
	}

	for _, directory := range hexrust.DirectoriesOfConcreteFunctions(&spec) {
		files = append(files, filepath.Join(srcDir, directory))
	}

	drivers, err := configsOfDrivers(srcDir, goldenpath.DriverDirectory)
	if err != nil {
		return nil, err
	}

	return existing(srcDir, append(files, drivers...)...)
}

func OfGoRoot(srcDir string, cells []string) ([]string, error) {
	spec, err := controllers.Go.Read(srcDir)
	if err != nil {
		return nil, fmt.Errorf("listing the files of concrete functions: %w", err)
	}

	if len(spec.Reconcilers) > 0 {
		files, err := reconcilergo.FilesOf(filepath.Join(srcDir, filepath.FromSlash(reconcilergo.Place)))
		if err != nil {
			return nil, fmt.Errorf("listing the files of the operator: %w", err)
		}

		return existing(srcDir, append(files, filepath.Join(srcDir, controllers.File))...)
	}

	files := []string{gomodule.File, controllers.File}
	files = append(files, hexgo.FilesOfConcreteFunctions(&spec)...)

	for _, cell := range cells {
		files = append(files, path.Join("internal", cell, cellmanifest.FileName), path.Join("internal", cell, program.CellConfigFile))
	}

	for i := range files {
		files[i] = filepath.Join(srcDir, filepath.FromSlash(files[i]))
	}

	drivers, err := configsOfDrivers(srcDir, goldenpath.GoDriverDirectory)
	if err != nil {
		return nil, err
	}

	return existing(srcDir, append(files, drivers...)...)
}

func OfTests(srcDir string) ([]string, error) {
	root := filepath.Dir(filepath.Clean(srcDir))
	files := []string{
		filepath.Join(root, cargoFile),
		filepath.Join(root, controllers.File),
		filepath.Join(root, configgen.SpecFile),
		filepath.Join(root, program.CellConfigFile),
	}

	if config := filepath.Join(root, program.CellConfigFile); exists(config) {
		documents, err := documentsOf(config)
		if err != nil {
			return nil, err
		}

		files = append(files, documents...)
	}

	drivers, err := configsOfDrivers(root, goldenpath.DriverDirectory)
	if err != nil {
		return nil, err
	}

	for _, driver := range drivers {
		documents, err := documentsOf(driver)
		if err != nil {
			return nil, err
		}

		files = append(files, driver, filepath.Join(filepath.Dir(driver), cellmanifest.FileName))
		files = append(files, documents...)
	}

	return existing(srcDir, files...)
}

func documentsOf(cellConfig string) ([]string, error) {
	source, err := os.ReadFile(cellConfig)
	if err != nil {
		return nil, fmt.Errorf("listing the documents of a cell: %w", err)
	}

	type document struct {
		SpecPath string `json:"specPath"`
	}

	var config struct {
		OpenAPI document `json:"openapi"`
		Proto   document `json:"proto"`
		Wiring  document `json:"wiring"`
	}
	if err := yaml12.Decode(source, &config); err != nil {
		return nil, fmt.Errorf("listing the documents of %s: %w", cellConfig, err)
	}

	files := []string{}

	for _, d := range []document{config.OpenAPI, config.Proto, config.Wiring} {
		if d.SpecPath != "" {
			files = append(files, filepath.Join(filepath.Dir(cellConfig), d.SpecPath))
		}
	}

	return files, nil
}

func existing(srcDir string, files ...string) ([]string, error) {
	reads := []string{}

	for _, file := range files {
		for !exists(file) && file != filepath.Dir(file) {
			file = filepath.Dir(file)
		}

		relative, err := filepath.Rel(srcDir, file)
		if err != nil {
			return nil, fmt.Errorf("naming %s from %s: %w", file, srcDir, err)
		}

		reads = append(reads, filepath.ToSlash(relative))
	}

	slices.Sort(reads)

	return slices.Compact(reads), nil
}

func exists(path string) bool {
	_, err := os.Stat(path)

	return err == nil
}
