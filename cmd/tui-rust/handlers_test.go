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

const document = "src/driver/tui/tui.yaml"

func inputOf(t *testing.T, cell string) GenerateInput {
	t.Helper()

	root := programtest.CopyFiles(t, "../../demo/tui-rust", "Cargo.toml", "controllers.yaml", document)

	return GenerateInput{
		Name: "demo-tui-rust", Kind: "tui", Language: "rust",
		WiringSpec: programtest.Read(t, root, document),
		SrcDir:     filepath.Join(root, cell),
	}
}

func TestTheEngineFillsTheTuiRustCellOnly(t *testing.T) {
	for change, input := range map[string]func(*GenerateInput){
		"rest": func(input *GenerateInput) { input.Kind = "rest" },
		"go":   func(input *GenerateInput) { input.Language = "go" },
	} {
		refused := inputOf(t, "src/driver/tui")
		input(&refused)

		if _, err := NewHandlers().Generate(context.Background(), refused); err == nil || !strings.Contains(err.Error(), change) {
			t.Errorf("%s was not refused by name: %v", change, err)
		}
	}
}

func TestTheAnswerHoldsTheFlatDriverAndItsManifest(t *testing.T) {
	out, err := NewHandlers().Generate(context.Background(), inputOf(t, "src/driver/tui"))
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
}

func TestACellInAnyOtherDirectoryIsRefused(t *testing.T) {
	for _, cell := range []string{"src/tui", "src/driver/tui/v1", "src/adapter/tui", "tui"} {
		if _, err := NewHandlers().Generate(context.Background(), inputOf(t, cell)); err == nil || !strings.Contains(err.Error(), "src/driver") {
			t.Errorf("the cell %s was not refused with the right place: %v", cell, err)
		}
	}
}
