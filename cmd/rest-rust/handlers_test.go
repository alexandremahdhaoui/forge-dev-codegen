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

package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const program = "../../internal/restrust/testdata/players"

func inputOf(t *testing.T, cell string) GenerateInput {
	t.Helper()

	root := programtest.Copy(t, program)

	return GenerateInput{
		Name: "players", Kind: "rest", Language: "rust",
		OpenapiSpec: programtest.Read(t, root, "api/places.v1.yaml"),
		SrcDir:      filepath.Join(root, cell),
	}
}

func TestTheEngineFillsTheRestRustCellOnly(t *testing.T) {
	for change, input := range map[string]func(*GenerateInput){
		"hexagonal": func(input *GenerateInput) { input.Kind = "hexagonal" },
		"go":        func(input *GenerateInput) { input.Language = "go" },
	} {
		refused := inputOf(t, "src/adapter/places_client")
		input(&refused)

		if _, err := NewHandlers().Generate(context.Background(), refused); err == nil || !strings.Contains(err.Error(), change) {
			t.Errorf("%s was not refused by name: %v", change, err)
		}
	}
}

func TestTheDirectoryOfTheCellDecidesBetweenAClientAndADriver(t *testing.T) {
	calls := map[string]any{"calls": map[string]any{"getPlace": map[string]any{"method": "Slip.findPlace"}}}

	for cell, tc := range map[string]struct {
		layout map[string]any
		holds  string
	}{
		"src/adapter/places_client": {nil, "pub struct PlacesRestClient {"},
		"src/driver/places":         {calls, "pub struct HttpDriver {"},
	} {
		input := inputOf(t, cell)
		input.Layout = tc.layout

		out, err := NewHandlers().Generate(context.Background(), input)
		if err != nil {
			t.Fatalf("generating %s: %v", cell, err)
		}

		files := map[string]string{}
		for _, f := range out.Files {
			files[f.Path] = f.Content
		}

		if !strings.Contains(files["mod.rs"], tc.holds) || files["zz_generated_wire.rs"] == "" || files["zz_generated_cell.yaml"] == "" || len(files) != 3 || !out.Manifest {
			t.Errorf("%s has other files than the three of its form", cell)
		}
	}
}

func TestACellInAnyOtherDirectoryIsRefused(t *testing.T) {
	for _, cell := range []string{"src/rest", "src/driver/rest/v1", "rest"} {
		if _, err := NewHandlers().Generate(context.Background(), inputOf(t, cell)); err == nil || !strings.Contains(err.Error(), "src/driver") {
			t.Errorf("the cell %s was not refused with the right place: %v", cell, err)
		}
	}
}
