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

package tuirust

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/commands"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
)

const MaxTickMs = 60000

var namedKeys = map[string]string{
	"backspace": "Input::Backspace",
	"down":      "Input::Down",
	"enter":     "Input::Enter",
	"escape":    "Input::Escape",
	"left":      "Input::Left",
	"right":     "Input::Right",
	"space":     "Input::Char(' ')",
	"up":        "Input::Up",
}

type spec struct {
	Command string                     `json:"command"`
	TickMs  int                        `json:"tickMs"`
	Keys    map[string][]string        `json:"keys"`
	Calls   map[string]configgen.Entry `json:"calls"`
}

func parseSpec(doc []byte) (spec, error) {
	raw, err := yaml12.ToJSON(doc)
	if err != nil {
		return spec{}, fmt.Errorf("reading the terminal document: %w", err)
	}

	if err := configgen.RefuseASecondDocument(doc); err != nil {
		return spec{}, fmt.Errorf("reading the terminal document: %w", err)
	}

	s := spec{}
	if err := configgen.Decode(raw, &s); err != nil {
		return spec{}, fmt.Errorf("reading the terminal document: %w", err)
	}

	return s, nil
}

func (s spec) check() error {
	mistakes := []error{}

	if s.TickMs < 1 || s.TickMs > MaxTickMs {
		mistakes = append(mistakes, refusal.At(fmt.Errorf("tickMs is %d, and it is a number from 1 to %d", s.TickMs, MaxTickMs), "tickMs"))
	}

	if s.Command != "" {
		if err := commands.CheckName(s.Command); err != nil {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("command %q: %w", s.Command, err), "command"))
		}
	}

	if len(s.Keys) == 0 {
		mistakes = append(mistakes, refusal.At(fmt.Errorf("keys is missing, it maps each action to its keys"), "keys"))
	}

	places := map[string]string{}

	for _, action := range s.actions() {
		if len(s.Keys[action]) == 0 {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("keys.%s holds no key", action), "keys", action))
		}

		for i, key := range s.Keys[action] {
			if _, err := patternOf(key); err != nil {
				mistakes = append(mistakes, refusal.At(fmt.Errorf("keys.%s: %w", action, err), "keys", action, i))
			}

			if other, taken := places[key]; taken {
				mistakes = append(mistakes, refusal.At(fmt.Errorf("%s and keys.%s both hold the key %q", other, action, key), "keys", action, i))
			}

			places[key] = "keys." + action
		}
	}

	if err := errors.Join(mistakes...); err != nil {
		return fmt.Errorf("reading the terminal document: %w", err)
	}

	return nil
}

func (s spec) actions() []string { return slices.Sorted(maps.Keys(s.Keys)) }

func patternOf(key string) (string, error) {
	if pattern, named := namedKeys[key]; named {
		return pattern, nil
	}

	r, _ := utf8.DecodeRuneInString(key)

	switch {
	case utf8.RuneCountInString(key) != 1 || r <= ' ':
		return "", fmt.Errorf("%q is no key, a key is one character or one of %s", key, strings.Join(slices.Sorted(maps.Keys(namedKeys)), ", "))
	case r == '\'' || r == '\\':
		return `Input::Char('\` + key + `')`, nil
	default:
		return "Input::Char('" + key + "')", nil
	}
}
