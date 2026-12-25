// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package apidocument

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type Document struct {
	Path       string
	Operations []Operation
}

type Operation struct {
	Name       string
	Method     string
	Path       string
	Line       int
	Parameters []Parameter
	Body       *Schema
	Answers    []Answer
}

type Parameter struct {
	Name string
	In   string
}

type Answer struct {
	Status string
	Line   int
	Column int
	Body   *Schema
}

type Schema struct {
	reader *reader
	node   *yaml.Node
}

const anyOtherStatus = "default"

var methods = []string{"delete", "get", "head", "options", "patch", "post", "put", "trace"}

type reader struct {
	root     *yaml.Node
	mistakes []error
}

func Read(path string) (Document, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return Document{}, fmt.Errorf("reading the API document: %w", err)
	}

	var root yaml.Node
	if err := yaml.Unmarshal(text, &root); err != nil {
		return Document{}, fmt.Errorf("reading the API document %s: %w", path, err)
	}

	d := Document{Path: path}

	if len(root.Content) > 0 {
		r := &reader{root: root.Content[0]}
		d.Operations = r.operations()

		if err := errors.Join(r.mistakes...); err != nil {
			return Document{}, fmt.Errorf("reading the API document %s: %w", path, err)
		}
	}

	if len(d.Operations) == 0 {
		return Document{}, fmt.Errorf("reading the API document %s: it declares no operation below paths", path)
	}

	return d, nil
}

func (r *reader) refuse(at *yaml.Node, format string, values ...any) {
	r.mistakes = append(r.mistakes, fmt.Errorf("line %d: "+format, append([]any{at.Line}, values...)...))
}

func (r *reader) operations() []Operation {
	found := []Operation{}

	for _, path := range entriesOf(entry(r.root, "paths")) {
		item := r.resolved(path.value)

		for _, method := range entriesOf(item) {
			if !slices.Contains(methods, method.key.Value) {
				continue
			}

			o := r.operation(method, item)
			o.Path = path.key.Value

			switch {
			case o.Name == "":
				r.refuse(method.key, "%s %s has no operationId", o.Method, o.Path)
			case slices.ContainsFunc(found, func(earlier Operation) bool { return earlier.Name == o.Name }):
				r.refuse(method.key, "two operations have the name %s", o.Name)
			}

			found = append(found, o)
		}
	}

	return found
}

func (r *reader) operation(method pair, item *yaml.Node) Operation {
	o := Operation{Name: textOf(entry(method.value, "operationId")), Method: strings.ToUpper(method.key.Value), Line: method.key.Line}

	for _, list := range []*yaml.Node{entry(item, "parameters"), entry(method.value, "parameters")} {
		if list == nil {
			continue
		}

		for _, declared := range list.Content {
			declared = r.resolved(declared)
			o.Parameters = append(o.Parameters, Parameter{Name: textOf(entry(declared, "name")), In: textOf(entry(declared, "in"))})
		}
	}

	o.Body = r.bodyOf(r.resolved(entry(method.value, "requestBody")))

	for _, answer := range entriesOf(entry(method.value, "responses")) {
		o.Answers = append(o.Answers, Answer{
			Status: answer.key.Value, Line: answer.key.Line, Column: answer.key.Column, Body: r.bodyOf(r.resolved(answer.value)),
		})
	}

	return o
}

func (r *reader) bodyOf(holder *yaml.Node) *Schema {
	for _, media := range entriesOf(entry(holder, "content")) {
		name, _, _ := strings.Cut(media.key.Value, ";")
		if name == "application/json" || strings.HasSuffix(name, "+json") {
			return &Schema{reader: r, node: entry(media.value, "schema")}
		}
	}

	return nil
}

func (r *reader) resolved(node *yaml.Node) *yaml.Node {
	seen := []string{}

	for {
		reference := entry(node, "$ref")
		if reference == nil {
			return node
		}

		if slices.Contains(seen, reference.Value) {
			r.refuse(reference, "%s leads back to itself", reference.Value)

			return nil
		}

		seen = append(seen, reference.Value)

		if node = r.named(reference.Value); node == nil {
			r.refuse(reference, "%s names nothing in this document", reference.Value)

			return nil
		}
	}
}

func (r *reader) named(reference string) *yaml.Node {
	path, isHere := strings.CutPrefix(reference, "#/")
	if !isHere {
		return nil
	}

	node := r.root
	for name := range strings.SplitSeq(path, "/") {
		node = entry(node, strings.NewReplacer("~1", "/", "~0", "~").Replace(name))
	}

	return node
}

func (o Operation) AnswerOf(status int) (Answer, bool) {
	text := strconv.Itoa(status)

	for _, name := range []string{text, text[:1] + "XX", anyOtherStatus} {
		if at := slices.IndexFunc(o.Answers, func(a Answer) bool { return a.Status == name }); at != -1 {
			return o.Answers[at], true
		}
	}

	return Answer{}, false
}

func (s Schema) parts() []*yaml.Node {
	if s.node == nil {
		return nil
	}

	node := s.reader.resolved(s.node)
	parts := []*yaml.Node{node}

	for _, key := range []string{"allOf", "anyOf", "oneOf"} {
		if list := entry(node, key); list != nil {
			for _, part := range list.Content {
				parts = append(parts, Schema{reader: s.reader, node: part}.parts()...)
			}
		}
	}

	return parts
}

func (s Schema) Fields() (names []string, isOpen bool) {
	for _, part := range s.parts() {
		for _, field := range entriesOf(entry(part, "properties")) {
			names = append(names, field.key.Value)
		}

		more := entry(part, "additionalProperties")
		isOpen = isOpen || (more != nil && more.Value != "false")
	}

	slices.Sort(names)

	return slices.Compact(names), isOpen || len(names) == 0
}

func (s Schema) Required() []string {
	names := []string{}

	for _, part := range s.parts() {
		if list := entry(part, "required"); list != nil {
			for _, name := range list.Content {
				names = append(names, name.Value)
			}
		}
	}

	return names
}

func (s Schema) Field(name string) Schema {
	for _, part := range s.parts() {
		if field := entry(entry(part, "properties"), name); field != nil {
			return Schema{reader: s.reader, node: field}
		}
	}

	for _, part := range s.parts() {
		if more := entry(part, "additionalProperties"); more != nil && more.Kind == yaml.MappingNode {
			return Schema{reader: s.reader, node: more}
		}
	}

	return Schema{reader: s.reader}
}

func (s Schema) Item() Schema {
	for _, part := range s.parts() {
		if item := entry(part, "items"); item != nil {
			return Schema{reader: s.reader, node: item}
		}
	}

	return Schema{reader: s.reader}
}

func (s Schema) IsSecret() bool {
	return slices.ContainsFunc(s.parts(), func(part *yaml.Node) bool { return textOf(entry(part, "x-secret")) == "true" })
}

type pair struct{ key, value *yaml.Node }

func entriesOf(node *yaml.Node) []pair {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}

	entries := []pair{}
	for i := 0; i < len(node.Content); i += 2 {
		entries = append(entries, pair{key: node.Content[i], value: node.Content[i+1]})
	}

	return entries
}

func entry(node *yaml.Node, name string) *yaml.Node {
	for _, e := range entriesOf(node) {
		if e.key.Value == name {
			return e.value
		}
	}

	return nil
}

func textOf(node *yaml.Node) string {
	if node == nil {
		return ""
	}

	return node.Value
}
