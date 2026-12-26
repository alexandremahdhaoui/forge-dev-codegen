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

package restapi

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/pattern"
)

type Bounds struct {
	Enum      []string
	MinLength *int
	MaxLength *int
	Pattern   *pattern.Pattern
	Format    string
	Minimum   *Limit
	Maximum   *Limit
}

func (b Bounds) declared() bool {
	return len(b.Enum) > 0 || b.MinLength != nil || b.MaxLength != nil || b.Pattern != nil
}

func (b Bounds) admits(value string) bool {
	length := utf8.RuneCountInString(value)

	switch {
	case len(b.Enum) > 0 && !slices.Contains(b.Enum, value):
		return false
	case b.MinLength != nil && length < *b.MinLength:
		return false
	case b.MaxLength != nil && length > *b.MaxLength:
		return false
	case formats[b.Format].admits != nil && !formats[b.Format].admits(value):
		return false
	default:
		return b.Pattern == nil || b.Pattern.Portable.MatchString(value)
	}
}

func schemasInside(s schema) []schema {
	inner := slices.Concat(s.AllOf, s.AnyOf, s.OneOf)

	for _, name := range sortedKeys(s.Properties) {
		inner = append(inner, s.Properties[name])
	}

	if s.Items != nil {
		inner = append(inner, *s.Items)
	}

	var free schema
	if json.Unmarshal(s.AdditionalProperties, &free) == nil {
		inner = append(inner, free)
	}

	return inner
}

func ruleInside(s schema, schemas map[string]schema, followed []string, keywordOf func(schema) string) string {
	for _, each := range schemasInside(s) {
		reached := followed

		if each.Ref != "" {
			if slices.Contains(followed, each.Ref) {
				continue
			}

			reached = append(slices.Clone(followed), each.Ref)
			each = schemas[strings.TrimPrefix(each.Ref, schemaPrefix)]
		}

		if keyword := keywordOf(each); keyword != "" {
			return keyword
		}

		if keyword := ruleInside(each, schemas, reached, keywordOf); keyword != "" {
			return keyword
		}
	}

	return ""
}

func boundKeyword(s schema) string {
	switch {
	case s.Enum != nil:
		return "enum"
	case s.MinLength != nil:
		return "minLength"
	case s.MaxLength != nil:
		return "maxLength"
	case s.Pattern != nil:
		return "pattern"
	default:
		return ""
	}
}

func choicesOf(s schema) schema {
	return schema{AllOf: s.AllOf, AnyOf: s.AnyOf, OneOf: s.OneOf}
}

func besideAType(keyword string) string {
	return "declares " + keyword + " inside allOf, anyOf or oneOf beside a type, and the engine reads only the bound that stands beside the type, move the bound there"
}

type reach struct {
	what       string
	withBounds bool
	byName     map[string]TypeDef
}

func (r reach) check(name string) error {
	return r.checkBelow(FieldType{Kind: "ref", Ref: name}, "", nil)
}

func (r reach) keyword(unnamed, unreached string) string {
	if r.withBounds && unnamed != "" {
		return unnamed
	}

	return unreached
}

func (r reach) checkBelow(ft FieldType, place string, inside []string) error {
	keyword := r.keyword(ft.Unnamed, ft.Unreached)

	if keyword != "" && ft.Kind == "value" {
		return fmt.Errorf("%s property %q declares %s inside a schema without a name, and the engine checks only a named schema, move the schema to components.schemas", r.what, place, keyword)
	}

	if r.withBounds && ft.Unnamed != "" && ft.Kind == "map" {
		return fmt.Errorf("%s property %q declares %s below additionalProperties, and the engine checks no value of a map", r.what, place, ft.Unnamed)
	}

	if keyword != "" {
		return fmt.Errorf("%s property %q %s", r.what, place, besideAType(keyword))
	}

	switch ft.Kind {
	case "array":
		return r.checkBelow(*ft.Item, place+"[]", inside)
	case "map":
		return r.checkBelow(*ft.Item, place+".*", inside)
	case "ref":
		if slices.Contains(inside, ft.Ref) {
			if r.withBounds && holdsABound(ft, nil, r.byName) {
				return fmt.Errorf("%s property %q holds schema %q inside %q, and the engine checks no bound in a schema that holds itself", r.what, place, ft.Ref, inside[len(inside)-1])
			}

			return nil
		}

		held := r.byName[ft.Ref]
		if keyword := r.keyword(held.Unnamed, held.Unreached); keyword != "" {
			return fmt.Errorf("%s holds schema %q, which declares %s below additionalProperties, allOf, anyOf or oneOf, and the engine checks only the properties of a schema, move the bound to a property", r.what, ft.Ref, keyword)
		}

		for _, f := range held.Fields {
			if err := r.checkBelow(f.Type, strings.TrimPrefix(place+"."+f.Name, "."), append(slices.Clone(inside), ft.Ref)); err != nil {
				return err
			}
		}
	}

	return nil
}

func holdsABound(ft FieldType, inside []string, byName map[string]TypeDef) bool {
	if ft.Bounds.declared() || ft.Unnamed != "" {
		return true
	}

	if ft.Kind == "array" {
		return holdsABound(*ft.Item, inside, byName)
	}

	if ft.Kind != "ref" || slices.Contains(inside, ft.Ref) {
		return false
	}

	return byName[ft.Ref].Unnamed != "" || slices.ContainsFunc(byName[ft.Ref].Fields, func(f Field) bool {
		return holdsABound(f.Type, append(slices.Clone(inside), ft.Ref), byName)
	})
}

func (s Spec) BrokenBounds(op Operation, input map[string]json.RawMessage) []string {
	broken := []string{}

	for _, p := range op.Params {
		if breaks(p.Bounds, input[p.Name]) {
			broken = append(broken, "path parameter "+strconv.Quote(p.Name))
		}
	}

	for _, q := range op.Query {
		if breaks(q.Bounds, input[q.Name]) {
			broken = append(broken, "query parameter "+strconv.Quote(q.Name))
		}
	}

	byName := map[string]TypeDef{}
	for _, t := range s.Types {
		byName[t.Name] = t
	}

	if op.Body == "" {
		return broken
	}

	body, err := json.Marshal(input)
	if err != nil {
		return broken
	}

	for _, place := range brokenPlaces(FieldType{Kind: "ref", Ref: op.Body}, body, "", byName) {
		if described := "body property " + strconv.Quote(place); !slices.Contains(broken, described) {
			broken = append(broken, described)
		}
	}

	return broken
}

func breaks(b Bounds, raw json.RawMessage) bool {
	var text *string
	if json.Unmarshal(raw, &text) == nil {
		return text != nil && !b.admits(*text)
	}

	var number int64

	return json.Unmarshal(raw, &number) == nil && !b.admitsInteger(number)
}

func breaksARangeOfNumbers(b Bounds, raw json.RawMessage) bool {
	var number *float64

	return json.Unmarshal(raw, &number) == nil && number != nil && !b.admitsNumber(*number)
}

func brokenPlaces(ft FieldType, raw json.RawMessage, place string, byName map[string]TypeDef) []string {
	broken := []string{}

	switch ft.Kind {
	case "string", "integer":
		if breaks(ft.Bounds, raw) {
			broken = append(broken, place)
		}
	case "number":
		if breaksARangeOfNumbers(ft.Bounds, raw) {
			broken = append(broken, place)
		}
	case "array":
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) != nil {
			return broken
		}

		for _, item := range items {
			broken = append(broken, brokenPlaces(*ft.Item, item, place+"[]", byName)...)
		}
	case "map":
		var items map[string]json.RawMessage
		if json.Unmarshal(raw, &items) != nil {
			return broken
		}

		for _, key := range sortedKeys(items) {
			broken = append(broken, brokenPlaces(*ft.Item, items[key], place+".*", byName)...)
		}
	case "ref":
		var held map[string]json.RawMessage
		if json.Unmarshal(raw, &held) != nil {
			return broken
		}

		for _, f := range byName[ft.Ref].Fields {
			if value, named := held[f.Name]; named {
				broken = append(broken, brokenPlaces(f.Type, value, strings.TrimPrefix(place+"."+f.Name, "."), byName)...)
			}
		}
	}

	return broken
}
