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
	"regexp"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
)

func TestTheGeneratedFileHoldsNoControlCharacterThatTheRecommendedRulesOfESLintRefuseInARegularExpression(t *testing.T) {
	controlCharacter := regexp.MustCompile(`\\x[01][0-9a-fA-F]|\\u00[01][0-9a-fA-F]|\\u\{0*[01]?[0-9a-fA-F]\}|[\x00-\x08\x0b-\x1f]`)

	out, err := generate(GenerateInput{Kind: "rest-api", Language: "typescript", Name: "words", Version: "0.1.0", OpenapiSpec: programtest.OperationsOfTheLog})
	if err != nil {
		t.Fatal(err)
	}

	for at, line := range strings.Split(out.Files[0].Content, "\n") {
		if controlCharacter.MatchString(line) {
			t.Errorf("line %d holds a control character: %q", at+1, line)
		}
	}
}

func TestEachMistakeInTheDocumentsIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	const config = "kind: rest-api\nlanguage: typescript\nname: demo\n"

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
		"a limit that no handler checks": {config, `
paths:
  /rooms/{warmth}:
    put:
      operationId: heatRoom
      parameters:
        - name: warmth
          in: path
          schema:
            type: number
            minimum: -50
      requestBody:
        content: {}
`, []string{
			`openapi:11: the schema of the parameter "warmth" holds minimum, and the handler gets every parameter as unchecked text`,
			`openapi:10: the parameter "warmth" has the type number, and the handler gets every parameter as unchecked text`,
			`openapi:12: the operation has a request body, and the handler gets none`,
		}},
		"the kind": {"name: demo\nkind: cli\n", "", []string{
			`config:2: emitting "cli": rest-typescript-fastify fills the rest-api cell only`,
		}},
		"the language": {"kind: rest-api\nname: demo\nlanguage: go\n", "", []string{
			`config:3: emitting for "go": rest-typescript-fastify generates typescript only`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			documents := map[string]string{refusal.Config: test.config, refusal.OpenAPI: test.openapi}
			refusaltest.CheckInput(t, GenerateInput{OpenapiSpec: test.openapi}, documents, generate, NewHandlers().Generate,
				func(output *GenerateOutput) []Refusal { return output.Refusals }, test.want...)
		})
	}
}
