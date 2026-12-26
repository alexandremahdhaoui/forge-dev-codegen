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

package program

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
)

const cellsKey = "cells"

func CellsFromLayout(layout map[string]interface{}) ([]string, error) {
	mistakes := []error{}

	for _, key := range slices.Sorted(maps.Keys(layout)) {
		if key != cellsKey {
			mistakes = append(mistakes, wire.InLayout(fmt.Errorf("reading layout: unknown key %q, the only key is cells", key), key))
		}
	}

	raw, given := layout[cellsKey]
	if !given {
		return nil, errors.Join(mistakes...)
	}

	entries, isList := raw.([]interface{})
	if !isList {
		mistakes = append(mistakes, wire.InLayout(fmt.Errorf("reading cells: it holds %v, cells is a list of directories below src, such as driver/rest", raw), cellsKey))
	}

	names := make([]string, 0, len(entries))

	for i, entry := range entries {
		name, isText := entry.(string)
		if !isText || name == "" {
			mistakes = append(mistakes, InCells(i, fmt.Errorf("reading cells entry %d: it is a directory below src, such as driver/rest, not %v", i, entry)))
		}

		names = append(names, name)
	}

	return names, errors.Join(mistakes...)
}

func InCells(at int, err error) error { return wire.InLayout(err, cellsKey, at) }
