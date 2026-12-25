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

package lsprust

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	nodes "gopkg.in/yaml.v3"
	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
)

type spec struct {
	Documents map[string]fileKind
	source    []byte
}

type declared struct {
	Documents map[string]json.RawMessage `json:"documents"`
}

type fileKind struct {
	declaredKind

	Actions map[string]declaredAction
}

type declaredKind struct {
	Files    []string                   `json:"files"`
	FileType string                     `json:"fileType"`
	Schema   string                     `json:"schema"`
	Calls    map[string]string          `json:"calls"`
	Declared map[string]json.RawMessage `json:"actions"`
}

type declaredAction struct {
	Description string `json:"description"`
	Calls       string `json:"calls"`
}

type openapi struct {
	Components struct {
		Schemas map[string]any `json:"schemas"`
	} `json:"components"`
}

var (
	documentName    = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)
	typeOfNeovim    = regexp.MustCompile(`^[a-z0-9_-]+$`)
	wordsOfAMessage = regexp.MustCompile(`[A-Za-z0-9_-]+`)
)

func parseSpec(doc, described []byte) (spec, error) {
	s, err := decode(doc)
	if err == nil {
		err = s.check(described)
	}

	if err != nil {
		return spec{}, spec{source: doc}.located(err)
	}

	return s, nil
}

func decode(doc []byte) (spec, error) {
	raw, err := yaml.YAMLToJSONStrict(doc)
	if err != nil {
		return spec{}, fmt.Errorf("parsing the document: %w", err)
	}

	if err := configgen.RefuseASecondDocument(doc); err != nil {
		return spec{}, err
	}

	d := declared{}
	if err := configgen.Decode(raw, &d); err != nil {
		return spec{}, err
	}

	if len(d.Documents) == 0 {
		return spec{}, errors.New("documents is missing, it names each kind of file that the server handles")
	}

	s := spec{Documents: map[string]fileKind{}, source: doc}

	for _, name := range slices.Sorted(maps.Keys(d.Documents)) {
		if !documentName.MatchString(name) {
			return spec{}, fmt.Errorf("documents.%s: the name is not camel case", name)
		}

		kind, err := decodeKind(d.Documents[name])
		if err != nil {
			return spec{}, fmt.Errorf("documents.%s%w", name, err)
		}

		s.Documents[name] = kind
	}

	return s, nil
}

type FileKind struct {
	Files   []string
	Matches bool
}

func KindsOf(doc []byte) (map[string]FileKind, error) {
	s, err := decode(doc)
	kinds := map[string]FileKind{}

	for name, kind := range s.Documents {
		kinds[name] = FileKind{Files: kind.Files, Matches: kind.Calls[MatchEvent] != ""}
	}

	return kinds, err
}

func decodeKind(raw json.RawMessage) (fileKind, error) {
	kind := fileKind{Actions: map[string]declaredAction{}}
	if err := configgen.Decode(raw, &kind.declaredKind); err != nil {
		return fileKind{}, fmt.Errorf(": %w", err)
	}

	if kind.Calls != nil && len(kind.Calls) == 0 {
		return fileKind{}, errors.New(": calls is empty, remove the key")
	}

	if err := checkEvents(kind.Calls); err != nil {
		return fileKind{}, fmt.Errorf(".calls %w", err)
	}

	if kind.FileType != "" && !typeOfNeovim.MatchString(kind.FileType) {
		return fileKind{}, fmt.Errorf(": fileType is %q, a type of Neovim holds small letters, digits, - and _", kind.FileType)
	}

	if kind.Declared != nil && len(kind.Declared) == 0 {
		return fileKind{}, errors.New(": actions is empty, remove the key")
	}

	for _, name := range slices.Sorted(maps.Keys(kind.Declared)) {
		if !documentName.MatchString(name) {
			return fileKind{}, fmt.Errorf(".actions.%s: the name is not camel case", name)
		}

		a := declaredAction{}
		if err := configgen.Decode(kind.Declared[name], &a); err != nil {
			return fileKind{}, fmt.Errorf(".actions.%s: %w", name, err)
		}

		if a.Description == "" {
			return fileKind{}, fmt.Errorf(".actions.%s: description is missing, the editor shows this text in its menu", name)
		}

		if a.Calls == "" {
			return fileKind{}, fmt.Errorf(".actions.%s: calls is missing, name the method that answers the place to open, such as calls: Menu.sourceOfCopy", name)
		}

		kind.Actions[name] = a
	}

	return kind, nil
}

func (s spec) names() []string { return slices.Sorted(maps.Keys(s.Documents)) }

func (s spec) check(described []byte) error {
	schemas, err := schemasOf(described)
	if err != nil {
		return err
	}

	ownerOf := map[string]string{}
	ownerOfAction := map[string]string{}

	for _, name := range s.names() {
		if err := s.Documents[name].check(name, schemas, ownerOf); err != nil {
			return fmt.Errorf("documents.%s: %w", name, err)
		}

		for _, action := range slices.Sorted(maps.Keys(s.Documents[name].Actions)) {
			if owner, taken := ownerOfAction[action]; taken {
				return fmt.Errorf("documents.%s.actions.%s: documents.%s declares the same action, give each action its own name", name, action, owner)
			}

			ownerOfAction[action] = name
		}
	}

	return nil
}

func schemasOf(described []byte) ([]string, error) {
	var document openapi
	if err := yaml.Unmarshal(described, &document); err != nil {
		return nil, fmt.Errorf("parsing the document that openapi.specPath names: %w", err)
	}

	return slices.Sorted(maps.Keys(document.Components.Schemas)), nil
}

func (k fileKind) check(name string, schemas []string, ownerOf map[string]string) error {
	if len(k.Files) == 0 && k.Calls[MatchEvent] == "" {
		return errors.New("files and calls.match are missing, so no file belongs to this kind, write patterns such as menu.yaml or weeks/*.yaml below files")
	}

	for _, pattern := range k.Files {
		if err := checkPattern(pattern); err != nil {
			return fmt.Errorf("files names %q, %w", pattern, err)
		}

		for _, other := range slices.Sorted(maps.Keys(ownerOf)) {
			if (ownerOf[other] != name || other == pattern) && oneFileFitsBoth(pattern, other) {
				return fmt.Errorf("files names %q, and documents.%s names %q, so one file can fit both, give each file one document", pattern, ownerOf[other], other)
			}
		}

		ownerOf[pattern] = name
	}

	switch {
	case k.Schema == "" && k.Calls[CheckEvent] == "" && k.Calls[CheckOnSaveEvent] == "" && len(k.Actions) == 0:
		return errors.New("schema, calls.check, calls.checkOnSave and actions are missing, so the server would do nothing")
	case k.Schema == "" && k.Calls[NamesEvent] != "":
		return errors.New("calls.names needs schema, because only a schema refers to a name")
	case k.Schema == "":
		return nil
	case len(schemas) == 0:
		return fmt.Errorf("schema is %s, and forge-dev.yaml names no document with schemas below openapi.specPath", k.Schema)
	case !slices.Contains(schemas, k.Schema):
		return fmt.Errorf("schema is %s, the schemas of the OpenAPI document are %s", k.Schema, strings.Join(schemas, ", "))
	default:
		return nil
	}
}

func (s spec) located(err error) error {
	var root nodes.Node
	if nodes.Unmarshal(s.source, &root) != nil || len(root.Content) == 0 {
		return fmt.Errorf("reading lsp.yaml: %w", err)
	}

	line, held := root.Content[0].Line, root.Content[0]

	for _, word := range wordsOfAMessage.FindAllString(err.Error(), -1) {
		if key, value := entryOf(held, word); key != nil {
			line, held = key.Line, value
		}
	}

	if held.Kind == nodes.SequenceNode {
		for _, item := range held.Content {
			if strings.Contains(err.Error(), "names "+strconv.Quote(item.Value)+",") {
				line = item.Line
			}
		}
	}

	return fmt.Errorf("reading lsp.yaml: line %d: %w", line, err)
}

func entryOf(node *nodes.Node, name string) (*nodes.Node, *nodes.Node) {
	if node.Kind != nodes.MappingNode {
		return nil, nil
	}

	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == name {
			return node.Content[i], node.Content[i+1]
		}
	}

	return nil, nil
}
