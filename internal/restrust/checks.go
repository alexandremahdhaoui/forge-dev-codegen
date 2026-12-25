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

package restrust

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restapi"
)

var cratesOfAPattern = []string{"regex"}

type checkWriter struct {
	fieldsByType map[string][]restapi.Field
	invalid      string
	patterns     []string
	usesEnum     bool
	usesLength   bool
}

func (w *checkWriter) value(ft restapi.FieldType, optional bool, owner, place string, inside []string) []string {
	if !optional && !ft.Nullable {
		return w.present(ft, "&"+owner, owner, place, inside)
	}

	lines := w.present(ft, "value", "value", place, inside)
	if len(lines) == 0 {
		return nil
	}

	some := "Some(value)"
	if optional && ft.Nullable {
		some = "Some(Some(value))"
	}

	return []string{"if let " + some + " = &" + owner + " { " + strings.Join(lines, " ") + " }"}
}

func (w *checkWriter) present(ft restapi.FieldType, reference, owner, place string, inside []string) []string {
	switch ft.Kind {
	case "string":
		return w.calls(ft.Bounds, reference, place)
	case "array":
		lines := w.present(*ft.Item, "value", "value", place+"[]", inside)
		if len(lines) == 0 {
			return nil
		}

		items := reference
		if ft.Item.Nullable {
			items = owner + ".iter().flatten()"
		}

		return []string{"for value in " + items + " { " + strings.Join(lines, " ") + " }"}
	case "ref":
		if slices.Contains(inside, ft.Ref) {
			return nil
		}

		return w.fields(ft.Ref, owner, place, inside)
	default:
		return nil
	}
}

func (w *checkWriter) fields(typeName, owner, place string, inside []string) []string {
	lines := []string{}

	for _, f := range w.fieldsByType[typeName] {
		lines = append(lines, w.value(f.Type, f.Optional, owner+"."+f.Ident, strings.TrimPrefix(place+"."+f.Name, "."), append(slices.Clone(inside), typeName))...)
	}

	return lines
}

func (w *checkWriter) calls(b restapi.Bounds, reference, place string) []string {
	lines := []string{}
	name := strconv.Quote(place)

	if len(b.Enum) > 0 {
		w.usesEnum = true

		allowed := make([]string, 0, len(b.Enum))
		for _, value := range b.Enum {
			allowed = append(allowed, `"`+rustLiteral(value)+`"`)
		}

		lines = append(lines, fmt.Sprintf("one_of(%s, %s, &[%s], %s)?;", name, reference, strings.Join(allowed, ", "), w.invalid))
	}

	if b.MinLength != nil || b.MaxLength != nil {
		w.usesLength = true

		floor := 0
		if b.MinLength != nil {
			floor = *b.MinLength
		}

		ceiling := "None"
		if b.MaxLength != nil {
			ceiling = fmt.Sprintf("Some(%d)", *b.MaxLength)
		}

		lines = append(lines, fmt.Sprintf("length_within(%s, %s, %d, %s, %s)?;", name, reference, floor, ceiling, w.invalid))
	}

	if b.Pattern != nil {
		lines = append(lines, fmt.Sprintf(`matches_pattern(%s, %s, &PATTERN_%d, "%s", %s)?;`, name, reference, w.pattern(b.Pattern.Portable.String()), rustLiteral(b.Pattern.Declared), w.invalid))
	}

	return lines
}

func (w *checkWriter) pattern(portable string) int {
	if at := slices.Index(w.patterns, portable); at >= 0 {
		return at + 1
	}

	w.patterns = append(w.patterns, portable)

	return len(w.patterns)
}

func rustLiteral(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, `\`, `\\`), `"`, `\"`)
}
