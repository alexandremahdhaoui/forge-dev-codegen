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

package controllers

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const chainSeparator = ": "

var errorValue = regexp.MustCompile(`\{([a-z][A-Za-z0-9]*)\}`)

const (
	firstStatusOfAnError = 400
	lastStatusOfAnError  = 599
)

var functionsOfAnError = []string{"error_type", "http_status"}

type DeclaredError struct {
	Name       string
	Message    string
	HTTPStatus int
}

type declaredError struct {
	HTTPStatus *int   `json:"httpStatus"`
	Message    string `json:"message"`
}

func (s *Spec) readErrors(d document) error {
	for _, name := range slices.Sorted(maps.Keys(d.Errors)) {
		declared, err := errorOf(name, d.Errors[name])
		if err == nil {
			err = declared.CheckBeside(s.Errors)
		}

		if err != nil {
			return refusal.At(fmt.Errorf("error %q: %w", name, err), "errors", name)
		}

		s.Errors = append(s.Errors, declared)
	}

	return nil
}

func errorOf(name string, raw json.RawMessage) (DeclaredError, error) {
	if err := refuseAReservedName(name); err != nil {
		return DeclaredError{}, err
	}

	var d declaredError
	if err := configgen.Decode(raw, &d); err != nil {
		return DeclaredError{}, err
	}

	if d.Message == "" {
		return DeclaredError{}, fmt.Errorf("it has no message, a person reads the message")
	}

	declared := DeclaredError{Name: name, Message: d.Message}
	if d.HTTPStatus == nil {
		return declared, nil
	}

	if *d.HTTPStatus < firstStatusOfAnError || *d.HTTPStatus > lastStatusOfAnError {
		return DeclaredError{}, refusal.At(fmt.Errorf("httpStatus is %d, and the status of an error is a number from %d to %d", *d.HTTPStatus, firstStatusOfAnError, lastStatusOfAnError), "httpStatus")
	}

	declared.HTTPStatus = *d.HTTPStatus

	return declared, nil
}

func refuseAReservedName(name string) error {
	snake := rustname.Snake(name)

	if slices.Contains(functionsOfAnError, snake) {
		return fmt.Errorf("the name is reserved, the generator writes the function %s", snake)
	}

	for own := range ServerErrors() {
		if rustname.Snake(own) == snake {
			return fmt.Errorf("the name is reserved, a server gives the error %s itself", own)
		}
	}

	return nil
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

func (e DeclaredError) With(value string) string {
	return errorValue.ReplaceAllLiteralString(e.Message, value)
}

func (e DeclaredError) Matches(stderr string) bool {
	fixed := errorValue.Split(e.Message, -1)
	for i := range fixed {
		fixed[i] = regexp.QuoteMeta(fixed[i])
	}

	return regexp.MustCompile(chainSeparator + strings.Join(fixed, ".*") + `\n?$`).MatchString(stderr)
}

func (e DeclaredError) canPrintTheSameAs(other DeclaredError) bool {
	return meet(patternOf(e.Message), patternOf(other.Message))
}

const anyText = -1

func patternOf(message string) []rune {
	pattern := []rune{}

	for i, part := range errorValue.Split(message, -1) {
		if i > 0 {
			pattern = append(pattern, anyText)
		}

		pattern = append(pattern, []rune(part)...)
	}

	return pattern
}

func meet(a, b []rune) bool {
	reached := make([][]bool, len(a)+1)
	for i := range reached {
		reached[i] = make([]bool, len(b)+1)
	}

	for i := len(a); i >= 0; i-- {
		for j := len(b); j >= 0; j-- {
			endA, endB := i == len(a), j == len(b)

			switch {
			case endA && endB:
				reached[i][j] = true
			case !endA && a[i] == anyText:
				reached[i][j] = reached[i+1][j] || (!endB && reached[i][j+1])
			case !endB && b[j] == anyText:
				reached[i][j] = reached[i][j+1] || (!endA && reached[i+1][j])
			default:
				reached[i][j] = !endA && !endB && a[i] == b[j] && reached[i+1][j+1]
			}
		}
	}

	return reached[0][0]
}

func (e DeclaredError) CheckBeside(earlier []DeclaredError) error {
	if !camelCase.MatchString(e.Name) {
		return fmt.Errorf("the name is not camel case")
	}

	if !rustname.IsFieldName(e.Name) {
		return fmt.Errorf("the name gives no function of Rust")
	}

	for _, other := range earlier {
		if rustname.Snake(other.Name) == rustname.Snake(e.Name) {
			return fmt.Errorf("the error %q already has the name %s in Rust", other.Name, rustname.Snake(e.Name))
		}
	}

	if err := e.check(); err != nil {
		return err
	}

	for _, other := range earlier {
		if e.canPrintTheSameAs(other) {
			return fmt.Errorf("the message %q and the message %q of the error %q can print the same text, so no case can tell them apart", e.Message, other.Message, other.Name)
		}
	}

	return nil
}

func (e DeclaredError) check() error {
	inOneLine := strings.ReplaceAll(e.Message, "\n", " ")

	if strings.ContainsFunc(inOneLine, unicode.IsControl) {
		return fmt.Errorf("the message holds a control character, and only a line break is allowed")
	}

	if strings.Trim(e.Message, "\n") != e.Message {
		return fmt.Errorf("the message starts or ends with a line break, in YAML a text with more than one line starts with |-")
	}

	if _, _, err := ReadPattern("message", inOneLine); err != nil {
		return err
	}

	if strings.Contains(e.Message, chainSeparator) {
		return fmt.Errorf("the message holds %q, which separates the parts of an error chain", chainSeparator)
	}

	if !strings.ContainsFunc(errorValue.ReplaceAllString(e.Message, ""), unicode.IsLetter) {
		return fmt.Errorf("the message %q holds no word of its own", e.Message)
	}

	for _, value := range e.Values() {
		if !rustname.IsFieldName(value) {
			return fmt.Errorf("the value {%s} gives no argument of a Rust function", value)
		}
	}

	return nil
}

type ErrorFunction struct {
	Function  string
	Arguments []string
	Format    string
	Shown     []string
}

func (e DeclaredError) RustFunction() ErrorFunction {
	view := ErrorFunction{Function: rustname.RustIdent(e.Name), Format: errorValue.ReplaceAllString(e.Message, "{}")}

	for _, value := range e.Values() {
		view.Arguments = append(view.Arguments, rustname.RustIdent(value))
	}

	for _, found := range errorValue.FindAllStringSubmatch(e.Message, -1) {
		view.Shown = append(view.Shown, rustname.RustIdent(found[1]))
	}

	return view
}
