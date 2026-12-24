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

package clirust

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const wrappedFailure = "failed"

var errorValue = regexp.MustCompile(`\{([a-z][A-Za-z0-9]*)\}`)

type DeclaredError struct {
	Name    string
	Message string
}

func (e DeclaredError) Values() []string {
	names := []string{}

	for _, found := range errorValue.FindAllStringSubmatch(e.Message, -1) {
		if !slices.Contains(names, found[1]) {
			names = append(names, found[1])
		}
	}

	return names
}

func (e DeclaredError) Matches(text string) bool {
	fixed := errorValue.Split(e.Message, -1)
	for i := range fixed {
		fixed[i] = regexp.QuoteMeta(fixed[i])
	}

	return regexp.MustCompile(strings.Join(fixed, ".*")).MatchString(text)
}

func errorOf(name string, raw json.RawMessage, earlier []DeclaredError) (DeclaredError, error) {
	if !parameterName.MatchString(name) {
		return DeclaredError{}, fmt.Errorf("the name is not camel case")
	}

	if name == wrappedFailure {
		return DeclaredError{}, fmt.Errorf("the name is reserved, the generated CommandError::failed wraps the error of a port")
	}

	if !rustname.IsFieldName(name) {
		return DeclaredError{}, fmt.Errorf("the name gives no function of Rust")
	}

	for _, other := range earlier {
		if rustname.Snake(other.Name) == rustname.Snake(name) {
			return DeclaredError{}, fmt.Errorf("the error %q already has the name %s in Rust", other.Name, rustname.Snake(name))
		}
	}

	declared := DeclaredError{Name: name}
	if err := json.Unmarshal(raw, &declared.Message); err != nil {
		return DeclaredError{}, fmt.Errorf("the message is no text")
	}

	return declared, declared.check()
}

func (e DeclaredError) check() error {
	if strings.TrimSpace(e.Message) == "" {
		return fmt.Errorf("the message is empty")
	}

	if strings.ContainsFunc(e.Message, unicode.IsControl) {
		return fmt.Errorf("the message holds a line break or another control character")
	}

	fixed := errorValue.ReplaceAllString(e.Message, "")
	if strings.ContainsAny(fixed, "{}") {
		return fmt.Errorf("the message holds a brace that surrounds no name, a value is written as {title}")
	}

	if !strings.ContainsFunc(fixed, unicode.IsLetter) {
		return fmt.Errorf("the message %q holds no word of its own", e.Message)
	}

	for _, value := range e.Values() {
		if !rustname.IsFieldName(value) {
			return fmt.Errorf("the value {%s} gives no argument of a Rust function", value)
		}
	}

	return nil
}

type errorView struct {
	Function  string
	Arguments []string
	Format    string
	Shown     []string
}

func errorViewOf(e DeclaredError) errorView {
	view := errorView{Function: rustname.RustIdent(e.Name), Format: errorValue.ReplaceAllString(e.Message, "{}")}

	for _, value := range e.Values() {
		view.Arguments = append(view.Arguments, rustname.RustIdent(value))
	}

	for _, found := range errorValue.FindAllStringSubmatch(e.Message, -1) {
		view.Shown = append(view.Shown, rustname.RustIdent(found[1]))
	}

	return view
}
