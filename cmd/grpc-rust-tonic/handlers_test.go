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
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const program = "../../internal/grpcrust/testdata/ledger"

func inputOf(t *testing.T, cell string) GenerateInput {
	t.Helper()

	root := programtest.Copy(t, program)

	return GenerateInput{
		Name: "ledger", Kind: "grpc", Language: "rust",
		ProtoSpec: programtest.Read(t, root, "api/ledger.v1.proto"),
		SrcDir:    filepath.Join(root, cell),
	}
}

func TestTheEngineFillsTheGrpcRustCellOnly(t *testing.T) {
	for change, input := range map[string]func(*GenerateInput){
		"rest-api": func(input *GenerateInput) { input.Kind = "rest-api" },
		"go":       func(input *GenerateInput) { input.Language = "go" },
	} {
		refused := inputOf(t, "src/adapter/ledger_client")
		input(&refused)

		if _, err := NewHandlers().Generate(context.Background(), refused); err == nil || !strings.Contains(err.Error(), change) {
			t.Errorf("%s was not refused by name: %v", change, err)
		}
	}
}

func TestTheDirectoryOfTheCellDecidesBetweenAClientAndADriver(t *testing.T) {
	entry := func(method string) map[string]any { return map[string]any{"method": method} }
	renamed := map[string]any{"label": "type"}
	calls := map[string]any{"calls": map[string]any{
		"CloseAll": entry("Account.closeAll"), "List": entry("Account.list"), "Open": entry("Account.open"), "Refuse": entry("Account.refuse"),
		"Measure": map[string]any{"method": "Measure.measure", "request": renamed, "reply": renamed},
	}}

	for cell, tc := range map[string]struct {
		layout map[string]any
		holds  string
	}{
		"src/adapter/ledger_client": {nil, "pub struct LedgerGrpcClient {"},
		"src/driver/grpc":           {calls, "pub struct GrpcDriver {"},
	} {
		input := inputOf(t, cell)
		input.Layout = tc.layout

		out, err := NewHandlers().Generate(context.Background(), input)
		if err != nil {
			t.Fatalf("generating %s: %v", cell, err)
		}

		paths := []string{}

		for _, f := range out.Files {
			paths = append(paths, f.Path)

			if f.Path == "mod.rs" && !strings.Contains(f.Content, tc.holds) {
				t.Errorf("%s lacks %q\n%s", cell, tc.holds, f.Content)
			}
		}

		slices.Sort(paths)

		if want := []string{"mod.rs", "zz_generated_build.rs", "zz_generated_cell.yaml", "zz_generated_ledger.proto", "zz_generated_wire.rs"}; !slices.Equal(paths, want) || !out.Manifest {
			t.Errorf("%s has the files %v, want %v", cell, paths, want)
		}
	}
}

func TestACellInAnyOtherDirectoryIsRefused(t *testing.T) {
	for _, cell := range []string{"src/grpc", "src/driver/grpc/v1", "grpc"} {
		if _, err := NewHandlers().Generate(context.Background(), inputOf(t, cell)); err == nil || !strings.Contains(err.Error(), "src/driver") {
			t.Errorf("the cell %s was not refused with the right place: %v", cell, err)
		}
	}
}
