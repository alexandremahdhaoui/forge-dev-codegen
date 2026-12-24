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

package hexrust

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const CellConfigFile = "forge-dev.yaml"

type cells struct {
	listed      []string
	placeOf     map[string]string
	handwritten []string
	manifests   []cellmanifest.Manifest
}

func (c cells) mountedIn(layer string) []string {
	names := []string{}

	for _, cell := range c.listed {
		if path.Dir(cell) == layer {
			names = append(names, path.Base(cell))
		}
	}

	slices.Sort(names)

	return names
}

func CellsFromLayout(layout map[string]interface{}) ([]string, error) {
	for _, key := range sortedKeys(layout) {
		if key != "cells" {
			return nil, fmt.Errorf("reading layout: unknown key %q, the only key is cells", key)
		}
	}

	raw, given := layout["cells"]
	if !given {
		return nil, nil
	}

	entries, isList := raw.([]interface{})
	if !isList {
		return nil, fmt.Errorf("reading cells: it holds %v, cells is a list of directories below src, such as driver/rest", raw)
	}

	names := make([]string, 0, len(entries))

	for i, entry := range entries {
		name, isText := entry.(string)
		if !isText || name == "" {
			return nil, fmt.Errorf("reading cells entry %d: it is a directory below src, such as driver/rest, not %v", i, entry)
		}

		names = append(names, name)
	}

	return names, nil
}

func checkCells(listed []string) error {
	for i, cell := range listed {
		layer, name := path.Split(cell)
		layer = strings.TrimSuffix(layer, "/")

		if layer != rustlayers.Driver && layer != rustlayers.Adapter {
			return fmt.Errorf("mounting cell %q: a cell is a directory of src/%s or src/%s, such as driver/rest or adapter/identity_client", cell, rustlayers.Driver, rustlayers.Adapter)
		}

		if !rustname.IsModuleName(name) {
			return fmt.Errorf("mounting cell %q: %q is not a name Rust can spell as a module, use lowercase letters, digits and underscores and start with a letter", cell, name)
		}

		if fault := goldenpath.DirectoryFault("src/" + cell); fault != "" {
			return fmt.Errorf("mounting cell %q: %s", cell, fault)
		}

		if slices.Contains(listed[:i], cell) {
			return fmt.Errorf("mounting cell %q: it is listed twice", cell)
		}
	}

	return nil
}

func readCells(srcDir string, listed []string) (cells, error) {
	if err := checkCells(listed); err != nil {
		return cells{}, err
	}

	read := cells{listed: listed, placeOf: map[string]string{}}

	for _, cell := range listed {
		dir := filepath.Join(srcDir, "src", cell)

		if missing(filepath.Join(dir, CellConfigFile)) {
			if path.Dir(cell) != rustlayers.Driver || missing(filepath.Join(dir, "mod.rs")) {
				return cells{}, fmt.Errorf("mounting cell %q: src/%s/%s is missing, a listed cell owns its own generator", cell, cell, CellConfigFile)
			}

			read.handwritten = append(read.handwritten, cell)

			continue
		}

		if missing(filepath.Join(dir, cellmanifest.FileName)) {
			return cells{}, fmt.Errorf("mounting cell %q: src/%s/%s is missing, build the cell before the root", cell, cell, cellmanifest.FileName)
		}

		manifest, err := cellmanifest.Read(filepath.Join(dir, cellmanifest.FileName))
		if err != nil {
			return cells{}, fmt.Errorf("mounting cell %q: %w", cell, err)
		}

		if err := checkManifest(cell, manifest); err != nil {
			return cells{}, fmt.Errorf("mounting cell %q: %w", cell, err)
		}

		read.placeOf[manifest.Cell] = cell
		read.manifests = append(read.manifests, manifest)
	}

	return read, nil
}

func checkManifest(cell string, m cellmanifest.Manifest) error {
	if m.Cell != path.Base(cell) {
		return fmt.Errorf("its manifest names the cell %q, set layout.cell to %q", m.Cell, path.Base(cell))
	}

	provides := m.Provides
	drives := len(provides.Drivers) > 0 || provides.Tool != nil
	answers := len(provides.Ports) > 0 || len(provides.Adapters) > 0

	switch {
	case len(provides.Controllers) > 0:
		return fmt.Errorf("it provides a controller, controllers.yaml declares every controller")
	case path.Dir(cell) == rustlayers.Driver && answers:
		return fmt.Errorf("it provides a port or an adapter, a client is a cell of its own in src/%s", rustlayers.Adapter)
	case path.Dir(cell) == rustlayers.Adapter && drives:
		return fmt.Errorf("it provides a driver, a driver is a cell of its own in src/%s", rustlayers.Driver)
	default:
		return nil
	}
}

func missing(file string) bool {
	_, err := os.Stat(file)

	return err != nil
}

func ReadManifests(srcDir string, listed []string) ([]cellmanifest.Manifest, error) {
	read, err := readCells(srcDir, listed)

	return read.manifests, err
}
