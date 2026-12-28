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
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
)

func deliveryBelow(t *testing.T, goMod string) GenerateInput {
	t.Helper()

	root := t.TempDir()
	cell := filepath.Join(root, "containers")

	if err := os.Mkdir(cell, 0o750); err != nil {
		t.Fatal(err)
	}

	if goMod != "" {
		if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(goMod), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return GenerateInput{
		Name: "demo", Kind: "delivery", Language: "go", SrcDir: cell,
		Layout: map[string]interface{}{"repo": "demo", "binaries": []interface{}{map[string]interface{}{"name": "greet"}}},
	}
}

func TestTheImageThatBuildsAGoProgramHasTheGoVersionOfItsModule(t *testing.T) {
	for version, image := range map[string]string{
		"1.27.5": "FROM docker.io/library/golang:1.27.5-alpine AS build",
		"1.28":   "FROM docker.io/library/golang:1.28-alpine AS build",
	} {
		output, err := generate(deliveryBelow(t, "module example.test/demo\n\ngo "+version+"\n"))
		if err != nil {
			t.Fatalf("go %s: %v", version, err)
		}

		if len(output.Files) != 1 || !strings.Contains(output.Files[0].Content, "\n"+image+"\n") {
			t.Errorf("go %s: the file has no line %q: %+v", version, image, output.Files)
		}

		if want := []string{"../go.mod"}; !slices.Equal(output.Reads, want) {
			t.Errorf("go %s: the engine reads %v, want %v", version, output.Reads, want)
		}
	}
}

func TestAGoProgramWithoutAGoVersionGetsNoImage(t *testing.T) {
	for goMod, want := range map[string]string{
		"":                           "no go.mod lies in CELL or above it",
		"module example.test/demo\n": "ROOT/go.mod names no Go version, add a line such as go 1.27.5",
	} {
		input := deliveryBelow(t, goMod)
		want = strings.NewReplacer("CELL", input.SrcDir, "ROOT", filepath.Dir(input.SrcDir)).Replace(want)

		if _, err := generate(input); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("go.mod %q: got %v, want %q", goMod, err, want)
		}
	}
}

func TestEachMistakeInTheConfigIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	const wrongLayout = `
name: demo
kind: delivery
layout:
  repo: ""
  binaries:
    - name: greet
    - kind: cli
    - stop
`

	const noBinaries = `
name: demo
kind: delivery
layout:
  repo: demo
`

	const wrongLanguage = `
kind: delivery
name: demo
language: ruby
layout:
  repo: demo
  binaries:
    - name: greet
`

	for config, want := range map[string][]string{
		wrongLayout: {
			`config:5: layout.repo is required; the build steps name the module by it`,
			`config:8: binaries entry 1 has no name`,
			`config:9: binaries entry 2 is not an object`,
		},
		noBinaries:                 {`config:4: at least one layout.binaries entry is required`},
		wrongLanguage:              {`config:4: selecting container base for "ruby": not supported`},
		"name: demo\nkind: rest\n": {`config:2: emitting "rest": containerfile-gen fills the delivery cell only`},
	} {
		refusaltest.CheckInput(t, GenerateInput{}, map[string]string{refusal.Config: config}, generate, NewHandlers().Generate,
			func(output *GenerateOutput) []Refusal { return output.Refusals }, want...)
	}
}
