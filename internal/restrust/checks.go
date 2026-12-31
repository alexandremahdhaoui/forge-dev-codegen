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
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/pattern"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restapi"
)

const anyText = "Shape::Text(&[])"

var cratesOfAPattern = []string{"regex"}

func (v *shapes) shapeOfText(b restapi.Bounds) string {
	rules := []string{}

	for _, rule := range b.RulesOfAText(restapi.LanguageOfRules{
		Format: func(name string) string {
			v.Helpers = append(v.Helpers, checksOfFormats[name].helpers...)
			slices.Sort(v.Helpers)
			v.Helpers = slices.Compact(v.Helpers)

			return checksOfFormats[name].name
		},
		OneOf: func(values []string) string {
			quoted := make([]string, 0, len(values))
			for _, value := range values {
				quoted = append(quoted, `"`+rustLiteral(value)+`"`)
			}

			return "|text| matches!(text, " + strings.Join(quoted, " | ") + ")"
		},
		Length: checkOfALength,
		Pattern: func(p *pattern.Pattern) string {
			return fmt.Sprintf("|text| PATTERN_%d.is_match(text)", v.pattern(p.Portable.String()))
		},
	}) {
		rules = append(rules, fmt.Sprintf(`("%s", %s)`, rustLiteral(rule.Must), rule.Check))
	}

	return "Shape::Text(&[" + strings.Join(rules, ", ") + "])"
}

func checkOfALength(shortest int, longest *int) string {
	const length = "text.chars().count()"

	switch {
	case longest == nil:
		return fmt.Sprintf("|text| %s >= %d", length, shortest)
	case shortest == *longest:
		return fmt.Sprintf("|text| %s == %d", length, shortest)
	case shortest == 0:
		return fmt.Sprintf("|text| %s <= %d", length, *longest)
	default:
		return fmt.Sprintf("|text| (%d..=%d).contains(&%s)", shortest, *longest, length)
	}
}

func (v *shapes) pattern(portable string) int {
	at := slices.Index(v.patterns, portable)
	if at < 0 {
		v.patterns = append(v.patterns, portable)
		at = len(v.patterns) - 1
	}

	return at + 1
}

func (v shapes) Patterns() []string {
	patterns := make([]string, 0, len(v.patterns))
	for at, portable := range v.patterns {
		patterns = append(patterns, fmt.Sprintf(`static PATTERN_%d: LazyLock<Regex> = LazyLock::new(|| compiled("%s"));`, at+1, rustLiteral(portable)))
	}

	return patterns
}

func rustLiteral(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, `\`, `\\`), `"`, `\"`)
}
