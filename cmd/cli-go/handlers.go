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
	"fmt"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cellreads"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cligo"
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

	if input.Kind != "cli" {
		return nil, refusal.In(refusal.Config, fmt.Errorf("emitting %q: cli-go fills the cli cell only", input.Kind), "kind")
	}

	if input.Language != "go" {
		return nil, refusal.In(refusal.Config, fmt.Errorf("emitting for %q: cli-go generates go only", input.Language), "language")
	}

	files, err := cligo.Generate([]byte(input.WiringSpec), cligo.Options{
		Tool:        input.Name,
		Description: input.Description,
		SrcDir:      input.SrcDir,
		Layout:      input.Layout,
	})
	if err != nil {
		return nil, fmt.Errorf("emitting the cli cell of %q: %w", input.Name, err)
	}

	out := make([]GeneratedFile, 0, len(files))
	for _, f := range files {
		out = append(out, GeneratedFile{Path: f.Path, Content: f.Content})
	}

	reads, err := cellreads.OfGoCommands(input.SrcDir)
	if err != nil {
		return nil, fmt.Errorf("emitting the cli cell of %q: %w", input.Name, err)
	}

	return &GenerateOutput{Files: out, Manifest: true, Reads: reads}, nil
}
