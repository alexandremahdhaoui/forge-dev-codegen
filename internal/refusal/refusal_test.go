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

package refusal_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
)

type entry struct {
	Document string        `json:"document"`
	Message  string        `json:"message"`
	Path     []interface{} `json:"path,omitempty"`
}

type output struct {
	files    []string
	refusals []entry
}

func answer(err error) (*output, error) {
	generate := func(string) (*output, error) { return &output{files: []string{"a"}}, err }

	return refusal.Handler(refusal.Wiring, generate, func(refusals []entry) *output {
		return &output{refusals: refusals}
	})(context.Background(), "")
}

func TestEachPlaceOfAnErrorBecomesOneRefusalWithTheTextBelowThePlace(t *testing.T) {
	unknown := errors.New("the key is unknown")

	for name, test := range map[string]struct {
		err  error
		want []entry
	}{
		"one place": {
			refusal.At(unknown, "commands", "greet"),
			[]entry{{refusal.Wiring, "the key is unknown", []any{"commands", "greet"}}},
		},
		"a place inside of a place": {
			fmt.Errorf("reading: %w", refusal.At(fmt.Errorf("command greet: %w", refusal.At(unknown, "arguments", 0)), "commands", "greet")),
			[]entry{{refusal.Wiring, "the key is unknown", []any{"commands", "greet", "arguments", 0}}},
		},
		"a text between the place and the mistake": {
			refusal.At(fmt.Errorf("calls: %w", unknown), "calls"),
			[]entry{{refusal.Wiring, "calls: the key is unknown", []any{"calls"}}},
		},
		"two mistakes with their own places": {
			refusal.At(fmt.Errorf("reading: %w", errors.Join(refusal.At(unknown, "a"), refusal.At(errors.New("too long"), "b"))), "commands"),
			[]entry{{refusal.Wiring, "the key is unknown", []any{"commands", "a"}}, {refusal.Wiring, "too long", []any{"commands", "b"}}},
		},
		"one mistake that two steps find": {
			errors.Join(fmt.Errorf("show: %w", refusal.At(unknown, "ports")), fmt.Errorf("write: %w", refusal.At(unknown, "ports"))),
			[]entry{{refusal.Wiring, "the key is unknown", []any{"ports"}}},
		},
		"another document": {
			refusal.At(refusal.In(refusal.Config, refusal.At(unknown, "calls"), "layout"), "commands"),
			[]entry{{refusal.Config, "the key is unknown", []any{"layout", "calls"}}},
		},
		"a mistake in a file of another cell": {
			errors.Join(refusal.At(unknown, "a"), refusal.InAnotherFile(fmt.Errorf("src/driver/rest: %w", refusal.In(refusal.Config, unknown, "layout")))),
			[]entry{{refusal.Wiring, "the key is unknown", []any{"a"}}, {refusal.Wiring, "src/driver/rest: the key is unknown", nil}},
		},
		"a mistake without a place beside a mistake with one": {
			errors.Join(refusal.At(unknown, "a"), errors.New("no Cargo.toml")),
			[]entry{{refusal.Wiring, "the key is unknown", []any{"a"}}, {refusal.Wiring, "no Cargo.toml", nil}},
		},
		"a mistake in a file that no generator receives beside a mistake with a place": {
			errors.Join(refusal.At(unknown, "a"), refusal.In(refusal.Controllers, refusal.At(errors.New("too long"), "types"))),
			[]entry{{refusal.Wiring, "the key is unknown", []any{"a"}}, {refusal.Wiring, "too long", nil}},
		},
	} {
		got, err := answer(test.err)
		if err != nil || got.files != nil || !reflect.DeepEqual(got.refusals, test.want) {
			t.Errorf("%s: got  %+v and %v\nwant %+v", name, got, err, test.want)
		}
	}
}

func TestAnErrorWithoutAPlaceStaysAnError(t *testing.T) {
	for _, wrong := range []error{
		errors.New("no Cargo.toml"),
		fmt.Errorf("emitting: %w", refusal.In(refusal.Controllers, refusal.At(errors.New("too long"), "types"))),
	} {
		if got, err := answer(wrong); got != nil || err == nil || err.Error() != wrong.Error() {
			t.Errorf("got %+v and %v, want the error %v", got, err, wrong)
		}
	}
}

func TestAnAnswerWithoutAnErrorAndAPlaceWithoutAnErrorStayEmpty(t *testing.T) {
	if got, err := answer(nil); err != nil || len(got.files) != 1 || got.refusals != nil {
		t.Errorf("got %+v and %v, want the files", got, err)
	}

	if err := errors.Join(refusal.At(nil, "a"), refusal.In(refusal.Config, nil, "a")); err != nil {
		t.Errorf("no mistake became the error %v", err)
	}
}

func TestAPlaceNeverChangesTheTextOfAnError(t *testing.T) {
	err := fmt.Errorf("reading: %w", refusal.In(refusal.Config, refusal.At(errors.New("too long"), "a", 1), "layout"))

	if err.Error() != "reading: too long" {
		t.Errorf("the build prints %q", err)
	}
}
