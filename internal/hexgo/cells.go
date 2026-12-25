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
	"path/filepath"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/reconcilergo"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const (
	layersDirectory = "internal"
	commandCell     = "driver/clidriver"
	reconcilerCell  = "controller/" + reconcilergo.PackageName
	exampleOfCells  = "cells is a list of directories below internal, such as " + commandCell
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

		switch {
		case !isText || name != commandCell && name != reconcilerCell:
			mistakes = append(mistakes, wire.InLayout(fmt.Errorf("reading cells entry %d: it is %v, and the generated cells of a Go program are %s and %s", i, entry, commandCell, reconcilerCell), "cells", i))
		case i > 0:
			mistakes = append(mistakes, wire.InLayout(fmt.Errorf("reading cells entry %d: a Go program has one generated cell, either %s or %s", i, commandCell, reconcilerCell), "cells", i))
		}

		names = append(names, name)
	}

	return names, errors.Join(mistakes...)
}

func toolOf(srcDir string) (cellmanifest.Tool, error) {
	place := filepath.Join(layersDirectory, commandCell, cellmanifest.FileName)

	manifest, err := cellmanifest.Read(filepath.Join(srcDir, place))
	if errors.Is(err, fs.ErrNotExist) {
		return cellmanifest.Tool{}, fmt.Errorf("%s is missing, build the cell before the root", filepath.ToSlash(place))
	}

	if err != nil {
		return cellmanifest.Tool{}, err
	}

	if manifest.Provides.Tool == nil {
		return cellmanifest.Tool{}, fmt.Errorf("%s provides no commands, build the cell with cli-go", filepath.ToSlash(place))
	}

	return *manifest.Provides.Tool, nil
}
