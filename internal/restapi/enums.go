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

package restapi

import (
	"fmt"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
)

type enums struct {
	program  controllers.Spec
	types    map[string]*TypeDef
	messages map[string]wire.Message
	given    map[*FieldType][]string
	seen     map[[2]string]bool
}

func (s *Spec) WithEnumsOf(program controllers.Spec, calls map[string]wire.BoundCall) (*Spec, error) {
	checked := &Spec{Types: make([]TypeDef, 0, len(s.Types)), Operations: slices.Clone(s.Operations)}
	e := enums{program: program, types: map[string]*TypeDef{}, messages: s.Messages(), given: map[*FieldType][]string{}, seen: map[[2]string]bool{}}

	for _, t := range s.Types {
		t.Fields = slices.Clone(t.Fields)
		for i := range t.Fields {
			t.Fields[i].Type = copyOf(t.Fields[i].Type)
		}

		checked.Types = append(checked.Types, t)
	}

	for i := range checked.Types {
		e.types[checked.Types[i].Name] = &checked.Types[i]
	}

	for i := range checked.Operations {
		if err := e.addTo(s, &checked.Operations[i], calls[checked.Operations[i].ID]); err != nil {
			return nil, err
		}
	}

	return checked, nil
}

func copyOf(ft FieldType) FieldType {
	if ft.Item != nil {
		item := copyOf(*ft.Item)
		ft.Item = &item
	}

	return ft
}

func (e enums) addTo(s *Spec, op *Operation, call wire.BoundCall) error {
	input, known := e.program.Type(call.Method.Input)
	if !known {
		return nil
	}

	sources, err := s.Sources(*op, func(string, string) string { return "" })
	if err != nil {
		return err
	}

	fields := make([]wire.Field, 0, len(sources))
	for _, source := range sources {
		fields = append(fields, source.Field)
	}

	paired, err := wire.Pairs(fields, input, call.Request)
	if err != nil {
		return nil
	}

	op.Params, op.Query = slices.Clone(op.Params), slices.Clone(op.Query)

	for _, f := range input.Fields {
		name := paired[f.Name].Name

		for i, p := range op.Params {
			if p.Name == name {
				op.Params[i].Bounds = e.boundsOfAParameter(p.Kind, p.Bounds, f.Shape)
			}
		}

		for i, q := range op.Query {
			if q.Name == name {
				op.Query[i].Bounds = e.boundsOfAParameter(q.Kind, q.Bounds, f.Shape)
			}
		}

		if op.Body == "" {
			continue
		}

		if err := e.addToAField(op.Body, name, f.Shape); err != nil {
			return err
		}
	}

	return nil
}

func (e enums) boundsOfAParameter(kind string, bounds Bounds, own controllers.Shape) Bounds {
	ft := FieldType{Kind: kind, Bounds: bounds}
	_ = e.add(&ft, own, "")

	return ft.Bounds
}

func (e enums) addToAField(schema, name string, own controllers.Shape) error {
	at := slices.IndexFunc(e.types[schema].Fields, func(f Field) bool { return f.Name == name })
	if at < 0 {
		return nil
	}

	return e.add(&e.types[schema].Fields[at].Type, own, schema+"."+name)
}

func (e enums) add(ft *FieldType, own controllers.Shape, place string) error {
	switch own.Kind {
	case controllers.Optional:
		return e.add(ft, *own.Item, place)
	case controllers.List, controllers.Map:
		if ft.Item == nil {
			return nil
		}

		return e.add(ft.Item, *own.Item, place)
	case controllers.Named:
		declared, _ := e.program.Type(own.Type)
		if declared.IsEnum() {
			return e.addValues(ft, declared.Values, place)
		}

		return e.addToASchema(ft.Ref, declared)
	default:
		return e.addValues(ft, nil, place)
	}
}

func (e enums) addValues(ft *FieldType, values []string, place string) error {
	earlier, isGiven := e.given[ft]
	if ft.Kind != "string" || len(ft.Bounds.Enum) > 0 && !isGiven {
		return nil
	}

	if isGiven && !slices.Equal(earlier, values) {
		both := fmt.Sprintf("the operations give it to two enums of %s with different values, %s and %s", controllers.File, strings.Join(earlier, ", "), strings.Join(values, ", "))
		if len(earlier) == 0 || len(values) == 0 {
			both = fmt.Sprintf("one operation gives it to an enum of %s with the values %s, and another operation gives it to a type without an enum", controllers.File, strings.Join(append(earlier, values...), ", "))
		}

		return refusal.In(refusal.OpenAPI, fmt.Errorf("the property %s is any text, and %s. Declare the enum in the API document or use two schemas", place, both), "components", "schemas")
	}

	ft.Bounds.Enum, e.given[ft] = values, values

	return nil
}

func (e enums) addToASchema(schema string, declared controllers.Type) error {
	if e.types[schema] == nil || e.seen[[2]string{schema, declared.Name}] {
		return nil
	}

	e.seen[[2]string{schema, declared.Name}] = true

	paired, err := wire.Pairs(e.messages[schema].Fields, declared, nil)
	if err != nil {
		return nil
	}

	for _, f := range declared.Fields {
		if err := e.addToAField(schema, paired[f.Name].Name, f.Shape); err != nil {
			return err
		}
	}

	return nil
}
