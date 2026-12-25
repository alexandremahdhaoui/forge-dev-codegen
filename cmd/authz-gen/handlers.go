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

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/authzgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/spectext"
)

func NewHandlers() Handlers {
	return Handlers{Generate: refusal.Handler(refusal.Wiring, generate, func(refusals []Refusal) *GenerateOutput {
		return &GenerateOutput{Refusals: refusals, Reads: []string{}}
	})}
}

func generate(input GenerateInput) (*GenerateOutput, error) {
	if err := spectext.RefuseDirectionChange(input); err != nil {
		return nil, fmt.Errorf("reading the texts of %q: %w", input.Name, err)
	}

	files, reads, err := emit(input)
	if err != nil {
		return nil, err
	}

	out := make([]GeneratedFile, 0, len(files))
	for _, f := range files {
		out = append(out, GeneratedFile{Path: f.Path, Content: f.Content})
	}

	return &GenerateOutput{Files: out, Reads: reads}, nil
}

func emit(input GenerateInput) ([]authzgen.File, []string, error) {
	switch input.Kind {
	case "authz":
		files, err := emitModule(input)

		return files, []string{}, err
	case "combine":
		return emitCombination(input)
	}

	return nil, nil, refusal.In(refusal.Config, fmt.Errorf("emitting %q: authz-gen fills the authz and combine cells only", input.Kind), "kind")
}

func emitModule(input GenerateInput) ([]authzgen.File, error) {
	if input.WiringSpec == "" {
		return nil, fmt.Errorf("emitting the authz module of %q: the model carries no authz.yaml, name it under wiring.specPath", input.Name)
	}

	files, err := authzgen.Generate([]byte(input.WiringSpec))
	if err != nil {
		return nil, fmt.Errorf("emitting the authz module of %q: %w", input.Name, err)
	}

	return files, nil
}

func emitCombination(input GenerateInput) ([]authzgen.File, []string, error) {
	if input.WiringSpec == "" {
		return nil, nil, fmt.Errorf("emitting the combined model of %q: the model carries no combine.yaml, name it under wiring.specPath", input.Name)
	}

	modules, err := authzgen.ModulesFromSpec([]byte(input.WiringSpec))
	if err != nil {
		return nil, nil, fmt.Errorf("emitting the combined model of %q: %w", input.Name, err)
	}

	options := authzgen.CombineOptions{Name: input.Name, SrcDir: input.SrcDir, Modules: modules}

	files, err := authzgen.Combine(options)
	if err != nil {
		return nil, nil, fmt.Errorf("emitting the combined model of %q: %w", input.Name, err)
	}

	reads, err := authzgen.FilesOfTheModules(options)
	if err != nil {
		return nil, nil, fmt.Errorf("emitting the combined model of %q: %w", input.Name, err)
	}

	return files, reads, nil
}
