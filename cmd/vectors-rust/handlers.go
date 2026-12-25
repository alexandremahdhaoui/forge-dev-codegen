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
	"fmt"
	"maps"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cellreads"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/spectext"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorsrust"
)

func NewHandlers() Handlers {
	return Handlers{
		Generate: func(_ context.Context, input GenerateInput) (*GenerateOutput, error) {
			if err := spectext.RefuseDirectionChange(input); err != nil {
				return nil, fmt.Errorf("reading the texts of %q: %w", input.Name, err)
			}

			if input.Kind != "vectors" {
				return nil, fmt.Errorf("emitting %q: vectors-rust fills the vectors cell only", input.Kind)
			}

			if input.Language != "" && input.Language != "rust" {
				return nil, fmt.Errorf("emitting for %q: vectors-rust generates rust only", input.Language)
			}

			file, err := generate(input)
			if err != nil {
				return nil, fmt.Errorf("emitting the tests of %q: %w", input.Name, err)
			}

			reads, err := cellreads.OfTests(input.SrcDir)
			if err != nil {
				return nil, fmt.Errorf("emitting the tests of %q: %w", input.Name, err)
			}

			return &GenerateOutput{Files: []GeneratedFile{{Path: file.Path, Content: file.Content}}, Reads: reads}, nil
		},
	}
}

func generate(input GenerateInput) (vectorsrust.File, error) {
	if input.WiringSpec == "" {
		return vectorsrust.File{}, fmt.Errorf("wiring.specPath names no file, it names the vectors of a service or the cases of a command line tool")
	}

	if input.OpenapiSpec != "" || input.ProtoSpec != "" {
		return vectorsrust.File{}, fmt.Errorf("openapi and proto have no meaning here, each driver names its own document")
	}

	for _, key := range slices.Sorted(maps.Keys(input.Layout)) {
		return vectorsrust.File{}, fmt.Errorf("layout.%s has no meaning here, the drivers in src/driver say everything", key)
	}

	document := []byte(input.WiringSpec)
	options := vectorsrust.Options{Service: input.Name, SrcDir: input.SrcDir}

	if vectorsrust.IsVectors(document) {
		return vectorsrust.Generate(document, options)
	}

	return vectorsrust.GenerateCases(document, options)
}
