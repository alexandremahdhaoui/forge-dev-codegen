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
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
)

const cellOfTheServer = "src/driver/rest/zz_generated_cell.yaml"

func inputOf(t *testing.T, root, openapi string) GenerateInput {
	t.Helper()

	return GenerateInput{Name: "memo-chart", Kind: "chart", OpenapiSpec: openapi, SrcDir: filepath.Join(root, "chart")}
}

func rootOfTheProgram(t *testing.T) string {
	t.Helper()

	return programtest.CopyFiles(t, "../../demo/memo", "Cargo.toml", "controllers.yaml", "forge-dev.yaml", "wiring.yaml", "zz_generated_config_spec.yaml",
		"src/driver/cli/forge-dev.yaml", "src/driver/cli/zz_generated_cell.yaml", "src/driver/rest/forge-dev.yaml", cellOfTheServer)
}

func TestEachMistakeInTheDocumentsIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	const wrongKeys = `
components:
  schemas:
    Spec:
      properties:
        image:
          type: string
          x-env: MEMO_IMAGE
        rest_addr:
          type: string
        token:
          type: string
          x-env: MEMO_TOKEN
          x-secret: true
          default: a
        word:
          type: string
          x-env: MEMO_WORD
          x-required-when:
            equals: a
            key: words
`

	for name, test := range map[string]struct {
		openapi string
		want    []string
	}{
		"five keys": {wrongKeys, []string{
			`openapi:6: config key "image" clashes with the values key chart-gen writes itself, rename the config key`,
			`openapi:9: config key "rest_addr" carries no x-env, the loader reads it by that name`,
			`openapi:15: config key "token" carries x-secret and a default, a secret has no default because git holds no secret`,
			`openapi:21: config key "word" waits on choice "words", which the config spec does not declare`,
			`openapi:5: driver "rest" in cell "rest" listens on TCP and the config spec has no "driver_rest" key to read whether it starts`,
		}},
		"values of another type": {"components:\n  schemas:\n    Spec:\n      properties:\n        name:\n          x-env: 5\n          x-secret: a\n        word: a\n", []string{
			`openapi:6: key "components.schemas.Spec.properties.name.x-env" holds a number, it takes a text, so put it in quotes`,
			`openapi:7: key "components.schemas.Spec.properties.name.x-secret" holds a text, it takes true or false`,
			`openapi:8: key "components.schemas.Spec.properties.word" holds a text, it takes a map`,
		}},
		"the schema": {"components:\n  schemas:\n    Word: {}\n", []string{
			`openapi:2: reading the config spec: it declares no Spec schema`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			input := inputOf(t, rootOfTheProgram(t), test.openapi)

			_, build := generate(input)

			answer, err := NewHandlers().Generate(context.Background(), input)
			if err != nil {
				t.Fatalf("the check answers no refusal: %v", err)
			}

			refusaltest.CheckAgainstTheBuild(t, map[string]string{refusal.OpenAPI: test.openapi}, build, answer.Refusals, test.want...)
		})
	}
}

func TestAMistakeInTheProgramNeverPointsIntoTheConfigSpec(t *testing.T) {
	for file, change := range map[string]struct{ old, replacement, want string }{
		"wiring.yaml":    {"binary: memo", "binary: \"\"", "binary is empty"},
		"forge-dev.yaml": {"driver/rest", "driver/web", `mounting cell "driver/web"`},
	} {
		root := rootOfTheProgram(t)
		programtest.Change(t, root, file, change.old, change.replacement)

		out, err := NewHandlers().Generate(context.Background(), inputOf(t, root, programtest.Read(t, root, "zz_generated_config_spec.yaml")))
		if err == nil || !strings.Contains(err.Error(), change.want) {
			t.Errorf("wanted an error without a place for %s, got %+v and %v", file, out, err)
		}
	}
}
