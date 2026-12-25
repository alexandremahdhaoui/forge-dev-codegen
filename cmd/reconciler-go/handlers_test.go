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

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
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

	return GenerateInput{Name: "parking", Kind: "reconciler", Language: "go", WiringSpec: document, SrcDir: filepath.Join(root, "internal", "controller", "reconcilercontroller")}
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

		if _, err := generate(input); err == nil || !strings.Contains(err.Error(), reason) {
			t.Errorf("want %q, got %v", reason, err)
		}
	}
}

func TestEachMistakeInTheDocumentsIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	const wrongProgram = `
reconcilers:
  - name: Parking
    watch: a
    manages:
      - kind: value
        type: display
  - name: Door
`

	const misspelledKeys = `
reconcilers:
  - name: Parking
    watches:
      - typ: Reading
      - sensor
    manages:
      - kind: value
        typ: Display
  - nam: Door
    manages: []
  - object: Shop
    manages:
      - kind: labels
        own: []
      - kind: labels
        owns:
          - patern: a
      - kind: object
        apiVersion: v1
        objct: ConfigMap
`

	const missingKeys = `
reconcilers:
  - name: Parking
    manages:
      - kind: value
  - name: Door
    watches:
      - name: sensor
    manages:
      - kind: value
        type: Display
  - manages:
      - kind: value
        type: Display
`

	const wrongObject = `
reconcilers:
  - object: Parking
    manages:
      - kind: labels
        owns:
          - pattern: ^tier$
      - kind: object
        apiVersion: v1
        object: configMap
`

	const unknownObjects = `
reconcilers:
  - object: Parking
    manages:
      - kind: object
        apiVersion: v1
        object: ConfigMap
  - object: Door
    manages:
      - kind: object
        apiVersion: v1
        object: Secret
`

	for name, test := range map[string]struct {
		wiring, config string
		want           []string
	}{
		"a misspelled first key": {"reconciler:\n  - name: Parking\n", "", []string{
			`wiring:1: the key reconciler is unknown here. Repair: use one of controllers, errors, login, reconcilers, settings, stores, types`,
		}},
		"a program without Kubernetes": {wrongProgram, "", []string{
			`wiring:4: the key watch is unknown here. Repair: use one of object, name, watches, manages`,
			`wiring:7: display is no name of a Go type. Repair: start the name with an upper case letter and use letters and digits`,
			`wiring:8: a reconciler needs manages. Repair: list under manages what the program writes`,
		}},
		"one wrong key in each place": {misspelledKeys, "", []string{
			`wiring:5: the key typ is unknown here. Repair: use one of name, type`,
			`wiring:6: this place needs the keys name, type. Repair: write one key on each line`,
			`wiring:9: the key typ is unknown here. Repair: use one of kind, type`,
			`wiring:10: the key nam is unknown here. Repair: use one of object, name, watches, manages`,
			`wiring:15: the key own is unknown here. Repair: use one of kind, owns`,
			`wiring:18: the key patern is unknown here. Repair: use one of pattern`,
			`wiring:21: the key objct is unknown here. Repair: use one of kind, apiVersion, object`,
		}},
		"a missing key in each place": {missingKeys, "", []string{
			`wiring:3: a program without Kubernetes needs watches, or nothing starts a run after the first one. Repair: write watches with the name and the type of each input`,
			`wiring:5: the kind value needs type. Repair: write the Go type that your function returns`,
			`wiring:8: an entry of watches needs name and type. Repair: write both keys`,
			`wiring:12: a reconciler needs either object or name. Repair: write object for a Kubernetes object, and name in a program without Kubernetes`,
		}},
		"a Kubernetes object": {wrongObject, "", []string{
			`wiring:7: ^tier$ owns the label tier, which has no domain. Repair: start with the domain of your API group, for example ^example\.org/`,
			`wiring:10: configMap is no name of a Go type. Repair: start the name with an upper case letter and use letters and digits`,
		}},
		"two unknown objects": {unknownObjects, "", []string{
			`wiring:3: config/crd holds no CustomResourceDefinition of the kind Parking`,
			`wiring:8: config/crd holds no CustomResourceDefinition of the kind Door`,
		}},
		"the layout": {document, "name: parking\nlayout:\n  loop: std\n", []string{
			`config:2: emitting the reconcilers of "parking": the cell has no key layout, controllers.yaml carries every choice`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			input := inputOf(t)
			input.WiringSpec = test.wiring

			if err := yaml.Unmarshal([]byte(test.config), &input); err != nil {
				t.Fatalf("reading the config: %v", err)
			}

			_, build := generate(input)

			answer, err := NewHandlers().Generate(context.Background(), input)
			if err != nil {
				t.Fatalf("the check answers no refusal: %v", err)
			}

			documents := map[string]string{refusal.Wiring: test.wiring, refusal.Config: test.config}
			refusaltest.CheckAgainstTheBuild(t, documents, build, answer.Refusals, test.want...)
		})
	}
}
