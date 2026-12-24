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

package grpcrust

import (
	"fmt"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type kindOfScalar struct {
	kind controllers.Kind
	rust string
}

var kindsOfScalars = map[string]kindOfScalar{
	"bool":     {kind: controllers.Boolean},
	"bytes":    {kind: controllers.Bytes},
	"double":   {kind: controllers.Number},
	"fixed32":  {kind: controllers.Integer, rust: "u32"},
	"fixed64":  {kind: controllers.Integer, rust: "u64"},
	"float":    {kind: controllers.Number, rust: "f32"},
	"int32":    {kind: controllers.Integer, rust: "i32"},
	"int64":    {kind: controllers.Integer},
	"sfixed32": {kind: controllers.Integer, rust: "i32"},
	"sfixed64": {kind: controllers.Integer},
	"sint32":   {kind: controllers.Integer, rust: "i32"},
	"sint64":   {kind: controllers.Integer},
	"string":   {kind: controllers.String},
	"uint32":   {kind: controllers.Integer, rust: "u32"},
	"uint64":   {kind: controllers.Integer, rust: "u64"},
}

func messagesOf(spec *Spec, module string) map[string]wire.Message {
	messages := map[string]wire.Message{}

	for _, m := range spec.Messages {
		message := wire.Message{Name: m.Name, Rust: module + "::pb::" + rustname.Pascal(m.Name)}

		for _, f := range m.Fields {
			message.Fields = append(message.Fields, wire.Field{Name: f.Name, Ident: rustname.RustIdent(f.Name), Shape: shapeOf(f)})
		}

		messages[m.Name] = message
	}

	return messages
}

func shapeOf(f Field) wire.Shape {
	shape := wire.Shape{Kind: controllers.Named, Type: f.Message, Missing: !f.Repeated}

	if f.Kind == FieldScalar {
		scalar := kindsOfScalars[f.Scalar]
		shape = wire.Shape{Kind: scalar.kind, Scalar: scalar.rust}
	}

	if f.Repeated {
		return wire.Shape{Kind: controllers.List, Item: &shape}
	}

	return shape
}

func manifestMessage(spec *Spec, name, module string) (cellmanifest.Message, error) {
	m, ok := messageByName(spec.Messages, name)
	if !ok {
		return cellmanifest.Message{}, fmt.Errorf("resolving message %q: not defined", name)
	}

	out := cellmanifest.Message{Type: rustname.Pascal(m.Name), Module: module}

	for _, f := range m.Fields {
		out.Fields = append(out.Fields, cellmanifest.Field{
			Name:     f.Name,
			Number:   f.Number,
			Kind:     string(f.Kind),
			Repeated: f.Repeated,
			Optional: f.Kind == FieldMessage && !f.Repeated,
			Scalar:   f.Scalar,
			Message:  f.Message,
		})
	}

	return out, nil
}

func Closure(spec *Spec, roots []string) ([]Message, error) {
	seen := map[string]bool{}
	messages := []Message{}

	var visit func(name string) error

	visit = func(name string) error {
		if seen[name] {
			return nil
		}

		seen[name] = true

		m, ok := messageByName(spec.Messages, name)
		if !ok {
			return fmt.Errorf("resolving message %q: not defined", name)
		}

		messages = append(messages, m)

		for _, f := range m.Fields {
			if f.Kind != FieldMessage {
				continue
			}

			if err := visit(f.Message); err != nil {
				return err
			}
		}

		return nil
	}

	for _, root := range roots {
		if err := visit(root); err != nil {
			return nil, err
		}
	}

	return messages, nil
}
