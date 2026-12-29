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

package vectorsrust

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type document struct {
	Cases []json.RawMessage `json:"cases"`
}

type vector struct {
	Case                   string          `json:"case"`
	Operation              string          `json:"operation"`
	Input                  json.RawMessage `json:"input"`
	Hello                  json.RawMessage `json:"hello"`
	Session                string          `json:"session"`
	Bearer                 string          `json:"bearer"`
	Subject                string          `json:"subject"`
	ControllerReply        json.RawMessage `json:"controllerReply"`
	ExpectedStatus         int             `json:"expectedStatus"`
	ExpectedBody           json.RawMessage `json:"expectedBody"`
	ExpectedError          string          `json:"expectedError"`
	ExpectedErrorSubstring string          `json:"expectedErrorSubstring"`
}

func IsVectors(text []byte) bool {
	var held document

	return yaml12.Decode(text, &held) == nil && held.Cases != nil
}

func parseVectors(text []byte) ([]vector, error) {
	raw, err := yaml12.ToJSON(text)
	if err != nil {
		return nil, fmt.Errorf("parsing the vectors: %w", err)
	}

	if err := configgen.RefuseASecondDocument(text); err != nil {
		return nil, fmt.Errorf("reading the vectors: %w", err)
	}

	var d document
	if err := decode(raw, &d); err != nil {
		return nil, fmt.Errorf("reading the vectors: %w", err)
	}

	if len(d.Cases) == 0 {
		return nil, refusal.At(fmt.Errorf("reading the vectors: the list cases is empty"), "cases")
	}

	vectors := make([]vector, 0, len(d.Cases))
	named := map[string]bool{}
	mistakes := []error{}

	for i, held := range d.Cases {
		v, err := parseVector(i, held, named)
		if err != nil {
			mistakes = append(mistakes, refusal.At(err, "cases", i))
		}

		named[v.Case] = true
		vectors = append(vectors, v)
	}

	if err := errors.Join(mistakes...); err != nil {
		return nil, err
	}

	return vectors, nil
}

func parseVector(at int, held json.RawMessage, named map[string]bool) (vector, error) {
	var name struct {
		Case string `json:"case"`
	}

	err := configgen.DecodeKnownKeys(held, &name)
	if refusal.IsPlaced(err) {
		return vector{}, fmt.Errorf("vector %d: %w", at+1, err)
	}

	if err != nil || name.Case == "" {
		return vector{}, fmt.Errorf("vector %d has no case, the key case names the test", at+1)
	}

	v := vector{}
	if err := decode(held, &v); err != nil {
		return v, fmt.Errorf("vector %q: %w", name.Case, err)
	}

	switch {
	case !rustname.IsModuleName(v.Case):
		return v, refusal.At(fmt.Errorf("vector %q: the name gives no function of Rust, use lowercase letters, digits and underscores", v.Case), "case")
	case named[v.Case]:
		return v, refusal.At(fmt.Errorf("vector %q: another vector has the same name", v.Case), "case")
	case v.Operation == "":
		return v, fmt.Errorf("vector %q: it has no operation, which is an operationId or grpc_ with the name of an rpc", v.Case)
	default:
		return v, nil
	}
}

func below(key string, err error) error {
	return refusal.At(fmt.Errorf("%s: %w", key, err), key)
}

func decode(raw []byte, into any) error {
	if err := configgen.DecodeKnownKeys(raw, into); err != nil {
		return err
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()

	err := decoder.Decode(into)
	if err == nil {
		return nil
	}

	name := strings.TrimPrefix(err.Error(), "json: unknown field ")

	return refusal.At(fmt.Errorf("unknown key %s", name), strings.Trim(name, `"`))
}
