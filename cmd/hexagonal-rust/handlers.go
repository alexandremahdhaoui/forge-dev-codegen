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
	"fmt"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cellreads"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/spectext"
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

	if input.Kind != "hexagonal" {
		return nil, refusal.In(refusal.Config, fmt.Errorf("emitting %q: hexagonal-rust fills the hexagonal cell only", input.Kind), "kind")
	}

	if input.Language != "" && input.Language != "rust" {
		return nil, refusal.In(refusal.Config, fmt.Errorf("emitting for %q: hexagonal-rust generates rust only", input.Language), "language")
	}

	cells, err := program.CellsFromLayout(input.Layout)
	if err != nil {
		return nil, fmt.Errorf("emitting the skeleton of %q: %w", input.Name, err)
	}

	files, err := hexrust.Generate(hexrust.Options{
		Service: input.Name,
		SrcDir:  input.SrcDir,
		Cells:   cells,
		Wiring:  []byte(input.WiringSpec),
		OpenAPI: []byte(input.OpenapiSpec),

		Version:     input.Version,
		Description: input.Description,
	})
	if err != nil {
		return nil, fmt.Errorf("emitting the skeleton of %q: %w", input.Name, err)
	}

	out := make([]GeneratedFile, 0, len(files))
	for _, f := range files {
		out = append(out, GeneratedFile{Path: f.Path, Content: f.Content})
	}

	reads, err := cellreads.OfRoot(input.SrcDir, cells)
	if err != nil {
		return nil, fmt.Errorf("emitting the skeleton of %q: %w", input.Name, err)
	}

	return &GenerateOutput{Files: out, Reads: reads}, nil
}
