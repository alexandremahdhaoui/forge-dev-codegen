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

package refusal

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
)

const (
	Config      = "config"
	OpenAPI     = "openapi"
	Proto       = "proto"
	Wiring      = "wiring"
	Controllers = "controllers"

	controllersFile = "controllers.yaml"
)

var received = []string{Config, OpenAPI, Proto, Wiring}

type Entry interface {
	~struct {
		Document string `json:"document"`
		Message  string `json:"message"`
		Path     []any  `json:"path,omitempty"`
	}
}

type entry struct {
	Document string `json:"document"`
	Message  string `json:"message"`
	Path     []any  `json:"path,omitempty"`
}

type placed struct {
	cause    error
	document string
	path     []any
}

func (p *placed) Error() string { return p.cause.Error() }

func (p *placed) Unwrap() error { return p.cause }

func At(err error, path ...any) error { return In("", err, path...) }

func In(document string, err error, path ...any) error {
	if err == nil {
		return nil
	}

	return &placed{cause: err, document: document, path: path}
}

type elsewhere struct{ error }

func (e elsewhere) Unwrap() error { return e.error }

func InAnotherFile(err error) error {
	if err == nil {
		return nil
	}

	return elsewhere{err}
}

func IsPlaced(err error) bool {
	return err != nil && slices.ContainsFunc(entriesOf(err, entry{Document: Wiring}), entry.hasAPlace)
}

func (e entry) hasAPlace() bool {
	return len(e.Path) > 0 && slices.Contains(received, e.Document)
}

func Handler[I, O any, E Entry](document string, generate func(I) (*O, error), refusing func([]E) *O) func(context.Context, I) (*O, error) {
	return func(_ context.Context, input I) (*O, error) {
		output, err := generate(input)
		if err == nil {
			return output, nil
		}

		return refused(err, document, controllersOf(input), refusing)
	}
}

func Files[E Entry](refusals []E) []string {
	files := []string{}

	for _, refusal := range refusals {
		if document := entry(refusal).Document; !slices.Contains(received, document) && !slices.Contains(files, document) {
			files = append(files, document)
		}
	}

	return files
}

func controllersOf(input any) string {
	model := reflect.ValueOf(input)
	if model.Kind() != reflect.Struct || !model.FieldByName("SrcDir").IsValid() {
		return ""
	}

	cell := model.FieldByName("SrcDir").String()

	for above := "."; cell != ""; above = filepath.Join("..", above) {
		file := filepath.Join(above, controllersFile)
		if _, err := os.Stat(filepath.Join(cell, file)); err == nil {
			return filepath.ToSlash(file)
		}

		if directory, err := filepath.Abs(filepath.Join(cell, above)); err != nil || directory == filepath.Dir(directory) {
			break
		}
	}

	return ""
}

func refused[O any, E Entry](err error, document, controllers string, refusing func([]E) *O) (*O, error) {
	found := entriesOf(err, entry{Document: document, Message: err.Error()})

	for i := range found {
		if found[i].Document == Controllers && controllers != "" {
			found[i].Document = controllers
		}
	}

	isInControllers := func(e entry) bool { return controllers != "" && e.Document == controllers }
	if !slices.ContainsFunc(found, func(e entry) bool { return e.hasAPlace() || isInControllers(e) }) {
		return nil, err
	}

	refusals := make([]E, 0, len(found))

	for i, e := range found {
		if slices.ContainsFunc(found[:i], func(earlier entry) bool { return reflect.DeepEqual(earlier, e) }) {
			continue
		}

		if !slices.Contains(received, e.Document) && !isInControllers(e) {
			e.Document, e.Path = document, nil
		}

		refusals = append(refusals, E(e))
	}

	return refusing(refusals), nil
}

func entriesOf(err error, at entry) []entry {
	switch held := err.(type) {
	case elsewhere:
		inside := entriesOf(held.error, entry{Message: held.Error()})
		if !slices.ContainsFunc(inside, func(e entry) bool { return e.Document != Controllers }) {
			return inside
		}

		if at.Document == Controllers {
			at.Document, at.Path = "", nil
		}

		return []entry{at}
	case *placed:
		if held.document != "" {
			at.Document, at.Path = held.document, nil
		}

		at.Path = slices.Concat(at.Path, held.path)
		at.Message = held.cause.Error()

		return entriesOf(held.cause, at)
	case interface{ Unwrap() []error }:
		entries := []entry{}

		for _, cause := range held.Unwrap() {
			at.Message = cause.Error()
			entries = append(entries, entriesOf(cause, at)...)
		}

		return entries
	case interface{ Unwrap() error }:
		if cause := held.Unwrap(); cause != nil {
			return entriesOf(cause, at)
		}
	}

	return []entry{at}
}
