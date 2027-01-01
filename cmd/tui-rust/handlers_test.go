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

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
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

		if _, err := generate(refused); err == nil || !strings.Contains(err.Error(), change) {
			t.Errorf("%s was not refused by name: %v", change, err)
		}
	}
}

func TestEachMistakeInTheDocumentsIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	const wrongKeys = `
command: Set Up
tickMs: 100
keys:
  left:
    - h
    - lefft
  quit:
    - q
    - h
calls:
  key:
    method: Board.press
`

	const wrongCalls = `
command: setup
tickMs: 100
keys:
  left:
    - h
  down:
    - j
  up:
    - k
  right:
    - l
  act:
    - a
  write:
    - enter
  back:
    - escape
  edit:
    - e
  save:
    - s
  quit:
    - q
calls:
  apply:
    method: Archive.save
  key:
    method: Board.press
  line:
    method: Board.enter
    reply:
      end: ends
  start:
    method: Board.begin
  tick:
    method: Board.press
`

	const wrongAction = `
command: setup
tickMs: 100
keys:
  left:
    - h
  down:
    - j
  up:
    - k
  right:
    - l
  act:
    - a
  end-turm:
    - space
  write:
    - enter
  back:
    - escape
  edit:
    - e
  save:
    - s
  quit:
    - q
calls:
  apply:
    method: Archive.save
  key:
    method: Board.press
  line:
    method: Board.enter
  start:
    method: Board.begin
  tick:
    method: Board.press
`

	for name, test := range map[string]struct {
		wiring, config string
		want           []string
	}{
		"a misspelled action beside a wrong call": {wrongAction, "", []string{
			`wiring:15: reading the terminal document: keys names end-turm, the values of Key in controllers.yaml are left, down, up, right, act, end-turn, write, back, edit, save, quit`,
			`wiring:36: the input tick calls Board.press: KeyPress.key gets no value, the request carries state, name both alike or map a direct field with request`,
		}},
		"a command and two keys": {wrongKeys, "", []string{
			`wiring:2: command "Set Up": the name is not one or two words in kebab case`,
			`wiring:7: keys.left: "lefft" is no key, a key is one character or one of backspace, down, enter, escape, left, right, space, up`,
			`wiring:10: keys.left and keys.quit both hold the key "h"`,
			`wiring:11: the input line has no entry in calls, write method: Controller.method below line to name the method that answers it`,
			`wiring:11: the input start has no entry in calls, write method: Controller.method below start to name the method that answers it`,
			`wiring:11: the input tick has no entry in calls, write method: Controller.method below tick to name the method that answers it`,
		}},
		"an action without a key and two calls": {wrongCalls, "", []string{
			`wiring:4: reading the terminal document: keys gives no key to end-turn, a value of Key in controllers.yaml`,
			`wiring:33: the mapping names "end", the fields of Step are applies, edits, ends, frame, state`,
			`wiring:36: the input tick calls Board.press: KeyPress.key gets no value, the request carries state, name both alike or map a direct field with request`,
		}},
		"the layout": {wrongCalls, "layout:\n  cell: gui\n", []string{
			`config:2: reading layout: cell is "gui" and the directory of the cell is tui`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			input := inputOf(t, "src/driver/tui")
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
