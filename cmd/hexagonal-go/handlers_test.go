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

package main

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const wiring = `binary: desk
ports:
  Clock:
    default: clock_system
  OtherDesk:
    adapters:
      other_desk_system:
        adapterPolicy:
          defaultOperation:
            timeLimit: 10s
`

func inputOfTheDemo(t *testing.T) GenerateInput {
	t.Helper()

	root, err := filepath.Abs("../../demo/desk")
	if err != nil {
		t.Fatal(err)
	}

	return GenerateInput{
		Name: "desk", Kind: "hexagonal", Language: "go", Version: "0.1.0", WiringSpec: wiring, SrcDir: root,
		Layout: map[string]any{"cells": []any{"driver/clidriver"}},
	}
}

func TestTheAnswerHoldsMainAndNamesEveryFileItReadAlsoOneThatAPersonHasToWrite(t *testing.T) {
	output, err := NewHandlers().Generate(context.Background(), inputOfTheDemo(t))
	if err != nil || len(output.Refusals) > 0 {
		t.Fatalf("generating: %v %v", err, output)
	}

	if !slices.ContainsFunc(output.Files, func(f GeneratedFile) bool { return f.Path == "cmd/desk/zz_generated.main.go" }) {
		t.Error("the answer holds no main")
	}

	for _, want := range []string{
		"controllers.yaml", "go.mod", "internal/driver/clidriver/zz_generated_cell.yaml",
		"internal/adapter/clockadapter/fixed_now.go", "internal/adapter/clockadapter/system_open.go",
	} {
		if !slices.Contains(output.Reads, want) {
			t.Errorf("the answer reads %q and misses %s", output.Reads, want)
		}
	}
}

func TestAnotherCellIsRefusedByName(t *testing.T) {
	for want, change := range map[string]func(*GenerateInput){
		"hexagonal-go fills the hexagonal cell only":    func(i *GenerateInput) { i.Kind = "cli" },
		"hexagonal-go generates go only":                func(i *GenerateInput) { i.Language = "rust" },
		"invalid cell driver/cli: use driver/clidriver": func(i *GenerateInput) { i.Layout = map[string]any{"cells": []any{"driver/cli"}} },
	} {
		input := inputOfTheDemo(t)
		change(&input)

		if _, err := generate(input); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}
