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

package controllers

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type Kind string

const (
	String   Kind = "string"
	Integer  Kind = "integer"
	Number   Kind = "number"
	Boolean  Kind = "boolean"
	Bytes    Kind = "bytes"
	Named    Kind = "type"
	List     Kind = "list"
	Map      Kind = "map"
	Optional Kind = "optional"
)

const (
	FormatDateTime = "date-time"

	SubjectType  = "Subject"
	StoredPrefix = "Stored"

	enumKey         = "enum"
	secretKey       = "x-secret"
	formatKey       = "format"
	personalDataKey = "personalData"
)

var (
	scalars  = []string{string(String), string(Integer), string(Number), string(Boolean), string(Bytes)}
	wrappers = []string{string(List), string(Map), string(Optional)}
)

type Type struct {
	Name    string
	Snake   string
	Fields  []Field
	Values  []string
	Choices []Choice
}

type Field struct {
	Name         string
	Ident        string
	Shape        Shape
	Secret       bool
	PersonalData bool
	Format       string
}

func (f Field) IsHidden() bool { return f.Secret || f.PersonalData }

type Shape struct {
	Kind Kind
	Type string
	Item *Shape
}

func (t Type) IsEnum() bool { return t.Values != nil }

func (t Type) HoldsSecret() bool {
	return slices.ContainsFunc(t.Fields, func(f Field) bool { return f.Secret })
}

func (t Type) HidesAField() bool { return slices.ContainsFunc(t.Fields, Field.IsHidden) }

func (s *Spec) PathsOfPersonalData(row Type) []string {
	paths := []string{}

	for _, f := range row.Fields {
		shape := f.Shape
		for shape.Kind == Optional {
			shape = *shape.Item
		}

		switch {
		case f.PersonalData:
			paths = append(paths, f.Name)
		case shape.Kind == Named:
			t, _ := s.Type(shape.Type)
			for _, path := range s.PathsOfPersonalData(t) {
				paths = append(paths, f.Name+"."+path)
			}
		case s.holderOf(shape, func(held Field) bool { return held.PersonalData }, nil) != "":
			paths = append(paths, f.Name)
		}
	}

	return paths
}

func (t Type) Field(name string) (Field, bool) {
	return find(t.Fields, func(f Field) bool { return f.Name == name })
}

func (t Type) FieldNames() string {
	return namesOf(t.Fields, func(f Field) string { return f.Name })
}

func (s Shape) String() string {
	switch s.Kind {
	case Named:
		return s.Type
	case List, Map, Optional:
		return string(s.Kind) + " of " + s.Item.String()
	default:
		return string(s.Kind)
	}
}

func (s Shape) Rust(named func(string) string) string {
	switch s.Kind {
	case Integer:
		return "i64"
	case Number:
		return "f64"
	case Boolean:
		return "bool"
	case Bytes:
		return "Vec<u8>"
	case Named:
		return named(s.Type)
	case List:
		return "Vec<" + s.Item.Rust(named) + ">"
	case Map:
		return "std::collections::BTreeMap<String, " + s.Item.Rust(named) + ">"
	case Optional:
		return "Option<" + s.Item.Rust(named) + ">"
	default:
		return "String"
	}
}

func (s *Spec) IsCopy(shape Shape) bool {
	switch shape.Kind {
	case Integer, Number, Boolean:
		return true
	case Optional:
		return s.IsCopy(*shape.Item)
	case Named:
		t, _ := s.Type(shape.Type)

		return t.IsEnum()
	default:
		return false
	}
}

func (s *Spec) TypesOfRows() map[string]bool {
	held := map[string]bool{}

	for _, store := range s.Stores {
		s.addTypesInside(store.Row, held)
	}

	return held
}

func (s *Spec) addTypesInside(name string, held map[string]bool) {
	if name == "" || held[name] {
		return
	}

	held[name] = true
	t, _ := s.Type(name)

	for _, f := range t.Fields {
		s.addTypesInside(f.Shape.innermost().Type, held)
	}
}

func (s Shape) innermost() Shape {
	for s.Item != nil {
		s = *s.Item
	}

	return s
}

func (s *Spec) readTypes(d document) error {
	names := slices.Sorted(maps.Keys(d.Types))

	for _, name := range names {
		t, err := typeOf(name, d.Types[name])
		if err != nil {
			return refusal.At(fmt.Errorf("type %q: %w", name, err), "types", name)
		}

		s.Types = append(s.Types, t)
	}

	if err := refuseEqualNames(names); err != nil {
		return refusal.At(fmt.Errorf("types: %w", err), "types")
	}

	for _, t := range s.Types {
		for _, f := range t.Fields {
			if inner := f.Shape.innermost(); inner.Kind == Named && !slices.Contains(names, inner.Type) {
				return refusal.At(fmt.Errorf("type %q: field %q: %s is not a type, the types are %s", t.Name, f.Name, inner.Type, list(names)), "types", t.Name, f.Name)
			}
		}
	}

	for _, t := range s.Types {
		if circle := s.circleOf(t.Name, []string{t.Name}); circle != nil {
			return refusal.At(fmt.Errorf("type %q: it holds itself through %s, put a list or a map in between", t.Name, strings.Join(circle, ", ")), "types", t.Name)
		}
	}

	return nil
}

func (s *Spec) circleOf(name string, followed []string) []string {
	t, _ := s.Type(name)

	for _, f := range t.Fields {
		shape := f.Shape
		for shape.Kind == Optional {
			shape = *shape.Item
		}

		if shape.Kind != Named {
			continue
		}

		path := append(slices.Clone(followed), shape.Type)
		if shape.Type == followed[0] {
			return path
		}

		if slices.Contains(followed, shape.Type) {
			continue
		}

		if circle := s.circleOf(shape.Type, path); circle != nil {
			return circle
		}
	}

	return nil
}

func typeOf(name string, raw json.RawMessage) (Type, error) {
	if err := checkPascalCase(name); err != nil {
		return Type{}, err
	}

	if name == SubjectType {
		return Type{}, fmt.Errorf("the name is reserved, the generator writes the type %s for the account of the caller", SubjectType)
	}

	if rustname.IsTypeOfRust(name) {
		return Type{}, fmt.Errorf("the name already has a meaning in Rust, choose another name")
	}

	t := Type{Name: name, Snake: rustname.Snake(name)}
	if !rustname.IsModuleName(t.Snake) {
		return Type{}, fmt.Errorf("the file of the type gets the name %s, which has a meaning in Rust, choose another name", t.Snake)
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || len(fields) == 0 {
		return Type{}, fmt.Errorf("it holds %s, a type takes a map from a field to its type, or the key enum with a list of texts", raw)
	}

	if values, enum := fields[enumKey]; enum {
		if len(fields) > 1 {
			return Type{}, fmt.Errorf("it carries enum and fields, a type is one of them")
		}

		err := t.readValues(values)

		return t, err
	}

	names := slices.Sorted(maps.Keys(fields))

	for _, field := range names {
		f, err := fieldOf(field, fields[field])
		if err != nil {
			return Type{}, refusal.At(fmt.Errorf("field %q: %w", field, err), field)
		}

		t.Fields = append(t.Fields, f)
	}

	return t, refuseEqualNames(names)
}

func (t *Type) readValues(raw json.RawMessage) error {
	if err := json.Unmarshal(raw, &t.Values); err != nil || len(t.Values) == 0 {
		return fmt.Errorf("its enum holds %s, enum takes a list of texts", raw)
	}

	variants := map[string]string{}

	for _, value := range t.Values {
		variant := rustname.Pascal(value)
		if !rustname.IsPascalIdent(variant) || variant == "Self" {
			return fmt.Errorf("the value %q gives no name of a Rust variant", value)
		}

		if earlier, taken := variants[variant]; taken {
			return fmt.Errorf("the values %q and %q both give the Rust variant %s", earlier, value, variant)
		}

		variants[variant] = value
	}

	return nil
}

func fieldOf(name string, raw json.RawMessage) (Field, error) {
	if err := checkCamelCase(name); err != nil {
		return Field{}, err
	}

	f := Field{Name: name, Ident: rustname.RustIdent(name)}

	var held map[string]json.RawMessage
	if json.Unmarshal(raw, &held) == nil && (held[string(Named)] != nil || held[personalDataKey] != nil) {
		err := f.readLongForm(raw)

		return f, err
	}

	shape, err := shapeOf(raw)
	f.Shape = shape

	return f, err
}

func (f *Field) readLongForm(raw json.RawMessage) error {
	held, err := keysOf(raw, formatKey, personalDataKey, string(Named), secretKey)
	if err != nil {
		return err
	}

	if held[string(Named)] == nil {
		return errors.New("it has no type, add a line such as type: string")
	}

	if f.Shape, err = shapeOf(held[string(Named)]); err != nil {
		return err
	}

	if personal, given := held[personalDataKey]; given {
		if string(personal) != "true" {
			return fmt.Errorf("personalData is %s, the only value is true, remove the key when the field holds no personal data", personal)
		}

		f.PersonalData = true
	}

	if f.Shape.Kind != String && (held[secretKey] != nil || held[formatKey] != nil) {
		return fmt.Errorf("x-secret and format belong to type: string, and the type is %s", held[string(Named)])
	}

	var format string

	if secret, given := held[secretKey]; given {
		if string(secret) != "true" {
			return fmt.Errorf("x-secret is %s, the only value is true, remove the key when the field holds no secret", secret)
		}

		f.Secret = true
	}

	if raw, given := held[formatKey]; given {
		if json.Unmarshal(raw, &format) != nil || format != FormatDateTime {
			return fmt.Errorf("format %s generates nothing, the only format is %s", raw, FormatDateTime)
		}

		f.Format = format
	}

	switch {
	case f.Secret && f.Format != "":
		return fmt.Errorf("it carries x-secret and format, a secret is a random text")
	case !f.IsHidden() && f.Format == "":
		return fmt.Errorf("it carries only the type, write %s: %s", f.Name, f.Shape)
	default:
		return nil
	}
}

func shapeOf(raw json.RawMessage) (Shape, error) {
	var word string
	if json.Unmarshal(raw, &word) == nil {
		return shapeOfWord(word)
	}

	var held map[string]json.RawMessage
	if json.Unmarshal(raw, &held) != nil || len(held) != 1 {
		return Shape{}, fmt.Errorf("it holds %s, a type is a name or a map with one of the keys %s", raw, list(wrappers))
	}

	key := slices.Collect(maps.Keys(held))[0]
	if !slices.Contains(wrappers, key) {
		return Shape{}, fmt.Errorf("unknown key %q, the keys are %s", key, list(wrappers))
	}

	item, err := shapeOf(held[key])
	if err != nil {
		return Shape{}, fmt.Errorf("%s: %w", key, err)
	}

	if key == string(Optional) && item.Kind == Optional && item.Item.Kind == Optional {
		return Shape{}, fmt.Errorf("optional stands three times, the first one says that the value may be absent and the second one that it may be null")
	}

	return Shape{Kind: Kind(key), Item: &item}, nil
}

func shapeOfWord(word string) (Shape, error) {
	if slices.Contains(scalars, word) {
		return Shape{Kind: Kind(word)}, nil
	}

	if rustname.IsPascalIdent(word) {
		return Shape{Kind: Named, Type: word}, nil
	}

	return Shape{}, fmt.Errorf("%q is not a type, a type is one of %s or a name below types", word, list(scalars))
}

func (s *Spec) checkFormats() error {
	for _, t := range s.Types {
		for _, f := range t.Fields {
			sorts := func(store Store) bool { return store.Row == t.Name && store.Order == f.Name }

			if f.Format != "" && !slices.ContainsFunc(s.Stores, sorts) {
				return refusal.At(fmt.Errorf("type %q: field %q: format %s generates nothing here, it belongs on the order of a store", t.Name, f.Name, f.Format), "types", t.Name, f.Name)
			}
		}
	}

	return nil
}
