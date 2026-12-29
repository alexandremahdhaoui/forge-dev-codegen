// Copyright 2026 Alexandre Mahdhaoui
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

package documenttypes

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const placeOfSchemas = "#/components/schemas/"

const (
	List     = "list"
	Map      = "map"
	Named    = "type"
	Optional = "optional"
)

var scalars = map[string]string{"boolean": "bool", "integer": "i64", "number": "f64", "string": "String"}

type Type struct {
	Name          string
	Snake         string
	Fields        []Field
	Discriminator string
	Choices       []Choice
}

type Field struct {
	Name  string
	Ident string
	Shape Shape
}

type Choice struct {
	Word    string
	Variant string
	Type    string
}

type Shape struct {
	Kind string
	Type string
	Item *Shape
}

func (f Field) Rust() string { return f.Shape.rust() }

func (c Choice) Rust() string { return rustOf(c.Type) }

func (s Shape) rust() string {
	switch s.Kind {
	case List:
		return "Vec<" + s.Item.rust() + ">"
	case Map:
		return "std::collections::BTreeMap<String, " + s.Item.rust() + ">"
	case Named:
		return rustOf(s.Type)
	case Optional:
		return "Option<" + s.Item.rust() + ">"
	default:
		return scalars[s.Kind]
	}
}

func (s Shape) optional() Shape {
	if s.Kind == Optional {
		return s
	}

	return Shape{Kind: Optional, Item: &s}
}

type schema struct {
	Ref                  string                     `json:"$ref"`
	Type                 json.RawMessage            `json:"type"`
	Description          string                     `json:"description"`
	Nullable             bool                       `json:"nullable"`
	Properties           map[string]configgen.Entry `json:"properties"`
	Required             []string                   `json:"required"`
	AdditionalProperties json.RawMessage            `json:"additionalProperties"`
	Items                json.RawMessage            `json:"items"`
	AllOf                []configgen.Entry          `json:"allOf"`
	OneOf                []configgen.Entry          `json:"oneOf"`
	Discriminator        json.RawMessage            `json:"discriminator"`
	Enum                 json.RawMessage            `json:"enum"`
	Pattern              json.RawMessage            `json:"pattern"`
	Minimum              json.RawMessage            `json:"minimum"`
	Maximum              json.RawMessage            `json:"maximum"`
	ExclusiveMinimum     json.RawMessage            `json:"exclusiveMinimum"`
	ExclusiveMaximum     json.RawMessage            `json:"exclusiveMaximum"`
	MinLength            json.RawMessage            `json:"minLength"`
	MaxLength            json.RawMessage            `json:"maxLength"`
	MinItems             json.RawMessage            `json:"minItems"`
	MaxItems             json.RawMessage            `json:"maxItems"`
	Defines              string                     `json:"x-defines"`
	Refers               string                     `json:"x-refers"`
}

type discriminator struct {
	PropertyName string            `json:"propertyName"`
	Mapping      map[string]string `json:"mapping"`
}

type joined struct {
	kind       string
	nullable   bool
	properties map[string][]configgen.Entry
	required   []string
	values     json.RawMessage
	items      json.RawMessage
	choices    *schema
}

type reader struct {
	schemas map[string]configgen.Entry
	types   map[string]*Type
	holds   map[string][]string
	defined map[string]bool
	refers  map[string]bool
}

func unreadable(err error) error {
	return refusal.In(refusal.OpenAPI, fmt.Errorf("parsing the document that openapi.specPath names: %w", err))
}

func Read(document []byte, name string) ([]Type, error) {
	raw, err := yaml12.ToJSON(document)
	if err != nil {
		return nil, unreadable(err)
	}

	var declared struct {
		Components struct {
			Schemas map[string]configgen.Entry `json:"schemas"`
		} `json:"components"`
	}
	if err := configgen.DecodeKnownKeys(raw, &declared); err != nil {
		return nil, unreadable(err)
	}

	r := &reader{
		schemas: declared.Components.Schemas, types: map[string]*Type{}, holds: map[string][]string{},
		defined: map[string]bool{}, refers: map[string]bool{},
	}

	if _, known := r.schemas[name]; !known {
		return nil, fmt.Errorf("the schema %q is unknown, the schemas of the OpenAPI document are %s", name, list(r.schemas))
	}

	if err := r.add(name); err != nil {
		return nil, err
	}

	if err := errors.Join(r.refuseUnknownSets(name), r.refuseCircles()); err != nil {
		return nil, err
	}

	types := make([]Type, 0, len(r.types))
	for _, name := range slices.Sorted(maps.Keys(r.types)) {
		types = append(types, *r.types[name])
	}

	return types, nil
}

func (r *reader) add(name string) error {
	if r.types[name] != nil {
		return nil
	}

	r.types[name] = &Type{Name: name, Snake: rustname.Snake(name)}

	return inSchema(name, r.fill(r.types[name]))
}

func inSchema(name string, err error) error {
	if err == nil {
		return nil
	}

	return refusal.In(refusal.OpenAPI, fmt.Errorf("schema %q: %w", name, err), "components", "schemas", name)
}

func (r *reader) fill(t *Type) error {
	if !rustname.IsPascalIdent(t.Name) || !rustname.IsModuleName(t.Snake) || rustname.IsTypeOfRust(t.Name) {
		return errors.New("the name gives no name of a Rust type, start with an upper case letter, write letters and digits, and take no word of Rust")
	}

	all, err := r.join(r.schemas[t.Name])
	if err != nil {
		return err
	}

	switch {
	case all.choices != nil:
		return r.addChoices(t, all)
	case all.properties != nil:
		return r.addFields(t, all)
	default:
		return errors.New("it becomes no struct, write an object with properties or a oneOf with a discriminator")
	}
}

func (r *reader) addFields(t *Type, all joined) error {
	if len(all.properties) == 0 {
		return errors.New("its properties name no property")
	}

	if all.values != nil {
		return errors.New("it holds properties and additionalProperties, a Rust type is a struct or a map, keep one of them")
	}

	for _, name := range all.required {
		if _, known := all.properties[name]; !known {
			return refusal.At(fmt.Errorf("required names %q, the properties are %s", name, list(all.properties)), "required")
		}
	}

	owners := map[string]string{}

	for _, name := range slices.Sorted(maps.Keys(all.properties)) {
		field, err := r.fieldOf(t.Name, name, all)
		if err != nil {
			return refusal.At(fmt.Errorf("property %q: %w", name, err), "properties", name)
		}

		if other, taken := owners[field.Ident]; taken {
			return fmt.Errorf("the properties %q and %q both have the name %s in Rust", other, name, field.Ident)
		}

		owners[field.Ident] = name
		t.Fields = append(t.Fields, field)
	}

	return nil
}

func (r *reader) fieldOf(owner, name string, all joined) (Field, error) {
	if !rustname.IsFieldName(name) {
		return Field{}, errors.New("the name gives no name of a Rust field, write letters, digits and underscores and start with a letter")
	}

	field := Field{Name: name, Ident: rustname.RustIdent(name)}

	for _, entry := range all.properties[name] {
		held, err := r.shapeOf(entry)
		if err != nil {
			return Field{}, err
		}

		if !slices.Contains(all.required, name) {
			held = held.optional()
		}

		if field.Shape.Kind != "" && !reflect.DeepEqual(field.Shape, held) {
			return Field{}, fmt.Errorf("two parts of allOf give the property two types, %s and %s", field.Rust(), held.rust())
		}

		field.Shape = held
		r.hold(owner, held)
	}

	return field, nil
}

func (r *reader) addChoices(t *Type, all joined) error {
	if len(all.properties) > 0 {
		return errors.New("it holds properties beside oneOf, move the properties into each choice with allOf")
	}

	chosen, err := discriminatorOf(*all.choices)
	if err != nil {
		return err
	}

	schemas, err := r.schemasOfChoices(*all.choices, chosen)
	if err != nil {
		return err
	}

	t.Discriminator = chosen.PropertyName
	owners := map[string]string{}

	for _, word := range slices.Sorted(maps.Keys(schemas)) {
		choice := Choice{Word: word, Variant: rustname.Pascal(word), Type: schemas[word]}

		if !rustname.IsPascalIdent(choice.Variant) || choice.Variant == "Self" {
			return fmt.Errorf("the choice %q gives no name of a Rust variant", word)
		}

		if other, taken := owners[choice.Variant]; taken {
			return fmt.Errorf("the choices %q and %q both give the Rust variant %s", other, word, choice.Variant)
		}

		if err := r.add(schemas[word]); err != nil {
			return err
		}

		if err := r.refuseWithoutDiscriminator(schemas[word], t.Discriminator); err != nil {
			return err
		}

		owners[choice.Variant] = word
		t.Choices = append(t.Choices, choice)
		r.hold(t.Name, Shape{Kind: Named, Type: schemas[word]})
	}

	return nil
}

func discriminatorOf(choices schema) (discriminator, error) {
	var chosen discriminator

	if choices.Discriminator == nil {
		return chosen, errors.New("its oneOf has no discriminator, name the property that selects the schema below discriminator.propertyName")
	}

	if err := configgen.Decode(choices.Discriminator, &chosen); err != nil {
		return chosen, refusal.At(fmt.Errorf("discriminator: %w", err), "discriminator")
	}

	if chosen.PropertyName == "" {
		return chosen, refusal.At(errors.New("its discriminator has no propertyName, name the property that selects the schema"), "discriminator")
	}

	return chosen, nil
}

func (r *reader) schemasOfChoices(choices schema, chosen discriminator) (map[string]string, error) {
	schemas := map[string]string{}

	for word, ref := range chosen.Mapping {
		name, err := r.target(ref)
		if err != nil {
			return nil, refusal.At(fmt.Errorf("the choice %q: %w", word, err), "discriminator", "mapping", word)
		}

		schemas[word] = name
	}

	if len(schemas) > 0 {
		return schemas, nil
	}

	for i, entry := range choices.OneOf {
		name, err := r.nameOf(entry)
		if err != nil {
			return nil, refusal.At(err, "oneOf", i)
		}

		if name == "" {
			return nil, refusal.At(fmt.Errorf("choice %d of oneOf is no $ref, write the choice as a schema below components.schemas", i), "oneOf", i)
		}

		schemas[name] = name
	}

	return schemas, nil
}

func (r *reader) refuseWithoutDiscriminator(name, property string) error {
	t := r.types[name]
	if len(t.Fields) == 0 || slices.ContainsFunc(t.Fields, func(f Field) bool { return f.Name == property }) {
		return nil
	}

	return fmt.Errorf("the discriminator reads the property %q, and the schema %q has no such property", property, name)
}

func (r *reader) shapeOf(entry configgen.Entry) (Shape, error) {
	all, err := r.join(entry)
	if err != nil {
		return Shape{}, err
	}

	held, err := r.shapeWithoutNull(entry, all)
	if err != nil {
		return Shape{}, err
	}

	if all.nullable {
		return held.optional(), nil
	}

	return held, nil
}

func (r *reader) shapeWithoutNull(entry configgen.Entry, all joined) (Shape, error) {
	if all.choices != nil || all.properties != nil {
		name, err := r.nameOf(entry)
		if err != nil {
			return Shape{}, err
		}

		if name == "" {
			return Shape{}, errors.New("it describes an object in place, write the object as a schema below components.schemas and name the schema with $ref")
		}

		return Shape{Kind: Named, Type: name}, r.add(name)
	}

	if _, isScalar := scalars[all.kind]; isScalar {
		return Shape{Kind: all.kind}, nil
	}

	inner, kind, key := all.items, List, "items"

	switch all.kind {
	case "array":
	case "object":
		inner, kind, key = all.values, Map, "additionalProperties"
	case "":
		return Shape{}, errors.New("it names no type, so the value has no Rust type")
	default:
		return Shape{}, refusal.At(fmt.Errorf("the type %q is unknown, the types are array, boolean, integer, number, object, string", all.kind), "type")
	}

	if inner == nil {
		return Shape{}, fmt.Errorf("its type is %s, and %s is missing", all.kind, key)
	}

	if string(inner) == "true" {
		return Shape{}, refusal.At(fmt.Errorf("%s is true, so any value fits and the value has no Rust type, write a schema", key), key)
	}

	held, err := r.shapeOf(configgen.Entry(inner))
	if err != nil {
		return Shape{}, refusal.At(fmt.Errorf("%s: %w", key, err), key)
	}

	return Shape{Kind: kind, Item: &held}, nil
}

func (r *reader) join(entry configgen.Entry) (joined, error) {
	parts, err := r.partsOf(entry, nil)
	if err != nil {
		return joined{}, err
	}

	all := joined{}

	for i, part := range parts {
		kind, err := part.kind()
		if err != nil {
			return joined{}, refusal.At(err, "type")
		}

		if kind != "" && all.kind != "" && kind != all.kind {
			return joined{}, fmt.Errorf("two parts give the value two types, %s and %s", all.kind, kind)
		}

		if part.OneOf != nil && all.choices != nil {
			return joined{}, errors.New("two parts hold oneOf, one discriminator selects the schema")
		}

		if part.OneOf != nil {
			all.choices = &parts[i]
		}

		if part.Properties != nil && all.properties == nil {
			all.properties = map[string][]configgen.Entry{}
		}

		for name, property := range part.Properties {
			all.properties[name] = append(all.properties[name], property)
		}

		if part.AdditionalProperties != nil {
			all.values = part.AdditionalProperties
		}

		if part.Items != nil {
			all.items = part.Items
		}

		if kind != "" {
			all.kind = kind
		}

		all.nullable = all.nullable || part.Nullable
		all.required = append(all.required, part.Required...)
	}

	return all, nil
}

func (r *reader) partsOf(entry configgen.Entry, followed []string) ([]schema, error) {
	s, err := r.read(entry)
	if err != nil {
		return nil, err
	}

	parts := []schema{s}

	if s.Ref != "" {
		name, err := r.target(s.Ref)
		if err != nil {
			return nil, refusal.At(err, "$ref")
		}

		if slices.Contains(followed, name) {
			return nil, fmt.Errorf("the schema %q refers only to itself, write its type", name)
		}

		below, err := r.partsOf(r.schemas[name], append(slices.Clone(followed), name))
		if err != nil {
			return nil, inSchema(name, err)
		}

		parts = append(parts, below...)
	}

	for i, part := range s.AllOf {
		below, err := r.partsOf(part, followed)
		if err != nil {
			return nil, refusal.At(fmt.Errorf("part %d of allOf: %w", i, err), "allOf", i)
		}

		parts = append(parts, below...)
	}

	return parts, nil
}

func (r *reader) read(entry configgen.Entry) (schema, error) {
	var s schema
	if err := entry.Decode(&s); err != nil {
		return schema{}, err
	}

	if s.Defines != "" {
		r.defined[s.Defines] = true
	}

	if s.Refers != "" {
		r.refers[s.Refers] = true
	}

	return s, nil
}

func (s schema) kind() (string, error) {
	if s.Type == nil {
		switch {
		case s.Properties != nil || s.AdditionalProperties != nil:
			return "object", nil
		case s.Items != nil:
			return "array", nil
		default:
			return "", nil
		}
	}

	var kind string
	if err := json.Unmarshal(s.Type, &kind); err != nil {
		return "", fmt.Errorf("type holds %s, write one word such as string, and nullable: true for a value that may be empty", s.Type)
	}

	return kind, nil
}

func (r *reader) nameOf(entry configgen.Entry) (string, error) {
	s, err := r.read(entry)
	if err != nil {
		return "", err
	}

	rest := s
	rest.Ref, rest.AllOf, rest.Description, rest.Nullable = "", nil, "", false

	switch {
	case !reflect.DeepEqual(rest, schema{}):
		return "", nil
	case s.Ref != "" && len(s.AllOf) == 0:
		return r.target(s.Ref)
	case s.Ref == "" && len(s.AllOf) == 1:
		return r.nameOf(s.AllOf[0])
	default:
		return "", nil
	}
}

func (r *reader) target(ref string) (string, error) {
	name := strings.TrimPrefix(ref, placeOfSchemas)
	if _, known := r.schemas[name]; !known {
		return "", fmt.Errorf("the schema %q is unknown, the schemas of the OpenAPI document are %s", name, list(r.schemas))
	}

	return name, nil
}

func (r *reader) hold(owner string, held Shape) {
	if held.Kind == Optional {
		held = *held.Item
	}

	if held.Kind == Named {
		r.holds[owner] = append(r.holds[owner], held.Type)
	}
}

func (r *reader) refuseUnknownSets(name string) error {
	mistakes := []error{}

	for _, set := range slices.Sorted(maps.Keys(r.refers)) {
		if !r.defined[set] {
			mistakes = append(mistakes, fmt.Errorf("x-refers names the set %q, and no schema below %q defines the set with x-defines, so no value is ever right", set, name))
		}
	}

	return errors.Join(mistakes...)
}

func (r *reader) refuseCircles() error {
	for _, name := range slices.Sorted(maps.Keys(r.holds)) {
		if circle := r.circleOf(name, []string{name}); circle != nil {
			return inSchema(name, fmt.Errorf("it holds itself through %s, put a list or a map in between", strings.Join(circle, ", ")))
		}
	}

	return nil
}

func (r *reader) circleOf(name string, followed []string) []string {
	for _, held := range r.holds[name] {
		path := append(slices.Clone(followed), held)

		if held == followed[0] {
			return path
		}

		if slices.Contains(followed, held) {
			continue
		}

		if circle := r.circleOf(held, path); circle != nil {
			return circle
		}
	}

	return nil
}

func rustOf(name string) string { return "super::" + rustname.Snake(name) + "::" + name }

func list[V any](held map[string]V) string {
	if len(held) == 0 {
		return "none"
	}

	return strings.Join(slices.Sorted(maps.Keys(held)), ", ")
}
