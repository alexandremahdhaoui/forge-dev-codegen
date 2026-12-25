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
	"reflect"
	"slices"
)

const (
	Config      = "config"
	OpenAPI     = "openapi"
	Proto       = "proto"
	Wiring      = "wiring"
	Controllers = "controllers"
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

		return refused(err, document, refusing)
	}
}

func refused[O any, E Entry](err error, document string, refusing func([]E) *O) (*O, error) {
	found := entriesOf(err, entry{Document: document, Message: err.Error()})
	if !slices.ContainsFunc(found, entry.hasAPlace) {
		return nil, err
	}

	refusals := make([]E, 0, len(found))

	for i, e := range found {
		if slices.ContainsFunc(found[:i], func(earlier entry) bool { return reflect.DeepEqual(earlier, e) }) {
			continue
		}

		if !slices.Contains(received, e.Document) {
			e.Document, e.Path = document, nil
		}

		refusals = append(refusals, E(e))
	}

	return refusing(refusals), nil
}

func entriesOf(err error, at entry) []entry {
	switch held := err.(type) {
	case elsewhere:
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
