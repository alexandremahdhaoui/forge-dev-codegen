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

package layoutports

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

type Spec struct {
	Name     string
	Kind     string
	Adapters *[]string
	Settings map[string]interface{}
}

var entryKeys = []string{"adapters", "kind", "name", "spec"}

func (s Spec) NamesAForeignPort() bool {
	return s.Kind == "" && s.Adapters == nil && s.Settings == nil
}

func (s *Spec) UnmarshalJSON(raw []byte) error {
	var entry interface{}
	if err := json.Unmarshal(raw, &entry); err != nil {
		return fmt.Errorf("reading a port entry: %w", err)
	}

	spec, err := readEntry(entry)
	if err != nil {
		return fmt.Errorf("reading a port entry: %w", err)
	}

	*s = spec

	return nil
}

func Read(layout map[string]interface{}) ([]Spec, error) {
	raw, ok := layout["ports"]
	if !ok {
		return nil, nil
	}

	entries, ok := raw.([]interface{})
	if !ok {
		return nil, fmt.Errorf("reading layout.ports: it is a list whose entries are a port name or an object naming the port, not %v", raw)
	}

	specs := make([]Spec, 0, len(entries))

	for i, entry := range entries {
		spec, err := readEntry(entry)
		if err != nil {
			return nil, fmt.Errorf("reading layout.ports entry %d: %w", i, err)
		}

		specs = append(specs, spec)
	}

	return specs, nil
}

func readEntry(entry interface{}) (Spec, error) {
	if name, ok := entry.(string); ok && name != "" {
		return Spec{Name: name}, nil
	}

	fields, ok := entry.(map[string]interface{})
	if !ok {
		return Spec{}, fmt.Errorf("it is a port name or an object naming the port, not %v", entry)
	}

	var spec Spec

	spec.Name, _ = fields["name"].(string)
	if spec.Name == "" {
		return Spec{}, fmt.Errorf("it names no port, name is a string")
	}

	for _, key := range slices.Sorted(maps.Keys(fields)) {
		if !slices.Contains(entryKeys, key) {
			return Spec{}, fmt.Errorf("port %q carries the key %q, a port entry carries %s, and spec holds the settings", spec.Name, key, strings.Join(entryKeys, ", "))
		}
	}

	if settings, spelled := fields["spec"]; spelled {
		spec.Settings, _ = settings.(map[string]interface{})
		if len(spec.Settings) == 0 {
			return Spec{}, fmt.Errorf("port %q: its spec is an object with at least one setting, not %v", spec.Name, settings)
		}
	}

	if kind, spelled := fields["kind"]; spelled {
		spec.Kind, _ = kind.(string)
		if spec.Kind == "" {
			return Spec{}, fmt.Errorf("port %q names its kind as %v, a kind is a string", spec.Name, kind)
		}
	}

	if _, spelled := fields["adapters"]; !spelled {
		return spec, nil
	}

	adapters, err := adapterKinds(fields["adapters"])
	if err != nil {
		return Spec{}, fmt.Errorf("port %q: %w", spec.Name, err)
	}

	spec.Adapters = &adapters

	return spec, nil
}

func adapterKinds(raw interface{}) ([]string, error) {
	entries, ok := raw.([]interface{})
	if !ok {
		return nil, fmt.Errorf("its adapters is a list of adapter kinds, not %v", raw)
	}

	names := make([]string, 0, len(entries))

	for _, entry := range entries {
		name, ok := entry.(string)
		if !ok || name == "" {
			return nil, fmt.Errorf("an adapters entry is an adapter kind, not %v", entry)
		}

		names = append(names, name)
	}

	return names, nil
}
