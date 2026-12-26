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
	"fmt"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restapi"
)

var (
	kindsInGo = map[string]string{
		"array": "isList", "boolean": "isFlag", "integer": "isInteger", "map": "isMap", "number": "isNumber", "ref": "isObject", "string": "isText", "value": "isAny",
	}
	checksOfFormats = map[string]string{"byte": "isBase64", "date": "isDate", "date-time": "isDateTime", "uuid": "isUUID"}
)

func shapeOf(ft restapi.FieldType) string {
	parts := []string{"kind: " + kindsInGo[ft.Kind]}
	add := func(format string, values ...any) { parts = append(parts, fmt.Sprintf(format, values...)) }

	if ft.Nullable {
		add("orNull: true")
	}

	switch ft.Kind {
	case "array", "map":
		add("item: &%s", shapeOf(*ft.Item))
	case "ref":
		add("body: %s", configgen.Quote(ft.Ref))
	case "integer":
		if fault := ft.Bounds.FaultOfTheRange(); fault != "" {
			floor, ceiling := ft.Bounds.Interval()
			add("fault: %s, floor: %d, ceiling: %d", configgen.Quote(fault), floor, ceiling)
		}
	case "number":
		if fault := ft.Bounds.FaultOfTheNumbers(); fault != "" {
			lowest, highest := ft.Bounds.IntervalOfNumbers()
			add("fault: %s, lowest: %v, highest: %v", configgen.Quote(fault), lowest, highest)
		}
	case "string":
		addBoundsOfAText(ft.Bounds, add)
	}

	return "shape{" + strings.Join(parts, ", ") + "}"
}

func addBoundsOfAText(b restapi.Bounds, add func(format string, values ...any)) {
	if fault := b.FaultOfTheFormat(); fault != "" {
		add("fault: %s, admits: %s", configgen.Quote(fault), checksOfFormats[b.Format])
	}

	if len(b.Enum) > 0 {
		values := make([]string, 0, len(b.Enum))
		for _, value := range b.Enum {
			values = append(values, configgen.Quote(value))
		}

		add("values: []string{%s}", strings.Join(values, ", "))
	}

	if b.MinLength != nil {
		add("shortest: %d", *b.MinLength)
	}

	if b.MaxLength != nil {
		add("longest: new(%d)", *b.MaxLength)
	}

	if b.Pattern != nil {
		add("pattern: compiled(%s), declared: %s", configgen.Quote(b.Pattern.Portable.String()), configgen.Quote(b.Pattern.Declared))
	}
}
