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

package livecall

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	document "gopkg.in/yaml.v3"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/apidocument"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

const withoutEncryption = "none"

type Declared struct {
	Document string `json:"document"`
	TLS      string `json:"tls"`
}

type Target struct {
	Name     string
	Document string

	operations []apidocument.Operation
}

type Targets []Target

func Read(rootDir string, declared map[string]Declared) (Targets, error) {
	targets := Targets{}

	for _, name := range slices.Sorted(maps.Keys(declared)) {
		held := declared[name]
		if held.TLS != withoutEncryption {
			return nil, fmt.Errorf("targets.%s.tls is %q, the only value is %s so far, and %s means without encryption", name, held.TLS, withoutEncryption, withoutEncryption)
		}

		path := held.Document
		if !filepath.IsAbs(path) {
			path = filepath.Join(rootDir, path)
		}

		read, err := apidocument.Read(path)
		if err != nil {
			return nil, fmt.Errorf("targets.%s: %w", name, err)
		}

		shown, err := seenFrom(rootDir, path)
		if err != nil {
			return nil, fmt.Errorf("targets.%s: %w", name, err)
		}

		targets = append(targets, Target{Name: name, Document: shown, operations: read.Operations})
	}

	return targets, nil
}

func seenFrom(rootDir, path string) (string, error) {
	root, err := filepath.Abs(rootDir)
	if err != nil {
		return "", fmt.Errorf("resolving %s: %w", rootDir, err)
	}

	if path, err = filepath.Abs(path); err != nil {
		return "", fmt.Errorf("resolving the document: %w", err)
	}

	return filepath.Rel(root, path)
}

func (t Target) Operations() []apidocument.Operation { return t.operations }

func (t Target) operation(name string) (apidocument.Operation, bool) {
	at := slices.IndexFunc(t.operations, func(o apidocument.Operation) bool { return o.Name == name })
	if at == -1 {
		return apidocument.Operation{}, false
	}

	return t.operations[at], true
}

func (t Targets) Of(call *vectorcase.Call) (Target, apidocument.Operation, error) {
	if len(t) == 0 {
		return Target{}, apidocument.Operation{}, errors.New("the stage names no targets, so no call finds its server")
	}

	holding, names, known := Targets{}, []string{}, []string{}

	for _, target := range t {
		for _, o := range target.operations {
			known = append(known, o.Name)
		}

		if _, holds := target.operation(call.Operation); holds {
			holding, names = append(holding, target), append(names, target.Name)
		}
	}

	at := slices.Index(names, call.At)

	switch {
	case len(holding) == 0:
		slices.Sort(known)

		return Target{}, apidocument.Operation{}, fmt.Errorf("no target has this operation, the operations are %s", strings.Join(slices.Compact(known), ", "))
	case call.At == "" && len(holding) > 1:
		return Target{}, apidocument.Operation{}, fmt.Errorf("the targets %s have this operation, name one of them with at", strings.Join(names, " and "))
	case call.At == "":
		at = 0
	case at == -1:
		return Target{}, apidocument.Operation{}, fmt.Errorf("at names %s, the targets with this operation are %s", call.At, strings.Join(names, ", "))
	case len(holding) == 1:
		return Target{}, apidocument.Operation{}, fmt.Errorf("only %s has this operation, so remove at", names[0])
	}

	o, _ := holding[at].operation(call.Operation)

	return holding[at], o, nil
}

func (t Targets) Check(cases []vectorcase.Case) error {
	mistakes := []error{}

	for _, c := range cases {
		for i, step := range slices.Concat(c.Steps, c.Cleanup) {
			if step.Call == nil {
				continue
			}

			if err := t.check(step); err != nil {
				keys := []any{c.Name, "steps", i}
				if i >= len(c.Steps) {
					keys = []any{c.Name, "cleanup", i - len(c.Steps)}
				}

				mistakes = append(mistakes, refusal.At(fmt.Errorf("line %d: case %q: call %s: %w", step.Line, c.Name, step.Call.Operation, err), keys...))
			}
		}
	}

	return errors.Join(mistakes...)
}

func (t Targets) check(step vectorcase.StoryStep) error {
	call := step.Call

	_, o, err := t.Of(call)
	if err != nil {
		return err
	}

	if step.Within != 0 && o.Method != http.MethodGet && o.Method != http.MethodHead {
		return fmt.Errorf("within repeats the step, and %s changes something", o.Method)
	}

	if err := checkInput(call.Input, o); err != nil {
		return err
	}

	answer, declared := o.AnswerOf(call.Status)
	if !declared {
		known := []string{}
		for _, a := range o.Answers {
			known = append(known, a.Status)
		}

		return fmt.Errorf("the document declares no answer %d for this operation, the answers are %s", call.Status, strings.Join(known, ", "))
	}

	switch {
	case call.Body == nil:
		return nil
	case answer.Body == nil:
		return fmt.Errorf("expect.body stands beside the status %d, and the document declares no body for this answer", call.Status)
	default:
		return checkNode("expect.body", call.Body, *answer.Body)
	}
}

func checkInput(input map[string]any, o apidocument.Operation) error {
	known := []string{}

	for _, parameter := range o.Parameters {
		known = append(known, parameter.Name)
		value, given := input[parameter.Name]

		switch value.(type) {
		case []any, map[string]any:
			return fmt.Errorf("input.%s holds a list or a map, and a %s takes one value", parameter.Name, parameter.In)
		}

		if !given && parameter.In == "path" {
			return fmt.Errorf("input has no %s, and the path %s needs the value", parameter.Name, o.Path)
		}
	}

	if o.Body == nil {
		return checkNames("input", slices.Sorted(maps.Keys(input)), known, false)
	}

	fields, isOpen := o.Body.Fields()
	if err := checkNames("input", slices.Sorted(maps.Keys(input)), slices.Concat(known, fields), isOpen); err != nil {
		return err
	}

	for _, name := range slices.Sorted(maps.Keys(input)) {
		if !slices.Contains(known, name) {
			if err := checkValue("input."+name, input[name], o.Body.Field(name)); err != nil {
				return err
			}
		}
	}

	return nil
}

func checkNames(at string, names, known []string, isOpen bool) error {
	for _, name := range names {
		if !isOpen && !slices.Contains(known, name) {
			known = slices.Compact(slices.Sorted(slices.Values(known)))

			return fmt.Errorf("%s.%s is no field, the fields are %s", at, name, strings.Join(known, ", "))
		}
	}

	return nil
}

func checkValue(at string, value any, schema apidocument.Schema) error {
	switch held := value.(type) {
	case map[string]any:
		names := slices.Sorted(maps.Keys(held))

		fields, isOpen := schema.Fields()
		if err := checkNames(at, names, fields, isOpen); err != nil {
			return err
		}

		for _, name := range names {
			if err := checkValue(at+"."+name, held[name], schema.Field(name)); err != nil {
				return err
			}
		}
	case []any:
		for i, item := range held {
			if err := checkValue(fmt.Sprintf("%s[%d]", at, i), item, schema.Item()); err != nil {
				return err
			}
		}
	}

	return nil
}

func checkNode(at string, node *document.Node, schema apidocument.Schema) error {
	var value any
	if err := node.Decode(&value); err != nil {
		return fmt.Errorf("reading %s: %w", at, err)
	}

	return checkValue(at, value, schema)
}
