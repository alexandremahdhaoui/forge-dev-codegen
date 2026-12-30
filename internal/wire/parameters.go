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

package wire

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type Parameter struct {
	configgen.Key

	Directory bool
	File      bool
}

func ParameterOf(key configgen.Key, property map[string]any) Parameter {
	format := property["format"]

	return Parameter{Key: key, Directory: format == cellmanifest.FormatDirectory, File: format == cellmanifest.FormatFile}
}

func Force() Parameter {
	return Parameter{Key: configgen.Key{Name: controllers.Force, Flag: controllers.Force, Type: configgen.TypeBool}}
}

func (p Parameter) IsForce() bool { return p.Name == controllers.Force }

func Parameters(program controllers.Spec, crate, input string, given []Parameter) ([]Assignment, error) {
	if input == "" {
		if len(given) > 0 {
			return nil, fmt.Errorf("it reads the parameter %s, and the method takes no input", given[0].Name)
		}

		return nil, nil
	}

	t, _ := program.Type(input)

	for _, p := range given {
		if !slices.ContainsFunc(t.Fields, p.Fills) {
			return nil, fmt.Errorf("it reads the parameter %s, and %s has no field with this name, the fields are %s", p.Name, t.Name, t.FieldNames())
		}
	}

	assignments := make([]Assignment, 0, len(t.Fields))

	for _, f := range t.Fields {
		at := slices.IndexFunc(given, func(p Parameter) bool { return p.Fills(f) })
		if at == -1 {
			return nil, fmt.Errorf("%s.%s gets no value, give the command a parameter with this name", t.Name, f.Name)
		}

		assignment, err := given[at].Assignment(program, crate, t.Name, f)
		if err != nil {
			return nil, err
		}

		assignments = append(assignments, assignment)
	}

	return assignments, nil
}

func (p Parameter) Fills(f controllers.Field) bool {
	return f.Ident == rustname.RustIdent(rustname.Snake(p.Name))
}

func (p Parameter) Assignment(program controllers.Spec, crate, typeName string, f controllers.Field) (Assignment, error) {
	code, err := p.valueFor(program, crate, typeName, f)

	return Assignment{Ident: f.Ident, Code: code}, err
}

func (p Parameter) shape() controllers.Shape {
	text := controllers.Shape{Kind: controllers.String}

	switch p.Type {
	case configgen.TypeInt, configgen.TypeDuration:
		return controllers.Shape{Kind: controllers.Integer}
	case configgen.TypeBool:
		return controllers.Shape{Kind: controllers.Boolean}
	case configgen.TypeList:
		return controllers.Shape{Kind: controllers.List, Item: &text}
	case configgen.TypeMap:
		return controllers.Shape{Kind: controllers.Map, Item: &text}
	default:
		return text
	}
}

func (p Parameter) valueFor(program controllers.Spec, crate, typeName string, f controllers.Field) (string, error) {
	value := "config." + rustname.RustIdent(rustname.Snake(p.Name))
	place := typeName + "." + f.Name

	if p.Secret != f.Secret {
		return "", fmt.Errorf("the parameter %s and %s differ, x-secret: true stands on both or on none", p.Name, place)
	}

	named, _ := program.Type(f.Shape.Type)

	if p.Type == configgen.TypeEnum {
		if !named.IsEnum() {
			return "", fmt.Errorf("the parameter %s is one of %s, and %s is %s, declare a type with enum in %s", p.Name, strings.Join(p.Values, ", "), place, f.Shape, controllers.File)
		}

		return p.choice(crate, value, named)
	}

	if p.File {
		return p.file(crate, value, place, f.Shape, named)
	}

	if named.IsEnum() {
		return "", fmt.Errorf("the parameter %s takes any text, and %s is one of %s, give the parameter an enum", p.Name, place, strings.Join(named.Values, ", "))
	}

	if p.HoldsRecords() {
		return p.records(program, crate, value, place, f.Shape)
	}

	if shape := p.shape(); shape.String() != f.Shape.String() {
		return "", fmt.Errorf("the parameter %s is %s, and %s is %s", p.Name, shape, place, f.Shape)
	}

	switch {
	case p.IsForce():
		return controllers.Force, nil
	case p.Directory:
		return "directory_text(" + configgen.Quote(p.Name) + ", &" + value + ")?", nil
	case p.Type == configgen.TypeInt || p.Type == configgen.TypeDuration || p.Type == configgen.TypeBool:
		return value, nil
	default:
		return value + ".clone()", nil
	}
}

func (p Parameter) file(crate, value, place string, shape controllers.Shape, t controllers.Type) (string, error) {
	fields := map[string]string{}
	for _, f := range t.Fields {
		fields[f.Name] = f.Shape.String()
	}

	if shape.Kind != controllers.Named || len(t.Choices) > 0 || !maps.Equal(fields, map[string]string{"content": "bytes", "path": "string"}) {
		return "", fmt.Errorf("the parameter %s is a file, and %s is %s, declare a type in %s with only the fields content: bytes and path: string", p.Name, place, shape, controllers.File)
	}

	name := crate + "::types::" + t.Snake + "::" + t.Name

	return crate + "::adapter::file_of_the_user::read(&" + value + ", refusal).map(|(path, content)| " + name + " { path, content })?", nil
}

func (p Parameter) records(program controllers.Spec, crate, value, place string, shape controllers.Shape) (string, error) {
	if shape.Kind != controllers.List || shape.Item.Kind != controllers.Named {
		return "", fmt.Errorf("the parameter %s is a list of objects with the properties %s, and %s is %s, declare a type with these fields in %s and use a list of this type", p.Name, strings.Join(p.Fields, ", "), place, shape, controllers.File)
	}

	t, _ := program.Type(shape.Item.Type)
	fields := make([]Assignment, 0, len(t.Fields))

	for _, f := range t.Fields {
		if !slices.Contains(p.Fields, f.Name) || f.Secret {
			return "", fmt.Errorf("the parameter %s has the string properties %s, and %s.%s is not one of them", p.Name, strings.Join(p.Fields, ", "), t.Name, f.Name)
		}

		if property := p.property(f.Name); property.String() != f.Shape.String() {
			return "", fmt.Errorf("the property %s of the parameter %s is %s, and %s.%s is %s", f.Name, p.Name, property, t.Name, f.Name, f.Shape)
		}

		fields = append(fields, Assignment{Ident: f.Ident, Code: "entry." + f.Ident + ".clone()"})
	}

	if len(fields) != len(p.Fields) {
		return "", fmt.Errorf("the parameter %s has the string properties %s, and %s has only the fields %s", p.Name, strings.Join(p.Fields, ", "), t.Name, t.FieldNames())
	}

	return value + ".iter().map(|entry| " + Literal(crate+"::types::"+t.Snake+"::"+t.Name, fields) + ").collect()", nil
}

func (p Parameter) property(name string) controllers.Shape {
	text := controllers.Shape{Kind: controllers.String}

	if p.IsOptional(name) {
		return controllers.Shape{Kind: controllers.Optional, Item: &text}
	}

	return text
}

func (p Parameter) choice(crate, value string, t controllers.Type) (string, error) {
	arms := make([]string, 0, len(p.Values))

	for _, word := range p.Values {
		if !slices.Contains(t.Values, word) {
			return "", fmt.Errorf("the parameter %s has the value %q, and %s has only %s", p.Name, word, t.Name, strings.Join(t.Values, ", "))
		}

		variant := rustname.Pascal(word)
		arms = append(arms, crate+"::config::"+rustname.Pascal(p.Name)+"Choice::"+variant+" => "+crate+"::types::"+t.Snake+"::"+t.Name+"::"+variant)
	}

	return "match " + value + " { " + strings.Join(arms, ", ") + " }", nil
}
