// Copyright 2024 Alexandre Mahdhaoui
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
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/generatedfile"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const (
	cellMarker = "forge-dev.yaml"
	moduleFile = "mod.rs"
	cellPlaces = "move a server to " + DriverDirectory + "/PROTOCOL and a client to " + AdapterDirectory + "/" + AnyName
)

type layerDirectory struct {
	path   string
	layer  string
	own    string
	isCell bool
}

func checkRust(rootDir string, cratesOfEveryLayer []string) ([]Finding, error) {
	var findings []Finding

	if !fileExists(filepath.Join(rootDir, "Cargo.toml")) {
		return append(findings, Finding{Rule: "rust-cargo-toml", Path: "Cargo.toml", Message: "missing Cargo.toml"}), nil
	}

	if !fileExists(filepath.Join(rootDir, "src/lib.rs")) {
		return append(findings, Finding{Rule: "rust-lib-rs", Path: "src/lib.rs", Message: "missing src/lib.rs"}), nil
	}

	manifestFindings, err := checkCargoManifest(rootDir, cratesOfEveryLayer)
	if err != nil {
		return nil, err
	}
	findings = append(findings, manifestFindings...)

	if !fileExists(filepath.Join(rootDir, "forge.yaml")) {
		findings = append(findings, Finding{Rule: "rust-forge-yaml", Path: "forge.yaml", Message: "missing forge.yaml"})
	}

	hasGenerated, err := treeHasZzGenerated(filepath.Join(rootDir, "src"))
	if err != nil {
		return nil, err
	}
	if hasGenerated && !fileExists(filepath.Join(rootDir, cellMarker)) {
		findings = append(findings, Finding{
			Rule:    "rust-forge-dev-yaml",
			Path:    cellMarker,
			Message: "missing forge-dev.yaml although zz_generated files exist under src",
		})
	}

	directories, err := layerDirectories(rootDir)
	if err != nil {
		return nil, err
	}

	files, err := layerFiles(rootDir, directories)
	if err != nil {
		return nil, err
	}

	for _, check := range []func(string, []layerDirectory) ([]Finding, error){
		checkPlaces,
		checkSpecPlaces,
		checkCells,
		checkNoStrayFiles,
		checkEveryFileIsMounted,
		checkClippyLink,
		checkModuleRoots,
	} {
		checkFindings, err := check(rootDir, directories)
		if err != nil {
			return nil, err
		}
		findings = append(findings, checkFindings...)
	}

	for _, check := range []func(string, []rustFile) ([]Finding, error){
		checkNoCodeIsHidden,
		checkCellsStandAlone,
		checkUtilIsPure,
		checkConcreteFunctions,
		checkAdaptersAreGenerated,
	} {
		checkFindings, err := check(rootDir, files)
		if err != nil {
			return nil, err
		}
		findings = append(findings, checkFindings...)
	}

	return findings, nil
}

func layerDirectories(rootDir string) ([]layerDirectory, error) {
	var directories []layerDirectory

	for _, layer := range layerNames() {
		directory := "src/" + layer
		if directory == BinDirectory || !dirExists(filepath.Join(rootDir, directory)) {
			continue
		}

		directories = append(directories, layerDirectory{path: directory, layer: layer})

		if !isListed(directory + "/" + AnyName) {
			continue
		}

		entries, err := entriesOf(rootDir, directory)
		if err != nil {
			return nil, err
		}

		for _, entry := range entries {
			own := directory + "/" + entry.Name()
			if !entry.IsDir() || !isDirectoryOfTheLayout(own) {
				continue
			}

			holds, isCell, err := holdsRustOrACell(rootDir, own)
			if err != nil {
				return nil, err
			}

			if holds {
				directories = append(directories, layerDirectory{path: own, layer: layer, own: entry.Name(), isCell: isCell})
			}
		}
	}

	return directories, nil
}

func holdsRustOrACell(rootDir, directory string) (holds, isCell bool, err error) {
	full := filepath.Join(rootDir, directory)
	if fileExists(filepath.Join(full, cellMarker)) {
		return true, true, nil
	}

	holds, err = treeHasRust(full)

	return holds, false, err
}

func checkPlaces(rootDir string, _ []layerDirectory) ([]Finding, error) {
	var findings []Finding

	err := filepath.WalkDir(filepath.Join(rootDir, "src"), func(full string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		relative, err := filepath.Rel(rootDir, full)
		if err != nil {
			return err
		}

		place := filepath.ToSlash(relative)

		if !entry.IsDir() {
			if fault := fileFault(place); fault != "" {
				findings = append(findings, Finding{Rule: "rust-src-layout", Path: place, Message: fault})
			}

			return nil
		}

		fault := DirectoryFault(place)
		if fault == "" {
			return nil
		}

		holds, isCell, err := holdsRustOrACell(rootDir, place)
		if err != nil || !holds {
			return err
		}

		if isCell && !isListed(DriverDirectory+"/"+path.Base(place)) {
			fault = place + " is not a directory of the layout, " + cellPlaces
		}

		findings = append(findings, Finding{Rule: "rust-src-layout", Path: place, Message: fault})

		return filepath.SkipDir
	})
	if err != nil {
		return nil, fmt.Errorf("looking for wrong places in %q: %w", rootDir, err)
	}

	return findings, nil
}

func fileFault(file string) string {
	directory, name := path.Dir(file), path.Base(file)
	isRust := path.Ext(name) == ".rs"

	switch {
	case directory == "src" && name == "main.rs":
		return file + " stands beside lib.rs, move the file to " + BinDirectory
	case directory == "src" && isRust && name != "lib.rs":
		return file + " stands beside lib.rs, move its code to its layer, src holds only " + inWords(layerNames())
	case directory == DriverDirectory && isRust && name != moduleFile:
		return file + " has no directory of its own, move the file to " + DriverDirectory + "/" + AnyName
	case name == cellMarker && path.Dir(directory) != DriverDirectory && path.Dir(directory) != AdapterDirectory:
		return directory + " is no place for a cell, " + cellPlaces
	default:
		return ""
	}
}

func checkSpecPlaces(rootDir string, _ []layerDirectory) ([]Finding, error) {
	var findings []Finding

	err := filepath.WalkDir(rootDir, func(full string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.IsDir() {
			if full != rootDir && isOutsideOfTheProject(full, entry.Name()) {
				return filepath.SkipDir
			}

			return nil
		}

		relative, err := filepath.Rel(rootDir, full)
		if err != nil {
			return err
		}

		place := filepath.ToSlash(relative)
		if fault := SpecFileFault(place); fault != "" {
			findings = append(findings, Finding{Rule: "rust-spec-place", Path: place, Message: fault})
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("looking for spec files in %q: %w", rootDir, err)
	}

	return findings, nil
}

func isOutsideOfTheProject(directory, name string) bool {
	return strings.HasPrefix(name, ".") ||
		fileExists(filepath.Join(directory, "CACHEDIR.TAG")) ||
		fileExists(filepath.Join(directory, "Cargo.toml"))
}

func checkCells(rootDir string, directories []layerDirectory) ([]Finding, error) {
	var findings []Finding

	for _, directory := range directories {
		if !directory.isCell {
			continue
		}

		manifest := path.Join(directory.path, cellmanifest.FileName)

		content, err := os.ReadFile(filepath.Join(rootDir, manifest))
		if os.IsNotExist(err) {
			hasGenerated, err := treeHasZzGenerated(filepath.Join(rootDir, directory.path))
			if err != nil {
				return nil, err
			}

			if hasGenerated {
				findings = append(findings, Finding{
					Rule:    "rust-cell-manifest",
					Path:    manifest,
					Message: "missing zz_generated_cell.yaml although the cell holds generated files, run forge build --force",
				})
			}

			continue
		}
		if err != nil {
			return nil, fmt.Errorf("reading %q: %w", manifest, err)
		}

		var cell cellmanifest.Manifest
		if err := yaml.Unmarshal(content, &cell); err != nil {
			return nil, fmt.Errorf("parsing %q: %w", manifest, err)
		}

		for _, fault := range cellFaults(directory.layer, cell.Provides) {
			findings = append(findings, Finding{Rule: "rust-cell-place", Path: directory.path, Message: "the cell provides " + fault})
		}
	}

	return findings, nil
}

func cellFaults(layer string, provides cellmanifest.Provides) []string {
	const declare = "declare the %s in controllers.yaml beside Cargo.toml"

	isDriver := layer == rustlayers.Driver

	var faults []string

	if isDriver && len(provides.Adapters) > 0 {
		faults = append(faults, "an adapter, move a generated client to "+AdapterDirectory+"/"+AnyName)
	}

	if !isDriver && len(provides.Drivers) > 0 {
		faults = append(faults, "a driver, move a server to "+DriverDirectory+"/PROTOCOL")
	}

	if len(provides.Controllers) > 0 {
		faults = append(faults, "a controller, "+fmt.Sprintf(declare, "controller"))
	}

	if isDriver && len(provides.Ports) > 0 {
		faults = append(faults, "a port, "+fmt.Sprintf(declare, "port"))
	}

	return faults
}

func checkNoStrayFiles(rootDir string, directories []layerDirectory) ([]Finding, error) {
	var findings []Finding

	places := []string{BinDirectory}

	for _, directory := range directories {
		if directory.own == "" || directory.layer == rustlayers.Adapter && !directory.isCell {
			places = append(places, directory.path)
		}
	}

	for _, place := range places {
		entries, err := entriesOf(rootDir, place)
		if err != nil {
			return nil, err
		}

		for _, entry := range entries {
			file := path.Join(place, entry.Name())
			if entry.IsDir() || path.Ext(file) == ".rs" || entry.Name() == cellMarker || SpecFileFault(file) != "" {
				continue
			}

			findings = append(findings, Finding{
				Rule:    "rust-layer-stray-file",
				Path:    file,
				Message: fmt.Sprintf("%s holds only Rust files, move %s to another place", place, entry.Name()),
			})
		}
	}

	return findings, nil
}

func entriesOf(rootDir, directory string) ([]os.DirEntry, error) {
	full := filepath.Join(rootDir, directory)
	if !dirExists(full) {
		return nil, nil
	}

	entries, err := os.ReadDir(full)
	if err != nil {
		return nil, fmt.Errorf("reading %q: %w", full, err)
	}

	return entries, nil
}

var modLineRe = regexp.MustCompile(`(?m)^\s*(?:pub(?:\([^)]*\))?\s+)?mod\s+([A-Za-z0-9_]+)\s*;`)

func checkEveryFileIsMounted(rootDir string, directories []layerDirectory) ([]Finding, error) {
	var findings []Finding

	for _, directory := range directories {
		written, err := partsWrittenByAPerson(rootDir, directory, directories)
		if err != nil {
			return nil, err
		}

		root := path.Join(directory.path, moduleFile)

		content, err := os.ReadFile(filepath.Join(rootDir, root))
		if err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("reading %q: %w", root, err)
		}

		isGeneratedRoot := generatedfile.Is(root, string(content))
		isWrittenDriver := directory.layer == rustlayers.Driver && directory.own != "" && !directory.isCell

		if !isGeneratedRoot && !(isWrittenDriver && content != nil) {
			if len(written) > 0 || directory.own != "" {
				findings = append(findings, Finding{
					Rule:    "rust-layer-mod-rs",
					Path:    root,
					Message: directory.path + " has no generated mod.rs, so no generator knows its files",
				})
			}

			continue
		}

		var mounted []string
		for _, line := range modLineRe.FindAllStringSubmatch(rustCode(string(content)), -1) {
			mounted = append(mounted, line[1])
		}

		for _, part := range written {
			if slices.Contains(mounted, strings.TrimSuffix(path.Base(part), ".rs")) {
				continue
			}

			what := "directory"
			if path.Ext(part) == ".rs" {
				what = "file"
			}

			findings = append(findings, Finding{
				Rule:    "rust-file-not-mounted",
				Path:    part,
				Message: fmt.Sprintf("no mod line in %s reaches this %s, run forge build --force", root, what),
			})
		}
	}

	return findings, nil
}

func partsWrittenByAPerson(rootDir string, directory layerDirectory, directories []layerDirectory) ([]string, error) {
	var parts []string

	entries, err := entriesOf(rootDir, directory.path)
	if err != nil {
		return nil, err
	}

	for _, entry := range entries {
		part := path.Join(directory.path, entry.Name())

		if entry.IsDir() {
			if slices.ContainsFunc(directories, func(below layerDirectory) bool { return below.path == part }) {
				parts = append(parts, part)
			}

			continue
		}

		if path.Ext(part) != ".rs" || entry.Name() == moduleFile {
			continue
		}

		generated, err := isGenerated(filepath.Join(rootDir, part))
		if err != nil {
			return nil, err
		}

		if !generated {
			parts = append(parts, part)
		}
	}

	return parts, nil
}
