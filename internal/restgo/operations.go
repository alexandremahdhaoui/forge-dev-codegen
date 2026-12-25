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

package restgo

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restapi"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/taxonomy"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
)

type view struct {
	Header      string
	Module      string
	Package     string
	Types       string
	Controllers []controllerView
	Operations  []operationView
	Bodies      []bodyView
	Readers     []readerView
	Writers     []writerView
	Kinds       []taxonomy.Member
	Runtime     taxonomy.Member
	Imports     []string

	WritesValues bool
}

func (v view) ReadsFields() bool {
	return slices.ContainsFunc(v.Operations, func(op operationView) bool { return len(op.Reads) > 0 })
}

func (v view) UsesTypes() bool {
	return slices.ContainsFunc(v.Operations, func(op operationView) bool { return op.Input != "" || op.HasAnswer })
}

type controllerView struct {
	Var     string
	Package string
}

type operationView struct {
	Method     string
	Path       string
	Status     int
	Invalid    int
	Parameters []parameterView
	Body       string
	Input      string
	Reads      []string
	Call       string
	Answer     string
	Event      string
	HasAnswer  bool

	controller string
}

type parameterView struct {
	Name       string
	IsInPath   bool
	IsRequired bool
	Shape      string
}

type bodyView struct {
	Name       string
	Properties []propertyView
}

type propertyView struct {
	Name       string
	IsRequired bool
	Shape      string
}

type readerView struct {
	Name   string
	Type   string
	Fields []string
}

type writerView struct {
	Name     string
	Type     string
	Fields   []writtenField
	Optional []writtenField
}

type writtenField struct {
	JSON  string
	Name  string
	Value string
}

type writer struct {
	spec       *restapi.Spec
	program    controllers.Spec
	types      string
	messages   map[string]wire.Message
	fields     map[string][]restapi.Field
	converter  *wire.Converter
	operations []operationView
	bodies     map[string]bodyView
	readers    map[string]readerView
	writers    map[string]writerView

	writesValues bool
}

func newWriter(spec *restapi.Spec, program controllers.Spec, types string) *writer {
	messages := spec.Messages()

	return &writer{
		spec: spec, program: program, types: types, messages: messages, fields: spec.FieldsByType(), converter: wire.For(program, messages),
		bodies: map[string]bodyView{}, readers: map[string]readerView{}, writers: map[string]writerView{},
	}
}

func (w *writer) view(module, cell string) view {
	v := view{
		Header: header, Module: module, Package: cell, Types: w.types, Operations: w.operations,
		Kinds: taxonomy.Detailed(""), Runtime: taxonomy.Runtime(""),
		Bodies: valuesOf(w.bodies), Readers: valuesOf(w.readers), Writers: valuesOf(w.writers), WritesValues: w.writesValues,
	}

	called := map[string]bool{}
	for _, op := range w.operations {
		called[op.controller] = true
	}

	for _, name := range slices.Sorted(maps.Keys(called)) {
		c := controllerView{Var: varOf(name), Package: goname.Word(name) + "controller"}
		v.Controllers = append(v.Controllers, c)
		v.Imports = append(v.Imports, module+"/internal/controller/"+c.Package)
	}

	return v
}

func varOf(controller string) string { return goname.Unexported(controller) + "Controller" }

func valuesOf[T any](byName map[string]T) []T {
	values := make([]T, 0, len(byName))
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		values = append(values, byName[name])
	}

	return values
}

func (w *writer) addOperations(bound map[string]wire.BoundCall) error {
	mistakes := []error{}

	for _, op := range w.spec.Operations {
		call := bound[op.ID]

		if op.Auth {
			mistakes = append(mistakes, refusal.In(refusal.OpenAPI, fmt.Errorf("operation %s uses x-auth, but rest-go does not support login yet", op.ID), append(op.Place(), "x-auth")...))

			continue
		}

		view, err := w.operation(op, call)
		if err != nil {
			mistakes = append(mistakes, wire.InLayout(fmt.Errorf("operation %s calls %s.%s: %w", op.ID, call.Controller.Name, call.Method.Name, err), "calls", op.ID))
		}

		w.operations = append(w.operations, view)
	}

	slices.SortStableFunc(w.operations, func(a, b operationView) int { return morePrecise(a.Path, b.Path) })

	return errors.Join(mistakes...)
}

func morePrecise(a, b string) int {
	partsOfA, partsOfB := strings.Split(a, "/"), strings.Split(b, "/")

	for i := range min(len(partsOfA), len(partsOfB)) {
		if order := cmp.Compare(strings.Count(partsOfA[i], "{"), strings.Count(partsOfB[i], "{")); order != 0 {
			return order
		}
	}

	return 0
}

func (w *writer) operation(op restapi.Operation, call wire.BoundCall) (operationView, error) {
	if err := op.CheckCall(call); err != nil {
		return operationView{}, err
	}

	v := operationView{
		Method: op.Method, Path: op.Path, Status: op.Status, Invalid: op.InvalidStatus, HasAnswer: op.Response != "",
		Call: varOf(call.Controller.Name) + "." + goname.Exported(call.Method.Name), controller: call.Controller.Name,
	}

	for _, p := range op.Params {
		v.Parameters = append(v.Parameters, parameterView{Name: p.Name, IsInPath: true, IsRequired: true, Shape: shapeOf(restapi.FieldType{Kind: p.Kind, Bounds: p.Bounds})})
	}

	for _, q := range op.Query {
		v.Parameters = append(v.Parameters, parameterView{Name: q.Name, IsRequired: q.Required, Shape: shapeOf(restapi.FieldType{Kind: q.Kind, Bounds: q.Bounds})})
	}

	if op.Body != "" {
		v.Body = op.Body
		w.needBody(op.Body)
	}

	if err := w.readInput(&v, op, call); err != nil {
		return v, err
	}

	return v, w.writeAnswer(&v, op, call)
}

func (w *writer) readInput(v *operationView, op restapi.Operation, call wire.BoundCall) error {
	sources, err := w.spec.Sources(op, func(what, _ string) string {
		if what == restapi.InBody {
			return "given.body"
		}

		return "given.parameters"
	})
	if err != nil {
		return err
	}

	if _, err := w.converter.Argument(sources, call, func(string) string { return "" }); err != nil || call.Method.Input == "" {
		return err
	}

	fields := make([]wire.Field, 0, len(sources))
	for _, source := range sources {
		fields = append(fields, source.Field)
	}

	input, _ := w.program.Type(call.Method.Input)

	from, err := wire.Pairs(fields, input, call.Request)
	if err != nil {
		return err
	}

	v.Input = w.types + "." + call.Method.Input

	for _, f := range input.Fields {
		at := slices.IndexFunc(sources, func(s wire.Source) bool { return s.Name == from[f.Name].Name })
		v.Reads = append(v.Reads, fmt.Sprintf("read(%s, %s, %s, &input.%s)", sources[at].Expr, configgen.Quote(sources[at].Name), w.reader(sources[at].Shape, f.Shape), goname.Exported(f.Name)))
	}

	return nil
}

func (w *writer) reader(outside wire.Shape, own controllers.Shape) string {
	switch own.Kind {
	case controllers.Optional:
		if own.Item.Kind == controllers.Optional {
			return "present(" + w.reader(*outside.Item, *own.Item) + ")"
		}

		return "optional(" + w.reader(*outside.Item, *own.Item) + ")"
	case controllers.List:
		return "listOf(" + w.reader(*outside.Item, *own.Item) + ")"
	case controllers.Map:
		return "mapOf(" + w.reader(*outside.Item, *own.Item) + ")"
	case controllers.Named:
		return w.readerOfAType(outside.Type, own.Type)
	default:
		return "plain[" + own.Go("") + "]"
	}
}

func (w *writer) readerOfAType(message, name string) string {
	declared, _ := w.program.Type(name)

	if declared.IsEnum() {
		values := []string{}
		for _, value := range declared.Values {
			values = append(values, w.types+"."+name+goname.Exported(value))
		}

		return "oneOf(" + strings.Join(values, ", ") + ")"
	}

	function := "read" + goname.Exported(message) + "As" + name
	if _, known := w.readers[function]; known {
		return function
	}

	reader := readerView{Name: function, Type: w.types + "." + name}
	w.readers[function] = reader

	from, _ := wire.Pairs(w.messages[message].Fields, declared, nil)
	for _, f := range declared.Fields {
		source := from[f.Name]
		reader.Fields = append(reader.Fields, fmt.Sprintf("read(fields, %s, %s, &made.%s)", configgen.Quote(source.Name), w.reader(source.Shape, f.Shape), goname.Exported(f.Name)))
	}

	w.readers[function] = reader

	return function
}

func (w *writer) writeAnswer(v *operationView, op restapi.Operation, call wire.BoundCall) error {
	if op.Response == "" {
		return nil
	}

	shape := controllers.Shape{Kind: controllers.Named, Type: call.Method.Stream}
	if op.Stream {
		v.Event = w.types + "." + call.Method.Stream
	} else {
		shape = *call.Method.Answer
	}

	if _, err := w.converter.Answer("answer", shape, call.Reply, op.Response, func(string) string { return "" }); err != nil {
		return err
	}

	switch {
	case shape.Kind == controllers.List:
		field := w.messages[op.Response].Fields[0]
		v.Answer = "map[string]any{" + configgen.Quote(field.Name) + ": " + w.written("answer", field.Shape, shape) + "}"
	case len(call.Reply) > 0:
		function := "write" + goname.Exported(op.ID)
		w.addWriter(function, op.Response, shape.Type, call.Reply)
		v.Answer = function + "(answer)"
	default:
		v.Answer = w.writtenType(op.Response, shape.Type) + "(answer)"
	}

	return nil
}

func (w *writer) written(value string, outside wire.Shape, own controllers.Shape) string {
	inside := func(function string) string {
		w.writesValues = true

		return "jsonvalues." + function + "(" + value + ", func(value " + own.Item.Go(w.types+".") + ") any { return " + w.written("value", *outside.Item, *own.Item) + " })"
	}

	switch own.Kind {
	case controllers.Optional:
		return inside("WriteOptional")
	case controllers.List:
		return inside("WriteList")
	case controllers.Map:
		return inside("WriteMap")
	case controllers.Number:
		return "number(" + value + ")"
	case controllers.Named:
		if declared, _ := w.program.Type(own.Type); !declared.IsEnum() {
			return w.writtenType(outside.Type, own.Type) + "(" + value + ")"
		}
	}

	return value
}

func (w *writer) writtenType(message, name string) string {
	function := "write" + name + "As" + goname.Exported(message)
	if _, known := w.writers[function]; !known {
		w.addWriter(function, message, name, nil)
	}

	return function
}

func (w *writer) addWriter(function, message, name string, renames map[string]string) {
	written := writerView{Name: function, Type: w.types + "." + name}
	w.writers[function] = written
	declared, _ := w.program.Type(name)
	targets, _ := wire.Pairs(w.messages[message].Fields, declared, renames)

	for _, target := range w.fields[message] {
		for _, f := range declared.Fields {
			outside, isPaired := targets[f.Name]
			if !isPaired || outside.Name != target.Name {
				continue
			}

			field := writtenField{JSON: target.Name, Name: "value." + goname.Exported(f.Name)}

			if target.Optional {
				field.Value = w.written("*"+field.Name, *outside.Shape.Item, *f.Shape.Item)
				written.Optional = append(written.Optional, field)
			} else {
				field.Value = w.written(field.Name, outside.Shape, f.Shape)
				written.Fields = append(written.Fields, field)
			}
		}
	}

	w.writers[function] = written
}

func (w *writer) needBody(name string) {
	if _, known := w.bodies[name]; known {
		return
	}

	body := bodyView{Name: name}
	w.bodies[name] = body

	for _, f := range w.fields[name] {
		held := f.Type
		held.Nullable = held.Nullable || f.Optional
		body.Properties = append(body.Properties, propertyView{Name: f.Name, IsRequired: !f.Optional, Shape: shapeOf(held)})

		for inner := &held; inner != nil; inner = inner.Item {
			if inner.Kind == "ref" {
				w.needBody(inner.Ref)
			}
		}
	}

	w.bodies[name] = body
}
