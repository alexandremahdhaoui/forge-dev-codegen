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

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clirust"
)

const openPart = "<REPLACE "

func OpenPart(what string) string {
	return openPart + what + ">"
}

var mark = regexp.MustCompile(`\{([A-Za-z0-9_-]+)\}`)

type scalar struct {
	path   string
	text   string
	line   int
	binary bool
}

type fileBytes struct {
	Files  map[string]any `yaml:"files"`
	Expect struct {
		Files map[string]any `yaml:"files"`
	} `yaml:"expect"`
}

func bytesOf(node *document.Node) (fileBytes, error) {
	for _, held := range scalarsOf(node, "") {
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

func scalarsOf(node *document.Node, path string) []scalar {
	switch node.Kind {
	case document.MappingNode:
		found := []scalar{}

		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			below := strings.TrimPrefix(path+"."+key.Value, ".")
			found = append(found, scalar{path: below, text: key.Value, line: key.Line})
			found = append(found, scalarsOf(node.Content[i+1], below)...)
		}

		return found
	case document.SequenceNode:
		found := []scalar{}

		for i, entry := range node.Content {
			found = append(found, scalarsOf(entry, fmt.Sprintf("%s[%d]", path, i))...)
		}

		return found
	case document.ScalarNode:
		return []scalar{{path: path, text: node.Value, line: node.Line, binary: node.Tag == "!!binary"}}
	case document.AliasNode:
		return scalarsOf(node.Alias, path)
	default:
		return nil
	}
}

func checkTexts(node *document.Node, tool clirust.Declaration) error {
	places := []string{}

	for _, key := range tool.Keys {
		if tool.IsPlace(key.Name) {
			places = append(places, key.Name)
		}
	}

	for _, held := range scalarsOf(node, "") {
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

func lineOf(name, held *document.Node, message string) int {
	line := name.Line
	section, _, _ := strings.Cut(message, " ")

	for _, part := range strings.Split(strings.TrimSuffix(section, ":"), ".") {
		name, entry, isEntry := strings.Cut(strings.TrimSuffix(part, "]"), "[")

		key, value := entryOf(held, name)
		if key == nil {
			break
		}

		line, held = key.Line, value

		if at, err := strconv.Atoi(entry); isEntry && err == nil && at < len(held.Content) {
			held = held.Content[at]
			line = held.Line
		}
	}

	for _, found := range scalarsOf(held, "") {
		if strings.Contains(message, strconv.Quote(found.text)) || strings.Contains(message, strconv.Quote(found.path)) {
			return found.line
		}
	}

	return line
}
