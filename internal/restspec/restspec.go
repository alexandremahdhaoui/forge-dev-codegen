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

package restspec

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/surface"
)

type Operation struct {
	Method      string
	MethodLower string
	Path        string
	ColonPath   string
	GoName      string
	CamelName   string
	SnakeName   string
	Description string
}

var sortedMethods = []string{"delete", "get", "head", "options", "patch", "post", "put", "trace"}

func Operations(doc []byte) ([]Operation, error) {
	var parsed struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
			Summary     string `json:"summary"`
		} `json:"paths"`
	}

	if err := yaml.Unmarshal(doc, &parsed); err != nil {
		return nil, fmt.Errorf("parsing the OpenAPI document: %w", err)
	}

	if len(parsed.Paths) == 0 {
		return nil, refusal.At(fmt.Errorf("reading the OpenAPI paths: a rest engine's surface is its paths, and there are none"), "paths")
	}

	ops := []Operation{}
	mistakes := []error{}

	for _, path := range slices.Sorted(maps.Keys(parsed.Paths)) {
		for _, method := range sortedMethods {
			op, ok := parsed.Paths[path][method]
			if !ok {
				continue
			}

			if op.OperationID == "" {
				mistakes = append(mistakes, refusal.At(
					fmt.Errorf("reading %s %s: operationId is required, it names the handler", strings.ToUpper(method), path),
					"paths", path, method,
				))
			}

			ops = append(ops, Operation{
				Method:      strings.ToUpper(method),
				MethodLower: method,
				Path:        path,
				ColonPath:   colonPath(path),
				GoName:      surface.Pascal(op.OperationID),
				CamelName:   surface.Camel(op.OperationID),
				SnakeName:   surface.Snake(op.OperationID),
				Description: op.Summary,
			})
		}
	}

	return ops, errors.Join(mistakes...)
}

func colonPath(path string) string {
	out := strings.ReplaceAll(path, "{", ":")

	return strings.ReplaceAll(out, "}", "")
}
