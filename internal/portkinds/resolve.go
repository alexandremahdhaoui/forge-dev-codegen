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

package portkinds

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layoutports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type Schema struct {
	Name       string
	Properties []Property
}

type Property struct {
	Name     string
	Field    string
	Type     string
	Optional bool
}

func (s Schema) Snake() string { return rustname.Snake(s.Name) }

func (s Schema) Field() string { return s.Properties[0].Field }

type Port struct {
	Name  string
	Snake string
	Kind  string
	Error string

	keys     map[string]Schema
	methods  []Method
	adapters []portAdapter
	body     language
}

type portAdapter struct {
	kind     string
	settings map[string]interface{}
	config   map[string]cellmanifest.ConfigField
}

func (t Table) Resolve(language string, spec layoutports.Spec, schemas map[string]Schema) (Port, error) {
	if spec.Kind == "" {
		return Port{}, fmt.Errorf("port %q names no kind and declares more than its name, the kinds are %s, an entry with a name alone is a port that another cell provides", spec.Name, list(t.Names()))
	}

	kind, known := t.kinds[spec.Kind]
	if !known {
		return Port{}, fmt.Errorf("port %q is of kind %q, the kinds are %s", spec.Name, spec.Kind, list(t.Names()))
	}

	body, written := kind.languages[language]
	if !written {
		return Port{}, fmt.Errorf("port %q: kind %s has no %s body, the languages are %s", spec.Name, spec.Kind, language, list(sortedKeys(kind.languages)))
	}

	port := Port{
		Name:    spec.Name,
		Snake:   rustname.Snake(spec.Name),
		Kind:    spec.Kind,
		methods: kind.Methods,
		body:    body,
	}

	if kind.Fails {
		port.Error = spec.Name + "Error"
	}

	if err := kind.fill(&port, spec, schemas); err != nil {
		return Port{}, fmt.Errorf("%s port %q %w", spec.Kind, spec.Name, err)
	}

	return port, nil
}

func (k Kind) fill(port *Port, spec layoutports.Spec, schemas map[string]Schema) error {
	if err := k.checkSpecKeys(spec); err != nil {
		return err
	}

	keys, err := k.schemasOf(spec, schemas)
	if err != nil {
		return err
	}

	port.keys = keys

	if spec.Adapters == nil {
		return fmt.Errorf("names no adapters, adapters lists which of %s the engine emits", list(sortedKeys(k.Adapters)))
	}

	if len(*spec.Adapters) == 0 {
		return fmt.Errorf("names an empty adapters list, a port nobody can build is a port nobody can use")
	}

	if err := k.checkBlocks(spec); err != nil {
		return err
	}

	seen := map[string]bool{}

	for _, name := range *spec.Adapters {
		if seen[name] {
			return fmt.Errorf("lists the %s adapter twice", name)
		}

		seen[name] = true

		adapter, err := k.adapterOf(name, *port, spec)
		if err != nil {
			return err
		}

		port.adapters = append(port.adapters, adapter)
	}

	return nil
}

func (k Kind) checkSpecKeys(spec layoutports.Spec) error {
	allowed := append(layoutports.SpecKeys(), sortedKeys(k.Keys)...)

	for _, name := range sortedKeys(k.Adapters) {
		if len(k.Adapters[name].Keys) > 0 {
			allowed = append(allowed, name)
		}
	}

	sort.Strings(allowed)

	for _, key := range sortedKeys(spec.Keys) {
		if !slices.Contains(allowed, key) {
			return fmt.Errorf("declares %s, a %s port declares %s", key, spec.Kind, list(allowed))
		}
	}

	return nil
}

func (k Kind) checkBlocks(spec layoutports.Spec) error {
	for _, name := range sortedKeys(k.Adapters) {
		_, declared := spec.Keys[name]
		if len(k.Adapters[name].Keys) > 0 && declared && !slices.Contains(*spec.Adapters, name) {
			return fmt.Errorf("declares a %s block while its adapters do not list %s, a block no adapter reads is a declaration nobody honours", name, name)
		}
	}

	return nil
}

func (k Kind) schemasOf(spec layoutports.Spec, schemas map[string]Schema) (map[string]Schema, error) {
	resolved := map[string]Schema{}
	keyOf := map[string]string{}

	for _, key := range sortedKeys(k.Keys) {
		rule := k.Keys[key]
		name, _ := spec.Keys[key].(string)

		if name == "" {
			return nil, fmt.Errorf("names no %s, %s is %s", key, key, rule.rule())
		}

		schema, known := schemas[name]
		if !known {
			return nil, fmt.Errorf("names %s %q, which is not a schema of components.schemas", key, name)
		}

		if err := rule.checkSchema(schema); err != nil {
			return nil, fmt.Errorf("names %s %q, %w, %s is %s", key, name, err, key, rule.rule())
		}

		if other, taken := keyOf[name]; taken {
			return nil, fmt.Errorf("names %q as both its %s and its %s, two keys name two schemas", name, other, key)
		}

		keyOf[name] = key
		resolved[key] = schema
	}

	return resolved, nil
}

func (k Key) rule() string {
	if k.OneProperty != "" {
		return "a schema that holds one property, a required " + k.OneProperty
	}

	return "a schema that holds at least one property, each a required " + k.EveryProperty
}

func (k Key) checkSchema(schema Schema) error {
	if len(schema.Properties) == 0 {
		return fmt.Errorf("which declares no properties")
	}

	if k.OneProperty != "" && len(schema.Properties) != 1 {
		return fmt.Errorf("which declares %d properties", len(schema.Properties))
	}

	for _, property := range schema.Properties {
		if property.Optional {
			return fmt.Errorf("whose property %q is optional and of type %s", property.Name, property.Type)
		}

		if property.Type != k.OneProperty+k.EveryProperty {
			return fmt.Errorf("whose property %q is of type %s", property.Name, property.Type)
		}
	}

	return nil
}

func (k Kind) adapterOf(name string, port Port, spec layoutports.Spec) (portAdapter, error) {
	adapter, known := k.Adapters[name]
	if !known {
		return portAdapter{}, fmt.Errorf("names adapter kind %q, a %s adapter is one of %s", name, spec.Kind, list(sortedKeys(k.Adapters)))
	}

	settings, err := adapter.settingsOf(name, spec)
	if err != nil {
		return portAdapter{}, err
	}

	for _, key := range sortedKeys(adapter.Needs) {
		for _, needed := range adapter.Needs[key] {
			holds := func(p Property) bool { return p.Name == needed }

			if !slices.ContainsFunc(port.keys[key].Properties, holds) {
				return portAdapter{}, fmt.Errorf("lists the %s adapter and its %s %q declares no %s property, which the adapter reads", name, key, port.keys[key].Name, needed)
			}
		}
	}

	config, err := k.configOf(name, port, settings)
	if err != nil {
		return portAdapter{}, err
	}

	return portAdapter{kind: name, settings: settings, config: config}, nil
}

func (a Adapter) settingsOf(name string, spec layoutports.Spec) (map[string]interface{}, error) {
	settings := map[string]interface{}{}
	block, _ := spec.Keys[name].(map[string]interface{})

	for _, key := range sortedKeys(block) {
		if _, known := a.Keys[key]; !known {
			return nil, fmt.Errorf("declares %s in its %s block, a %s block declares %s", key, name, name, list(sortedKeys(a.Keys)))
		}
	}

	for _, key := range sortedKeys(a.Keys) {
		value, err := settingOf(a.Keys[key], block[key])
		if err != nil {
			return nil, fmt.Errorf("lists the %s adapter and names no %s %s, %s %w", name, name, key, key, err)
		}

		settings[key] = value
	}

	return settings, nil
}

func settingOf(shape string, raw interface{}) (interface{}, error) {
	if shape == keyString {
		if text, ok := raw.(string); ok && text != "" {
			return text, nil
		}

		return nil, fmt.Errorf("is a string")
	}

	entries, _ := raw.([]interface{})
	texts := make([]string, 0, len(entries))

	for _, entry := range entries {
		if text, ok := entry.(string); ok && text != "" {
			texts = append(texts, text)
		}
	}

	if len(texts) == 0 || len(texts) != len(entries) {
		return nil, fmt.Errorf("is a list of at least one string")
	}

	return texts, nil
}

var repeatedSetting = regexp.MustCompile(`^\{([^{}.]+)\.field\}$`)

func (k Kind) placeholders(adapter, setting string) ([]string, string) {
	names := append([]string{"port"}, sortedKeys(k.Keys)...)

	for _, key := range sortedKeys(k.Adapters[adapter].Keys) {
		if k.Adapters[adapter].Keys[key] == keyString {
			names = append(names, adapter+"."+key)
		}
	}

	repeated := repeatedSetting.FindStringSubmatch(setting)
	if repeated == nil {
		return names, ""
	}

	if _, known := k.Keys[repeated[1]]; !known {
		return names, ""
	}

	return append(names, repeated[1]+".field", repeated[1]+".property"), repeated[1]
}

func (k Kind) checkPlaceholders(adapter, setting string, field cellmanifest.ConfigField) error {
	names, _ := k.placeholders(adapter, setting)

	values := map[string]string{}
	for _, name := range names {
		values[name] = name
	}

	_, _, err := expandSetting(setting, field, values)

	return err
}

func (k Kind) configOf(adapter string, port Port, settings map[string]interface{}) (map[string]cellmanifest.ConfigField, error) {
	config := map[string]cellmanifest.ConfigField{}
	declared := k.Adapters[adapter].Config

	values := map[string]string{"port": port.Snake}
	for key, schema := range port.keys {
		values[key] = schema.Name
	}

	for key, value := range settings {
		if text, ok := value.(string); ok {
			values[adapter+"."+key] = text
		}
	}

	for _, setting := range sortedKeys(declared) {
		_, repeated := k.placeholders(adapter, setting)

		properties := port.keys[repeated].Properties
		if repeated == "" {
			properties = []Property{{}}
		}

		for _, property := range properties {
			values[repeated+".field"] = property.Field
			values[repeated+".property"] = property.Name

			name, field, err := expandSetting(setting, declared[setting], values)
			if err != nil {
				return nil, err
			}

			if _, taken := config[name]; taken {
				return nil, fmt.Errorf("gives its %s adapter the setting %q twice, rename the property that takes the name", adapter, name)
			}

			config[name] = field
		}
	}

	return config, nil
}

func expandSetting(setting string, field cellmanifest.ConfigField, values map[string]string) (string, cellmanifest.ConfigField, error) {
	name, err := expand(setting, values)
	if err != nil {
		return "", field, err
	}

	if field.Description, err = expand(field.Description, values); err != nil {
		return "", field, err
	}

	if text, ok := field.Default.(string); ok {
		if field.Default, err = expand(text, values); err != nil {
			return "", field, err
		}
	}

	return name, field, nil
}

var placeholder = regexp.MustCompile(`\{([^{}]*)\}`)

func expand(text string, values map[string]string) (string, error) {
	for _, match := range placeholder.FindAllStringSubmatch(text, -1) {
		if _, known := values[match[1]]; !known {
			return "", fmt.Errorf("%q reads {%s}, a text here reads one of %s", text, match[1], list(sortedKeys(values)))
		}
	}

	return placeholder.ReplaceAllStringFunc(text, func(found string) string {
		return values[strings.Trim(found, "{}")]
	}), nil
}
