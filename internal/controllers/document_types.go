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

package controllers

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/documenttypes"
)

const rootConfig = "forge-dev.yaml"

type Choice struct {
	Variant string
	Type    string
}

func openAPIOf(rootDir string) (string, error) {
	source, err := os.ReadFile(filepath.Join(rootDir, rootConfig))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("reading %s: %w", rootConfig, err)
	}

	var config struct {
		OpenAPI struct {
			SpecPath string `json:"specPath"`
		} `json:"openapi"`
	}
	if err := yaml.Unmarshal(source, &config); err != nil {
		return "", fmt.Errorf("reading %s: %w", rootConfig, err)
	}

	if config.OpenAPI.SpecPath == "" {
		return "", nil
	}

	return filepath.Join(rootDir, config.OpenAPI.SpecPath), nil
}

func (s *Spec) answeredSchemas() []string {
	names := []string{}

	for _, c := range s.Controllers {
		for _, m := range c.Methods {
			if m.Answer == nil {
				continue
			}

			answered := m.Answer.innermost().Type
			if _, own := s.Type(answered); answered != "" && !own {
				names = append(names, answered)
			}
		}
	}

	slices.Sort(names)

	return slices.Compact(names)
}

func (s *Spec) readDocumentTypes(openAPI func() (string, error)) error {
	names := s.answeredSchemas()
	if len(names) == 0 {
		return nil
	}

	place, err := openAPI()
	if err != nil {
		return err
	}

	if place == "" {
		return fmt.Errorf("a method answers the schema %s, and %s names no OpenAPI document, add openapi.specPath", names[0], rootConfig)
	}

	document, err := os.ReadFile(place)
	if err != nil {
		return fmt.Errorf("reading the OpenAPI document of the schema %s: %w", names[0], err)
	}

	for _, name := range names {
		types, err := documenttypes.Read(document, name)
		if err != nil {
			return fmt.Errorf("a method answers the schema %s: %w", name, err)
		}

		for _, t := range types {
			if !slices.ContainsFunc(s.documentTypes, func(other Type) bool { return other.Name == t.Name }) {
				s.documentTypes = append(s.documentTypes, ofDocument(t))
			}
		}
	}

	return nil
}

func ofDocument(declared documenttypes.Type) Type {
	t := Type{Name: declared.Name, Snake: declared.Snake}

	for _, f := range declared.Fields {
		t.Fields = append(t.Fields, Field{Name: f.Name, Ident: f.Ident, Shape: shapeOfDocument(f.Shape)})
	}

	for _, c := range declared.Choices {
		t.Choices = append(t.Choices, Choice{Variant: c.Variant, Type: c.Type})
	}

	return t
}

func shapeOfDocument(declared documenttypes.Shape) Shape {
	shape := Shape{Kind: Kind(declared.Kind), Type: declared.Type}

	if declared.Item != nil {
		item := shapeOfDocument(*declared.Item)
		shape.Item = &item
	}

	return shape
}
