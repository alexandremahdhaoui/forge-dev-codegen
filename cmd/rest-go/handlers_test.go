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
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const (
	declared = `types:
  Word:
    text: string
controllers:
  Word:
    methods:
      say:
        input: Word
        answer: Word
`
	document = `openapi: 3.1.0
paths:
  /words/{text}:
    get:
      operationId: sayWord
      parameters:
        - name: text
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: The word
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Word"
components:
  schemas:
    Word:
      type: object
      required:
        - text
      properties:
        text:
          type: string
`
)

func inputOfAServer(t *testing.T) GenerateInput {
	t.Helper()

	root := t.TempDir()
	goprogramtest.Write(t, root, "go.mod", "module example.org/words\n")
	goprogramtest.Write(t, root, "controllers.yaml", declared)

	return GenerateInput{
		Name: "words", Kind: "rest", Language: "go", OpenapiSpec: document, SrcDir: filepath.Join(root, "internal/driver/restdriver"),
		Layout: map[string]any{"calls": map[string]any{"sayWord": map[string]any{"method": "Word.say"}}},
	}
}

func TestTheAnswerHoldsTheServerAndItsManifestAndNamesTheFilesItRead(t *testing.T) {
	output, err := NewHandlers().Generate(context.Background(), inputOfAServer(t))
	if err != nil || len(output.Refusals) > 0 {
		t.Fatalf("generating: %v %v", err, output)
	}

	paths := []string{}
	for _, file := range output.Files {
		paths = append(paths, file.Path)
	}

	want := []string{"zz_generated.driver.go", "zz_generated.operations.go", "zz_generated.values.go", cellmanifest.FileName}
	if !output.Manifest || !slices.Equal(slices.Sorted(slices.Values(paths)), want) {
		t.Errorf("the answer says manifest %t and holds %q, want %q", output.Manifest, paths, want)
	}

	for _, want := range []string{"../../../controllers.yaml", "../../../go.mod"} {
		if !slices.Contains(output.Reads, want) {
			t.Errorf("the answer reads %q and misses %s", output.Reads, want)
		}
	}
}

func TestAnotherCellIsRefusedByName(t *testing.T) {
	for want, change := range map[string]func(*GenerateInput){
		`unsupported kind "cli", rest-go supports only rest`:          func(i *GenerateInput) { i.Kind = "cli" },
		`unsupported language "rust", rest-go supports only go`:       func(i *GenerateInput) { i.Language = "rust" },
		"such as internal/driver/restdriver":                          func(i *GenerateInput) { i.SrcDir = filepath.Dir(i.SrcDir) },
		"the operation sayWord has no entry in calls":                 func(i *GenerateInput) { i.Layout = nil },
		`cell is "other" and the directory of the cell is restdriver`: func(i *GenerateInput) { i.Layout["cell"] = "other" },
	} {
		input := inputOfAServer(t)
		change(&input)

		if _, err := generate(input); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}

func TestAMistakeInTheControllersStandsInThatFile(t *testing.T) {
	input := inputOfAServer(t)

	refusaltest.CheckControllers(t, input, input.SrcDir, "../../../controllers.yaml", generate, NewHandlers().Generate,
		func(o *GenerateOutput) ([]Refusal, []string) { return o.Refusals, o.Reads })
}

func TestAMixedPathSegmentIsRefusedOnItsLine(t *testing.T) {
	input := inputOfAServer(t)
	input.OpenapiSpec = strings.Replace(document, "/words/{text}:", "/words/{text}.txt:", 1)
	above, _, _ := strings.Cut(input.OpenapiSpec, "    get:\n")

	refusaltest.CheckInput(t, input, map[string]string{refusal.OpenAPI: input.OpenapiSpec}, generate, NewHandlers().Generate,
		func(o *GenerateOutput) []Refusal { return o.Refusals },
		fmt.Sprintf("openapi:%d: operation sayWord: invalid path segment \"{text}.txt\", a parameter must be the whole segment", strings.Count(above, "\n")+1))
}
