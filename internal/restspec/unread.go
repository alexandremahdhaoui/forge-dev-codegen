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

package restspec

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
)

var keysOfAPlainText = []string{"deprecated", "description", "example", "examples", "title", "type"}

func refuseWhatNoHandlerGets(doc []byte) error {
	var document map[string]any
	if err := yaml12.Decode(doc, &document); err != nil {
		return fmt.Errorf("parsing the OpenAPI document: %w", err)
	}

	paths, _ := document["paths"].(map[string]any)
	mistakes := []error{}

	for _, path := range slices.Sorted(maps.Keys(paths)) {
		item, _ := paths[path].(map[string]any)

		if _, shares := item["parameters"]; shares {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("reading the path %q: it holds parameters, write the parameters in each operation of the path", path), "paths", path, "parameters"))
		}

		for _, method := range methods {
			operation, _ := item[method].(map[string]any)

			for _, err := range unreadParts(operation) {
				mistakes = append(mistakes, refusal.At(err, "paths", path, method))
			}
		}
	}

	return errors.Join(mistakes...)
}

func unreadParts(operation map[string]any) []error {
	mistakes := []error{}
	parameters, _ := operation["parameters"].([]any)

	for i, each := range parameters {
		parameter, _ := each.(map[string]any)
		mistakes = append(mistakes, unreadPartsOfAParameter(parameter, i)...)
	}

	if _, held := operation["requestBody"]; held {
		mistakes = append(mistakes, refusal.At(errors.New("the operation has a request body, and the handler gets none"), "requestBody"))
	}

	return mistakes
}

func unreadPartsOfAParameter(parameter map[string]any, at int) []error {
	if _, refers := parameter["$ref"]; refers {
		return []error{refusal.At(errors.New("a parameter holds $ref, write the parameter in the operation"), "parameters", at, "$ref")}
	}

	name, place := parameter["name"], parameter["in"]
	if place != "path" {
		return []error{refusal.At(fmt.Errorf("the parameter %q stands in %v, and the handler gets only parameters of the path", name, place), "parameters", at, "in")}
	}

	mistakes := []error{}
	schema, _ := parameter["schema"].(map[string]any)

	for _, key := range slices.Sorted(maps.Keys(schema)) {
		if !slices.Contains(keysOfAPlainText, key) && !strings.HasPrefix(key, "x-") {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("the schema of the parameter %q holds %s, and the handler gets every parameter as unchecked text", name, key), "parameters", at, "schema", key))
		}
	}

	if kind, declared := schema["type"]; declared && kind != "string" {
		mistakes = append(mistakes, refusal.At(fmt.Errorf("the parameter %q has the type %v, and the handler gets every parameter as unchecked text", name, kind), "parameters", at, "schema", "type"))
	}

	return mistakes
}
