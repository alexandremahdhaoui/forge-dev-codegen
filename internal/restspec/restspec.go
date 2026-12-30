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
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/surface"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
)

type Operation struct {
	ID          string
	Method      string
	MethodLower string
	Path        string
	ColonPath   string
	GoName      string
	CamelName   string
	SnakeName   string
	Description string
}

var methods = []string{"delete", "get", "head", "options", "patch", "post", "put", "trace"}

func Operations(doc []byte) ([]Operation, error) {
	raw, err := yaml12.ToJSON(doc)
	if err != nil {
		return nil, fmt.Errorf("parsing the OpenAPI document: %w", err)
	}

	var parsed struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}

	if err := configgen.DecodeKnownKeys(raw, &parsed); err != nil {
		return nil, fmt.Errorf("parsing the OpenAPI document: %w", err)
	}

	if len(parsed.Paths) == 0 {
		return nil, refusal.At(fmt.Errorf("reading the OpenAPI paths: a rest engine's surface is its paths, and there are none"), "paths")
	}

	if err := refuseWhatNoHandlerGets(doc); err != nil {
		return nil, err
	}

	ops := []Operation{}
	mistakes := []error{}

	for _, path := range slices.Sorted(maps.Keys(parsed.Paths)) {
		for _, method := range slices.Sorted(maps.Keys(parsed.Paths[path])) {
			var op struct {
				OperationID string `json:"operationId"`
				Summary     string `json:"summary"`
			}

			err := configgen.DecodeKnownKeys(parsed.Paths[path][method], &op)
			isOperation := slices.Contains(methods, method)

			if err == nil && isOperation && op.OperationID == "" {
				err = errors.New("operationId is required, it names the handler")
			}

			if err != nil {
				mistakes = append(mistakes, refusal.At(fmt.Errorf("reading %s %s: %w", strings.ToUpper(method), path, err), "paths", path, method))
			}

			if !isOperation {
				continue
			}

			ops = append(ops, Operation{
				ID:          op.OperationID,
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
