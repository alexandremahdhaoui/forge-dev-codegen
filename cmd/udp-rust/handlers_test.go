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

const program = "../../internal/udprust/testdata/arena"

func inputOf(t *testing.T, cell string) GenerateInput {
	t.Helper()

	root := programtest.Copy(t, program)

	return GenerateInput{
		Name: "arena", Kind: "udp", Language: "rust",
		ProtoSpec: programtest.Read(t, root, "api/arena.v1.proto"),
		SrcDir:    filepath.Join(root, cell),
	}
}

func TestTheEngineFillsTheUdpRustCellOnly(t *testing.T) {
	for change, input := range map[string]func(*GenerateInput){
		"grpc": func(input *GenerateInput) { input.Kind = "grpc" },
		"go":   func(input *GenerateInput) { input.Language = "go" },
	} {
		refused := inputOf(t, "src/adapter/arena_client")
		input(&refused)

		if _, err := NewHandlers().Generate(context.Background(), refused); err == nil || !strings.Contains(err.Error(), change) {
			t.Errorf("%s was not refused by name: %v", change, err)
		}
	}
}

func TestTheDirectoryOfTheCellDecidesBetweenAClientAndADriver(t *testing.T) {
	entry := func(method string) map[string]any { return map[string]any{"method": method} }
	renamed := map[string]any{"label": "type"}
	calls := map[string]any{"hello": "Hello", "goodbye": "Goodbye", "calls": map[string]any{
		"Count": entry("Game.count"), "Goodbye": entry("Game.end"), "Hello": entry("Session.open"), "Leave": entry("Game.leave"),
		"Measure": map[string]any{"method": "Game.measure", "request": renamed, "reply": renamed},
		"Move":    map[string]any{"method": "Game.move", "request": map[string]any{"sender": "sessionId"}},
	}}

	for cell, tc := range map[string]struct {
		layout map[string]any
		holds  string
	}{
		"src/adapter/arena_client": {nil, "pub struct ArenaUdpClient {"},
		"src/driver/udp":           {calls, "pub struct UdpDriver {"},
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

		if want := []string{"mod.rs", "zz_generated_cell.yaml", "zz_generated_wire.rs"}; !slices.Equal(paths, want) || !out.Manifest {
			t.Errorf("%s has the files %v, want %v", cell, paths, want)
		}
	}
}

func TestACellInAnyOtherDirectoryIsRefused(t *testing.T) {
	for _, cell := range []string{"src/udp", "src/driver/udp/v1", "udp"} {
		if _, err := NewHandlers().Generate(context.Background(), inputOf(t, cell)); err == nil || !strings.Contains(err.Error(), "src/driver") {
			t.Errorf("the cell %s was not refused with the right place: %v", cell, err)
		}
	}
}
