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

package hexgo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/reconcilergo"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const (
	layersDirectory = "internal"
	commandCell     = "driver/clidriver"
	reconcilerCell  = "controller/" + reconcilergo.PackageName
	exampleOfCells  = "cells is a list of directories below internal, such as " + commandCell

	exampleOfAClient = "adapter/placesclientadapter"
)

var (
	driverCell     = regexp.MustCompile(`^driver/[a-z][a-z0-9]*driver$`)
	clientCell     = regexp.MustCompile(`^adapter/[a-z][a-z0-9]*clientadapter$`)
	cellsOfTheRoot = []string{"driver/healthdriver", "driver/operatordriver", "driver/outboxdriver"}
)

func CellsFromLayout(layout map[string]any) ([]string, error) {
	mistakes := []error{}

	for key := range layout {
		if key != "cells" {
			mistakes = append(mistakes, wire.InLayout(fmt.Errorf("reading layout: unknown key %q, the only key is cells", key), key))
		}
	}

	entries, isList := layout["cells"].([]any)
	if !isList || len(entries) == 0 {
		mistakes = append(mistakes, wire.InLayout(fmt.Errorf("reading cells: it holds %v, %s", layout["cells"], exampleOfCells), "cells"))
	}

	names := make([]string, 0, len(entries))

	for i, entry := range entries {
		name, isText := entry.(string)

		if fault := faultOfACell(name, isText, names); fault != "" {
			mistakes = append(mistakes, wire.InLayout(fmt.Errorf("invalid cell %v: %s", entry, fault), "cells", i))
		}

		names = append(names, name)
	}

	return names, errors.Join(mistakes...)
}

func faultOfACell(name string, isText bool, earlier []string) string {
	switch {
	case isText && slices.Contains(earlier, name):
		return "it is listed twice"
	case isText && slices.Contains(cellsOfTheRoot, name):
		return "the name is reserved for a driver that hexagonal-go writes itself"
	case name != commandCell && name != reconcilerCell && !driverCell.MatchString(name) && !clientCell.MatchString(name):
		return fmt.Sprintf("use %s, %s, a server such as driver/restdriver or a client such as %s", commandCell, reconcilerCell, exampleOfAClient)
	case len(earlier) > 0 && (name == reconcilerCell || slices.Contains(earlier, reconcilerCell)):
		return "a program with " + reconcilerCell + " cannot have other cells"
	default:
		return ""
	}
}

func manifestOf(srcDir, cell string) (cellmanifest.Manifest, error) {
	place := filepath.Join(layersDirectory, filepath.FromSlash(cell), cellmanifest.FileName)

	manifest, err := cellmanifest.Read(filepath.Join(srcDir, place))
	if errors.Is(err, fs.ErrNotExist) {
		return cellmanifest.Manifest{}, fmt.Errorf("%s is missing, build the cell before the root", filepath.ToSlash(place))
	}

	return manifest, err
}

func (w *writer) readCells(cells []string) (cellmanifest.Tool, error) {
	tool := cellmanifest.Tool{}

	for _, cell := range cells {
		manifest, err := manifestOf(w.srcDir, cell)
		if err != nil {
			return tool, err
		}

		if clientCell.MatchString(cell) {
			if err := w.addClient(cell, manifest.Provides); err != nil {
				return tool, err
			}

			continue
		}

		if cell != commandCell {
			if len(manifest.Provides.Drivers) != 1 {
				return tool, fmt.Errorf("cell %s has no driver, generate it with rest-go", cell)
			}

			if err := w.checkNameOf(cell); err != nil {
				return tool, err
			}

			w.drivers = append(w.drivers, manifest.Provides.Drivers[0])

			continue
		}

		if manifest.Provides.Tool == nil {
			return tool, fmt.Errorf("cell %s has no commands, generate it with cli-go", cell)
		}

		tool = *manifest.Provides.Tool
	}

	return tool, nil
}

func (w *writer) checkNameOf(cell string) error {
	place := path.Join(layersDirectory, cell, program.CellConfigFile)

	source, err := os.ReadFile(filepath.Join(w.srcDir, filepath.FromSlash(place)))
	if err != nil {
		return fmt.Errorf("reading the name of the cell %s: %w", cell, err)
	}

	config := struct {
		Name string `json:"name"`
	}{}
	if err := yaml12.Decode(source, &config); err != nil {
		return fmt.Errorf("reading %s: %w", place, err)
	}

	if config.Name != w.binary {
		return fmt.Errorf("name in %s is %q, but binary in the wiring is %q, use the same name", place, config.Name, w.binary)
	}

	return nil
}
