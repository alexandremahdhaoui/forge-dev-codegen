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

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/concerns"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/spectext"
)

func NewHandlers() Handlers {
	return Handlers{Generate: refusal.Handler(refusal.Config, generate, func(refusals []Refusal) *GenerateOutput {
		return &GenerateOutput{Refusals: refusals, Reads: []string{}}
	})}
}

func generate(input GenerateInput) (*GenerateOutput, error) {
	if err := spectext.RefuseDirectionChange(input); err != nil {
		return nil, fmt.Errorf("reading the texts of %q: %w", input.Name, err)
	}

	if input.Kind != "delivery" {
		return nil, refusal.At(fmt.Errorf("emitting %q: containerfile-gen fills the delivery cell only", input.Kind), "kind")
	}

	lang := concerns.Language(input.Language)
	if input.Language == "" {
		lang = concerns.LangGo
	}

	repo, binaries, err := deliveryLayout(input.Layout)
	if err != nil {
		return nil, refusal.At(fmt.Errorf("reading the layout for %q: %w", input.Name, err), "layout")
	}

	files, reads, err := concerns.EmitDelivery(lang, input.SrcDir, repo, binaries)
	if err != nil {
		return nil, fmt.Errorf("emitting delivery for %q: %w", input.Name, err)
	}

	out := make([]GeneratedFile, 0, len(files))
	for _, f := range files {
		out = append(out, GeneratedFile{Path: f.Path, Content: f.Content})
	}

	return &GenerateOutput{Files: out, Reads: reads}, nil
}

func deliveryLayout(layout map[string]interface{}) (string, []concerns.Binary, error) {
	mistakes := []error{}

	repo, _ := layout["repo"].(string)
	if repo == "" {
		mistakes = append(mistakes, refusal.At(fmt.Errorf("layout.repo is required; the build steps name the module by it"), "repo"))
	}

	raw, ok := layout["binaries"].([]interface{})
	if !ok || len(raw) == 0 {
		mistakes = append(mistakes, refusal.At(fmt.Errorf("at least one layout.binaries entry is required"), "binaries"))
	}

	binaries := make([]concerns.Binary, 0, len(raw))

	for i, entry := range raw {
		binary, err := deliveryBinary(i, entry)
		mistakes = append(mistakes, refusal.At(err, "binaries", i))
		binaries = append(binaries, binary)
	}

	return repo, binaries, errors.Join(mistakes...)
}

func deliveryBinary(i int, entry interface{}) (concerns.Binary, error) {
	m, ok := entry.(map[string]interface{})
	if !ok {
		return concerns.Binary{}, fmt.Errorf("binaries entry %d is not an object", i)
	}

	name, _ := m["name"].(string)
	if name == "" {
		return concerns.Binary{}, fmt.Errorf("binaries entry %d has no name", i)
	}

	kind, _ := m["kind"].(string)

	return concerns.Binary{Name: name, Kind: kind}, nil
}
