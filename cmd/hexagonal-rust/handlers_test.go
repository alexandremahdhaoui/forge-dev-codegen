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
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const program = "../../internal/hexrust/testdata/social"

func inputOfTheProgram(t *testing.T) GenerateInput {
	t.Helper()

	wiring, err := os.ReadFile(filepath.Join(program, "wiring.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	return GenerateInput{
		Name: "social", Kind: "hexagonal", Language: "rust", SrcDir: program, WiringSpec: string(wiring),
		Layout: map[string]interface{}{"cells": []interface{}{"driver/lines", "driver/tray", "adapter/identity_client"}},
	}
}

func TestTheEngineAnswersTheRootOfAProgramAndNoCellManifest(t *testing.T) {
	out, err := NewHandlers().Generate(context.Background(), inputOfTheProgram(t))
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	byPath := map[string]string{}
	for _, f := range out.Files {
		byPath[f.Path] = f.Content
	}

	if !strings.Contains(byPath["src/driver/mod.rs"], "pub mod lines;") {
		t.Errorf("src/driver/mod.rs mounts no cell\n%s", byPath["src/driver/mod.rs"])
	}

	if _, given := byPath[cellmanifest.FileName]; given {
		t.Error("the root reads manifests and never writes one")
	}

	for _, file := range []string{"controllers.yaml", "src/driver/lines/zz_generated_cell.yaml"} {
		if !slices.Contains(out.Reads, file) {
			t.Errorf("a change in %s does not build the root again, the list holds %q", file, out.Reads)
		}
	}
}

func TestAnInputThatTheEngineCannotFillIsRefusedByName(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*GenerateInput)
		want   string
	}{
		"another kind":          {func(input *GenerateInput) { input.Kind = "cli" }, "cli"},
		"another language":      {func(input *GenerateInput) { input.Language = "go" }, "go"},
		"no wiring":             {func(input *GenerateInput) { input.WiringSpec = "" }, "names no wiring file"},
		"cells that is no list": {func(input *GenerateInput) { input.Layout["cells"] = "rest" }, "cells is a list of directories below src, such as driver/rest"},
		"a port in the layout":  {func(input *GenerateInput) { input.Layout["ports"] = []interface{}{} }, `unknown key "ports", the only key is cells`},
		"a helper in the layout": {
			func(input *GenerateInput) { input.Layout["helpers"] = []interface{}{"presence"} },
			`unknown key "helpers", the only key is cells`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			input := inputOfTheProgram(t)
			c.change(&input)

			if _, err := NewHandlers().Generate(context.Background(), input); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("the error is %v, want %s", err, c.want)
			}
		})
	}
}
