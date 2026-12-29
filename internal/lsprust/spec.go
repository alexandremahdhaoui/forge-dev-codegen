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
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
)

type spec struct {
	Documents map[string]fileKind
}

type declared struct {
	Documents map[string]configgen.Entry `json:"documents"`
}

type fileKind struct {
	declaredKind

	Actions map[string]declaredAction
	isWrong bool
}

type declaredKind struct {
	Files    []string                   `json:"files"`
	FileType string                     `json:"fileType"`
	Schema   string                     `json:"schema"`
	Calls    map[string]string          `json:"calls"`
	Declared map[string]configgen.Entry `json:"actions"`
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
	documentName = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)
	typeOfNeovim = regexp.MustCompile(`^[a-z0-9_-]+$`)
)

func parseSpec(doc, described []byte) (spec, error) {
	s, err := decode(doc)
	if len(s.Documents) > 0 {
		err = errors.Join(err, s.check(described))
	}

	if err != nil {
		return s, fmt.Errorf("reading lsp.yaml: %w", err)
	}

	return s, nil
}

func decode(doc []byte) (spec, error) {
	raw, err := yaml12.ToJSON(doc)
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
		return spec{}, refusal.At(errors.New("documents is missing, it names each kind of file that the server handles"), "documents")
	}

	s := spec{Documents: map[string]fileKind{}}
	mistakes := []error{}

	for _, name := range slices.Sorted(maps.Keys(d.Documents)) {
		kind, err := decodeKind("documents."+name, name, d.Documents[name])
		if err != nil {
			mistakes = append(mistakes, refusal.At(err, "documents", name))
		}

		kind.isWrong = err != nil
		s.Documents[name] = kind
	}

	return s, errors.Join(mistakes...)
}

type FileKind struct {
	Files     []string
	Matches   bool
	HasSchema bool
}

func KindsOf(doc []byte) (map[string]FileKind, error) {
	s, err := decode(doc)
	kinds := map[string]FileKind{}

	for name, kind := range s.Documents {
		kinds[name] = FileKind{Files: kind.Files, Matches: kind.Calls[MatchEvent] != "", HasSchema: kind.Schema != ""}
	}

	return kinds, err
}

func decodeKind(owner, name string, declared configgen.Entry) (fileKind, error) {
	if !documentName.MatchString(name) {
		return fileKind{}, fmt.Errorf("%s: the name is not camel case", owner)
	}

	kind := fileKind{Actions: map[string]declaredAction{}}
	if err := declared.Decode(&kind.declaredKind); err != nil {
		return fileKind{}, fmt.Errorf("%s: %w", owner, err)
	}

	mistakes := []error{refusal.At(checkEvents(owner, kind.Calls), "calls")}

	if kind.Calls != nil && len(kind.Calls) == 0 {
		mistakes = append(mistakes, refusal.At(fmt.Errorf("%s: calls is empty, remove the key", owner), "calls"))
	}

	if kind.FileType != "" && !typeOfNeovim.MatchString(kind.FileType) {
		mistakes = append(mistakes, refusal.At(fmt.Errorf("%s: fileType is %q, a type of Neovim holds small letters, digits, - and _", owner, kind.FileType), "fileType"))
	}

	if kind.Declared != nil && len(kind.Declared) == 0 {
		mistakes = append(mistakes, refusal.At(fmt.Errorf("%s: actions is empty, remove the key", owner), "actions"))
	}

	for _, action := range slices.Sorted(maps.Keys(kind.Declared)) {
		a, err := decodeAction(action, kind.Declared[action])
		if err != nil {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("%s.actions.%s: %w", owner, action, err), "actions", action))
		}

		if a.Calls != "" {
			kind.Actions[action] = a
		}
	}

	return kind, errors.Join(mistakes...)
}

func decodeAction(name string, declared configgen.Entry) (declaredAction, error) {
	a := declaredAction{}

	if !documentName.MatchString(name) {
		return a, errors.New("the name is not camel case")
	}

	if err := declared.Decode(&a); err != nil {
		return a, err
	}

	if a.Description == "" {
		return a, errors.New("description is missing, the editor shows this text in its menu")
	}

	if a.Calls == "" {
		return a, errors.New("calls is missing, name the method that answers the place to open, such as calls: Menu.sourceOfCopy")
	}

	return a, nil
}

func (s spec) names() []string { return slices.Sorted(maps.Keys(s.Documents)) }

func (s spec) check(described []byte) error {
	schemas, err := schemasOf(described)
	if err != nil {
		return err
	}

	ownerOf := map[string]string{}
	ownerOfAction := map[string]string{}
	mistakes := []error{}

	for _, name := range s.names() {
		if s.Documents[name].isWrong {
			continue
		}

		if err := s.Documents[name].check(name, schemas, ownerOf); err != nil {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("documents.%s: %w", name, err), "documents", name))
		}

		for _, action := range slices.Sorted(maps.Keys(s.Documents[name].Actions)) {
			if owner, taken := ownerOfAction[action]; taken {
				same := fmt.Errorf("documents.%s.actions.%s: documents.%s declares the same action, give each action its own name", name, action, owner)
				mistakes = append(mistakes, refusal.At(same, "documents", name, "actions", action))
			}

			ownerOfAction[action] = name
		}
	}

	return errors.Join(mistakes...)
}

func schemasOf(described []byte) ([]string, error) {
	raw, err := yaml12.ToJSON(described)
	if err != nil {
		return nil, fmt.Errorf("parsing the document that openapi.specPath names: %w", err)
	}

	var document openapi
	if err := configgen.DecodeKnownKeys(raw, &document); err != nil {
		return nil, refusal.In(refusal.OpenAPI, fmt.Errorf("parsing the document that openapi.specPath names: %w", err))
	}

	return slices.Sorted(maps.Keys(document.Components.Schemas)), nil
}

func (k fileKind) check(name string, schemas []string, ownerOf map[string]string) error {
	if len(k.Files) == 0 && k.Calls[MatchEvent] == "" {
		return errors.New("files and calls.match are missing, so no file belongs to this kind, write patterns such as menu.yaml or weeks/*.yaml below files")
	}

	for i, pattern := range k.Files {
		if err := checkPattern(pattern); err != nil {
			return refusal.At(fmt.Errorf("files names %q, %w", pattern, err), "files", i)
		}

		for _, other := range slices.Sorted(maps.Keys(ownerOf)) {
			if (ownerOf[other] != name || other == pattern) && oneFileFitsBoth(pattern, other) {
				return refusal.At(fmt.Errorf("files names %q, and documents.%s names %q, so one file can fit both, give each file one document", pattern, ownerOf[other], other), "files", i)
			}
		}

		ownerOf[pattern] = name
	}

	switch {
	case k.Schema == "" && k.Calls[LintEvent] == "" && k.Calls[LintOnSaveEvent] == "" && len(k.Actions) == 0:
		return errors.New("schema, calls.lint, calls.lintOnSave and actions are missing, so the server would do nothing")
	case k.Schema == "" && k.Calls[NamesEvent] != "":
		return refusal.At(errors.New("calls.names needs schema, because only a schema refers to a name"), "calls", NamesEvent)
	case k.Schema == "":
		return nil
	case len(schemas) == 0:
		return refusal.At(fmt.Errorf("schema is %s, and forge-dev.yaml names no document with schemas below openapi.specPath", k.Schema), "schema")
	case !slices.Contains(schemas, k.Schema):
		return refusal.At(fmt.Errorf("schema is %s, the schemas of the OpenAPI document are %s", k.Schema, strings.Join(schemas, ", ")), "schema")
	default:
		return nil
	}
}
