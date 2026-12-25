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

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const (
	formattingKey = "formatting"
	nameOfAnItem  = "name"
)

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
	if err := checkItem(item, formatting.Formats, program); err != nil {
		return err
	}

	if c.Formatted, err = typesBelow(item, program, nil); err != nil {
		return err
	}

	slices.SortFunc(c.Formatted, func(a, b controllers.Type) int { return strings.Compare(a.Name, b.Name) })
	c.Formatting = &formatting

	return nil
}

func readFormatting(raw json.RawMessage) (cellmanifest.Formatting, error) {
	var f cellmanifest.Formatting
	if err := configgen.Decode(raw, &f); err != nil {
		return f, fmt.Errorf("formatting: %w", err)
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

	return f, nil
}

func exampleDefault(formats []string) string {
	if slices.Contains(formats, cellmanifest.FormatTable) {
		return cellmanifest.FormatTable
	}

	return formats[0]
}

func checkItem(item controllers.Type, formats []string, program controllers.Spec) error {
	name, _ := item.Field(nameOfAnItem)

	if slices.Contains(formats, cellmanifest.FormatName) && name.Shape.Kind != controllers.String {
		return fmt.Errorf("the format name prints the field name, and %s has no field name of the type string", item.Name)
	}

	hasColumn := slices.ContainsFunc(item.Fields, func(f controllers.Field) bool { return hasOneValue(f.Shape, program) })
	if slices.Contains(formats, cellmanifest.FormatTable) && !hasColumn {
		return fmt.Errorf("the format table prints one column for each field with one value, and %s has only lists, maps and types", item.Name)
	}

	return nil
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
