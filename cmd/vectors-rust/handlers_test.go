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
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	demo    = "../../demo/memo/e2e"
	service = "../../internal/vectorsrust/testdata/greeter/tests"
)

func inputOf(t *testing.T, name, directory, file string) GenerateInput {
	t.Helper()

	document, err := os.ReadFile(filepath.Join(directory, file))
	if err != nil {
		t.Fatalf("reading the document: %v", err)
	}

	return GenerateInput{Name: name, Kind: "vectors", Language: "rust", WiringSpec: string(document), SrcDir: directory}
}

func TestTheDocumentDecidesBetweenTheVectorsOfAServiceAndTheCasesOfATool(t *testing.T) {
	for want, input := range map[string]GenerateInput{
		"zz_generated_cases.rs":   inputOf(t, "memo", demo, "cases.yaml"),
		"zz_generated_vectors.rs": inputOf(t, "greeter", service, "vectors.yaml"),
	} {
		out, err := NewHandlers().Generate(context.Background(), input)
		if err != nil {
			t.Fatalf("generating %s: %v", want, err)
		}

		if len(out.Files) != 1 || out.Files[0].Path != want {
			t.Fatalf("got the files %+v, want %s", out.Files, want)
		}

		if !slices.Contains(out.Reads, "../controllers.yaml") {
			t.Errorf("a change in controllers.yaml does not build %s again, the list holds %q", want, out.Reads)
		}
	}
}

func TestEveryInputThatTheGeneratorDoesNotReadIsRefusedByName(t *testing.T) {
	for want, change := range map[string]func(*GenerateInput){
		"vectors-rust fills the vectors cell only":                         func(input *GenerateInput) { input.Kind = "hexagonal" },
		"vectors-rust generates rust only":                                 func(input *GenerateInput) { input.Language = "go" },
		"wiring.specPath names no file":                                    func(input *GenerateInput) { input.WiringSpec = "" },
		"each driver names its own document":                               func(input *GenerateInput) { input.OpenapiSpec = "openapi: 3.1.0" },
		"proto have no meaning here":                                       func(input *GenerateInput) { input.ProtoSpec = "syntax = \"proto3\";" },
		"layout.crateDir has no meaning here":                              func(input *GenerateInput) { input.Layout = map[string]interface{}{"restCell": "rest", "crateDir": "."} },
		"holds U+202E, a character that changes the direction of the text": func(input *GenerateInput) { input.Name = "a\u202eb" },
	} {
		input := inputOf(t, "greeter", service, "vectors.yaml")
		change(&input)

		if _, err := NewHandlers().Generate(context.Background(), input); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}
