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

package vectorsrust

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const bitsOfAnInteger = 64

type refusedByTheDriver struct{ why string }

func (r refusedByTheDriver) Error() string { return r.why }

type values struct {
	program  program
	messages map[string]wire.Message
	defaults bool
}

func (p program) valuesOf(d driver) values {
	return values{program: p, messages: d.messages, defaults: d.kind == kindGrpc}
}

func refusalIn(err error) (string, bool) {
	var refused refusedByTheDriver
	if errors.As(err, &refused) {
		return err.Error(), true
	}

	return "", false
}

func fieldsHeld(raw json.RawMessage, fields []wire.Field) (map[string]json.RawMessage, error) {
	held := map[string]json.RawMessage{}
	if len(raw) == 0 {
		return held, nil
	}

	if err := json.Unmarshal(raw, &held); err != nil {
		return nil, fmt.Errorf("it is no object")
	}

	names := make([]string, 0, len(fields))
	for _, f := range fields {
		names = append(names, f.Name)
	}

	slices.Sort(names)

	for _, name := range slices.Sorted(maps.Keys(held)) {
		if len(names) == 0 {
			return nil, fmt.Errorf("no field has the name %q, there are no fields", name)
		}

		if !slices.Contains(names, name) {
			return nil, fmt.Errorf("no field has the name %q, the fields are %s", name, strings.Join(names, ", "))
		}
	}

	return held, nil
}

func (v values) field(held map[string]json.RawMessage, f wire.Field, to controllers.Shape) (string, error) {
	raw, given := held[f.Name]

	if !given && !v.defaults && f.Shape.Kind != controllers.Optional {
		return "", fmt.Errorf("the field %q has no value", f.Name)
	}

	literal, err := v.typed(raw, f.Shape, to)
	if err != nil {
		return "", fmt.Errorf("%s: %w", f.Name, err)
	}

	return literal, nil
}

func (v values) record(held map[string]json.RawMessage, fields []wire.Field, typeName string, renames map[string]string) (string, error) {
	t, _ := v.program.spec.Type(typeName)

	paired, err := wire.Pairs(fields, t, renames)
	if err != nil {
		return "", err
	}

	assignments := make([]wire.Assignment, 0, len(t.Fields))

	for _, f := range t.Fields {
		from, carried := paired[f.Name]
		if !carried {
			assignments = append(assignments, wire.Assignment{Ident: f.Ident, Code: v.empty(f.Shape)})

			continue
		}

		literal, err := v.field(held, from, f.Shape)
		if err != nil {
			return "", err
		}

		assignments = append(assignments, wire.Assignment{Ident: f.Ident, Code: literal})
	}

	return wire.Literal(v.program.typePath(typeName), assignments), nil
}

func (v values) typed(raw json.RawMessage, from wire.Shape, to controllers.Shape) (string, error) {
	isNull := string(raw) == "null"

	if to.Kind == controllers.Optional {
		item := from
		item.Missing = false

		if from.Kind == controllers.Optional {
			item = *from.Item
		}

		if len(raw) == 0 || isNull && item.Kind != controllers.Optional {
			return "None", nil
		}

		literal, err := v.typed(raw, item, *to.Item)

		return "Some(" + literal + ")", err
	}

	if isNull {
		return "", fmt.Errorf("it is null, and the document allows no null here")
	}

	if len(raw) == 0 {
		if from.Missing {
			return "", refusedByTheDriver{"the message is missing"}
		}

		raw = defaultOf(from.Kind)
	}

	switch to.Kind {
	case controllers.Named:
		return v.named(raw, from, to)
	case controllers.List:
		return listOf(raw, func(item json.RawMessage) (string, error) { return v.typed(item, *from.Item, *to.Item) })
	case controllers.Map:
		return mapOf(raw, func(item json.RawMessage) (string, error) { return v.typed(item, *from.Item, *to.Item) })
	case controllers.Integer:
		literal, err := scalarOf(raw, from)
		if _, fault := strconv.ParseInt(literal, 10, bitsOfAnInteger); err == nil && fault != nil {
			return "", refusedByTheDriver{"the number is out of range"}
		}

		return literal, err
	case controllers.Number:
		literal, err := scalarOf(raw, from)
		if from.Scalar != "" {
			literal = "f64::from(" + literal + from.Scalar + ")"
		}

		return literal, err
	default:
		return scalarOf(raw, from)
	}
}

func (v values) named(raw json.RawMessage, from wire.Shape, to controllers.Shape) (string, error) {
	t, _ := v.program.spec.Type(to.Type)

	if !t.IsEnum() {
		fields := v.messages[from.Type].Fields

		held, err := fieldsHeld(raw, fields)
		if err != nil {
			return "", err
		}

		return v.record(held, fields, to.Type, nil)
	}

	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return "", fmt.Errorf("it is no string")
	}

	if !slices.Contains(t.Values, text) {
		return "", refusedByTheDriver{"the value is not one of " + strings.Join(t.Values, ", ")}
	}

	return v.program.typePath(t.Name) + "::" + rustname.Pascal(text), nil
}

func (v values) empty(shape controllers.Shape) string {
	switch shape.Kind {
	case controllers.Integer:
		return "0"
	case controllers.Number:
		return "0.0"
	case controllers.Boolean:
		return "false"
	case controllers.Bytes, controllers.List:
		return "vec![]"
	case controllers.Map:
		return "std::collections::BTreeMap::new()"
	case controllers.Optional:
		return "None"
	case controllers.Named:
		t, _ := v.program.spec.Type(shape.Type)
		if t.IsEnum() {
			return v.program.typePath(t.Name) + "::" + rustname.Pascal(t.Values[0])
		}

		assignments := make([]wire.Assignment, 0, len(t.Fields))
		for _, f := range t.Fields {
			assignments = append(assignments, wire.Assignment{Ident: f.Ident, Code: v.empty(f.Shape)})
		}

		return wire.Literal(v.program.typePath(t.Name), assignments)
	default:
		return "String::new()"
	}
}

func (v values) reply(raw json.RawMessage, call wire.BoundCall, message string) (string, error) {
	answer := call.Method.Answer
	if call.Method.Stream != "" {
		answer = &controllers.Shape{Kind: controllers.Named, Type: call.Method.Stream}
	}

	fields := v.messages[message].Fields

	held, err := fieldsHeld(raw, fields)
	if err != nil {
		return "", err
	}

	switch {
	case answer == nil:
		return "()", nil
	case len(fields) == 0:
		return v.empty(*answer), nil
	case answer.Kind == controllers.List:
		return v.field(held, fields[0], *answer)
	default:
		return v.record(held, fields, answer.Type, call.Reply)
	}
}

func (v values) message(raw json.RawMessage, name string) (string, error) {
	m := v.messages[name]

	held, err := fieldsHeld(raw, m.Fields)
	if err != nil {
		return "", err
	}

	assignments := make([]wire.Assignment, 0, len(m.Fields))

	for _, f := range m.Fields {
		literal, err := v.sent(held[f.Name], f.Shape)
		if err != nil {
			return "", fmt.Errorf("%s: %w", f.Name, err)
		}

		assignments = append(assignments, wire.Assignment{Ident: f.Ident, Code: literal})
	}

	return wire.Literal(m.Rust, assignments), nil
}

func (v values) sent(raw json.RawMessage, shape wire.Shape) (string, error) {
	switch {
	case shape.Missing && (len(raw) == 0 || string(raw) == "null"):
		return "None", nil
	case string(raw) == "null":
		return "", fmt.Errorf("it is null, and the document allows no null here")
	case len(raw) == 0:
		raw = defaultOf(shape.Kind)
	}

	switch shape.Kind {
	case controllers.List:
		return listOf(raw, func(item json.RawMessage) (string, error) { return v.sent(item, *shape.Item) })
	case controllers.Named:
		literal, err := v.message(raw, shape.Type)
		if shape.Missing {
			literal = "Some(" + literal + ")"
		}

		return literal, err
	default:
		return scalarOf(raw, shape)
	}
}

func defaultOf(kind controllers.Kind) json.RawMessage {
	switch kind {
	case controllers.Integer, controllers.Number:
		return json.RawMessage("0")
	case controllers.Boolean:
		return json.RawMessage("false")
	case controllers.List:
		return json.RawMessage("[]")
	default:
		return json.RawMessage(`""`)
	}
}

func listOf(raw json.RawMessage, literalOf func(json.RawMessage) (string, error)) (string, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return "", fmt.Errorf("it is no list")
	}

	literals := make([]string, 0, len(items))

	for i, item := range items {
		literal, err := literalOf(item)
		if err != nil {
			return "", fmt.Errorf("entry %d: %w", i+1, err)
		}

		literals = append(literals, literal)
	}

	return "vec![" + strings.Join(literals, ", ") + "]", nil
}

func mapOf(raw json.RawMessage, literalOf func(json.RawMessage) (string, error)) (string, error) {
	var items map[string]json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return "", fmt.Errorf("it is no object")
	}

	literals := make([]string, 0, len(items))

	for _, key := range slices.Sorted(maps.Keys(items)) {
		literal, err := literalOf(items[key])
		if err != nil {
			return "", fmt.Errorf("%s: %w", key, err)
		}

		literals = append(literals, "("+configgen.Quote(key)+".to_string(), "+literal+")")
	}

	return "std::collections::BTreeMap::from([" + strings.Join(literals, ", ") + "])", nil
}

func scalarOf(raw json.RawMessage, shape wire.Shape) (string, error) {
	switch shape.Kind {
	case controllers.Boolean:
		var truth bool
		if err := json.Unmarshal(raw, &truth); err != nil {
			return "", fmt.Errorf("it is no boolean")
		}

		return strconv.FormatBool(truth), nil
	case controllers.Integer:
		return integerOf(raw, shape.Scalar)
	case controllers.Number:
		var number float64
		if err := json.Unmarshal(raw, &number); err != nil {
			return "", fmt.Errorf("it is no number")
		}

		literal := strconv.FormatFloat(number, 'g', -1, bitsOfAnInteger)
		if !strings.ContainsAny(literal, ".e") {
			literal += ".0"
		}

		return literal, nil
	case controllers.Bytes:
		var held []byte
		if err := json.Unmarshal(raw, &held); err != nil {
			return "", fmt.Errorf("it holds no bytes in base64")
		}

		literals := make([]string, 0, len(held))
		for _, b := range held {
			literals = append(literals, strconv.Itoa(int(b)))
		}

		return "vec![" + strings.Join(literals, ", ") + "]", nil
	default:
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return "", fmt.Errorf("it is no string")
		}

		return configgen.Quote(text) + ".to_string()", nil
	}
}

func integerOf(raw json.RawMessage, scalar string) (string, error) {
	if scalar == "" {
		scalar = "i64"
	}

	number, whole := new(big.Int).SetString(string(raw), 10)
	if !whole {
		return "", fmt.Errorf("it is no integer")
	}

	size, _ := strconv.Atoi(scalar[1:])

	_, fault := strconv.ParseInt(number.String(), 10, size)
	if strings.HasPrefix(scalar, "u") {
		_, fault = strconv.ParseUint(number.String(), 10, size)
	}

	if fault != nil {
		return "", fmt.Errorf("it does not fit into %s", scalar)
	}

	return number.String(), nil
}
