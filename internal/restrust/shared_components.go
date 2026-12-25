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

package restrust

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
)

type declaredComponents struct {
	Schemas       map[string]json.RawMessage `json:"schemas"`
	Parameters    map[string]json.RawMessage `json:"parameters"`
	RequestBodies map[string]json.RawMessage `json:"requestBodies"`
	Responses     map[string]json.RawMessage `json:"responses"`
}

type components struct {
	Schemas       map[string]schema
	Parameters    map[string]parameter
	RequestBodies map[string]requestBody
	Responses     map[string]response
}

func (d declaredComponents) read() (c components, wrongSchemas, others error) {
	c.Schemas, wrongSchemas = readEach[schema]("schemas", d.Schemas)

	var parameters, bodies, responses error

	c.Parameters, parameters = readEach[parameter]("parameters", d.Parameters)
	c.RequestBodies, bodies = readEach[requestBody]("requestBodies", d.RequestBodies)
	c.Responses, responses = readEach[response]("responses", d.Responses)

	return c, wrongSchemas, errors.Join(parameters, bodies, responses)
}

func readEach[V any](section string, declared map[string]json.RawMessage) (map[string]V, error) {
	read := map[string]V{}
	mistakes := []error{}

	for _, name := range sortedKeys(declared) {
		var value V

		err := configgen.DecodeKnownKeys(declared[name], &value)
		read[name] = value
		mistakes = append(mistakes, refusal.At(err, "components", section, name))
	}

	return read, errors.Join(mistakes...)
}

type shared struct {
	Ref string `json:"$ref"`
}

func (s shared) reference() string {
	return s.Ref
}

type parameter struct {
	shared

	Name     string `json:"name"`
	In       string `json:"in"`
	Required bool   `json:"required"`
	Schema   schema `json:"schema"`
}

type requestBody struct {
	shared

	Content map[string]content `json:"content"`
}

type response struct {
	shared

	Headers map[string]any     `json:"headers"`
	Content map[string]content `json:"content"`
}

func (c components) resolve(op *operation) error {
	var err error

	for i, p := range op.Parameters {
		if op.Parameters[i], err = follow("a parameter", "parameters", p, c.Parameters); err != nil {
			return refusal.At(err, "parameters", i)
		}
	}

	if op.RequestBody, err = follow("the request body", "requestBodies", op.RequestBody, c.RequestBodies); err != nil {
		return refusal.At(err, "requestBody")
	}

	for _, code := range sortedKeys(op.Responses) {
		if op.Responses[code], err = follow("the "+code+" response", "responses", op.Responses[code], c.Responses); err != nil {
			return refusal.At(err, "responses", code)
		}
	}

	return nil
}

func follow[V interface{ reference() string }](what, directory string, value V, declared map[string]V) (V, error) {
	followed := map[string]bool{}

	for value.reference() != "" {
		ref := value.reference()
		if followed[ref] {
			return value, fmt.Errorf("resolving %q of %s: the reference comes back to itself", ref, what)
		}

		followed[ref] = true

		name, found := strings.CutPrefix(ref, "#/components/"+directory+"/")
		if !found {
			return value, fmt.Errorf("resolving %q of %s: only #/components/%s refs are supported", ref, what, directory)
		}

		next, known := declared[name]
		if !known {
			return value, fmt.Errorf("resolving %q of %s: no such component", ref, what)
		}

		value = next
	}

	return value, nil
}
