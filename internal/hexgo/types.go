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

package hexgo

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/crateports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
)

type typeView struct {
	Name        string
	Fields      []typeField
	Values      []enumValue
	HidesAField bool
	StoredFrom  string
}

type typeField struct {
	Name   string
	Type   string
	Secret bool
	Hidden bool
}

type enumValue struct {
	Name string
	Text string
}

type errorView struct {
	Function  string
	Fields    string
	Format    string
	Arguments []string
	Shown     []string
}

func (w *writer) addTypes() error {
	view := map[string]any{"Header": header, "Package": w.typesPackage()}
	places := map[string]string{
		"Error":   "the type of every declared error",
		"TypeOf":  "the function that returns the type of an error",
		"ErrorOf": "the function that returns the declared error",
	}
	types := []typeView{}

	take := func(name, owner string) error {
		if other, taken := places[name]; taken {
			return fmt.Errorf("types: %s gets the Go name %s, and %s has the same name, rename one of them", owner, name, other)
		}

		places[name] = owner

		return nil
	}

	for _, schema := range w.functions.DocumentTypes() {
		if err := take(schema.Name, "the schema "+schema.Name+" of the OpenAPI document"); err != nil {
			return err
		}
	}

	storedFrom := w.addStoredTypes()
	declaredTypes := w.spec.Types

	if w.spec.Login != nil {
		subject := controllers.Type{Name: controllers.SubjectType}
		for _, field := range crateports.SubjectFields() {
			subject.Fields = append(subject.Fields, controllers.Field{Name: field.Name, Shape: controllers.Shape{Kind: controllers.String}})
		}

		declaredTypes = append(slices.Clone(declaredTypes), subject)
	}

	for _, declared := range declaredTypes {
		if err := take(declared.Name, "the type "+declared.Name); err != nil {
			return err
		}

		t := typeView{Name: declared.Name, HidesAField: declared.HidesAField(), StoredFrom: storedFrom[declared.Name]}
		if t.StoredFrom != "" {
			if err := take(declared.Name+"Of", "the function that makes "+declared.Name); err != nil {
				return err
			}
		}

		for _, field := range declared.Fields {
			t.Fields = append(t.Fields, typeField{Name: goname.Exported(field.Name), Type: field.Shape.Go(""), Secret: field.Secret, Hidden: field.IsHidden()})
		}

		if t.HidesAField {
			if err := refuseAFieldThatHidesFormat(t.Fields); err != nil {
				return fmt.Errorf("types: %s: %w", declared.Name, err)
			}
		}

		for _, value := range declared.Values {
			name := declared.Name + goname.Exported(value)
			if err := take(name, fmt.Sprintf("the value %q of %s", value, declared.Name)); err != nil {
				return err
			}

			t.Values = append(t.Values, enumValue{Name: name, Text: value})
		}

		types = append(types, t)
	}

	view["Types"] = types

	if len(types) > 0 {
		if err := w.render(path.Join(w.typesPlace(), filePrefix+"types.go"), "types.go.tmpl", view); err != nil {
			return err
		}
	}

	declared := []errorView{}

	for _, e := range w.spec.Errors {
		if err := take("New"+goname.Exported(e.Name), "the error "+e.Name); err != nil {
			return err
		}

		declared = append(declared, w.viewOfError(e))
	}

	view["Errors"], view["AnswersErrors"] = declared, w.spec.AnswersErrors
	view["InternalServerError"], view["ServiceUnavailable"] = w.fieldsOf(controllers.InternalServerError), w.fieldsOf(controllers.ServiceUnavailable)
	view["TitleOfAnInternalServerError"] = controllers.InternalServerError.Title
	view["Texts"] = w.packageOf("internal/util/texts")

	return w.render(path.Join(w.typesPlace(), filePrefix+"errors.go"), "errors.go.tmpl", view)
}

func refuseAFieldThatHidesFormat(fields []typeField) error {
	if slices.ContainsFunc(fields, func(f typeField) bool { return f.Name == "Format" }) {
		return fmt.Errorf("a field gets the Go name Format, and the generated method Format hides the secrets and the personal data, choose another name")
	}

	return nil
}

func (w *writer) fieldsOf(e controllers.StandardError) string {
	if !w.spec.AnswersErrors {
		return fmt.Sprintf("Type: %q", e.Name)
	}

	return fmt.Sprintf("Type: %q, IsStandard: true, HTTPStatus: %d, Title: %q", e.Name, e.HTTPStatus, e.Title)
}

func (w *writer) viewOfError(declared controllers.DeclaredError) errorView {
	view := errorView{Function: "New" + goname.Exported(declared.Name), Fields: fmt.Sprintf("Type: %q", declared.Name)}
	values := []string{}

	for _, value := range declared.Values() {
		argument := goname.Argument(value)
		view.Arguments = append(view.Arguments, argument)
		values = append(values, fmt.Sprintf("%q: fmt.Sprint(%s)", value, argument))
	}

	if w.spec.AnswersErrors {
		view.Fields += fmt.Sprintf(", HTTPStatus: %d, Title: %q", declared.HTTPStatus, controllers.TitleOf(declared.Name))

		if declared.RetryAfter > 0 {
			view.Fields += fmt.Sprintf(", RetryAfter: %d", declared.RetryAfter)
		}

		if len(values) > 0 {
			view.Fields += ", Values: map[string]string{" + strings.Join(values, ", ") + "}"
		}
	}

	format, shown := declared.GoFormat()
	view.Format = format

	for _, value := range shown {
		view.Shown = append(view.Shown, goname.Argument(value))
	}

	return view
}
