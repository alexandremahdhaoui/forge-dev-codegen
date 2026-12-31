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
	"math"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/pattern"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restapi"
)

var (
	kindsInGo = map[string]string{
		"array": "isList", "boolean": "isFlag", "integer": "isInteger", "map": "isMap", "number": "isNumber", "ref": "isObject", "string": "isText", "value": "isAny",
	}
	checksOfFormats = map[string]string{"byte": "isBase64", "date": "isDate", "date-time": "isDateTime", "uuid": "isUUID"}
	rulesInGo       = restapi.LanguageOfRules{
		Format: func(name string) string { return checksOfFormats[name] },
		OneOf: func(values []string) string {
			quoted := make([]string, 0, len(values))
			for _, value := range values {
				quoted = append(quoted, configgen.Quote(value))
			}

			return "isOneOf(" + strings.Join(quoted, ", ") + ")"
		},
		Length: func(shortest int, longest *int) string {
			if longest == nil {
				return fmt.Sprintf("hasLetters(%d, %d)", shortest, math.MaxInt32)
			}

			return fmt.Sprintf("hasLetters(%d, %d)", shortest, *longest)
		},
		Pattern: func(p *pattern.Pattern) string {
			return "matches(" + configgen.Quote(p.Portable.String()) + ")"
		},
	}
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
		if must := ft.Bounds.MustOfTheRange(); must != "" {
			floor, ceiling := ft.Bounds.Interval()
			add("must: %s, floor: %d, ceiling: %d", configgen.Quote(must), floor, ceiling)
		}
	case "number":
		if must := ft.Bounds.MustOfTheNumbers(); must != "" {
			lowest, highest := ft.Bounds.IntervalOfNumbers()
			add("must: %s, lowest: %v, highest: %v", configgen.Quote(must), lowest, highest)
		}
	case "string":
		rules := []string{}
		for _, rule := range ft.Bounds.RulesOfAText(rulesInGo) {
			rules = append(rules, fmt.Sprintf("{%s, %s}", configgen.Quote(rule.Must), rule.Check))
		}

		if len(rules) > 0 {
			add("rules: []rule{%s}", strings.Join(rules, ", "))
		}
	}

	return "shape{" + strings.Join(parts, ", ") + "}"
}
