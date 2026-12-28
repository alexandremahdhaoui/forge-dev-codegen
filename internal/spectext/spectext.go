// Copyright 2024 Alexandre Mahdhaoui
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

package spectext

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
)

var documents = map[string]string{
	"openapiSpec": refusal.OpenAPI,
	"protoSpec":   refusal.Proto,
	"wiringSpec":  refusal.Wiring,
}

func RefuseDirectionChange(input any) error {
	raw, err := json.Marshal(input)
	if err != nil {
		return fmt.Errorf("reading the texts of the input: %w", err)
	}

	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return fmt.Errorf("reading the texts of the input: %w", err)
	}

	mistakes := []error{}

	for _, name := range slices.Sorted(maps.Keys(fields)) {
		value := fields[name]

		if text, isText := value.(string); isText {
			var document map[string]any
			if yaml12.Decode([]byte(text), &document) == nil && len(document) > 0 {
				value = document
			}
		}

		mistake := refusal.In(refusal.Config, check(name, value), name)
		if document, isDocument := documents[name]; isDocument {
			mistake = refusal.In(document, check(name, value))
		}

		mistakes = append(mistakes, mistake)
	}

	return errors.Join(mistakes...)
}

func check(path string, value any) error {
	mistakes := []error{}

	switch held := value.(type) {
	case string:
		return checkText(path, held)
	case []any:
		for i, entry := range held {
			mistakes = append(mistakes, refusal.At(check(fmt.Sprintf("%s[%d]", path, i), entry), i))
		}
	case map[string]any:
		for _, name := range slices.Sorted(maps.Keys(held)) {
			mistakes = append(mistakes,
				refusal.At(checkText("a key of "+path, name), name),
				refusal.At(check(path+"."+name, held[name]), name))
		}
	}

	return errors.Join(mistakes...)
}

func checkText(path, text string) error {
	at := strings.IndexAny(text, "\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069")
	if at == -1 {
		return nil
	}

	return fmt.Errorf("%s holds %U, a character that changes the direction of the text, remove it", path, []rune(text[at:])[0])
}
