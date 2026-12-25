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
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/reconcilergo"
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

	if input.Kind != reconcilergo.CellKind {
		return nil, refusal.In(refusal.Config, fmt.Errorf("emitting %q: reconciler-go fills the reconciler cell only", input.Kind), "kind")
	}

	if input.Language != "" && input.Language != "go" {
		return nil, refusal.In(refusal.Config, fmt.Errorf("emitting for %q: reconciler-go generates go only", input.Language), "language")
	}

	if len(input.Layout) > 0 {
		return nil, refusal.In(refusal.Config, fmt.Errorf("emitting the reconcilers of %q: the cell has no key layout, controllers.yaml carries every choice", input.Name), "layout")
	}

	if input.WiringSpec == "" {
		return nil, fmt.Errorf("emitting the reconcilers of %q: the model carries no controllers.yaml, name it under wiring.specPath", input.Name)
	}

	files, err := reconcilergo.Generate([]byte(input.WiringSpec), reconcilergo.Options{Program: input.Name, SrcDir: input.SrcDir})
	if err != nil {
		return nil, fmt.Errorf("emitting the reconcilers of %q: %w", input.Name, err)
	}

	out := make([]GeneratedFile, 0, len(files))
	for _, f := range files {
		out = append(out, GeneratedFile{Path: f.Path, Content: f.Content})
	}

	reads, err := cellreads.OfReconcilers(input.SrcDir)
	if err != nil {
		return nil, fmt.Errorf("emitting the reconcilers of %q: %w", input.Name, err)
	}

	return &GenerateOutput{Files: out, Reads: reads}, nil
}
