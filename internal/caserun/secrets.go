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
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/apidocument"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

type secrets []string

func (s *secrets) remember(held any, schema apidocument.Schema) {
	switch typed := held.(type) {
	case []any:
		for _, entry := range typed {
			s.remember(entry, schema.Item())
		}
	case map[string]any:
		for name, entry := range typed {
			s.remember(entry, schema.Field(name))
		}
	}

	if schema.IsSecret() {
		s.add(held)
	}
}

func (s *secrets) add(held any) {
	switch typed := held.(type) {
	case []any:
		for _, entry := range typed {
			s.add(entry)
		}
	case map[string]any:
		for _, entry := range typed {
			s.add(entry)
		}
	case string, json.Number:
		if text := fmt.Sprint(typed); text != "" && !slices.Contains(*s, text) {
			*s = append(*s, text)
		}
	}
}

func (s *secrets) rememberInput(call *vectorcase.Call, o apidocument.Operation, known values) {
	input, _ := known.filled(call.Input).(map[string]any)

	for _, parameter := range o.Parameters {
		if parameter.IsSecret {
			s.add(input[parameter.Name])
		}
	}

	if o.Body != nil {
		s.remember(input, *o.Body)
	}
}

func (s *secrets) hide(text string) string {
	forms := []string{}

	for _, secret := range *s {
		quoted, encoded := strconv.Quote(secret), shownJSON(secret)
		forms = append(forms, secret, quoted[1:len(quoted)-1], encoded[1:len(encoded)-1], url.QueryEscape(secret), url.PathEscape(secret))
	}

	slices.SortFunc(forms, func(a, b string) int { return cmp.Compare(len(b), len(a)) })

	pairs := make([]string, 0, 2*len(forms))
	for _, form := range forms {
		pairs = append(pairs, form, hiddenValue)
	}

	return strings.NewReplacer(pairs...).Replace(text)
}

func (s *secrets) hideAll(reasons []string) []string {
	hidden := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		hidden = append(hidden, s.hide(reason))
	}

	return hidden
}
