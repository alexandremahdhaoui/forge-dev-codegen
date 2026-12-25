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

package spectext_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/spectext"
)

type input struct {
	Name   string         `json:"name"`
	Layout map[string]any `json:"layout,omitempty"`
	Spec   string         `json:"openapiSpec,omitempty"`
	Proto  string         `json:"protoSpec,omitempty"`
}

func TestACharacterThatChangesTheDirectionOfTheTextIsRefusedWithItsPlace(t *testing.T) {
	const change = ", a character that changes the direction of the text, remove it"

	for name, test := range map[string]struct {
		given input
		want  string
	}{
		"in a text of a document":             {input{Spec: "a:\n  b:\n    - x\n    - \"y \u202e z\"\n"}, "openapiSpec.a.b[1] holds U+202E" + change},
		"as an escape in a document":          {input{Spec: "a:\n  b: \"y \\u2066 z\"\n"}, "openapiSpec.a.b holds U+2066" + change},
		"in a name of a document":             {input{Spec: "a:\n  \"b\u2069\": 1\n"}, "a key of openapiSpec.a holds U+2069" + change},
		"in a document that is no YAML":       {input{Proto: "syntax = \"proto3\";\n// \u202d\nmessage A {}\n"}, "protoSpec holds U+202D" + change},
		"in a list of the layout":             {input{Layout: map[string]any{"commands": []any{"a", "b\u202a"}}}, "layout.commands[1] holds U+202A" + change},
		"in the name":                         {input{Name: "a\u202e"}, "name holds U+202E" + change},
		"text of another direction is valid":  {input{Name: "a", Spec: "a: \"\u0633\u0644\u0627\u0645 \u05e9\u05dc\u05d5\u05dd \u200e\u200f\u061c\"\n"}, ""},
		"a comment reaches no generated file": {input{Spec: "a: b # \u202e\n"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			got := ""
			if err := spectext.RefuseDirectionChange(test.given); err != nil {
				got = err.Error()
			}

			if got != test.want {
				t.Fatalf("got  %s\nwant %s", got, test.want)
			}
		})
	}
}

func TestEveryGeneratorRefusesACharacterThatChangesTheDirectionOfTheText(t *testing.T) {
	handlers, err := filepath.Glob("../../cmd/*/handlers.go")
	if err != nil || len(handlers) == 0 {
		t.Fatalf("finding the generators: %d files, %v", len(handlers), err)
	}

	for _, path := range handlers {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading %s: %v", path, err)
		}

		if _, body, generates := strings.Cut(string(content), "input GenerateInput) (*GenerateOutput, error) {\n"); generates &&
			!strings.HasPrefix(strings.TrimSpace(body), "if err := spectext.RefuseDirectionChange(input); err != nil {") {
			t.Errorf("%s does not start with spectext.RefuseDirectionChange(input)", path)
		}
	}
}
