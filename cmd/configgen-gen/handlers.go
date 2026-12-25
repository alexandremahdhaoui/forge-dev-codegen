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

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/spectext"
)

func NewHandlers() Handlers {
	return Handlers{Generate: refusal.Handler(refusal.OpenAPI, generate, func(refusals []Refusal) *GenerateOutput {
		return &GenerateOutput{Refusals: refusals, Reads: []string{}}
	})}
}

func generate(input GenerateInput) (*GenerateOutput, error) {
	if err := spectext.RefuseDirectionChange(input); err != nil {
		return nil, fmt.Errorf("reading the texts of %q: %w", input.Name, err)
	}

	binary, err := configgen.FromOpenAPI([]byte(input.OpenapiSpec), input.Name)
	if err != nil {
		return nil, fmt.Errorf("deriving config keys for %q from the spec in %q: %w", input.Name, input.SrcDir, err)
	}

	pkg := input.PackageName
	if pkg == "" {
		pkg = "main"
	}

	file, err := configgen.Emit(input.Language, pkg, binary)
	if err != nil {
		return nil, refusal.At(fmt.Errorf("emitting config for %q: %w", input.Name, err), "components", "schemas", "Spec")
	}

	return &GenerateOutput{
		Files: []GeneratedFile{{Path: file.Path, Content: file.Content}},
		Reads: []string{},
	}, nil
}
