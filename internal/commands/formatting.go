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

package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const formattingKey = "formatting"

var kindsWithOneValue = []controllers.Kind{controllers.Boolean, controllers.Integer, controllers.Number, controllers.String}

func KeyOfTheFormat(f cellmanifest.Formatting) configgen.Key {
	return configgen.Key{Name: cellmanifest.OutputFlag, Flag: cellmanifest.OutputFlag, Type: configgen.TypeEnum, Values: f.Formats, Default: f.Default}
}

func (d document) formats() bool {
	for _, declared := range d.Commands {
		var c declaredCommand
		if err := declared.Decode(&c); err == nil && c.Formatting != nil {
			return true
		}
	}

	return false
}

func refuseTheNameOfTheFlag(program controllers.Spec) error {
	if _, taken := program.Settings.Properties[cellmanifest.OutputFlag]; !taken {
		return nil
	}

	err := fmt.Errorf("the setting %s of %s has the name of the flag --%s, which the generator adds to every command with formatting, rename the setting",
		cellmanifest.OutputFlag, controllers.File, cellmanifest.OutputFlag)

	return refusal.In(refusal.Controllers, err, "settings", cellmanifest.OutputFlag)
}

func (c *Command) bindFormatting(raw json.RawMessage, program controllers.Spec) error {
	formatting, err := readFormatting(raw)
	if err != nil {
		return err
	}

	switch {
	case c.Print != "":
		return errors.New("it carries print and formatting, print writes one fixed line and formatting lets the user choose, keep one of them")
	case c.ExitCode > 0:
		return errors.New("it carries exitCodeWhenPrinted and formatting, and a format such as json prints an empty list too, so remove exitCodeWhenPrinted")
	case c.Method.Answer == nil:
		return fmt.Errorf("it carries formatting, and %s answers nothing", c.Calls)
	}

	item := itemOf(program, *c.Method.Answer)
	places := []error{}

	for i, column := range formatting.Columns {
		places = append(places, refusal.At(checkPlace(item, column, program), "columns", i, "value"))
	}

	wrongPlace := errors.Join(places...)
	if wrongPlace == nil {
		wrongPlace = checkName(item, formatting, program)
	}

	selection := refusal.At(c.checkSelection(formatting, program), "selectedBy")
	if err := errors.Join(checkTable(item, formatting, program), wrongPlace, selection); err != nil {
		return err
	}

	if c.Formatted, err = typesBelow(item, program, nil); err != nil {
		return err
	}

	slices.SortFunc(c.Formatted, func(a, b controllers.Type) int { return strings.Compare(a.Name, b.Name) })
	c.Formatting = &formatting

	return nil
}

type declaredFormatting struct {
	Default string            `json:"default"`
	Formats []string          `json:"formats"`
	Columns []configgen.Entry `json:"columns"`

	SelectedBy string `json:"selectedBy"`
}

func (c *Command) checkSelection(f cellmanifest.Formatting, program controllers.Spec) error {
	if f.SelectedBy == "" {
		return nil
	}

	input, _ := program.Type(c.Method.Input)
	field, _ := input.Field(f.SelectedBy)

	switch {
	case !slices.Contains(c.Arguments, f.SelectedBy):
		return fmt.Errorf("selectedBy names %q, which is no argument of the command, the arguments are %s", f.SelectedBy, listOrNone(c.Arguments))
	case field.Shape.Kind != controllers.List:
		return fmt.Errorf("selectedBy names the argument %q, which is no list, declare the argument with type: array", f.SelectedBy)
	case c.Method.Answer.Kind != controllers.List:
		return fmt.Errorf("selectedBy names %q, and %s answers one %s, so every run gives one object, remove selectedBy", f.SelectedBy, c.Calls, c.Method.Answer)
	case !slices.Contains(f.Formats, cellmanifest.FormatJSON) && !slices.Contains(f.Formats, cellmanifest.FormatYAML):
		return fmt.Errorf("selectedBy names %q, and only json and yaml can show one object without a list, add one of them to formats or remove selectedBy", f.SelectedBy)
	default:
		return nil
	}
}

func (s *spec) checkDefaultOfTheSelection(c Command) error {
	if c.Formatting == nil {
		return nil
	}

	if values, _ := s.Properties[c.Formatting.SelectedBy]["default"].([]any); len(values) > 0 {
		wrong := fmt.Errorf("selectedBy names %q, and the default of this argument holds a value, so a run without a typed value would not give every object, write default: []", c.Formatting.SelectedBy)

		return refusal.At(wrong, formattingKey, "selectedBy")
	}

	return nil
}

func (s *spec) checkShownColumns(c Command) error {
	if c.Formatting == nil {
		return nil
	}

	mistakes := []error{}

	for i, column := range c.Formatting.Columns {
		var wrong error

		switch name := column.ShownWith; {
		case name == "":
		case name == force:
			wrong = fmt.Errorf("the column %s has shownWith: force, and --force chooses no columns, declare another boolean", column.Name)
		case !slices.Contains(c.Listed, name):
			wrong = fmt.Errorf("the column %s has shownWith: %s, which is no parameter of the command, the parameters are %s", column.Name, name, listOrNone(c.Listed))
		case s.Properties[name]["type"] != "boolean":
			wrong = fmt.Errorf("the column %s has shownWith: %s, and this parameter has the type %v, only a boolean shows or hides a column", column.Name, name, s.Properties[name]["type"])
		}

		mistakes = append(mistakes, refusal.At(wrong, formattingKey, "columns", i, "shownWith"))
	}

	return errors.Join(mistakes...)
}

func listOrNone(names []string) string {
	if len(names) == 0 {
		return "none"
	}

	return strings.Join(names, ", ")
}

func readFormatting(raw json.RawMessage) (cellmanifest.Formatting, error) {
	var d declaredFormatting
	if err := configgen.Decode(raw, &d); err != nil {
		return cellmanifest.Formatting{}, fmt.Errorf("formatting: %w", err)
	}

	f := cellmanifest.Formatting{Default: d.Default, Formats: d.Formats, SelectedBy: d.SelectedBy}

	for i, entry := range d.Columns {
		var column cellmanifest.Column
		if err := entry.Decode(&column); err != nil {
			return f, refusal.At(fmt.Errorf("column %d: %w", i+1, err), "columns", i)
		}

		f.Columns = append(f.Columns, column)
	}

	known := strings.Join(cellmanifest.Formats(), ", ")

	if len(f.Formats) == 0 {
		return f, fmt.Errorf("formatting names no format, the formats are %s", known)
	}

	for i, format := range f.Formats {
		if !slices.Contains(cellmanifest.Formats(), format) {
			return f, refusal.At(fmt.Errorf("formatting names the format %q, the formats are %s", format, known), "formats", i)
		}

		if slices.Contains(f.Formats[:i], format) {
			return f, refusal.At(fmt.Errorf("formatting names the format %q twice", format), "formats", i)
		}
	}

	slices.Sort(f.Formats)

	if f.Default == "" {
		return f, fmt.Errorf("formatting names no default, write one of the formats below default, such as default: %s", exampleDefault(f.Formats))
	}

	if !slices.Contains(f.Formats, f.Default) {
		return f, refusal.At(fmt.Errorf("the default is %s, and formats does not list it, the listed formats are %s", f.Default, strings.Join(f.Formats, ", ")), "default")
	}

	return f, checkColumns(f)
}

func checkColumns(f cellmanifest.Formatting) error {
	isAlwaysShown := func(c cellmanifest.Column) bool { return c.ShownWith == "" }

	if len(f.Columns) > 0 && !slices.ContainsFunc(f.Columns, isAlwaysShown) {
		return refusal.At(errors.New("every column carries shownWith, and a table needs one column that is always there, remove shownWith from one of them"), "columns")
	}

	for i, column := range f.Columns {
		isRead := slices.Contains(f.Formats, cellmanifest.FormatTable) || (slices.Contains(f.Formats, cellmanifest.FormatName) && column == f.ColumnOfTheName())

		switch {
		case column.Name == "":
			return refusal.At(fmt.Errorf("column %d has no name, write the title of the column below name, such as name: NAME", i+1), "columns", i)
		case column.Name != strings.TrimSpace(column.Name) || strings.ContainsFunc(column.Name, func(r rune) bool { return !unicode.IsPrint(r) }):
			return refusal.At(fmt.Errorf("the title %q of a column has a space at its start or end or a letter that no terminal shows", column.Name), "columns", i, "name")
		case slices.ContainsFunc(f.Columns[:i], func(other cellmanifest.Column) bool { return other.Name == column.Name }):
			return refusal.At(fmt.Errorf("two columns have the title %q", column.Name), "columns", i, "name")
		case column.Value == "":
			return refusal.At(fmt.Errorf("the column %s has no value, write the place of the value below value, such as value: metadata.name", column.Name), "columns", i)
		case !isRead:
			return refusal.At(fmt.Errorf("no format reads the column %s, table reads every column and name reads the column %s, add one of them to formats or remove the column", column.Name, f.ColumnOfTheName().Name), "columns", i)
		case !isAlwaysShown(column) && !slices.Contains(f.Formats, cellmanifest.FormatTable):
			return refusal.At(fmt.Errorf("the column %s carries shownWith, and only the format table can hide a column, add table to formats or remove shownWith", column.Name), "columns", i, "shownWith")
		}
	}

	return nil
}

func checkPlace(item controllers.Type, column cellmanifest.Column, program controllers.Spec) error {
	if err := checkField(item, column.Place(), program); err != nil {
		return fmt.Errorf("the column %s reads %s, and %w", column.Name, column.Value, err)
	}

	return nil
}

func checkField(holder controllers.Type, place []string, program controllers.Spec) error {
	for _, choice := range holder.Choices {
		chosen, _ := program.Type(choice.Type)
		if err := checkField(chosen, place, program); err != nil {
			return err
		}
	}

	if len(holder.Choices) > 0 {
		return nil
	}

	name := place[0]

	field, exists := holder.Field(name)
	if !exists {
		return fmt.Errorf("%s has no field %q, the fields are %s", holder.Name, name, holder.FieldNames())
	}

	if len(place) == 1 {
		if !hasOneValue(field.Shape, program) {
			return fmt.Errorf("%s.%s has the type %s, a column shows one value", holder.Name, name, field.Shape)
		}

		return nil
	}

	shape := field.Shape
	for shape.Kind == controllers.Optional {
		shape = *shape.Item
	}

	below, _ := program.Type(shape.Type)
	if shape.Kind != controllers.Named || below.IsEnum() {
		return fmt.Errorf("%s.%s has the type %s, which has no field %q", holder.Name, name, field.Shape, place[1])
	}

	return checkField(below, place[1:], program)
}

func exampleDefault(formats []string) string {
	if slices.Contains(formats, cellmanifest.FormatTable) {
		return cellmanifest.FormatTable
	}

	return formats[0]
}

func checkTable(item controllers.Type, f cellmanifest.Formatting, program controllers.Spec) error {
	hasColumn := slices.ContainsFunc(item.Fields, func(f controllers.Field) bool { return hasOneValue(f.Shape, program) })
	if slices.Contains(f.Formats, cellmanifest.FormatTable) && len(f.Columns) == 0 && !hasColumn {
		return fmt.Errorf("the format table prints one column for each field with one value, and %s has only lists, maps and types, so write the place of each column below columns", item.Name)
	}

	return nil
}

func checkName(item controllers.Type, f cellmanifest.Formatting, program controllers.Spec) error {
	column := f.ColumnOfTheName()

	if !slices.Contains(f.Formats, cellmanifest.FormatName) || isAlwaysText(item, column.Place(), program) {
		return nil
	}

	if slices.Contains(f.Columns, column) {
		return fmt.Errorf("the format name prints the column %s, and %s has no text at %s in every answer", column.Name, item.Name, column.Value)
	}

	return fmt.Errorf("the format name prints the field name, and %s has no field name of the type string, name the place of the text in a column with the name %s", item.Name, column.Name)
}

func isAlwaysText(holder controllers.Type, place []string, program controllers.Spec) bool {
	if len(holder.Choices) > 0 {
		return !slices.ContainsFunc(holder.Choices, func(choice controllers.Choice) bool {
			chosen, _ := program.Type(choice.Type)

			return !isAlwaysText(chosen, place, program)
		})
	}

	field, _ := holder.Field(place[0])
	if len(place) == 1 {
		return field.Shape.Kind == controllers.String
	}

	below, _ := program.Type(field.Shape.Type)

	return field.Shape.Kind == controllers.Named && isAlwaysText(below, place[1:], program)
}

func hasOneValue(shape controllers.Shape, program controllers.Spec) bool {
	if shape.Kind == controllers.Optional {
		return hasOneValue(*shape.Item, program)
	}

	named, _ := program.Type(shape.Type)

	return slices.Contains(kindsWithOneValue, shape.Kind) || shape.Kind == controllers.Named && named.IsEnum()
}

func typesBelow(t controllers.Type, program controllers.Spec, found []controllers.Type) ([]controllers.Type, error) {
	if slices.ContainsFunc(found, func(other controllers.Type) bool { return other.Name == t.Name }) {
		return found, nil
	}

	found = append(found, t)

	for _, choice := range t.Choices {
		chosen, _ := program.Type(choice.Type)

		var err error
		if found, err = typesBelow(chosen, program, found); err != nil {
			return nil, err
		}
	}

	for _, f := range t.Fields {
		if f.Secret {
			return nil, fmt.Errorf("a format shows every field of the answer, and %s.%s is a secret", t.Name, f.Name)
		}

		shape := f.Shape
		for shape.Item != nil {
			shape = *shape.Item
		}

		if shape.Kind == controllers.Bytes {
			return nil, fmt.Errorf("a format shows every field of the answer, and %s.%s is bytes, which no format can show", t.Name, f.Name)
		}

		below, isNamed := program.Type(shape.Type)
		if !isNamed {
			continue
		}

		var err error
		if found, err = typesBelow(below, program, found); err != nil {
			return nil, err
		}
	}

	return found, nil
}
