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

package controllers_test

import (
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
)

func TestADeclaredErrorMatchesOnlyTheCompleteLastPartOfTheChain(t *testing.T) {
	for name, test := range map[string]struct {
		message, stderr string
		matches         bool
	}{
		"the complete last part":        {"the file is broken", "memo: Nothing changed: the file is broken\n", true},
		"a value between two words":     {"the memo \"{title}\" has no text", "memo: Nothing changed: the memo \"today\" has no text\n", true},
		"a value at the end":            {"the title is {title}", "memo: running show: the title is a: b\n", true},
		"a warning before the error":    {"the file is broken", "Kept: a.txt\nmemo: the file is broken\n", true},
		"the start of the last part":    {"the file", "memo: Nothing changed: the file is broken\n", false},
		"the end of the last part":      {"file is broken", "memo: Nothing changed: the file is broken\n", false},
		"a part in the middle":          {"Nothing changed", "memo: Nothing changed: the file is broken\n", false},
		"a line before the last line":   {"the file is broken", "memo: the file is broken\nKept: a.txt\n", false},
		"a text without the tool first": {"the file is broken", "the file is broken\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := (controllers.DeclaredError{Name: "a", Message: test.message}).Matches(test.stderr); got != test.matches {
				t.Fatalf("%q matches %q: %t, want %t", test.message, test.stderr, got, test.matches)
			}
		})
	}
}
