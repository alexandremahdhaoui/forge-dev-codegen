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
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const document = `reconcilers:
  - name: Parking
    watches:
      - name: sensor
        type: Reading
    manages:
      - kind: value
        type: Display
`

func inputOf(t *testing.T) GenerateInput {
	t.Helper()

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.org/parking\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	return GenerateInput{Name: "parking", Kind: "reconciler", Language: "go", WiringSpec: document, SrcDir: filepath.Join(root, "internal", "controller", "parkingcontroller")}
}

func TestTheEngineAnswersTheFilesOfTheCell(t *testing.T) {
	out, err := NewHandlers().Generate(context.Background(), inputOf(t))
	if err != nil {
		t.Fatal(err)
	}

	if len(out.Files) != 2 || out.Manifest {
		t.Fatalf("got %d files and the manifest %v", len(out.Files), out.Manifest)
	}

	if !slices.Equal(out.Reads, []string{"../../../go.mod"}) {
		t.Fatalf("got the list %q", out.Reads)
	}
}

func TestTheEngineRefusesWhatItCannotFill(t *testing.T) {
	for reason, change := range map[string]func(*GenerateInput){
		`"rest"`:              func(input *GenerateInput) { input.Kind = "rest" },
		`"rust"`:              func(input *GenerateInput) { input.Language = "rust" },
		"wiring.specPath":     func(input *GenerateInput) { input.WiringSpec = "" },
		"layout":              func(input *GenerateInput) { input.Layout = map[string]any{"loop": "std"} },
		"the key watch is":    func(input *GenerateInput) { input.WiringSpec = strings.ReplaceAll(document, "watches", "watch") },
		"internal/controller": func(input *GenerateInput) { input.SrcDir = filepath.Dir(input.SrcDir) },
		"holds U+202E":        func(input *GenerateInput) { input.Description = "a \u202e b" },
	} {
		input := inputOf(t)
		change(&input)

		if _, err := NewHandlers().Generate(context.Background(), input); err == nil || !strings.Contains(err.Error(), reason) {
			t.Errorf("want %q, got %v", reason, err)
		}
	}
}
