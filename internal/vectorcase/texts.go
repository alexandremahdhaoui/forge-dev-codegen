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

package vectorcase

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	document "gopkg.in/yaml.v3"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/commands"
)

const openPart = "<REPLACE "

func OpenPart(what string) string {
	return openPart + what + ">"
}

var mark = regexp.MustCompile(`\{([A-Za-z0-9_-]+)\}`)

type place struct {
	keys []any
	line int
}

func (p place) below(key any, line int) place {
	return place{keys: append(slices.Clone(p.keys), key), line: line}
}

type scalar struct {
	place

	path   string
	text   string
	binary bool
}

type fileBytes struct {
	Files  map[string]any `yaml:"files"`
	Expect struct {
		Files map[string]any `yaml:"files"`
	} `yaml:"expect"`
}

func bytesOf(node *document.Node) (fileBytes, error) {
	for _, held := range scalarsOf(node, "", place{}) {
		if held.binary && !strings.HasPrefix(held.path, "files.") && !strings.HasPrefix(held.path, "expect.files.") {
			return fileBytes{}, fmt.Errorf("%s holds !!binary, only files and expect.files hold bytes", held.path)
		}
	}

	var b fileBytes
	if err := node.Decode(&b); err != nil {
		return fileBytes{}, fmt.Errorf("reading the bytes of the files: %w", err)
	}

	return b, nil
}

func replaceTexts(files, held map[string]any) {
	for path := range files {
		_, isText := files[path].(string)
		if bytes, holdsBytes := held[path].(string); isText && holdsBytes {
			files[path] = bytes
		}
	}
}

func scalarsOf(node *document.Node, path string, at place) []scalar {
	switch node.Kind {
	case document.MappingNode:
		found := []scalar{}

		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			entry, name := at.below(key.Value, key.Line), strings.TrimPrefix(path+"."+key.Value, ".")
			found = append(found, scalar{place: entry, path: name, text: key.Value})
			found = append(found, scalarsOf(node.Content[i+1], name, entry)...)
		}

		return found
	case document.SequenceNode:
		found := []scalar{}

		for i, entry := range node.Content {
			found = append(found, scalarsOf(entry, fmt.Sprintf("%s[%d]", path, i), at.below(i, entry.Line))...)
		}

		return found
	case document.ScalarNode:
		return []scalar{{place: place{keys: at.keys, line: node.Line}, path: path, text: node.Value, binary: node.Tag == "!!binary"}}
	case document.AliasNode:
		return scalarsOf(node.Alias, path, at)
	default:
		return nil
	}
}

func checkTexts(node *document.Node, tool commands.Declaration) error {
	places := []string{}

	for _, key := range tool.Keys {
		if tool.IsPlace(key.Name) {
			places = append(places, key.Name)
		}
	}

	for _, held := range scalarsOf(node, "", place{}) {
		if strings.Contains(held.text, openPart) {
			return fmt.Errorf("%q still holds a part of an example, replace it", held.text)
		}

		for _, found := range mark.FindAllStringSubmatch(held.text, -1) {
			name := found[1]
			if slices.Contains(places, name) || !slices.ContainsFunc(places, func(place string) bool { return isMisspelled(name, place) }) {
				continue
			}

			return fmt.Errorf("%q holds {%s}, which is no place, the places are {%s}", held.text, name, strings.Join(places, "}, {"))
		}
	}

	return nil
}

func isMisspelled(name, place string) bool {
	edits := editsBetween(strings.ToLower(name), strings.ToLower(place))

	return edits <= 2 && edits*3 <= len(place)
}

func editsBetween(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}

	for i := range len(a) {
		diagonal := row[0]
		row[0] = i + 1

		for j := range len(b) {
			replaced := diagonal
			if a[i] != b[j] {
				replaced++
			}

			diagonal = row[j+1]
			row[j+1] = min(replaced, row[j]+1, row[j+1]+1)
		}
	}

	return row[len(b)]
}

func entryOf(node *document.Node, name string) (key, value *document.Node) {
	if node.Kind != document.MappingNode {
		return nil, nil
	}

	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == name {
			return node.Content[i], node.Content[i+1]
		}
	}

	return nil, nil
}

func placeOf(name, held *document.Node, message string) place {
	at := place{line: name.Line}
	section, _, _ := strings.Cut(message, " ")

	for _, part := range strings.Split(strings.TrimSuffix(section, ":"), ".") {
		name, entry, isEntry := strings.Cut(strings.TrimSuffix(part, "]"), "[")

		key, value := entryOf(held, name)
		if key == nil {
			break
		}

		at, held = at.below(key.Value, key.Line), value

		if i, err := strconv.Atoi(entry); isEntry && err == nil && i < len(held.Content) {
			held = held.Content[i]
			at = at.below(i, held.Line)
		}
	}

	for _, found := range scalarsOf(held, "", at) {
		if strings.Contains(message, strconv.Quote(found.text)) || strings.Contains(message, strconv.Quote(found.path)) {
			return found.place
		}
	}

	return at
}
