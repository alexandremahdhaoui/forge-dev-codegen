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

package yamltest_test

import (
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yamltest"
)

func TestAChangeReplacesAddsRemovesAndRenamesExactlyOnePlace(t *testing.T) {
	const document = "types:\n  Note:\n    title: string\n    tags:\n      - a\n      - b\n"

	for name, test := range map[string]struct{ path, value, want string }{
		"a value":             {"types/Note/title", "integer", "types:\n  Note:\n    title: integer\n    tags:\n      - a\n      - b\n"},
		"a value of two keys": {"types/Note/title", "type: string\nformat: uuid", "types:\n  Note:\n    title:\n      type: string\n      format: uuid\n    tags:\n      - a\n      - b\n"},
		"a new key":           {"types/Pass", "id: string", "types:\n  Note:\n    title: string\n    tags:\n      - a\n      - b\n  Pass:\n    id: string\n"},
		"a new entry":         {"types/Note/tags/2", "c", "types:\n  Note:\n    title: string\n    tags:\n      - a\n      - b\n      - c\n"},
		"a removed key":       {"types/Note/tags", "", "types:\n  Note:\n    title: string\n"},
		"a removed entry":     {"types/Note/tags/0", "", "types:\n  Note:\n    title: string\n    tags:\n      - b\n"},
		"a new name":          {"types/Note/title", "=> text", "types:\n  Note:\n    text: string\n    tags:\n      - a\n      - b\n"},
	} {
		if got := yamltest.Change(t, document, test.path, test.value); got != test.want {
			t.Errorf("%s gives\n%s\nwant\n%s", name, got, test.want)
		}
	}
}
