// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package caserun

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"reflect"
	"slices"
	"strings"

	document "gopkg.in/yaml.v3"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/apidocument"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

const hiddenValue = "a hidden value"

type body struct {
	known       values
	returned    values
	secrets     *secrets
	differences []string
}

func (b *body) differs(at *document.Node, format string, details ...any) {
	b.differences = append(b.differences, fmt.Sprintf("line %d: ", at.Line)+fmt.Sprintf(format, details...))
}

func (b *body) compare(at string, want *document.Node, got any, schema apidocument.Schema) {
	switch want.Kind {
	case document.AliasNode:
		b.compare(at, want.Alias, got, schema)
	case document.MappingNode:
		b.compareObject(at, want, got, schema)
	case document.SequenceNode:
		b.compareList(at, want, got, schema)
	default:
		if !b.holds(want, got) {
			b.differs(want, "%s is %s, the case expects %s", at, shownValue(got, schema), b.shownExpectation(want))
		}

		if schema.IsSecret() {
			for _, mark := range vectorcase.Mark.FindAllStringSubmatch(want.Value, -1) {
				b.secrets.add(b.returned[mark[2]])
			}
		}
	}
}

func (b *body) shownExpectation(want *document.Node) string {
	if isText(want) {
		return shownJSON(b.known.filled(want.Value))
	}

	return want.Value
}

func (b *body) compareObject(at string, want *document.Node, got any, schema apidocument.Schema) {
	held, isObject := got.(map[string]any)
	if !isObject {
		b.differs(want, "%s is %s, the case expects an object", at, shownValue(got, schema))

		return
	}

	for i := 0; i < len(want.Content); i += 2 {
		name := want.Content[i].Value

		value, isThere := held[name]
		if !isThere {
			b.differs(want.Content[i], "%s.%s is missing, the answer holds %s", at, name, namesOf(held))
			continue
		}

		b.compare(at+"."+name, want.Content[i+1], value, schema.Field(name))
	}
}

func namesOf(held map[string]any) string {
	if len(held) == 0 {
		return "no field"
	}

	return strings.Join(slices.Sorted(maps.Keys(held)), ", ")
}

func (b *body) compareList(at string, want *document.Node, got any, schema apidocument.Schema) {
	held, isList := got.([]any)
	if !isList {
		b.differs(want, "%s is %s, the case expects a list", at, shownValue(got, schema))

		return
	}

	if len(held) != len(want.Content) {
		b.differs(want, "%s holds %d values, the case expects %d", at, len(held), len(want.Content))

		return
	}

	for i, entry := range want.Content {
		b.compare(fmt.Sprintf("%s[%d]", at, i), entry, held[i], schema.Item())
	}
}

func isText(want *document.Node) bool {
	return want.Tag == "!!str" || want.Tag == "!!timestamp"
}

func (b *body) holds(want *document.Node, got any) bool {
	if isText(want) {
		return b.holdsText(want.Value, got)
	}

	switch want.Tag {
	case "!!null":
		return got == nil
	case "!!bool":
		var expected bool

		return want.Decode(&expected) == nil && got == expected
	default:
		number, isNumber := got.(json.Number)

		return isNumber && isTheSameNumber(want.Value, number)
	}
}

func isTheSame(expected, got any) bool {
	number, isNumber := expected.(json.Number)
	held, alsoNumber := got.(json.Number)

	if isNumber && alsoNumber {
		return isTheSameNumber(number.String(), held)
	}

	return got != nil && reflect.DeepEqual(expected, got)
}

func isTheSameNumber(want string, got json.Number) bool {
	expected, isExact := new(big.Rat).SetString(want)
	if !isExact {
		return false
	}

	held, isNumber := new(big.Rat).SetString(got.String())

	return isNumber && expected.Cmp(held) == 0
}

func (b *body) holdsText(want string, got any) bool {
	if mark := vectorcase.Mark.FindStringSubmatch(want); mark != nil && mark[0] == want {
		return b.holdsMark(mark[1], mark[2], got)
	}

	if expected, isKnown := b.known.only(want); isKnown {
		return isTheSame(expected, got)
	}

	text, isText := got.(string)
	if !isText {
		return false
	}

	returned, holds := b.known.match(want, text)
	maps.Copy(b.returned, returned)

	return holds
}

func (b *body) holdsMark(kind, name string, got any) bool {
	var holds bool

	switch kind {
	case markOfANumber:
		_, holds = got.(json.Number)
	case markOfAUUID:
		text, _ := got.(string)
		_, holds = values{}.match("<"+markOfAUUID+">", text)
	default:
		holds = got != nil
	}

	if holds && name != "" {
		b.returned[name] = got
	}

	return holds
}

func shownValue(got any, schema apidocument.Schema) string {
	return shownJSON(withoutSecrets(got, schema))
}

func shownJSON(held any) string {
	var text bytes.Buffer

	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(held); err != nil {
		return fmt.Sprint(held)
	}

	return strings.TrimSuffix(text.String(), "\n")
}

func withoutSecrets(got any, schema apidocument.Schema) any {
	if schema.IsSecret() {
		return hiddenValue
	}

	switch held := got.(type) {
	case []any:
		list := make([]any, 0, len(held))
		for _, entry := range held {
			list = append(list, withoutSecrets(entry, schema.Item()))
		}

		return list
	case map[string]any:
		entries := map[string]any{}
		for name, entry := range held {
			entries[name] = withoutSecrets(entry, schema.Field(name))
		}

		return entries
	default:
		return got
	}
}
