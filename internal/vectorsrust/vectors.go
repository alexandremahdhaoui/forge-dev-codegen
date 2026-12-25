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
	"fmt"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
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

	return yaml.Unmarshal(text, &held) == nil && held.Cases != nil
}

func parseVectors(text []byte) ([]vector, error) {
	raw, err := yaml.YAMLToJSONStrict(text)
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
		return nil, fmt.Errorf("reading the vectors: the list cases is empty")
	}

	vectors := make([]vector, 0, len(d.Cases))
	named := map[string]bool{}

	for i, held := range d.Cases {
		var name struct {
			Case string `json:"case"`
		}

		if err := json.Unmarshal(held, &name); err != nil || name.Case == "" {
			return nil, fmt.Errorf("vector %d has no case, the key case names the test", i+1)
		}

		v := vector{}
		if err := decode(held, &v); err != nil {
			return nil, fmt.Errorf("vector %q: %w", name.Case, err)
		}

		switch {
		case !rustname.IsModuleName(v.Case):
			return nil, fmt.Errorf("vector %q: the name gives no function of Rust, use lowercase letters, digits and underscores", v.Case)
		case named[v.Case]:
			return nil, fmt.Errorf("vector %q: another vector has the same name", v.Case)
		case v.Operation == "":
			return nil, fmt.Errorf("vector %q: it has no operation, which is an operationId or grpc_ with the name of an rpc", v.Case)
		}

		named[v.Case] = true
		vectors = append(vectors, v)
	}

	return vectors, nil
}

func decode(raw []byte, into any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()

	err := decoder.Decode(into)
	if err == nil {
		return nil
	}

	if name, unknown := strings.CutPrefix(err.Error(), "json: unknown field "); unknown {
		return fmt.Errorf("unknown key %s", name)
	}

	return err
}
