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

package program_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
)

func TestTheLayoutHoldsOnlyTheListOfCells(t *testing.T) {
	cells, err := program.CellsFromLayout(map[string]any{"cells": []any{"driver/rest", "adapter/identity_client"}})
	if err != nil || !slices.Equal(cells, []string{"driver/rest", "adapter/identity_client"}) {
		t.Errorf("the cells are %v and the error is %v", cells, err)
	}

	for want, layout := range map[string]map[string]any{
		`reading layout: unknown key "helpers", the only key is cells`:       {"helpers": []any{"presence"}},
		`reading layout: unknown key "ports", the only key is cells`:         {"cells": []any{}, "ports": []any{}},
		"cells is a list of directories below src, such as driver/rest":      {"cells": "rest"},
		"reading cells entry 1: it is a directory below src, such as driver": {"cells": []any{"driver/rest", 7}},
	} {
		if _, err := program.CellsFromLayout(layout); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the error is %v, want %s", err, want)
		}
	}
}
