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
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"sigs.k8s.io/yaml"
)

func RefuseDirectionChange(input any) error {
	raw, err := json.Marshal(input)
	if err != nil {
		return fmt.Errorf("reading the texts of the input: %w", err)
	}

	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return fmt.Errorf("reading the texts of the input: %w", err)
	}

	for _, name := range slices.Sorted(maps.Keys(fields)) {
		value := fields[name]

		if text, isText := value.(string); isText {
			var document map[string]any
			if yaml.Unmarshal([]byte(text), &document) == nil && len(document) > 0 {
				value = document
			}
		}

		if err := check(name, value); err != nil {
			return err
		}
	}

	return nil
}

func check(path string, value any) error {
	switch held := value.(type) {
	case string:
		return checkText(path, held)
	case []any:
		for i, entry := range held {
			if err := check(fmt.Sprintf("%s[%d]", path, i), entry); err != nil {
				return err
			}
		}
	case map[string]any:
		for _, name := range slices.Sorted(maps.Keys(held)) {
			if err := checkText("a key of "+path, name); err != nil {
				return err
			}

			if err := check(path+"."+name, held[name]); err != nil {
				return err
			}
		}
	}

	return nil
}

func checkText(path, text string) error {
	at := strings.IndexFunc(text, func(r rune) bool { return unicode.Is(unicode.Bidi_Control, r) })
	if at == -1 {
		return nil
	}

	return fmt.Errorf("%s holds %U, a character that changes the direction of the text, remove it", path, []rune(text[at:])[0])
}
