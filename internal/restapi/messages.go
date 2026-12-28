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
	"fmt"
	"net/http"
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	inPath  = "path parameter"
	inQuery = "query parameter"
	InBody  = "body property"

	DefaultAddress       = "127.0.0.1:0"
	DescriptionOfAddress = "The host and port the http driver binds"
)

func WireName(schema string) string { return rustname.Pascal(schema) + "Wire" }

func (s *Spec) OperationIDs() []string {
	names := make([]string, 0, len(s.Operations))
	for _, op := range s.Operations {
		names = append(names, op.ID)
	}

	return names
}

func (o Operation) CheckCall(call wire.BoundCall) error {
	switch method := call.Method; {
	case method.Changes:
		return fmt.Errorf("the method changes something, and only a command can show the changes and ask")
	case method.Subject && !o.Auth:
		return fmt.Errorf("the method needs a subject, and the operation has no x-auth")
	case o.Auth && !method.Subject:
		return fmt.Errorf("the operation has x-auth, and the method takes no subject, add subject: true to the method")
	case o.Stream && method.Stream == "":
		return fmt.Errorf("the operation answers %s, and the method has no stream", EventStream)
	case !o.Stream && method.Stream != "":
		return fmt.Errorf("the method gives a stream, and the operation does not answer %s", EventStream)
	case o.Response != "" && method.Answer == nil && method.Stream == "":
		return fmt.Errorf("the operation answers %s, and the method has no answer", o.Response)
	case o.Response == "":
		return call.RefuseReply("the operation answers no message")
	default:
		return nil
	}
}

func (p Param) IsAText() bool { return p.Kind == "string" }

func (o Operation) IsARead() bool { return o.Method == http.MethodGet && !o.Stream }

func (o Operation) PathWith(placeholder string) string {
	return pathParamPattern.ReplaceAllLiteralString(o.Path, placeholder)
}

func (s *Spec) RefuseUncheckedAnswer(o Operation) error {
	byName := map[string]TypeDef{}
	for _, t := range s.Types {
		byName[t.Name] = t
	}

	err := reach{what: "the answer", byName: byName}.check(o.Response)

	return refusal.In(refusal.OpenAPI, err, append(o.Place(), "responses")...)
}

func (s *Spec) FieldsByType() map[string][]Field {
	fields := map[string][]Field{}
	for _, t := range s.Types {
		fields[t.Name] = t.Fields
	}

	return fields
}

func (s *Spec) Messages() map[string]wire.Message {
	messages := map[string]wire.Message{}

	for _, t := range s.Types {
		m := wire.Message{Name: t.Name, Rust: WireName(t.Name)}
		for _, f := range t.Fields {
			m.Fields = append(m.Fields, wire.Field{Name: f.Name, Ident: f.Ident, Shape: shapeOf(f.Type, f.Optional)})
		}

		messages[t.Name] = m
	}

	return messages
}

func shapeOf(ft FieldType, optional bool) wire.Shape {
	if optional {
		inner := shapeOf(ft, false)

		return wire.Shape{Kind: controllers.Optional, Item: &inner}
	}

	if ft.Nullable {
		ft.Nullable = false

		return shapeOf(ft, true)
	}

	shape := wire.Shape{Kind: controllers.Kind(ft.Kind)}

	switch ft.Kind {
	case "ref":
		shape = wire.Shape{Kind: controllers.Named, Type: ft.Ref}
	case "array", "map":
		item := shapeOf(*ft.Item, false)
		shape = wire.Shape{Kind: controllers.Map, Item: &item}

		if ft.Kind == "array" {
			shape.Kind = controllers.List
		}
	case "string":
		shape.Values = ft.Bounds.Enum
	case "value":
		shape.Kind = "any JSON value"
	}

	return shape
}

func (s *Spec) Sources(op Operation, exprOf func(what, ident string) string) ([]wire.Source, error) {
	sources := []wire.Source{}

	add := func(what, name, ident string, shape wire.Shape) error {
		place := fmt.Sprintf("%s %q", what, name)

		if at := slices.IndexFunc(sources, func(s wire.Source) bool { return s.Ident == ident }); at >= 0 {
			same := fmt.Errorf("operation %s: %s and %s have the same name, one name is one field, rename one of them", op.ID, sources[at].Place, place)

			return refusal.In(refusal.OpenAPI, same, op.Place()...)
		}

		sources = append(sources, wire.Source{
			Field: wire.Field{Name: name, Ident: ident, Shape: shape}, Place: place, Expr: exprOf(what, ident),
		})

		return nil
	}

	for _, p := range op.Params {
		if err := add(inPath, p.Name, p.Ident, shapeOf(FieldType{Kind: p.Kind, Bounds: p.Bounds}, false)); err != nil {
			return nil, err
		}
	}

	for _, q := range op.Query {
		if err := add(inQuery, q.Name, q.Ident, shapeOf(FieldType{Kind: q.Kind, Bounds: q.Bounds}, !q.Required)); err != nil {
			return nil, err
		}
	}

	for _, f := range s.Messages()[op.Body].Fields {
		if err := add(InBody, f.Name, f.Ident, f.Shape); err != nil {
			return nil, err
		}
	}

	return sources, nil
}
