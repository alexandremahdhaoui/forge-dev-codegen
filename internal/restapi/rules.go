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

package restapi

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
)

type format struct {
	kind   string
	fault  string
	admits func(string) bool
}

var (
	uuidPattern  = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
	bytePattern  = regexp.MustCompile(`^[A-Za-z0-9+/]*={0,2}$`)
	clockPattern = regexp.MustCompile(`^([01]\d|2[0-3])(:[0-5]\d){2}(\.\d+)?(Z|[+-]([01]\d|2[0-3]):[0-5]\d)$`)
)

var formats = map[string]format{
	"byte": {
		kind: "string", fault: "the value is not base64",
		admits: func(value string) bool { return len(value)%4 == 0 && bytePattern.MatchString(value) },
	},
	"date": {
		kind: "string", fault: "the value is not a date like 2026-12-25",
		admits: isDateInGo,
	},
	"date-time": {
		kind: "string", fault: "the value is not a date-time like 2026-12-25T09:30:00Z",
		admits: func(value string) bool {
			date, clock, cut := strings.Cut(value, "T")

			return cut && isDateInGo(date) && clockPattern.MatchString(clock)
		},
	},
	"uuid": {
		kind: "string", fault: "the value is not a uuid",
		admits: uuidPattern.MatchString,
	},
	"int32":  {kind: "integer"},
	"int64":  {kind: "integer"},
	"double": {kind: "number"},
}

func isDateInGo(value string) bool {
	_, err := time.Parse(time.DateOnly, value)

	return err == nil
}

var (
	keywordsOfARule     = []string{"$ref", "additionalProperties", "allOf", "anyOf", "enum", "format", "items", "maxLength", "maximum", "minLength", "minimum", "nullable", "oneOf", "pattern", "properties", "required", "type"}
	keywordsThatExplain = []string{"$comment", "deprecated", "description", "example", "examples", "externalDocs", "title"}
)

func refuseUncheckedRules(document any) error {
	mistakes := []error{}
	at := func(schema any, place ...any) { mistakes = append(mistakes, uncheckedRules(schema, place)...) }

	declared := below(below(document, "components"), "schemas")
	for _, name := range sortedKeys(declared) {
		if name != forgeDevSpecSchema {
			at(declared[name], "components", "schemas", name)
		}
	}

	shared := below(below(document, "components"), "parameters")
	for _, name := range sortedKeys(shared) {
		at(below(shared, name)["schema"], "components", "parameters", name, "schema")
	}

	paths := below(document, "paths")
	for _, path := range sortedKeys(paths) {
		for _, method := range methods {
			parameters, _ := below(below(paths, path), method)["parameters"].([]any)
			for i, parameter := range parameters {
				held, _ := parameter.(map[string]any)
				at(held["schema"], "paths", path, method, "parameters", i, "schema")
			}
		}
	}

	return errors.Join(mistakes...)
}

func below(value any, key string) map[string]any {
	held, _ := value.(map[string]any)
	inner, _ := held[key].(map[string]any)

	return inner
}

func uncheckedRules(value any, place []any) []error {
	mistakes := []error{}

	held, isSchema := value.(map[string]any)
	if !isSchema {
		return mistakes
	}

	inside := func(schema any, path ...any) {
		mistakes = append(mistakes, uncheckedRules(schema, append(slices.Clone(place), path...))...)
	}

	for _, key := range sortedKeys(held) {
		if !slices.Contains(keywordsOfARule, key) && !slices.Contains(keywordsThatExplain, key) && !strings.HasPrefix(key, "x-") {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("reading %s: the schema holds %s, and the engine neither checks this key nor ignores it", dotted(place), key), append(slices.Clone(place), key)...))
		}
	}

	if name, declared := held["format"].(string); declared {
		if kind := kindOf(held["type"]); kind == "" || formats[name].kind != kind {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("reading %s: format is %q %s, the engine checks byte, date, date-time and uuid on a string, int32 and int64 on an integer and double on a number", dotted(place), name, onAKind(kind)), append(slices.Clone(place), "format")...))
		}
	}

	properties := below(held, "properties")
	for _, name := range sortedKeys(properties) {
		inside(properties[name], "properties", name)
	}

	for _, key := range []string{"items", "additionalProperties"} {
		inside(held[key], key)
	}

	for _, key := range []string{"allOf", "anyOf", "oneOf"} {
		choices, _ := held[key].([]any)
		for i, choice := range choices {
			inside(choice, key, i)
		}
	}

	return mistakes
}

func kindOf(declared any) string {
	if kind, single := declared.(string); single {
		return kind
	}

	many, _ := declared.([]any)
	for _, kind := range many {
		if name, _ := kind.(string); name != "null" {
			return name
		}
	}

	return ""
}

func onAKind(kind string) string {
	switch kind {
	case "":
		return "without a type"
	case "array", "integer", "object":
		return "on an " + kind
	default:
		return "on a " + kind
	}
}

func dotted(place []any) string {
	parts := make([]string, 0, len(place))
	for _, part := range place {
		parts = append(parts, fmt.Sprint(part))
	}

	return strings.Join(parts, ".")
}

func anyKeyword(s schema) string {
	if keyword := boundKeyword(s); keyword != "" {
		return keyword
	}

	return shapeKeyword(s)
}

func shapeKeyword(s schema) string {
	switch {
	case s.Format == "int32" || formats[s.Format].admits != nil:
		return "format"
	case s.Minimum != nil:
		return "minimum"
	case s.Maximum != nil:
		return "maximum"
	default:
		return ""
	}
}

func checkRange(s schema, ft FieldType) error {
	for _, bound := range []struct {
		keyword string
		value   *int64
	}{{"minimum", s.Minimum}, {"maximum", s.Maximum}} {
		if bound.value != nil && ft.Kind != "integer" {
			return refusal.At(fmt.Errorf("%s is declared on a property of type %s, a %s bounds an integer property only", bound.keyword, ft.Kind, bound.keyword), bound.keyword)
		}
	}

	floor, ceiling := Bounds{Format: s.Format, Minimum: s.Minimum, Maximum: s.Maximum}.Interval()
	if floor > ceiling {
		return refusal.At(fmt.Errorf("minimum %d is above maximum %d, no value fits", floor, ceiling), "minimum")
	}

	return nil
}

func (b Bounds) Interval() (int64, int64) {
	floor, ceiling := int64(math.MinInt64), int64(math.MaxInt64)

	if b.Format == "int32" {
		floor, ceiling = math.MinInt32, math.MaxInt32
	}

	if b.Minimum != nil {
		floor = max(floor, *b.Minimum)
	}

	if b.Maximum != nil {
		ceiling = min(ceiling, *b.Maximum)
	}

	return floor, ceiling
}

func (b Bounds) admitsInteger(value int64) bool {
	floor, ceiling := b.Interval()

	return value >= floor && value <= ceiling
}

func (b Bounds) FaultOfTheFormat() string { return formats[b.Format].fault }

func (b Bounds) FaultOfTheRange() string {
	floor, ceiling := b.Interval()

	switch {
	case floor == math.MinInt64 && ceiling == math.MaxInt64:
		return ""
	case ceiling == math.MaxInt64:
		return fmt.Sprintf("the value is below %d", floor)
	case floor == math.MinInt64:
		return fmt.Sprintf("the value is above %d", ceiling)
	default:
		return fmt.Sprintf("the value is not from %d to %d", floor, ceiling)
	}
}
