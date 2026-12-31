// Copyright 2026 Alexandre Mahdhaoui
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
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layoutports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	ToolKind    = "callTool"
	ToolAdapter = "system"
)

var toolName = nameForm{
	like: regexp.MustCompile(`^[a-z][A-Za-z0-9]*([-_][A-Za-z0-9]+)*$`),
	rule: "the name of a tool starts with a lowercase letter and holds letters, digits, - and _",
}

type ToolPort struct {
	Name    string
	Tools   []ConcreteMethod
	Program string
	Config  map[string]cellmanifest.ConfigField
}

func (p ToolPort) Operations() []cellmanifest.Operation {
	names := make([]string, 0, len(p.Tools))
	for _, tool := range p.Tools {
		names = append(names, tool.Name)
	}

	return cellmanifest.OperationsThatRunOnce(names...)
}

type declaredProgram struct {
	Program string                     `json:"program"`
	Config  map[string]json.RawMessage `json:"config"`
}

func (s *Spec) addToolPort(declared layoutports.Spec) error {
	port, err := s.toolPort(declared)
	if err != nil {
		return fmt.Errorf("%s port %q: %w", ToolKind, declared.Name, err)
	}

	s.ToolPorts = append(s.ToolPorts, port)

	return nil
}

func (s *Spec) toolPort(declared layoutports.Spec) (ToolPort, error) {
	if declared.Adapters == nil || !slices.Equal(*declared.Adapters, []string{ToolAdapter}) {
		return ToolPort{}, fmt.Errorf("adapters is a list with the one name %s", ToolAdapter)
	}

	raw, err := json.Marshal(declared.Settings)
	if err != nil {
		return ToolPort{}, fmt.Errorf("reading spec: %w", err)
	}

	spec, err := keysOf(raw, methodsKey, ToolAdapter)
	if err != nil {
		return ToolPort{}, fmt.Errorf("spec: %w", err)
	}

	port := ToolPort{Name: declared.Name}

	if port.Tools, err = s.methodsNamedLike(toolName, spec[methodsKey]); err != nil {
		return ToolPort{}, err
	}

	names := []string{}

	for _, tool := range port.Tools {
		if err := s.checkTool(tool); err != nil {
			return ToolPort{}, fmt.Errorf("%s: %w", tool.Name, err)
		}

		names = append(names, tool.Name)
	}

	if err := errors.Join(refuseEqualNames(names), refuseEqualTypeNames(names)); err != nil {
		return ToolPort{}, err
	}

	if err := (ConcretePort{Methods: port.Tools}).refuseNamesOfRust(); err != nil {
		return ToolPort{}, err
	}

	if port.Program, port.Config, err = programOf(declared.Name, spec[ToolAdapter]); err != nil {
		return ToolPort{}, fmt.Errorf("adapter %q: %w", ToolAdapter, err)
	}

	return port, nil
}

func refuseEqualTypeNames(tools []string) error {
	first := map[string]string{}

	for _, tool := range tools {
		snake := rustname.Snake(tool)
		name := rustname.Pascal(snake)

		if earlier, taken := first[name]; taken && rustname.Snake(earlier) != snake {
			return fmt.Errorf("%q and %q both give the name %s to a type in Rust and to a method in Go", earlier, tool, name)
		}

		first[name] = tool
	}

	return nil
}

func (s *Spec) checkTool(tool ConcreteMethod) error {
	for _, argument := range tool.Takes {
		if s.anyShapeIn(argument.Shape, func(shape Shape) bool { return shape.Kind == Bytes }) {
			return fmt.Errorf("argument %q: it holds bytes, and JSON has no form for them", argument.Name)
		}
	}

	if tool.Answers == nil {
		return nil
	}

	if t, _ := s.Type(tool.Answers.Type); tool.Answers.Kind != String && (tool.Answers.Kind != Named || t.IsEnum()) {
		return fmt.Errorf("answers: it is %s, a tool answers a type with fields or string", tool.Answers)
	}

	if s.anyShapeIn(*tool.Answers, func(shape Shape) bool { return shape.Kind == Bytes }) {
		return fmt.Errorf("answers: it holds bytes, and JSON has no form for them")
	}

	if s.anyShapeIn(*tool.Answers, func(shape Shape) bool { t, _ := s.Type(shape.Type); return t.HoldsSecret() }) {
		return fmt.Errorf("answers: it holds x-secret, and the message of a wrong answer shows a part of the answer")
	}

	if s.anyShapeIn(*tool.Answers, func(shape Shape) bool { t, _ := s.Type(shape.Type); return len(s.PathsOfPersonalData(t)) > 0 }) {
		return fmt.Errorf("answers: it holds personalData, and the message of a wrong answer shows a part of the answer")
	}

	return nil
}

func (s *Spec) anyShapeIn(shape Shape, holds func(Shape) bool) bool {
	inner := shape.innermost()
	if holds(inner) {
		return true
	}

	types := map[string]bool{}
	s.addTypesInside(inner.Type, types)

	for name := range types {
		t, _ := s.Type(name)
		if slices.ContainsFunc(t.Fields, func(f Field) bool { return holds(f.Shape.innermost()) }) {
			return true
		}
	}

	return false
}

func programOf(port string, raw json.RawMessage) (string, map[string]cellmanifest.ConfigField, error) {
	if raw == nil {
		return "", nil, fmt.Errorf("its block in spec is missing, the block has the keys program and config")
	}

	var d declaredProgram
	if err := configgen.Decode(raw, &d); err != nil {
		return "", nil, err
	}

	names := slices.Sorted(maps.Keys(d.Config))
	if !slices.Equal(names, []string{d.Program}) {
		return "", nil, fmt.Errorf("program is %q and config holds %s, program names the one entry of config", d.Program, list(names))
	}

	field, err := concreteConfigOf(d.Config[d.Program])
	if err != nil {
		return "", nil, fmt.Errorf("config %q: %w", d.Program, err)
	}

	if err := checkCamelCase(d.Program); err != nil {
		return "", nil, fmt.Errorf("config %q: %w", d.Program, err)
	}

	if field.Format != cellmanifest.FormatProgram {
		return "", nil, fmt.Errorf("config %q: it needs format: %s", d.Program, cellmanifest.FormatProgram)
	}

	if d.Program == cellmanifest.TimeLimitKey {
		return "", nil, fmt.Errorf("config %q: the adapter has a setting with this name already, choose another name", d.Program)
	}

	limit := cellmanifest.ConfigField{
		Type: cellmanifest.FieldTypeDuration, Wiring: cellmanifest.TimeLimitKey,
		Description: "Longest time of one call of a tool of " + port,
	}

	return d.Program, map[string]cellmanifest.ConfigField{d.Program: field, cellmanifest.TimeLimitKey: limit}, nil
}

func (s *Spec) TypesOfTools() map[string]bool {
	held := map[string]bool{}

	for _, port := range s.ToolPorts {
		for _, tool := range port.Tools {
			for _, argument := range tool.Takes {
				s.addTypesInside(argument.Shape.innermost().Type, held)
			}

			if tool.Answers != nil {
				s.addTypesInside(tool.Answers.innermost().Type, held)
			}
		}
	}

	return held
}
