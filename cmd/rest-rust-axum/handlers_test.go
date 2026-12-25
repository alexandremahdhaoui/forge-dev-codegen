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
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
)

func TestEachMistakeInTheDocumentsIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	const config = "kind: rest-api\nlanguage: rust\nname: demo\n"

	const wrongOperations = `
paths:
  /words:
    post:
      summary: Add a word
    get:
      operationId: listWords
  /greet/{name}:
    get:
      summary: Greet
`

	for name, test := range map[string]struct {
		config, openapi string
		want            []string
	}{
		"two operations": {config, wrongOperations, []string{
			`openapi:9: reading GET /greet/{name}: operationId is required, it names the handler`,
			`openapi:4: reading POST /words: operationId is required, it names the handler`,
		}},
		"what no handler receives": {config, `
paths:
  /words/{id}:
    put:
      operationId: putWord
      parameters:
        - name: id
          in: path
          schema:
            type: string
            format: uuid
        - name: page
          in: query
        - name: size
          in: path
          schema:
            type: integer
      requestBody:
        content: {}
`, []string{
			`openapi:11: the schema of the parameter "id" holds format, and the handler gets every parameter as unchecked text`,
			`openapi:13: the parameter "page" stands in query, and the handler gets only parameters of the path`,
			`openapi:17: the parameter "size" has the type integer, and the handler gets every parameter as unchecked text`,
			`openapi:18: the operation has a request body, and the handler gets none`,
		}},
		"shared parameters": {config, `
paths:
  /words/{id}:
    parameters:
      - name: id
        in: path
    get:
      operationId: getWord
      parameters:
        - $ref: "#/components/parameters/Id"
`, []string{
			`openapi:4: reading the path "/words/{id}": it holds parameters, write the parameters in each operation of the path`,
			`openapi:10: a parameter holds $ref, write the parameter in the operation`,
		}},
		"the kind": {"name: demo\nkind: cli\n", "", []string{
			`config:2: emitting "cli": rest-rust-axum fills the rest-api cell only`,
		}},
		"the language": {"kind: rest-api\nname: demo\nlanguage: go\n", "", []string{
			`config:3: emitting for "go": rest-rust-axum generates rust only`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			documents := map[string]string{refusal.Config: test.config, refusal.OpenAPI: test.openapi}
			refusaltest.CheckInput(t, GenerateInput{OpenapiSpec: test.openapi}, documents, generate, NewHandlers().Generate,
				func(output *GenerateOutput) []Refusal { return output.Refusals }, test.want...)
		})
	}
}
