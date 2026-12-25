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
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
)

const oneKey = `
components:
  schemas:
    Spec:
      type: object
      properties:
        addr:
          type: string
          default: "127.0.0.1:0"
`

func TestACellThatNamesNoLanguageGetsOneGoLoaderInItsPackage(t *testing.T) {
	out, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Kind: "cli", Name: "demo", OpenapiSpec: oneKey,
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	if len(out.Files) != 1 || out.Files[0].Path != "zz_generated.config.go" ||
		!strings.Contains(out.Files[0].Content, "\npackage main\n") {
		t.Fatalf("got %+v", out.Files)
	}
}

func TestARefusedSpecNamesTheBinaryAndTheDirectoryOfTheSpec(t *testing.T) {
	_, err := generate(GenerateInput{
		Kind: "cli", Name: "demo", SrcDir: "/repo/cmd/demo", OpenapiSpec: strings.Replace(oneKey, "default:", "defualt:", 1),
	})

	if err == nil || !strings.HasPrefix(err.Error(),
		`deriving config keys for "demo" from the spec in "/repo/cmd/demo": mapping key "addr": unknown key "defualt"`) {
		t.Fatalf("got %v", err)
	}
}

func TestARefusedLanguageNamesTheBinary(t *testing.T) {
	_, err := generate(GenerateInput{
		Kind: "cli", Language: "cobol", Name: "demo", OpenapiSpec: oneKey,
	})

	if err == nil || !strings.HasPrefix(err.Error(), `emitting config for "demo": no emitter for language "cobol"`) {
		t.Fatalf("got %v", err)
	}
}

func TestEachMistakeInTheDocumentsIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	const wrongKeys = `
components:
  schemas:
    Spec:
      type: object
      properties:
        addr:
          type: string
          defualt: a
        limit:
          type: number
`

	const wrongAmong = `components:
  schemas:
    Spec:
      properties:
        addr:
          type: strin
        empty:
        name:
          type: string
          default: "{nam}"
          x-env: A
        other:
          type: string
          x-env: A
        word:
          type: string
          default: "{addr}"
        wait:
          type: string
          x-required-when:
            key: addr
            equals: a
      required:
        - addr
        - missing
`

	const wrongNames = `
components:
  schemas:
    Spec:
      type: object
      x-commands:
        - show
      properties:
        self:
          type: string
          x-general: true
        mood:
          type: string
          x-general: true
          default: calm
          enum:
            - calm
            - "!"
`

	for name, test := range map[string]struct {
		openapi, config string
		want            []string
	}{
		"two keys": {wrongKeys, "language: rust\n", []string{
			`openapi:9: unknown key "defualt", the keys are additionalProperties, default, description, enum, format, items, minLength, type, x-argument-of, x-commands, x-env, x-flag, x-general, x-listen-protocol, x-required-when, x-secret`,
			`openapi:11: type "number" is not a config type; string, integer, boolean, array or object`,
		}},
		"one mistake in each of five keys": {wrongAmong, "language: rust\n", []string{
			`openapi:25: reading the Spec schema: required names "missing", which properties does not declare`,
			`openapi:6: type "strin" is not a config type; string, integer, boolean, array or object`,
			`openapi:7: mapping key "empty": it has no value`,
			`openapi:10: default "{nam}" names "nam", which the Spec schema does not declare`,
			`openapi:12: mapping key "other": the environment variable A already belongs to key "name"`,
		}},
		"the names of Rust": {wrongNames, "language: rust\n", []string{
			`openapi:18: key "mood": enum value "!" gives no Rust variant name`,
			`openapi:9: key "self": the name gives no field of a Rust struct`,
		}},
		"rules that Python does not have": {wrongNames, "language: python\n", []string{
			`openapi:6: the Spec schema names x-commands and the python emitter has no such rule yet`,
			`openapi:12: key "mood" carries x-general and the python emitter has no such rule yet`,
			`openapi:9: key "self" carries x-general and the python emitter has no such rule yet`,
		}},
		"the language": {oneKey, "language: cobol\n", []string{
			`config:1: no emitter for language "cobol", the languages are go, python, rust and typescript`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			input := GenerateInput{Kind: "cli", Name: "demo", OpenapiSpec: test.openapi}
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
