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
	NamesAUser bool
}

type Property struct {
	Name     string
	Field    string
	Type     string
	Optional bool
	Nullable bool
}

func (s Schema) Snake() string { return rustname.Snake(s.Name) }

func (s Schema) Field() string { return s.Properties[0].Field }

type Port struct {
	Name  string
	Snake string
	Kind  string
	Error string

	schemas  map[string]Schema
	settings map[string]givenSetting
	methods  []Method
	adapters []portAdapter
	body     language
}

type portAdapter struct {
	kind     string
	settings map[string]interface{}
	config   map[string]cellmanifest.ConfigField
}

func (t Table) Resolve(language string, spec layoutports.Spec, program []Parameter, schemas map[string]Schema) (Port, error) {
	port, err := t.ResolvePort(language, spec, program, schemas)
	if err != nil {
		return Port{}, err
	}

	if err := t.kinds[spec.Kind].fillAdapters(&port, spec); err != nil {
		return Port{}, fmt.Errorf("%s port %q %w", spec.Kind, spec.Name, err)
	}

	return port, nil
}

func (t Table) ResolvePort(language string, spec layoutports.Spec, program []Parameter, schemas map[string]Schema) (Port, error) {
	names := list(t.ofServers().Names())

	if spec.Kind == "" {
		return Port{}, fmt.Errorf("port %q names no kind and declares more than its name, the kinds are %s, an entry with a name alone is a port that another cell provides", spec.Name, names)
	}

	kind, known := t.kinds[spec.Kind]
	if kind.IsFunction() {
		return Port{}, fmt.Errorf("port %q is of kind %q, which belongs to a command, the kinds of a server are %s", spec.Name, spec.Kind, names)
	}

	if !known {
		return Port{}, fmt.Errorf("port %q is of kind %q, the kinds are %s", spec.Name, spec.Kind, names)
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

	err := kind.checkSettings(spec)
	if err == nil {
		port.schemas, err = kind.schemasOf(spec, schemas)
	}

	if err == nil {
		port.settings, err = kind.settingsOf(spec.Settings, program)
	}

	if err != nil {
		return Port{}, fmt.Errorf("%s port %q %w", spec.Kind, spec.Name, err)
	}

	return port, nil
}

func (k Kind) fillAdapters(port *Port, spec layoutports.Spec) error {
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

func (k Kind) checkSettings(spec layoutports.Spec) error {
	allowed := sortedKeys(k.Settings)

	for _, name := range sortedKeys(k.Adapters) {
		if len(k.Adapters[name].Settings) > 0 {
			allowed = append(allowed, name)
		}
	}

	sort.Strings(allowed)

	for _, setting := range sortedKeys(spec.Settings) {
		if !slices.Contains(allowed, setting) {
			return fmt.Errorf("holds the setting %s in its spec, the settings of %s are %s", setting, spec.Kind, list(allowed))
		}
	}

	return nil
}

func (k Kind) checkBlocks(spec layoutports.Spec) error {
	for _, name := range sortedKeys(k.Adapters) {
		_, declared := spec.Settings[name]
		if len(k.Adapters[name].Settings) > 0 && declared && !slices.Contains(*spec.Adapters, name) {
			return fmt.Errorf("declares a %s block while its adapters do not list %s, a block no adapter reads is a declaration nobody honours", name, name)
		}
	}

	return nil
}

func (k Kind) schemasOf(spec layoutports.Spec, schemas map[string]Schema) (map[string]Schema, error) {
	resolved := map[string]Schema{}
	settingOf := map[string]string{}

	for _, setting := range sortedKeys(k.Settings) {
		declared := k.Settings[setting]
		if declared.Type == settingOfTheProgram {
			continue
		}

		name, _ := spec.Settings[setting].(string)

		if name == "" {
			return nil, fmt.Errorf("names no %s in its spec, %s is %s", setting, setting, declared.rule())
		}

		schema, known := schemas[name]
		if !known {
			return nil, fmt.Errorf("names %s %q, which is not a type below types", setting, name)
		}

		if err := declared.checkSchema(schema); err != nil {
			return nil, fmt.Errorf("names %s %q, %w, %s is %s", setting, name, err, setting, declared.rule())
		}

		if other, taken := settingOf[name]; taken {
			return nil, fmt.Errorf("names %q as both its %s and its %s, two settings name two types", name, other, setting)
		}

		settingOf[name] = setting
		resolved[setting] = schema
	}

	return resolved, nil
}

func (s Setting) rule() string {
	if s.OneProperty != "" {
		return "a type that holds one field, a required " + s.OneProperty
	}

	return "a type that holds at least one field, each a required " + s.EveryProperty
}

func (s Setting) checkSchema(schema Schema) error {
	if len(schema.Properties) == 0 {
		return fmt.Errorf("which holds no field")
	}

	if s.OneProperty != "" && len(schema.Properties) != 1 {
		return fmt.Errorf("which holds %d fields", len(schema.Properties))
	}

	for _, property := range schema.Properties {
		if property.Optional {
			return fmt.Errorf("whose field %q is optional and of type %s", property.Name, property.Type)
		}

		if property.Nullable {
			return fmt.Errorf("whose field %q allows null and is of type %s", property.Name, property.Type)
		}

		if property.Type != s.OneProperty+s.EveryProperty {
			return fmt.Errorf("whose field %q is of type %s", property.Name, property.Type)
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

	for _, setting := range sortedKeys(adapter.Needs) {
		for _, needed := range adapter.Needs[setting] {
			holds := func(p Property) bool { return p.Name == needed }

			if !slices.ContainsFunc(port.schemas[setting].Properties, holds) {
				return portAdapter{}, fmt.Errorf("lists the %s adapter and its %s %q holds no field %s, which the adapter reads", name, setting, port.schemas[setting].Name, needed)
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
	block, _ := spec.Settings[name].(map[string]interface{})

	for _, setting := range sortedKeys(block) {
		if _, known := a.Settings[setting]; !known {
			return nil, fmt.Errorf("holds the setting %s in its %s block, the settings of the %s adapter are %s", setting, name, name, list(sortedKeys(a.Settings)))
		}
	}

	for _, setting := range sortedKeys(a.Settings) {
		value, err := settingValue(a.Settings[setting], block[setting])
		if err != nil {
			return nil, fmt.Errorf("lists the %s adapter and names no %s %s, %s %w", name, name, setting, setting, err)
		}

		settings[setting] = value
	}

	return settings, nil
}

func settingValue(shape string, raw interface{}) (interface{}, error) {
	if shape == settingString {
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

var repeatedConfigKey = regexp.MustCompile(`^\{([^{}.]+)\.field\}$`)

func (k Kind) placeholders(adapter, configKey string) ([]string, string) {
	names := append([]string{"port"}, sortedKeys(k.Settings)...)

	for _, setting := range sortedKeys(k.Adapters[adapter].Settings) {
		if k.Adapters[adapter].Settings[setting] == settingString {
			names = append(names, adapter+"."+setting)
		}
	}

	repeated := repeatedConfigKey.FindStringSubmatch(configKey)
	if repeated == nil {
		return names, ""
	}

	if _, known := k.Settings[repeated[1]]; !known {
		return names, ""
	}

	return append(names, repeated[1]+".field", repeated[1]+".property"), repeated[1]
}

func (k Kind) checkPlaceholders(adapter, configKey string, field cellmanifest.ConfigField) error {
	names, _ := k.placeholders(adapter, configKey)

	values := map[string]string{}
	for _, name := range names {
		values[name] = name
	}

	_, _, err := expandConfig(configKey, field, values)

	return err
}

func (k Kind) configOf(adapter string, port Port, settings map[string]interface{}) (map[string]cellmanifest.ConfigField, error) {
	config := map[string]cellmanifest.ConfigField{}
	declared := k.Adapters[adapter].Config

	values := map[string]string{"port": port.Snake}
	for setting, schema := range port.schemas {
		values[setting] = schema.Name
	}

	for setting, held := range port.settings {
		values[setting] = held.Name
	}

	for setting, value := range settings {
		if text, ok := value.(string); ok {
			values[adapter+"."+setting] = text
		}
	}

	for _, configKey := range sortedKeys(declared) {
		_, repeated := k.placeholders(adapter, configKey)

		properties := port.schemas[repeated].Properties
		if repeated == "" {
			properties = []Property{{}}
		}

		for _, property := range properties {
			values[repeated+".field"] = property.Field
			values[repeated+".property"] = property.Name

			name, field, err := expandConfig(configKey, declared[configKey], values)
			if err != nil {
				return nil, err
			}

			if _, taken := config[name]; taken {
				return nil, fmt.Errorf("gives its %s adapter the config key %q twice, rename the property that takes the name", adapter, name)
			}

			config[name] = field
		}
	}

	return config, nil
}

func expandConfig(configKey string, field cellmanifest.ConfigField, values map[string]string) (string, cellmanifest.ConfigField, error) {
	name, err := expand(configKey, values)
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
