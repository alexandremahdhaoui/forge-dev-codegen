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

package caserun

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"
)

func decodeWithTheSpellingOfTheKeys(text []byte, into any) error {
	var found any
	if err := json.Unmarshal(text, &found); err != nil {
		return err
	}

	if err := refuseAnotherSpelling(found, reflect.TypeOf(into).Elem()); err != nil {
		return err
	}

	return json.Unmarshal(text, into)
}

func refuseAnotherSpelling(found any, t reflect.Type) error {
	switch held := found.(type) {
	case []any:
		if t.Kind() != reflect.Slice {
			return nil
		}

		for _, entry := range held {
			if err := refuseAnotherSpelling(entry, t.Elem()); err != nil {
				return err
			}
		}
	case map[string]any:
		if t.Kind() != reflect.Struct {
			return nil
		}

		for i := range t.NumField() {
			name := t.Field(i).Tag.Get("json")

			for key, value := range held {
				if key != name && strings.EqualFold(key, name) {
					return fmt.Errorf("the key %s has another spelling than %s", key, name)
				}

				if key != name {
					continue
				}

				if err := refuseAnotherSpelling(value, t.Field(i).Type); err != nil {
					return err
				}
			}
		}
	}

	return nil
}

func decodeExactly(text []byte, into any) error {
	if !utf8.Valid(text) {
		return errors.New("the text is not UTF-8")
	}

	if err := json.Unmarshal(text, into); err != nil {
		return err
	}

	complete, err := json.Marshal(into)
	if err != nil {
		return err
	}

	if !isTheSameDocument(text, complete) {
		return fmt.Errorf("a key is missing, unknown, written twice or null, the complete record is %s", complete)
	}

	return nil
}

func isTheSameDocument(a, b []byte) bool {
	var inA, inB any

	return json.Unmarshal(a, &inA) == nil && json.Unmarshal(b, &inB) == nil && reflect.DeepEqual(inA, inB) && tokensIn(a) == tokensIn(b)
}

func tokensIn(text []byte) int {
	decoder := json.NewDecoder(bytes.NewReader(text))

	for count := 0; ; count++ {
		if _, err := decoder.Token(); err != nil {
			return count
		}
	}
}
