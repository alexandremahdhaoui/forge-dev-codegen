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
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
)

const program = "../../internal/restrust/testdata/players"

func inputOf(t *testing.T, cell string) GenerateInput {
	t.Helper()

	const places = "api/places.v1.yaml"

	root := programtest.Copy(t, program)
	programtest.Set(t, root, places, "paths /places", "")
	programtest.Set(t, root, places, "components schemas Place properties", "name:\n  type: string")

	return GenerateInput{
		Name: "players", Kind: "rest", Language: "rust",
		OpenapiSpec: programtest.Read(t, root, places),
		SrcDir:      filepath.Join(root, cell),
	}
}

func TestTheEngineFillsTheRestRustCellOnly(t *testing.T) {
	for change, input := range map[string]func(*GenerateInput){
		"hexagonal": func(input *GenerateInput) { input.Kind = "hexagonal" },
		"go":        func(input *GenerateInput) { input.Language = "go" },
	} {
		refused := inputOf(t, "src/adapter/places_client")
		input(&refused)

		if _, err := generate(refused); err == nil || !strings.Contains(err.Error(), change) {
			t.Errorf("%s was not refused by name: %v", change, err)
		}
	}
}

func TestAMistakeInTheDocumentOfTheProgramNamesItsFileAndNoPlaceInTheDocumentOfTheServer(t *testing.T) {
	const memo = "../../demo/memo"

	root := programtest.CopyFiles(t, memo, "Cargo.toml", "controllers.yaml", "forge-dev.yaml", "src/driver/rest/forge-dev.yaml")
	programtest.Change(t, root, "forge-dev.yaml", "wiring:\n", "openapi:\n  specPath: ./api/note.v1.yaml\nwiring:\n")
	programtest.Change(t, root, "controllers.yaml", "controllers:\n", "controllers:\n  Archive:\n    ports:\n      - kind: readTypedDocuments\n        spec:\n          directory: memoDir\n          schema: Note\n    methods:\n      listNotes:\n        answer:\n          list: Note\n")
	programtest.Write(t, root, "api/note.v1.yaml", "openapi: 3.0.3\ncomponents:\n  schemas:\n    Note:\n      type: object\n      properties:\n        size:\n          type: integer\n          format: int64\n")

	input := GenerateInput{
		Name: "memo", Kind: "rest", Language: "rust",
		OpenapiSpec: programtest.Read(t, memo, "api/memo.v1.yaml"),
		SrcDir:      filepath.Join(root, "src/driver/rest"),
		Layout:      map[string]interface{}{"calls": map[string]interface{}{"createMemo": map[string]interface{}{"method": "Memo.create"}}},
	}

	answer, err := NewHandlers().Generate(context.Background(), input)
	if answer != nil || err == nil || !strings.Contains(err.Error(), `reading api/note.v1.yaml: a method answers the schema Note: schema "Note"`) || !strings.Contains(err.Error(), `unknown key "format"`) {
		t.Fatalf("got %+v and %v, want an error that names api/note.v1.yaml and format", answer, err)
	}

	programtest.Change(t, root, "api/note.v1.yaml", "          format: int64\n", "")

	if _, err := generate(input); err != nil {
		t.Fatalf("the program without the mistake: %v", err)
	}
}

func TestEachMistakeInTheDocumentsIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	const rightDocument = `
paths:
  /places/{name}:
    get:
      operationId: getPlace
      parameters:
        - name: name
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: The place
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Place"
  /rest/{name}:
    get:
      operationId: getRest
      parameters:
        - name: name
          in: path
          required: true
          schema:
            type: string
      responses:
        "204":
          description: No answer
components:
  schemas:
    Place:
      type: object
      required:
        - name
      properties:
        name:
          type: string
`

	const wrongDocument = `
paths:
  /places:
    get:
      operationId: getPlace
      responses:
        "200":
          description: The place
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Plaza"
    post:
      operationId: addPlace
      parameters:
        - name: name
          in: query
          schema:
            type: string
        - name: size
          in: header
          schema:
            type: string
      responses:
        "204":
          description: No answer
components:
  schemas:
    Place:
      type: object
      properties:
        name:
          type: string
          pattern: "(?=a)"
        size:
          type: integer
          maxLength: 3
`

	const wrongTypes = `
paths:
  /places:
    get:
      operationId: getPlace
      parameters: a
      responses:
        "200":
          description: The place
          content:
            - application/json
    post:
      operationId: addPlace
      responses:
        "404":
          description: No place
components:
  schemas:
    Place:
      type: object
      properties:
        name:
          type: 5
          minLength: a
    Word:
      type: string
`

	const wrongSharedParameter = `
paths:
  /places:
    get:
      operationId: getPlace
      parameters:
        - $ref: "#/components/parameters/Size"
      responses:
        "204":
          description: No answer
components:
  parameters:
    Size:
      name: size
      in: query
      required: yess
      schema:
        type: string
`

	const rightLayout = `
layout:
  calls:
    getPlace:
      method: Slip.findPlace
    getRest:
      method: Slip.findPlace
`

	const wrongLayout = `
layout:
  calls:
    getPlace:
      method: Slip.findPlaza
    getRest:
      method: Slip.findPlace
      answer: Place
`

	const wrongMapping = `
layout:
  calls:
    getPlace:
      method: Slip.findPlace
      request:
        title: name
    getRest:
      method: Player.put
`

	const replyWithoutEffect = `
layout:
  calls:
    getPlace:
      method: Slip.findPlace
    getRest:
      method: Slip.findPlace
      reply:
        name: name
`

	for name, test := range map[string]struct {
		openapi, config string
		want            []string
	}{
		"a mapping for an operation without an answer": {rightDocument, replyWithoutEffect, []string{
			`config:8: reply maps a field, and the operation answers no message, remove reply`,
		}},
		"two schemas and two operations": {wrongDocument, rightLayout, []string{
			`openapi:34: pattern "(?=a)" holds a look ahead, which the crate regex does not know`,
			`openapi:37: maxLength is declared on a property of type integer, a length bounds a string property only`,
			`openapi:12: resolving "#/components/schemas/Plaza": no such schema`,
			`openapi:21: header parameter "size" is not generated, a parameter stands in path or in query`,
		}},
		"values of another type beside other mistakes": {wrongTypes, rightLayout, []string{
			`openapi:24: key "properties.name.minLength" holds a text, it takes a whole number`,
			`openapi:23: type holds neither a text nor a list of texts`,
			`openapi:26: reading schema "Word": only object schemas become types, got "string"`,
			`openapi:6: key "parameters" holds a text, it takes a list`,
			`openapi:10: key "responses.200.content" holds a list, it takes a map`,
			`openapi:14: a 2xx response is required`,
		}},
		"a shared parameter with a value of another type": {wrongSharedParameter, rightLayout, []string{
			`openapi:16: key "required" holds a text, it takes true or false`,
		}},
		"no document of an API": {"paths: a\n", rightLayout, []string{
			`openapi:1: key "paths" holds a text, it takes a map`,
		}},
		"two calls": {rightDocument, wrongLayout, []string{
			`config:5: controller Slip has no method findPlaza, the methods are echo, findPlace`,
			`config:8: unknown key "answer", the keys are method, reply, request`,
		}},
		"two calls that do not fit their methods": {rightDocument, wrongMapping, []string{
			`config:7: the mapping names "title", the fields of Place are name`,
			`config:8: operation getRest calls Player.put: path parameter "name" has no field in PutPlayer, whose fields are alias, badges, blank, born, castle, cursor, depth, friends, homes, id, labels, lang, letters, level, page, part, photo, placesByName, position, punctuation, rank, remark, score, scores, seenAt, share, solid, steps, tag, visitor, warmth, word, name both alike or map a direct field with request`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			input := inputOf(t, "src/driver/places")
			input.OpenapiSpec = test.openapi

			if err := yaml.Unmarshal([]byte(test.config), &input); err != nil {
				t.Fatalf("reading the config: %v", err)
			}

			_, build := generate(input)

			answer, err := NewHandlers().Generate(context.Background(), input)
			if err != nil {
				t.Fatalf("the check answers no refusal: %v", err)
			}

			documents := map[string]string{refusal.OpenAPI: test.openapi, refusal.Config: test.config}
			refusaltest.CheckAgainstTheBuild(t, documents, build, answer.Refusals, test.want...)
		})
	}
}

func TestTheDirectoryOfTheCellDecidesBetweenAClientAndADriver(t *testing.T) {
	calls := map[string]any{"calls": map[string]any{"getPlace": map[string]any{"method": "Slip.findPlace"}}}

	for cell, tc := range map[string]struct {
		layout map[string]any
		holds  string
		paths  []string
	}{
		"src/adapter/places_client": {nil, "pub struct PlacesRestClient {", []string{"mod.rs", "zz_generated_cell.yaml", "zz_generated_wire.rs"}},
		"src/driver/places":         {calls, "pub struct HttpDriver {", []string{"mod.rs", "zz_generated_cell.yaml", "zz_generated_connection.rs", "zz_generated_wire.rs"}},
	} {
		input := inputOf(t, cell)
		input.Layout = tc.layout

		out, err := NewHandlers().Generate(context.Background(), input)
		if err != nil {
			t.Fatalf("generating %s: %v", cell, err)
		}

		files := map[string]string{}
		for _, f := range out.Files {
			if f.Content == "" {
				t.Errorf("%s has the empty file %s", cell, f.Path)
			}

			files[f.Path] = f.Content
		}

		paths := slices.Sorted(maps.Keys(files))
		if !strings.Contains(files["mod.rs"], tc.holds) || !slices.Equal(paths, tc.paths) || !out.Manifest {
			t.Errorf("%s has the files %q, want %q", cell, paths, tc.paths)
		}
	}
}

func TestACellInAnyOtherDirectoryIsRefused(t *testing.T) {
	for _, cell := range []string{"src/rest", "src/driver/rest/v1", "rest"} {
		if _, err := NewHandlers().Generate(context.Background(), inputOf(t, cell)); err == nil || !strings.Contains(err.Error(), "src/driver") {
			t.Errorf("the cell %s was not refused with the right place: %v", cell, err)
		}
	}
}
