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
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cellreads"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/spectext"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorsrust"
)

func NewHandlers() Handlers {
	return Handlers{Generate: refusal.Handler(refusal.Wiring, generate, func(refusals []Refusal) *GenerateOutput {
		return &GenerateOutput{Refusals: refusals, Reads: refusal.Files(refusals)}
	})}
}

func generate(input GenerateInput) (*GenerateOutput, error) {
	if err := spectext.RefuseDirectionChange(input); err != nil {
		return nil, fmt.Errorf("reading the texts of %q: %w", input.Name, err)
	}

	if input.Kind != "vectors" {
		return nil, refusal.In(refusal.Config, fmt.Errorf("emitting %q: vectors-rust fills the vectors cell only", input.Kind), "kind")
	}

	if input.Language != "" && input.Language != "rust" {
		return nil, refusal.In(refusal.Config, fmt.Errorf("emitting for %q: vectors-rust generates rust only", input.Language), "language")
	}

	file, err := testsOf(input)
	if err != nil {
		return nil, fmt.Errorf("emitting the tests of %q: %w", input.Name, err)
	}

	reads, err := cellreads.OfTests(input.SrcDir)
	if err != nil {
		return nil, fmt.Errorf("emitting the tests of %q: %w", input.Name, err)
	}

	return &GenerateOutput{Files: []GeneratedFile{{Path: file.Path, Content: file.Content}}, Reads: reads}, nil
}

func testsOf(input GenerateInput) (vectorsrust.File, error) {
	if input.WiringSpec == "" {
		return vectorsrust.File{}, fmt.Errorf("wiring.specPath names no file, it names the vectors of a service or the cases of a command line tool")
	}

	mistakes := []error{}

	for _, document := range []struct{ key, text string }{{"openapi", input.OpenapiSpec}, {"proto", input.ProtoSpec}} {
		if document.text != "" {
			mistakes = append(mistakes, refusal.In(refusal.Config, fmt.Errorf("openapi and proto have no meaning here, each driver names its own document"), document.key))
		}
	}

	for _, key := range slices.Sorted(maps.Keys(input.Layout)) {
		mistakes = append(mistakes, refusal.In(refusal.Config, fmt.Errorf("layout.%s has no meaning here, the drivers in src/driver say everything", key), "layout", key))
	}

	if err := errors.Join(mistakes...); err != nil {
		return vectorsrust.File{}, err
	}

	document := []byte(input.WiringSpec)
	options := vectorsrust.Options{Service: input.Name, SrcDir: input.SrcDir}

	if vectorsrust.IsVectors(document) {
		return vectorsrust.Generate(document, options)
	}

	return vectorsrust.GenerateCases(document, options)
}
