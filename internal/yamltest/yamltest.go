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

package yamltest

import (
	"bytes"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const rename = "=> "

func Change(t testing.TB, document, path, value string) string {
	t.Helper()

	return ChangeAt(t, document, strings.Split(path, "/"), value)
}

func ChangeAt(t testing.TB, document string, steps []string, value string) string {
	t.Helper()

	var root yaml.Node
	if err := yaml.Unmarshal([]byte(document), &root); err != nil {
		t.Fatalf("reading the document: %v", err)
	}

	at := root.Content[0]

	for i, step := range steps[:len(steps)-1] {
		found := indexOf(at, step)
		if found == -1 {
			t.Fatalf("the document holds no %s", strings.Join(steps[:i+1], " "))
		}

		at = at.Content[found]
	}

	last := steps[len(steps)-1]
	found := indexOf(at, last)

	switch name, renames := strings.CutPrefix(value, rename); {
	case found == -1 && (value == "" || renames):
		t.Fatalf("the document holds no %s", strings.Join(steps, " "))
	case renames:
		at.Content[found-1].SetString(name)
	case value == "" && at.Kind == yaml.MappingNode:
		at.Content = slices.Delete(at.Content, found-1, found+1)
	case value == "":
		at.Content = slices.Delete(at.Content, found, found+1)
	case found != -1:
		at.Content[found] = parsed(t, value)
	case at.Kind == yaml.MappingNode:
		at.Content = append(at.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: last}, parsed(t, value))
	default:
		at.Content = append(at.Content, parsed(t, value))
	}

	var out bytes.Buffer

	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)

	if err := encoder.Encode(&root); err != nil {
		t.Fatalf("writing the document: %v", err)
	}

	return out.String()
}

func indexOf(node *yaml.Node, step string) int {
	if node.Kind == yaml.SequenceNode {
		index, err := strconv.Atoi(step)
		if err != nil || index >= len(node.Content) {
			return -1
		}

		return index
	}

	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == step {
			return i + 1
		}
	}

	return -1
}

func parsed(t testing.TB, value string) *yaml.Node {
	t.Helper()

	var node yaml.Node
	if err := yaml.Unmarshal([]byte(value), &node); err != nil {
		t.Fatalf("reading the value %q: %v", value, err)
	}

	return node.Content[0]
}
