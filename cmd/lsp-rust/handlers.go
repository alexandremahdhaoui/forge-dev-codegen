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
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/lsprust"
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

	if input.Kind != lsprust.Kind {
		return nil, refusal.In(refusal.Config, fmt.Errorf("emitting %q: lsp-rust fills the lsp cell only", input.Kind), "kind")
	}

	files, err := filesOf(input)
	if err != nil {
		return nil, fmt.Errorf("emitting the lsp cell of %q: %w", input.Name, err)
	}

	out := make([]GeneratedFile, 0, len(files))
	for _, f := range files {
		out = append(out, GeneratedFile{Path: f.Path, Content: f.Content})
	}

	if input.Language == plugin {
		return &GenerateOutput{Files: out, Reads: []string{}}, nil
	}

	reads, err := cellreads.OfCell(input.SrcDir)
	if err != nil {
		return nil, fmt.Errorf("emitting the lsp cell of %q: %w", input.Name, err)
	}

	return &GenerateOutput{Files: out, Manifest: true, Reads: reads}, nil
}

const plugin = "lua"

func filesOf(input GenerateInput) ([]lsprust.File, error) {
	switch input.Language {
	case "", "rust":
		return lsprust.Generate([]byte(input.WiringSpec), lsprust.Options{
			Program: input.Name, SrcDir: input.SrcDir, Layout: input.Layout, OpenAPI: []byte(input.OpenapiSpec),
		})
	case plugin:
		return lsprust.GeneratePlugin([]byte(input.WiringSpec), input.Name)
	default:
		return nil, refusal.In(refusal.Config, fmt.Errorf("the language is %s, lsp-rust writes the server in rust and the plugin for Neovim in lua", input.Language), "language")
	}
}
