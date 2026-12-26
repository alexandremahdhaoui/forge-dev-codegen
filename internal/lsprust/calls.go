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

package lsprust

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	wireModule = "zz_generated_wire"
	unsigned   = "usize"

	MatchEvent      = "match"
	LintEvent       = "lint"
	LintOnSaveEvent = "lintOnSave"
	NamesEvent      = "names"

	findings = "Findings"
	names    = "Names"
)

type event struct {
	name     string
	function string
	answer   string
	message  string
}

var (
	events = []event{
		{name: MatchEvent, function: "kind"},
		{name: LintEvent, function: "check", answer: "Finding", message: findings},
		{name: LintOnSaveEvent, function: "check_on_save", answer: "Finding", message: findings},
		{name: NamesEvent, function: "names", answer: "Name", message: names},
	}

	action = event{answer: "Target"}

	text  = wire.Shape{Kind: controllers.String}
	place = []wire.Field{number("line"), number("column"), number("endColumn")}

	severity = wire.Field{
		Name:         "severity",
		Ident:        "severity",
		Shape:        wire.Shape{Kind: controllers.String, Values: []string{"error", "warning", "info"}},
		WithoutField: `"error".to_string()`,
	}

	document = []wire.Source{
		{Field: word("path"), Place: "the path of the document", Expr: "document.path.clone()"},
		{Field: word("text"), Place: "the text of the document", Expr: "document.text.clone()"},
	}
)

func (e event) needs() controllers.Shape {
	one := controllers.Shape{Kind: controllers.Named, Type: e.answer}

	switch {
	case e.answer == "":
		return controllers.Shape{Kind: controllers.Boolean}
	case e.message == "":
		return one
	default:
		return controllers.Shape{Kind: controllers.List, Item: &one}
	}
}

type eventView struct {
	Function string
	Answer   string
	Message  string
	Calls    []callView
}

type actionView struct {
	callView

	Name        string
	Description string
}

type callView struct {
	Kind   string
	Call   string
	Answer string
}

func word(name string) wire.Field { return field(name, text) }

func number(name string) wire.Field {
	return field(name, wire.Shape{Kind: controllers.Integer, Scalar: unsigned})
}

func field(name string, shape wire.Shape) wire.Field {
	return wire.Field{Name: name, Ident: rustname.Snake(name), Shape: shape}
}

func messagesIn(module string) map[string]wire.Message {
	messages := map[string]wire.Message{}

	add := func(name string, fields ...wire.Field) {
		messages[name] = wire.Message{Name: name, Rust: module + "::" + name, Fields: fields}
	}

	add("Finding", slices.Concat([]wire.Field{word("path")}, place, []wire.Field{word("rule"), word("message"), severity})...)
	add("Name", slices.Concat([]wire.Field{word("set"), word("name"), word("path")}, place)...)
	add("Target", slices.Concat([]wire.Field{word("path")}, place)...)

	for _, e := range events {
		if e.answer == "" {
			continue
		}

		add(e.message, field("entries", wire.Shape{Kind: controllers.List, Item: &wire.Shape{Kind: controllers.Named, Type: e.answer}}))
	}

	return messages
}

func eventsOf(s spec, program controllers.Spec, converter *wire.Converter) ([]eventView, []string, error) {
	called := []string{}
	views := []eventView{}
	mistakes := []error{}

	for _, e := range events {
		view := eventView{Function: e.function, Answer: e.answer, Message: e.message}

		for _, name := range s.names() {
			method, given := s.Documents[name].Calls[e.name]
			if !given {
				continue
			}

			call, err := callOf(e, method, program, converter)
			if err != nil {
				wrong := fmt.Errorf("reading lsp.yaml: documents.%s.calls.%s: %w", name, e.name, err)
				mistakes = append(mistakes, refusal.At(wrong, "documents", name, "calls", e.name))
			}

			call.Kind = name
			view.Calls = append(view.Calls, call)
			called = append(called, method)
		}

		if len(view.Calls) > 0 {
			views = append(views, view)
		}
	}

	return views, called, errors.Join(mistakes...)
}

func actionsOf(s spec, program controllers.Spec, converter *wire.Converter) ([]actionView, []string, error) {
	called := []string{}
	views := []actionView{}
	mistakes := []error{}

	for _, kind := range s.names() {
		actions := s.Documents[kind].Actions

		for _, name := range slices.Sorted(maps.Keys(actions)) {
			call, err := callOf(action, actions[name].Calls, program, converter)
			if err != nil {
				wrong := fmt.Errorf("reading lsp.yaml: documents.%s.actions.%s.calls: %w", kind, name, err)
				mistakes = append(mistakes, refusal.At(wrong, "documents", kind, "actions", name, "calls"))
			}

			call.Kind = kind
			views = append(views, actionView{callView: call, Name: name, Description: actions[name].Description})
			called = append(called, actions[name].Calls)
		}
	}

	return views, called, errors.Join(mistakes...)
}

func checkEvents(owner string, calls map[string]string) error {
	known := make([]string, 0, len(events))
	for _, e := range events {
		known = append(known, e.name)
	}

	mistakes := []error{}

	for _, name := range slices.Sorted(maps.Keys(calls)) {
		if !slices.Contains(known, name) {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("%s.calls names the unknown event %s, the events are %s", owner, name, strings.Join(known, ", ")), name))
		}
	}

	return errors.Join(mistakes...)
}

func callOf(e event, name string, program controllers.Spec, converter *wire.Converter) (callView, error) {
	controller, method, err := program.Call(name)
	if err != nil {
		return callView{}, err
	}

	if err := checkForm(e, name, method); err != nil {
		return callView{}, err
	}

	input, _ := program.Type(method.Input)
	if err := checkFields(input, fieldsOf(document)); err != nil {
		return callView{}, err
	}

	fault := func(string) string { return `|cause| format!("reading the answer of ` + name + `: {cause}")` }

	argument, err := converter.Argument(document, wire.BoundCall{Controller: controller, Method: method}, fault)
	if err != nil {
		return callView{}, err
	}

	call := callView{Call: fmt.Sprintf("self.%s.%s(%s)", rustname.Snake(controller.Name+"Controller"), method.Ident, argument)}
	if e.answer == "" {
		return call, nil
	}

	item := method.Answer
	if item.Kind == controllers.List {
		item = item.Item
	}

	answer, _ := program.Type(item.Type)
	if err := checkFields(answer, converter.Messages[e.answer].Fields); err != nil {
		return callView{}, err
	}

	if e.message == findings {
		if err := checkSeverity(answer, program); err != nil {
			return callView{}, err
		}
	}

	call.Answer, err = converter.Answer("answer", *method.Answer, nil, cmp.Or(e.message, e.answer), fault)

	return call, err
}

func checkForm(e event, name string, method controllers.Method) error {
	switch {
	case method.Changes:
		return fmt.Errorf("%s changes something, and only a command can show the changes and ask", name)
	case method.Subject:
		return fmt.Errorf("%s needs a subject, and an editor carries no ticket", name)
	case method.Stream != "":
		return fmt.Errorf("%s gives a stream, and the event needs the answer %s", name, e.needs())
	case method.Input == "":
		return fmt.Errorf("%s takes no input, and the event hands over a document with path and text", name)
	case method.Answer == nil:
		return fmt.Errorf("%s has no answer, and the event needs the answer %s", name, e.needs())
	case method.Answer.Kind != e.needs().Kind:
		return fmt.Errorf("%s answers %s, and the event needs the answer %s", name, method.Answer, e.needs())
	default:
		return nil
	}
}

func fieldsOf(sources []wire.Source) []wire.Field {
	fields := make([]wire.Field, 0, len(sources))
	for _, source := range sources {
		fields = append(fields, source.Field)
	}

	return fields
}

func checkSeverity(t controllers.Type, program controllers.Spec) error {
	if slices.ContainsFunc(t.Fields, func(f controllers.Field) bool { return f.Name == severity.Name }) {
		return nil
	}

	for _, f := range t.Fields {
		shape := f.Shape
		if shape.Kind == controllers.Optional {
			shape = *shape.Item
		}

		named, _ := program.Type(shape.Type)
		if named.IsEnum() && !slices.ContainsFunc(named.Values, func(word string) bool { return !slices.Contains(severity.Shape.Values, word) }) {
			return fmt.Errorf("type %q: unknown field %q of type %s, did you mean %q?", t.Name, f.Name, named.Name, severity.Name)
		}
	}

	return nil
}

func checkFields(t controllers.Type, needed []wire.Field) error {
	missing := ""

	for _, f := range needed {
		if f.WithoutField == "" && !slices.ContainsFunc(t.Fields, func(own controllers.Field) bool { return own.Ident == f.Ident }) {
			missing += "\n    " + f.Name + ": " + f.Shape.String()
		}
	}

	if missing == "" {
		return nil
	}

	return fmt.Errorf("the type %s has not every field that the editor needs, add these lines below types in %s:\n  %s:%s", t.Name, controllers.File, t.Name, missing)
}
