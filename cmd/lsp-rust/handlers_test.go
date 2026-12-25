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
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
)

func inputOf(t *testing.T, cell string) GenerateInput {
	t.Helper()

	const program = "../../demo/lsp-rust"

	root := programtest.CopyFiles(t, program, "Cargo.toml", "controllers.yaml", "forge-dev.yaml", "wiring.yaml", "api/menu.v1.yaml")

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

		if _, err := generate(refused); err == nil || !strings.Contains(err.Error(), change) {
			t.Errorf("%s was not refused by name: %v", change, err)
		}
	}
}

func TestEachMistakeInTheDocumentsIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	const wrongKeys = `
documents:
  menu:
    files:
      - menu.yaml
    schema: Menu
    calls:
      lintOnSav: Menu.checkPrices
  copy:
    fileType: menu copy
    calls:
      match: Menu.isCopy
    actions:
      openSource:
        calls: Menu.sourceOfCopy
`

	const wrongPatterns = `
documents:
  menu:
    files:
      - weeks/one.yaml
      - men?.yaml
    schema: Menu
  week:
    files:
      - weeks/*.yaml
    schema: Weeks
`

	const wrongMethods = `
documents:
  menu:
    files:
      - menu.yaml
    schema: Menu
    calls:
      lintOnSave: Menu.checkPrizes
      names: Menu.listGuests
  copy:
    calls:
      match: Menu.isCopy
    actions:
      openSource:
        description: Open the source file
        calls: Menu.guests
`

	const wrongDocuments = `
documents:
  copy:
    fileType: menu-copy
    calls:
      match: Menu.isCopied
      lint: Menu.warnInCopy
  empty:
  menu:
    files:
      - menu.yaml
    schema: Menu
    calls:
      lintOnSave: Menu.checkPrice
  old:
    fileType: old menu
    schema: Menu
  week:
    files:
      - weeks/*.yaml
    schema: Weak
`

	for name, test := range map[string]struct {
		wiring, language string
		want             []string
	}{
		"one mistake in each of five documents": {wrongDocuments, "rust", []string{
			`wiring:8: documents.empty: it has no value`,
			`wiring:16: documents.old: fileType is "old menu", a type of Neovim holds small letters, digits, - and _`,
			`wiring:21: schema is Weak, the schemas of the OpenAPI document are Dish, Drink, Juice, Menu, Spec, Tea, Week`,
			`wiring:6: reading lsp.yaml: documents.copy.calls.match: controller Menu has no method isCopied, the methods are checkPrices, guests, isCopy, listGuests, sourceOfCopy, warnInCopy`,
			`wiring:14: reading lsp.yaml: documents.menu.calls.lintOnSave: controller Menu has no method checkPrice, the methods are checkPrices, guests, isCopy, listGuests, sourceOfCopy, warnInCopy`,
		}},
		"three keys in two documents": {wrongKeys, "rust", []string{
			`wiring:10: documents.copy: fileType is "menu copy", a type of Neovim holds small letters, digits, - and _`,
			`wiring:14: documents.copy.actions.openSource: description is missing, the editor shows this text in its menu`,
			`wiring:8: documents.menu.calls names the unknown event lintOnSav, the events are match, lint, lintOnSave, names`,
		}},
		"the plugin of Neovim": {wrongKeys, "lua", []string{
			`wiring:10: documents.copy: fileType is "menu copy", a type of Neovim holds small letters, digits, - and _`,
			`wiring:14: documents.copy.actions.openSource: description is missing, the editor shows this text in its menu`,
			`wiring:8: documents.menu.calls names the unknown event lintOnSav, the events are match, lint, lintOnSave, names`,
		}},
		"two patterns": {wrongPatterns, "rust", []string{
			`wiring:6: files names "men?.yaml", and ? has no meaning in a pattern, only * stands for other text, so name each file or directory`,
			`wiring:10: files names "weeks/*.yaml", and documents.menu names "weeks/one.yaml", so one file can fit both, give each file one document`,
		}},
		"three methods": {wrongMethods, "rust", []string{
			`wiring:8: reading lsp.yaml: documents.menu.calls.lintOnSave: controller Menu has no method checkPrizes, the methods are checkPrices, guests, isCopy, listGuests, sourceOfCopy, warnInCopy`,
			`wiring:9: reading lsp.yaml: documents.menu.calls.names: Menu.listGuests takes no input, and the event hands over a document with path and text`,
			`wiring:16: reading lsp.yaml: documents.copy.actions.openSource.calls: Menu.guests answers list of Name, and the event needs the answer Target`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			input := inputOf(t, "src/driver/lsp")
			input.WiringSpec, input.Language = test.wiring, test.language

			_, build := generate(input)

			answer, err := NewHandlers().Generate(context.Background(), input)
			if err != nil {
				t.Fatalf("the check answers no refusal: %v", err)
			}

			refusaltest.CheckAgainstTheBuild(t, map[string]string{refusal.Wiring: test.wiring}, build, answer.Refusals, test.want...)
		})
	}
}

func TestAMistakeInTheOpenAPIDocumentStandsInThatDocument(t *testing.T) {
	const described = "components:\n  schemas: a\n"

	input := inputOf(t, "src/driver/lsp")
	input.OpenapiSpec = described
	programtest.Write(t, input.SrcDir, "../../../api/menu.v1.yaml", described)

	_, build := generate(input)

	answer, err := NewHandlers().Generate(context.Background(), input)
	if err != nil {
		t.Fatalf("the check answers no refusal: %v", err)
	}

	refusaltest.CheckAgainstTheBuild(t, map[string]string{refusal.OpenAPI: described}, build, answer.Refusals,
		`openapi:2: key "components.schemas" holds a text, it takes a map`,
	)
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

	if want := []string{"../../../Cargo.toml", "../../../api/menu.v1.yaml", "../../../controllers.yaml", "../../../forge-dev.yaml", "../../../wiring.yaml"}; !slices.Equal(out.Reads, want) {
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
