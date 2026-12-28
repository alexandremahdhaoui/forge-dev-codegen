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

package yaml12

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	aText    = "!!str"
	aBoolean = "!!bool"
	aNull    = "!!null"
	anInt    = "!!int"
	aFloat   = "!!float"
	aMerge   = "!!merge"
)

var (
	booleans = regexp.MustCompile(`^(true|True|TRUE|false|False|FALSE)$`)
	nulls    = regexp.MustCompile(`^(null|Null|NULL|~|)$`)
	decimals = regexp.MustCompile(`^[-+]?[0-9]+$`)
	octals   = regexp.MustCompile(`^0o[0-7]+$`)
	hexes    = regexp.MustCompile(`^0x[0-9a-fA-F]+$`)
	floats   = regexp.MustCompile(`^[-+]?(\.[0-9]+|[0-9]+(\.[0-9]*)?)([eE][-+]?[0-9]+)?$`)
	infinite = regexp.MustCompile(`^([-+]?\.(inf|Inf|INF)|\.(nan|NaN|NAN))$`)
)

func Read(document []byte) (*yaml.Node, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(document, &root); err != nil {
		return nil, err
	}

	for _, value := range textKeysAndValues(&root) {
		if value.Style == 0 && value.Tag != aMerge {
			value.Tag, value.Value = typeOf(value.Value)
		}
	}

	return &root, nil
}

func ToJSON(document []byte) ([]byte, error) {
	root, err := Read(document)
	if err != nil {
		return nil, err
	}

	if root.Kind == 0 {
		return []byte("null"), nil
	}

	if err := refuseWhatJSONLacks(root); err != nil {
		return nil, err
	}

	var held any
	if err := root.Decode(&held); err != nil {
		return nil, err
	}

	return json.Marshal(held)
}

func Decode(document []byte, into any) error {
	raw, err := ToJSON(document)
	if err != nil {
		return err
	}

	return json.Unmarshal(raw, into)
}

func DecodeStrict(document []byte, into any) error {
	raw, err := ToJSON(document)
	if err != nil {
		return err
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()

	return decoder.Decode(into)
}

func textKeysAndValues(node *yaml.Node) []*yaml.Node {
	if node.Kind == yaml.ScalarNode {
		return []*yaml.Node{node}
	}

	values := []*yaml.Node{}

	for i, entry := range node.Content {
		if node.Kind == yaml.MappingNode && i%2 == 0 {
			node.Content[i] = keyOf(entry)
		}

		values = append(values, textKeysAndValues(entry)...)
	}

	return values
}

func keyOf(key *yaml.Node) *yaml.Node {
	held := key
	if key.Kind == yaml.AliasNode {
		held = key.Alias
	}

	if held.Kind != yaml.ScalarNode || held.Tag == aMerge {
		return key
	}

	return &yaml.Node{Kind: yaml.ScalarNode, Tag: aText, Value: held.Value, Line: key.Line, Column: key.Column}
}

func typeOf(value string) (tag, canonical string) {
	switch {
	case nulls.MatchString(value):
		return aNull, value
	case booleans.MatchString(value):
		return aBoolean, value
	case decimals.MatchString(value):
		return whole(value, 10)
	case octals.MatchString(value):
		return whole(strings.TrimPrefix(value, "0o"), 8)
	case hexes.MatchString(value):
		return whole(strings.TrimPrefix(value, "0x"), 16)
	case floats.MatchString(value), infinite.MatchString(value):
		return aFloat, value
	default:
		return aText, value
	}
}

func whole(digits string, base int) (tag, canonical string) {
	number, _ := new(big.Int).SetString(digits, base)
	if number.IsInt64() || number.IsUint64() {
		return anInt, number.String()
	}

	return aFloat, number.String()
}

func isTooLarge(number string) bool {
	_, err := strconv.ParseFloat(number, 64)

	return errors.Is(err, strconv.ErrRange)
}

func refuseWhatJSONLacks(node *yaml.Node) error {
	mistakes := []error{}

	if node.Kind == yaml.ScalarNode && node.Tag == aFloat && (infinite.MatchString(node.Value) || isTooLarge(node.Value)) {
		mistakes = append(mistakes, fmt.Errorf("line %d: %s does not fit into JSON, write a smaller number or add quotes", node.Line, node.Value))
	}

	for i, entry := range node.Content {
		if node.Kind == yaml.MappingNode && i%2 == 0 && entry.Kind != yaml.ScalarNode {
			mistakes = append(mistakes, fmt.Errorf("line %d: a key is a text, and this key is a list or a map", entry.Line))
		}

		mistakes = append(mistakes, refuseWhatJSONLacks(entry))
	}

	return errors.Join(mistakes...)
}
