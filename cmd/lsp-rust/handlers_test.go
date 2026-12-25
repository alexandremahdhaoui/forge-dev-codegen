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

func inputOf(t *testing.T, cell string) GenerateInput {
	t.Helper()

	const program = "../../demo/lsp-rust"

	root := programtest.CopyFiles(t, program, "Cargo.toml", "controllers.yaml")

	return GenerateInput{
		Name: "menu", Kind: "lsp", Language: "rust",
		OpenapiSpec: programtest.Read(t, program, "api/menu.v1.yaml"),
		WiringSpec:  programtest.Read(t, program, "src/driver/lsp/lsp.yaml"),
		SrcDir:      filepath.Join(root, cell),
	}
}

func TestTheEngineFillsTheLspRustCellOnly(t *testing.T) {
	for change, input := range map[string]func(*GenerateInput){
		"rest": func(input *GenerateInput) { input.Kind = "rest" },
		"go":   func(input *GenerateInput) { input.Language = "go" },
	} {
		refused := inputOf(t, "src/driver/lsp")
		input(&refused)

		if _, err := NewHandlers().Generate(context.Background(), refused); err == nil || !strings.Contains(err.Error(), change) {
			t.Errorf("%s was not refused by name: %v", change, err)
		}
	}
}

func TestTheAnswerHoldsTheFlatDriverAndItsManifest(t *testing.T) {
	out, err := NewHandlers().Generate(context.Background(), inputOf(t, "src/driver/lsp"))
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	paths := []string{}
	for _, f := range out.Files {
		paths = append(paths, f.Path)
	}

	slices.Sort(paths)

	if want := []string{"mod.rs", "zz_generated_cell.yaml", "zz_generated_wire.rs"}; !slices.Equal(paths, want) || !out.Manifest {
		t.Fatalf("the files are %v, want %v", paths, want)
	}

	if want := []string{"../../../Cargo.toml", "../../../controllers.yaml"}; !slices.Equal(out.Reads, want) {
		t.Fatalf("a change in %q builds the cell again, want %q", out.Reads, want)
	}
}

func TestALuaCellHoldsOnlyThePluginForNeovim(t *testing.T) {
	const program = "../../demo/lsp-rust"

	out, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Name: "menu", Kind: "lsp", Language: "lua", WiringSpec: programtest.Read(t, program, "src/driver/lsp/lsp.yaml"),
	})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	if len(out.Files) != 1 || out.Files[0].Path != "plugin/zz_generated_menu.lua" || out.Manifest {
		t.Fatalf("wanted only the plugin, got %+v", out)
	}

	if out.Reads == nil || len(out.Reads) != 0 {
		t.Fatalf("the plugin reads no other file, got %#v", out.Reads)
	}

	if want := "['copy'] = 'menu-copy',"; !strings.Contains(out.Files[0].Content, want) {
		t.Fatalf("the plugin lacks %s\n%s", want, out.Files[0].Content)
	}
}
