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

package concretefunctions

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layoutports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const (
	Kind = "runConcreteFunctions"

	StructFile = "adapter"
	Open       = "open"

	methodsKey = "methods"
)

var (
	Targets = []string{"linux", "macos", "windows"}
	Types   = []string{"boolean", "bytes", "optionalString", "string", "stringList", "uint32", "uint64"}

	camelCase   = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)
	adapterName = regexp.MustCompile(`^[a-z][a-z0-9]*$`)
)

type Port struct {
	Name     string
	Methods  []Method
	Adapters []Adapter
}

type Method struct {
	Name    string
	Takes   []Argument
	Answers string
}

type Argument struct {
	Name string
	Type string
}

type Adapter struct {
	Name   string
	Target string
	Config map[string]cellmanifest.ConfigField
}

type declaredMethod struct {
	Name    string            `json:"name"`
	Takes   []json.RawMessage `json:"takes"`
	Answers string            `json:"answers"`
}

type declaredArgument struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type declaredAdapter struct {
	Target string                     `json:"target"`
	Config map[string]json.RawMessage `json:"config"`
}

type declaredField struct {
	Type        string `json:"type"`
	Required    bool   `json:"required"`
	Secret      bool   `json:"secret"`
	Default     any    `json:"default"`
	Description string `json:"description"`
}

func Read(declared layoutports.Spec) (Port, error) {
	port, err := read(declared)
	if err != nil {
		return Port{}, fmt.Errorf("%s port %q: %w", Kind, declared.Name, err)
	}

	return port, nil
}

func read(declared layoutports.Spec) (Port, error) {
	if declared.Adapters == nil || len(*declared.Adapters) == 0 {
		return Port{}, fmt.Errorf("it names no adapters, adapters is a list of names such as system")
	}

	raw, err := json.Marshal(declared.Settings)
	if err != nil {
		return Port{}, fmt.Errorf("reading spec: %w", err)
	}

	var spec map[string]json.RawMessage
	if err := json.Unmarshal(raw, &spec); err != nil {
		return Port{}, fmt.Errorf("reading spec: %w", err)
	}

	port := Port{Name: declared.Name}

	if port.Methods, err = readMethods(spec[methodsKey]); err != nil {
		return Port{}, err
	}

	for _, name := range *declared.Adapters {
		if slices.ContainsFunc(port.Adapters, func(a Adapter) bool { return a.Name == name }) {
			return Port{}, fmt.Errorf("it lists the adapter %q twice", name)
		}

		adapter, err := readAdapter(name, spec[name])
		if err != nil {
			return Port{}, fmt.Errorf("adapter %q: %w", name, err)
		}

		port.Adapters = append(port.Adapters, adapter)
	}

	known := append([]string{methodsKey}, *declared.Adapters...)

	for _, key := range slices.Sorted(maps.Keys(spec)) {
		if !slices.Contains(known, key) {
			return Port{}, fmt.Errorf("spec: unknown key %q, the keys are %s", key, strings.Join(known, ", "))
		}
	}

	return port, nil
}

func readMethods(raw json.RawMessage) ([]Method, error) {
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil || len(entries) == 0 {
		return nil, fmt.Errorf("its spec names no methods, methods is a list such as [{ name: read, answers: string }]")
	}

	methods := make([]Method, 0, len(entries))
	seen := map[string]bool{}

	for i, entry := range entries {
		method, err := readMethod(entry)
		if err != nil {
			return nil, fmt.Errorf("method %d: %w", i, err)
		}

		if name := strings.ToLower(method.Name); seen[name] {
			return nil, fmt.Errorf("method %d: the name %q appears twice", i, method.Name)
		}

		seen[strings.ToLower(method.Name)] = true
		methods = append(methods, method)
	}

	return methods, nil
}

func readMethod(raw json.RawMessage) (Method, error) {
	var d declaredMethod
	if err := configgen.Decode(raw, &d); err != nil {
		return Method{}, err
	}

	if !camelCase.MatchString(d.Name) {
		return Method{}, fmt.Errorf("its name is %q, a name is camel case", d.Name)
	}

	if d.Name == Open || d.Name == StructFile {
		return Method{}, fmt.Errorf("the name %q is reserved for a file that every adapter has", d.Name)
	}

	if d.Answers != "" && !slices.Contains(Types, d.Answers) {
		return Method{}, fmt.Errorf("%s: it answers %q, the types are %s", d.Name, d.Answers, strings.Join(Types, ", "))
	}

	method := Method{Name: d.Name, Answers: d.Answers}

	for i, entry := range d.Takes {
		var argument declaredArgument
		if err := configgen.Decode(entry, &argument); err != nil {
			return Method{}, fmt.Errorf("%s: argument %d: %w", d.Name, i, err)
		}

		switch {
		case !camelCase.MatchString(argument.Name):
			return Method{}, fmt.Errorf("%s: argument %d: its name is %q, a name is camel case", d.Name, i, argument.Name)
		case argument.Name == StructFile:
			return Method{}, fmt.Errorf("%s: argument %d: the name %q is reserved for the first parameter of every function", d.Name, i, argument.Name)
		case slices.ContainsFunc(method.Takes, func(a Argument) bool { return strings.EqualFold(a.Name, argument.Name) }):
			return Method{}, fmt.Errorf("%s: argument %d: the name %q appears twice", d.Name, i, argument.Name)
		case !slices.Contains(Types, argument.Type):
			return Method{}, fmt.Errorf("%s: argument %q: its type is %q, the types are %s", d.Name, argument.Name, argument.Type, strings.Join(Types, ", "))
		}

		method.Takes = append(method.Takes, Argument(argument))
	}

	return method, nil
}

func readAdapter(name string, raw json.RawMessage) (Adapter, error) {
	if !adapterName.MatchString(name) || name == methodsKey {
		return Adapter{}, fmt.Errorf("a name is one word of lowercase letters and digits, and not %s", methodsKey)
	}

	adapter := Adapter{Name: name, Config: map[string]cellmanifest.ConfigField{}}
	if raw == nil {
		return adapter, nil
	}

	var d declaredAdapter
	if err := configgen.Decode(raw, &d); err != nil {
		return Adapter{}, err
	}

	if d.Target == "" && len(d.Config) == 0 {
		return Adapter{}, fmt.Errorf("its block in spec holds nothing, leave the block out")
	}

	if d.Target != "" && !slices.Contains(Targets, d.Target) {
		return Adapter{}, fmt.Errorf("its target is %q, the targets are %s", d.Target, strings.Join(Targets, ", "))
	}

	adapter.Target = d.Target

	for _, key := range slices.Sorted(maps.Keys(d.Config)) {
		field, err := readField(d.Config[key])
		if err != nil {
			return Adapter{}, fmt.Errorf("config %q: %w", key, err)
		}

		if !camelCase.MatchString(key) {
			return Adapter{}, fmt.Errorf("config %q: the name is not camel case", key)
		}

		adapter.Config[key] = field
	}

	return adapter, nil
}

func readField(raw json.RawMessage) (cellmanifest.ConfigField, error) {
	var d declaredField
	if err := configgen.Decode(raw, &d); err != nil {
		return cellmanifest.ConfigField{}, err
	}

	field := cellmanifest.ConfigField{Type: d.Type, Required: d.Required, Secret: d.Secret, Default: d.Default, Description: d.Description}

	switch {
	case !slices.Contains(cellmanifest.FieldTypes(), field.Type):
		return field, fmt.Errorf("its type is %q, the types are %s", field.Type, strings.Join(cellmanifest.FieldTypes(), ", "))
	case field.Description == "":
		return field, fmt.Errorf("it has no description, --help prints the description")
	case field.Required == (field.Default != nil):
		return field, fmt.Errorf("it carries required: true or a default, exactly one of them")
	case field.Required && field.Type != cellmanifest.FieldTypeString:
		return field, fmt.Errorf("it is required and of type %s, only a %s is required", field.Type, cellmanifest.FieldTypeString)
	case field.Secret && !field.Required:
		return field, fmt.Errorf("it is a secret with a default, git holds no secret")
	default:
		return field, nil
	}
}
