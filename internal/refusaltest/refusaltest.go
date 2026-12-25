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

package refusaltest

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
)

type Refusal struct {
	Document string        `json:"document"`
	Message  string        `json:"message"`
	Path     []interface{} `json:"path,omitempty"`
}

type entry interface {
	~struct {
		Document string        `json:"document"`
		Message  string        `json:"message"`
		Path     []interface{} `json:"path,omitempty"`
	}
}

func CheckAgainstTheBuild[E entry](t testing.TB, documents map[string]string, build error, refusals []E, want ...string) {
	t.Helper()

	if build == nil {
		t.Fatal("the build accepts the planted mistakes")
	}

	got := make([]string, 0, len(refusals))

	for _, r := range refusals {
		found := Refusal(r)
		if !strings.Contains(build.Error(), found.Message) {
			t.Errorf("the build never says %q, it says\n%v", found.Message, build)
		}

		got = append(got, fmt.Sprintf("%s:%d: %s", found.Document, lineOf(t, found, documents[found.Document]), found.Message))
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("the check says\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func lineOf(t testing.TB, found Refusal, document string) int {
	t.Helper()

	if len(found.Path) == 0 {
		return 1
	}

	if index, isLine := found.Path[0].(int); isLine && found.Document == refusal.Proto {
		return index + 1
	}

	return lineOfKeys(t, document, found.Path)
}

func lineOfKeys(t testing.TB, document string, path []any) int {
	t.Helper()

	var root yaml.Node
	if err := yaml.Unmarshal([]byte(document), &root); err != nil || len(root.Content) == 0 {
		t.Fatalf("reading the document %q: %v", document, err)
	}

	line, at := 1, root.Content[0]

	for _, step := range path {
		key, value := below(at, step)
		if value == nil {
			break
		}

		line, at = key.Line, value
	}

	return line
}

func below(node *yaml.Node, step any) (key, value *yaml.Node) {
	index, isIndex := step.(int)

	switch {
	case node.Kind == yaml.SequenceNode && isIndex && index < len(node.Content):
		return node.Content[index], node.Content[index]
	case node.Kind != yaml.MappingNode:
		return nil, nil
	}

	at := slices.IndexFunc(node.Content, func(n *yaml.Node) bool { return n.Value == fmt.Sprint(step) })
	if at == -1 || at%2 == 1 {
		return nil, nil
	}

	return node.Content[at], node.Content[at+1]
}
