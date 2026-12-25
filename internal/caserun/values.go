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
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

const (
	markOfANumber = "number"
	markOfAUUID   = "uuid"
)

var (
	patternOf = map[string]string{
		"any":         `[^\n]*?`,
		markOfANumber: `-?[0-9]+(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?`,
		markOfAUUID:   `[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}`,
	}

	valueOrMark = regexp.MustCompile(vectorcase.Value.String() + "|" + vectorcase.Mark.String())
)

type values map[string]any

func (v values) fill(text string) string {
	return vectorcase.Value.ReplaceAllStringFunc(text, func(found string) string {
		if held, isKnown := v[found[1:len(found)-1]]; isKnown {
			return fmt.Sprint(held)
		}

		return found
	})
}

func (v values) only(text string) (value any, isKnown bool) {
	name := vectorcase.Value.FindStringSubmatch(text)
	if name == nil || name[0] != text {
		return nil, false
	}

	value, isKnown = v[name[1]]

	return value, isKnown
}

func (v values) filled(held any) any {
	switch typed := held.(type) {
	case string:
		if value, isKnown := v.only(typed); isKnown {
			return value
		}

		return v.fill(typed)
	case []any:
		list := make([]any, 0, len(typed))
		for _, entry := range typed {
			list = append(list, v.filled(entry))
		}

		return list
	case map[string]any:
		entries := map[string]any{}
		for name, entry := range typed {
			entries[name] = v.filled(entry)
		}

		return entries
	default:
		return held
	}
}

func (v values) match(want, got string) (values, bool) {
	var pattern strings.Builder

	names, kinds, end := []string{}, []string{}, 0

	for _, at := range valueOrMark.FindAllStringSubmatchIndex(want, -1) {
		pattern.WriteString(regexp.QuoteMeta(want[end:at[0]]))
		end = at[1]

		if at[2] != -1 {
			pattern.WriteString(regexp.QuoteMeta(v.fill(want[at[0]:at[1]])))
			continue
		}

		kind, name := want[at[4]:at[5]], ""
		if at[6] != -1 {
			name = want[at[6]:at[7]]
		}

		names, kinds = append(names, name), append(kinds, kind)
		pattern.WriteString("(" + patternOf[kind] + ")")
	}

	pattern.WriteString(regexp.QuoteMeta(want[end:]))

	found := regexp.MustCompile(`\A` + pattern.String() + `\z`).FindStringSubmatch(got)
	if found == nil {
		return nil, false
	}

	returned := values{}

	for i, name := range names {
		switch {
		case name == "":
		case kinds[i] == markOfANumber:
			returned[name] = json.Number(found[i+1])
		default:
			returned[name] = found[i+1]
		}
	}

	return returned, true
}

func (v values) with(more values) values {
	all := maps.Clone(v)
	maps.Copy(all, more)

	return all
}
