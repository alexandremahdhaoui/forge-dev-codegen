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
	"path/filepath"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
)

func TestAMistakeInTheControllersStandsInThatFile(t *testing.T) {
	root := programtest.CopyFiles(t, "../../demo/lsp-rust",
		"Cargo.toml", "controllers.yaml", "forge-dev.yaml", "wiring.yaml", "zz_generated_config_spec.yaml", "api/menu.v1.yaml",
		"e2e/cases.yaml", "e2e/forge-dev.yaml", "src/driver/cli/cli.yaml", "src/driver/cli/forge-dev.yaml", "src/driver/cli/zz_generated_cell.yaml",
		"src/driver/lsp/lsp.yaml", "src/driver/lsp/forge-dev.yaml", "src/driver/lsp/zz_generated_cell.yaml")
	cell := filepath.Join(root, ".")

	refusaltest.CheckControllers(t, GenerateInput{
		Name: "menu", Kind: "hexagonal", Language: "rust", SrcDir: cell,
		OpenapiSpec: programtest.Read(t, root, "api/menu.v1.yaml"),
		WiringSpec:  programtest.Read(t, root, "wiring.yaml"),
		Layout:      map[string]interface{}{"cells": []interface{}{"driver/cli", "driver/lsp"}},
	}, cell, "controllers.yaml", generate, NewHandlers().Generate, func(o *GenerateOutput) ([]Refusal, []string) {
		return o.Refusals, o.Reads
	})
}
