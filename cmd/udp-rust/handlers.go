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
	"context"
	"fmt"
	"path/filepath"
	"sort"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layoutports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/udprust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

func NewHandlers() Handlers {
	return Handlers{
		Generate: func(_ context.Context, input GenerateInput) (*GenerateOutput, error) {
			if input.Kind != "udp" {
				return nil, fmt.Errorf("emitting %q: udp-rust fills the udp cell only", input.Kind)
			}

			if input.Language != "" && input.Language != "rust" {
				return nil, fmt.Errorf("emitting for %q: udp-rust generates rust only", input.Language)
			}

			push, err := layoutStrings(input.Layout, "push")
			if err != nil {
				return nil, fmt.Errorf("emitting the skeleton of %q: %w", input.Name, err)
			}

			ports, err := layoutports.Read(input.Layout)
			if err != nil {
				return nil, fmt.Errorf("emitting the skeleton of %q: %w", input.Name, err)
			}

			gate, err := layoutGate(input.Layout)
			if err != nil {
				return nil, fmt.Errorf("emitting the skeleton of %q: %w", input.Name, err)
			}

			cells, err := siblingCells(input.SrcDir, gate)
			if err != nil {
				return nil, fmt.Errorf("emitting the skeleton of %q: %w", input.Name, err)
			}

			files, err := udprust.Generate([]byte(input.ProtoSpec), udprust.Options{
				Service: input.Name,
				Cell:    layoutString(input.Layout, "cell"),
				Hello:   layoutString(input.Layout, "hello"),
				Push:    push,
				Ports:   ports,
				Gate:    gate,
				Cells:   cells,
				SrcDir:  input.SrcDir,
			})
			if err != nil {
				return nil, fmt.Errorf("emitting the skeleton of %q: %w", input.Name, err)
			}

			out := make([]GeneratedFile, 0, len(files))
			for _, f := range files {
				out = append(out, GeneratedFile{Path: f.Path, Content: f.Content})
			}

			return &GenerateOutput{Files: out, Manifest: true}, nil
		},
	}
}

func layoutString(layout map[string]interface{}, key string) string {
	v, _ := layout[key].(string)

	return v
}

var gateKeys = map[string]bool{"field": true, "adapters": true, "spec": true}

func sortedKeys(fields map[string]interface{}) []string {
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	return keys
}

func siblingCells(srcDir string, gate udprust.GateSpec) ([]cellmanifest.Manifest, error) {
	if gate.Client == nil {
		return nil, nil
	}

	return cellmanifest.ReadAll(filepath.Dir(filepath.Clean(srcDir)))
}

func layoutGate(layout map[string]interface{}) (udprust.GateSpec, error) {
	raw, ok := layout["gate"]
	if !ok {
		return udprust.GateSpec{}, nil
	}

	fields, ok := raw.(map[string]interface{})
	if !ok {
		return udprust.GateSpec{}, fmt.Errorf("reading layout.gate: it is an object naming field, adapters and spec, not %v", raw)
	}

	for _, key := range sortedKeys(fields) {
		if !gateKeys[key] {
			return udprust.GateSpec{}, fmt.Errorf("reading layout.gate: it carries key %q, a gate carries field, adapters and spec", key)
		}
	}

	var spec udprust.GateSpec

	spec.Field, _ = fields["field"].(string)

	if declared, spelled := fields["spec"]; spelled {
		client, err := gateClient(declared)
		if err != nil {
			return udprust.GateSpec{}, fmt.Errorf("reading layout.gate: %w", err)
		}

		spec.Client = client
	}

	if _, spelled := fields["adapters"]; spelled {
		adapters, err := layoutStrings(fields, "adapters")
		if err != nil {
			return udprust.GateSpec{}, fmt.Errorf("reading layout.gate: %w", err)
		}

		spec.Adapters = &adapters
	}

	return spec, nil
}

func gateClient(declared interface{}) (interface{}, error) {
	settings, _ := declared.(map[string]interface{})

	for _, setting := range sortedKeys(settings) {
		if setting != udprust.GateAdapterClient {
			return nil, fmt.Errorf("its spec holds the setting %q, the settings of a gate are %s", setting, udprust.GateAdapterClient)
		}
	}

	if settings[udprust.GateAdapterClient] == nil {
		return nil, fmt.Errorf("its spec is an object that holds %s, not %v", udprust.GateAdapterClient, declared)
	}

	return settings[udprust.GateAdapterClient], nil
}

func layoutStrings(layout map[string]interface{}, key string) ([]string, error) {
	raw, ok := layout[key]
	if !ok {
		return nil, nil
	}

	entries, ok := raw.([]interface{})
	if !ok {
		return nil, fmt.Errorf("reading layout.%s: it is a list of rpc names, not %v", key, raw)
	}

	names := make([]string, 0, len(entries))

	for i, entry := range entries {
		name, ok := entry.(string)
		if !ok || name == "" {
			return nil, fmt.Errorf("reading layout.%s entry %d: it is an rpc name, not %v", key, i, entry)
		}

		names = append(names, name)
	}

	return names, nil
}
