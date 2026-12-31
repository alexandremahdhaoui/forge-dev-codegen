// Copyright 2024 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
package controllers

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
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	ConcreteKind = "runConcreteFunctions"

	StructFile = "adapter"
	Open       = "open"

	methodsKey   = "methods"
	directoryKey = "directory"
)

var (
	targets       = []string{"linux", "macos", "windows"}
	typesOfConfig = []string{cellmanifest.FieldTypeString, cellmanifest.FieldTypeInteger, cellmanifest.FieldTypeBoolean}
	adapterName   = regexp.MustCompile(`^[a-z][a-z0-9]*$`)
)

type ConcretePort struct {
	Name     string
	Methods  []ConcreteMethod
	Adapters []ConcreteAdapter
}

type ConcreteMethod struct {
	Name    string
	Takes   []ConcreteArgument
	Answers *Shape
}

type ConcreteArgument struct {
	Name  string
	Shape Shape
}

type ConcreteAdapter struct {
	Name   string
	Target string
	Config map[string]cellmanifest.ConfigField
}

func (p ConcretePort) Directories() map[string]string {
	named := map[string]string{}

	for _, adapter := range p.Adapters {
		if setting := adapter.Config[directoryKey].Setting; setting != "" {
			named[adapter.Name] = setting
		}
	}

	return named
}

type declaredFunction struct {
	Name    string            `json:"name"`
	Takes   []json.RawMessage `json:"takes"`
	Answers json.RawMessage   `json:"answers"`
}

type declaredArgument struct {
	Name string          `json:"name"`
	Type json.RawMessage `json:"type"`
}

type declaredAdapter struct {
	Target    string                     `json:"target"`
	Directory string                     `json:"directory"`
	Config    map[string]json.RawMessage `json:"config"`
}

type declaredConfig struct {
	Type        string `json:"type"`
	Format      string `json:"format"`
	Default     any    `json:"default"`
	Description string `json:"description"`
	XSecret     bool   `json:"x-secret"`
}

func (s *Spec) addConcretePort(declared layoutports.Spec) error {
	port, err := s.concretePort(declared)
	if err == nil {
		err = port.refuseNamesOfRust()
	}

	if err != nil {
		return fmt.Errorf("%s port %q: %w", ConcreteKind, declared.Name, err)
	}

	s.ConcretePorts = append(s.ConcretePorts, port)

	return nil
}

func (s *Spec) concretePort(declared layoutports.Spec) (ConcretePort, error) {
	if declared.Adapters == nil || len(*declared.Adapters) == 0 {
		return ConcretePort{}, fmt.Errorf("it names no adapters, adapters is a list of names such as system")
	}

	raw, err := json.Marshal(declared.Settings)
	if err != nil {
		return ConcretePort{}, fmt.Errorf("reading spec: %w", err)
	}

	var spec map[string]json.RawMessage
	if err := json.Unmarshal(raw, &spec); err != nil {
		return ConcretePort{}, fmt.Errorf("reading spec: %w", err)
	}

	port := ConcretePort{Name: declared.Name}

	if port.Methods, err = s.concreteMethods(spec[methodsKey]); err != nil {
		return ConcretePort{}, err
	}

	for _, name := range *declared.Adapters {
		if slices.ContainsFunc(port.Adapters, func(a ConcreteAdapter) bool { return a.Name == name }) {
			return ConcretePort{}, fmt.Errorf("it lists the adapter %q twice", name)
		}

		adapter, err := concreteAdapterOf(name, spec[name])
		if err != nil {
			return ConcretePort{}, fmt.Errorf("adapter %q: %w", name, err)
		}

		port.Adapters = append(port.Adapters, adapter)
	}

	known := append([]string{methodsKey}, *declared.Adapters...)

	for _, key := range slices.Sorted(maps.Keys(spec)) {
		if !slices.Contains(known, key) {
			return ConcretePort{}, fmt.Errorf("spec: unknown key %q, the keys are %s", key, list(known))
		}
	}

	return port, nil
}

func (s *Spec) concreteMethods(raw json.RawMessage) ([]ConcreteMethod, error) {
	methods, err := s.methodsNamedLike(nameForm{like: camelCase, rule: "a name is camel case"}, raw)
	if err != nil {
		return nil, err
	}

	for i, method := range methods {
		if method.Name == Open || method.Name == StructFile {
			return nil, fmt.Errorf("method %d: the name %q is reserved for a file that every adapter has", i, method.Name)
		}

		at := slices.IndexFunc(method.Takes, func(a ConcreteArgument) bool { return a.Name == StructFile })
		if at != -1 {
			return nil, fmt.Errorf("method %d: %s: argument %d: the name %q is reserved for the first parameter of every function", i, method.Name, at, StructFile)
		}
	}

	return methods, nil
}

type nameForm struct {
	like *regexp.Regexp
	rule string
}

func (s *Spec) methodsNamedLike(form nameForm, raw json.RawMessage) ([]ConcreteMethod, error) {
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil || len(entries) == 0 {
		return nil, fmt.Errorf("its spec names no methods, methods is a list, and each entry has the key name")
	}

	methods := make([]ConcreteMethod, 0, len(entries))
	seen := map[string]bool{}

	for i, entry := range entries {
		method, err := s.methodNamedLike(form, entry)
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

func (s *Spec) methodNamedLike(form nameForm, raw json.RawMessage) (ConcreteMethod, error) {
	var d declaredFunction
	if err := configgen.Decode(raw, &d); err != nil {
		return ConcreteMethod{}, err
	}

	if !form.like.MatchString(d.Name) {
		return ConcreteMethod{}, fmt.Errorf("its name is %q, %s", d.Name, form.rule)
	}

	method := ConcreteMethod{Name: d.Name}

	if d.Answers != nil {
		answers, err := s.declaredShape(d.Answers)
		if err != nil {
			return ConcreteMethod{}, fmt.Errorf("%s: answers: %w", d.Name, err)
		}

		method.Answers = &answers
	}

	for i, entry := range d.Takes {
		var argument declaredArgument
		if err := configgen.Decode(entry, &argument); err != nil {
			return ConcreteMethod{}, fmt.Errorf("%s: argument %d: %w", d.Name, i, err)
		}

		switch {
		case !camelCase.MatchString(argument.Name):
			return ConcreteMethod{}, fmt.Errorf("%s: argument %d: its name is %q, a name is camel case", d.Name, i, argument.Name)
		case slices.ContainsFunc(method.Takes, func(a ConcreteArgument) bool { return strings.EqualFold(a.Name, argument.Name) }):
			return ConcreteMethod{}, fmt.Errorf("%s: argument %d: the name %q appears twice", d.Name, i, argument.Name)
		case argument.Type == nil:
			return ConcreteMethod{}, fmt.Errorf("%s: argument %q: it has no type", d.Name, argument.Name)
		}

		shape, err := s.declaredShape(argument.Type)
		if err != nil {
			return ConcreteMethod{}, fmt.Errorf("%s: argument %q: %w", d.Name, argument.Name, err)
		}

		method.Takes = append(method.Takes, ConcreteArgument{Name: argument.Name, Shape: shape})
	}

	return method, nil
}

func (s *Spec) declaredShape(raw json.RawMessage) (Shape, error) {
	shape, err := shapeOf(raw)
	if err != nil {
		return Shape{}, err
	}

	if inner := shape.innermost(); inner.Kind == Named {
		if _, declared := s.Type(inner.Type); !declared {
			return Shape{}, fmt.Errorf("%s is not a type, the types are %s", inner.Type, namesOf(s.Types, func(t Type) string { return t.Name }))
		}
	}

	return shape, nil
}

func concreteAdapterOf(name string, raw json.RawMessage) (ConcreteAdapter, error) {
	if !adapterName.MatchString(name) || name == methodsKey {
		return ConcreteAdapter{}, fmt.Errorf("a name is one word of lowercase letters and digits, and not %s", methodsKey)
	}

	adapter := ConcreteAdapter{Name: name, Config: map[string]cellmanifest.ConfigField{}}
	if raw == nil {
		return adapter, nil
	}

	var d declaredAdapter
	if err := configgen.Decode(raw, &d); err != nil {
		return ConcreteAdapter{}, err
	}

	if d.Target == "" && d.Directory == "" && len(d.Config) == 0 {
		return ConcreteAdapter{}, fmt.Errorf("its block in spec holds nothing, leave the block out")
	}

	if d.Target != "" && !slices.Contains(targets, d.Target) {
		return ConcreteAdapter{}, fmt.Errorf("its target is %q, the targets are %s", d.Target, list(targets))
	}

	adapter.Target = d.Target

	for _, key := range slices.Sorted(maps.Keys(d.Config)) {
		field, err := concreteConfigOf(d.Config[key])
		if err != nil {
			return ConcreteAdapter{}, fmt.Errorf("config %q: %w", key, err)
		}

		if !camelCase.MatchString(key) {
			return ConcreteAdapter{}, fmt.Errorf("config %q: the name is not camel case", key)
		}

		adapter.Config[key] = field
	}

	if d.Directory == "" {
		return adapter, nil
	}

	if _, isThere := adapter.Config[directoryKey]; isThere {
		return ConcreteAdapter{}, fmt.Errorf("it names %s twice, as a key of its block and below config", directoryKey)
	}

	adapter.Config[directoryKey] = cellmanifest.ConfigField{Type: cellmanifest.FieldTypeString, Format: cellmanifest.FormatDirectory, Setting: d.Directory}

	return adapter, nil
}

func concreteConfigOf(raw json.RawMessage) (cellmanifest.ConfigField, error) {
	var d declaredConfig
	if err := configgen.Decode(raw, &d); err != nil {
		return cellmanifest.ConfigField{}, err
	}

	field := cellmanifest.ConfigField{
		Type: d.Type, Required: d.Default == nil, Secret: d.XSecret, Default: d.Default, Description: d.Description, Format: d.Format,
	}

	if err := (parameter{Type: d.Type, Format: d.Format, Default: d.Default, Description: d.Description, XSecret: d.XSecret}).check(false); err != nil {
		return field, err
	}

	switch {
	case !slices.Contains(typesOfConfig, field.Type):
		return field, fmt.Errorf("its type is %q, the types are %s", field.Type, list(typesOfConfig))
	case field.Format != "" && !slices.Contains(cellmanifest.PathFormats(), field.Format):
		return field, fmt.Errorf("format %q generates nothing here, the formats are %s", field.Format, list(cellmanifest.PathFormats()))
	case field.Required && field.Type != cellmanifest.FieldTypeString:
		return field, fmt.Errorf("it has no default, and only a %s goes without one", cellmanifest.FieldTypeString)
	default:
		return field, nil
	}
}

func (p ConcretePort) refuseNamesOfRust() error {
	for _, method := range p.Methods {
		if slices.Contains(methodsOfRust, method.Name) || !rustname.IsModuleName(rustname.Snake(method.Name)) {
			return fmt.Errorf("the method %q is reserved, Rust has a meaning for this name", method.Name)
		}

		for _, argument := range method.Takes {
			if err := checkCamelCase(argument.Name); err != nil {
				return fmt.Errorf("argument %q of %s: %w", argument.Name, method.Name, err)
			}
		}
	}

	for _, adapter := range p.Adapters {
		names := slices.Sorted(maps.Keys(adapter.Config))

		for _, name := range names {
			if err := checkCamelCase(name); err != nil {
				return fmt.Errorf("adapter %q: config %q: %w", adapter.Name, name, err)
			}
		}

		if err := refuseEqualNames(names); err != nil {
			return fmt.Errorf("adapter %q: config: %w", adapter.Name, err)
		}
	}

	return nil
}
