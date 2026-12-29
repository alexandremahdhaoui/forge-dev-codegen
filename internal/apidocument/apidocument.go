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
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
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

	reader *reader
}

type Parameter struct {
	Name     string
	In       string
	IsSecret bool
}

type Answer struct {
	Status string
	Line   int
	Column int
	Body   *Schema
}

type Schema struct {
	reader   *reader
	nodes    []*yaml.Node
	isSecret bool
}

const anyOtherStatus = "default"

var methods = []string{"delete", "get", "head", "options", "patch", "post", "put", "trace"}

type reader struct {
	root         *yaml.Node
	mistakes     []error
	secretNames  []string
	holdsSecrets bool
}

func Read(path string) (Document, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return Document{}, fmt.Errorf("reading the API document: %w", err)
	}

	root, err := yaml12.Read(text)
	if err != nil {
		return Document{}, fmt.Errorf("reading the API document %s: %w", path, err)
	}

	d := Document{Path: path}

	if len(root.Content) > 0 {
		r := &reader{root: root.Content[0]}
		d.Operations = r.operations()
		r.visit(r.root)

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
	mistake := fmt.Errorf("line %d: "+format, append([]any{at.Line}, values...)...)

	if !slices.ContainsFunc(r.mistakes, func(known error) bool { return known.Error() == mistake.Error() }) {
		r.mistakes = append(r.mistakes, mistake)
	}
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
	o := Operation{reader: r, Name: textOf(entry(method.value, "operationId")), Method: strings.ToUpper(method.key.Value), Line: method.key.Line}

	for _, list := range []*yaml.Node{entry(item, "parameters"), entry(method.value, "parameters")} {
		if list == nil {
			continue
		}

		for _, declared := range list.Content {
			declared = r.resolved(declared)
			schema := Schema{reader: r, nodes: []*yaml.Node{declared, entry(declared, "schema")}}
			parameter := Parameter{Name: textOf(entry(declared, "name")), In: textOf(entry(declared, "in")), IsSecret: schema.IsSecret()}
			o.Parameters = append(o.Parameters, parameter)

			if parameter.IsSecret {
				r.secretNames = append(r.secretNames, parameter.Name)
			}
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
			return &Schema{reader: r, nodes: []*yaml.Node{entry(media.value, "schema")}}
		}
	}

	return nil
}

func (r *reader) visit(node *yaml.Node) {
	r.resolved(node)

	r.holdsSecrets = r.holdsSecrets || isMarkedAsSecret(node)

	for _, field := range entriesOf(entry(node, "properties")) {
		if (Schema{reader: r, nodes: []*yaml.Node{field.value}}).holdsSecretEntries(map[*yaml.Node]bool{}) {
			r.secretNames = append(r.secretNames, field.key.Value)
		}
	}

	for _, below := range node.Content {
		r.visit(below)
	}
}

func referenceIn(node *yaml.Node) *yaml.Node {
	if reference := entry(node, "$ref"); reference != nil && reference.Kind == yaml.ScalarNode {
		return reference
	}

	return nil
}

func (r *reader) resolved(node *yaml.Node) *yaml.Node {
	seen := []string{}

	for {
		reference := referenceIn(node)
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

	path, err := url.PathUnescape(path)
	if !isHere || err != nil {
		return nil
	}

	node := r.root
	for name := range strings.SplitSeq(path, "/") {
		node = childOf(node, strings.NewReplacer("~1", "/", "~0", "~").Replace(name))
	}

	return node
}

func childOf(node *yaml.Node, name string) *yaml.Node {
	if node == nil || node.Kind != yaml.SequenceNode {
		return entry(node, name)
	}

	at, err := strconv.Atoi(name)
	if err != nil || at < 0 || at >= len(node.Content) {
		return nil
	}

	return node.Content[at]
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

func (o Operation) SchemaOf(status int) Schema {
	if answer, isDeclared := o.AnswerOf(status); isDeclared && answer.Body != nil {
		return *answer.Body
	}

	return Schema{reader: o.reader}
}

func (o Operation) MayTextHoldASecret() bool { return o.reader != nil && o.reader.holdsSecrets }

func (o Operation) FieldsOfTheBody() []string {
	if o.Body == nil {
		return nil
	}

	fields, _ := o.Body.Fields()

	return fields
}

func (s Schema) parts() []*yaml.Node {
	parts, next := []*yaml.Node{}, slices.Clone(s.nodes)

	for len(next) > 0 {
		node := next[0]
		next = next[1:]

		if node == nil || slices.Contains(parts, node) {
			continue
		}

		parts = append(parts, node)

		if reference := referenceIn(node); reference != nil {
			next = append(next, s.reader.named(reference.Value))
		}

		for _, key := range []string{"allOf", "anyOf", "oneOf"} {
			if list := entry(node, key); list != nil {
				next = append(next, list.Content...)
			}
		}
	}

	return parts
}

func (s Schema) below(find func(part *yaml.Node) *yaml.Node) Schema {
	found := Schema{reader: s.reader, isSecret: s.IsSecret()}

	for _, part := range s.parts() {
		if node := find(part); node != nil {
			found.nodes = append(found.nodes, node)
		}
	}

	return found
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
	field := s.below(func(part *yaml.Node) *yaml.Node { return entry(entry(part, "properties"), name) })
	if len(field.nodes) == 0 {
		field = s.below(func(part *yaml.Node) *yaml.Node { return entry(part, "additionalProperties") })
	}

	field.isSecret = field.isSecret || s.reader != nil && slices.Contains(s.reader.secretNames, name)

	return field
}

func (s Schema) Item() Schema {
	return s.below(func(part *yaml.Node) *yaml.Node { return entry(part, "items") })
}

func (s Schema) IsSecret() bool {
	return s.isSecret || slices.ContainsFunc(s.parts(), isMarkedAsSecret)
}

func (s Schema) holdsSecretEntries(seen map[*yaml.Node]bool) bool {
	if s.IsSecret() {
		return true
	}

	for _, key := range []string{"items", "additionalProperties"} {
		entries := s.below(func(part *yaml.Node) *yaml.Node { return entry(part, key) })
		entries.nodes = slices.DeleteFunc(entries.nodes, func(node *yaml.Node) bool { return seen[node] })

		for _, node := range entries.nodes {
			seen[node] = true
		}

		if len(entries.nodes) > 0 && entries.holdsSecretEntries(seen) {
			return true
		}
	}

	return false
}

func isMarkedAsSecret(node *yaml.Node) bool { return textOf(entry(node, "x-secret")) == "true" }

type pair struct{ key, value *yaml.Node }

func entriesOf(node *yaml.Node) []pair {
	if node != nil && node.Kind == yaml.AliasNode {
		node = node.Alias
	}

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
