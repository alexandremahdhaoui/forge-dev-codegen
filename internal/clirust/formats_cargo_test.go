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

package clirust_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	guestsAsTable = `IS NEW   MOOD        NAME   NOTE      VISITS   WEIGHT
true     very-loud   ada    a: b\nc   12       1.5
false    calm        8080   <none>    -1       2
`

	hostAsYAML = `drinks:
- title: tea & 🍋
isNew: true
marks:
  "8080": 1
mood: very-loud
name: ada
note: |-
  a: b
  c
seat:
  row: 2
visits: 12
weight: 1.5
`

	guestsAsJSON = `[
  {
    "drinks": [
      {
        "title": "tea & 🍋"
      }
    ],
    "isNew": true,
    "marks": {
      "8080": 1
    },
    "mood": "very-loud",
    "name": "ada",
    "note": "a: b\nc",
    "seat": {
      "row": 2
    },
    "visits": 12,
    "weight": 1.5
  },
  {
    "drinks": [],
    "isNew": false,
    "marks": {},
    "mood": "calm",
    "name": "8080",
    "visits": -1,
    "weight": 2.0
  }
]
`
)

func withoutSpaces(t *testing.T, text string) string {
	t.Helper()

	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(text)); err != nil {
		t.Errorf("%s is no JSON: %v", text, err)
	}

	return compact.String()
}

func TestAProgramWithFormatsIsRefusedWithTheNameOfTheMissingOrDoublePart(t *testing.T) {
	for name, test := range map[string]struct{ file, old, replacement, want string }{
		"no crate for JSON":              {"Cargo.toml", "\nserde_json = ", "\nother = ", "the format json of a command needs the crates serde_json, and "},
		"a type with the name of a file": {"controllers.yaml", "\ntypes:\n", "\ntypes:\n  Formatting:\n    kind: string\n", "writing the files for formatting in cli.yaml: two declarations of controllers.yaml both give the file src/types/zz_generated_formatting.rs, rename one of them"},
		"a controller with the name":     {"controllers.yaml", "controllers:\n", "controllers:\n  Formatting:\n    methods:\n      guest:\n        answer: Guest\n", "the name is reserved, the generator writes the controller that chooses the format of an answer"},
	} {
		t.Run(name, func(t *testing.T) {
			root := programtest.Copy(t, "testdata/party")

			cell, err := programtest.GenerateCell(t, root, "driver/cli")
			if err != nil {
				t.Fatal(err)
			}

			for file, content := range cell {
				programtest.Write(t, root, file, content)
			}

			programtest.Change(t, root, test.file, test.old, test.replacement)

			if _, err := programtest.GenerateRoot(t, root); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got %v, want %s", err, test.want)
			}
		})
	}
}

func TestACommandPrintsItsAnswerInTheFormatThatTheUserChooses(t *testing.T) {
	t.Parallel()

	root := programtest.Copy(t, "testdata/party")
	programtest.Build(t, root)

	party := memo{binary: filepath.Join(build(t, root), "party"), home: t.TempDir()}

	t.Run("a program with formats passes the four layer runs", func(t *testing.T) {
		programtest.CheckLayers(t, root)
	})

	t.Run("each format shows the same answer", func(t *testing.T) {
		for _, test := range []struct {
			words []string
			out   string
		}{
			{[]string{"guests"}, guestsAsTable},
			{[]string{"guests", "--output=table"}, guestsAsTable},
			{[]string{"guests", "-o", "name"}, "ada\n8080\n"},
			{[]string{"guests", "-oname"}, "ada\n8080\n"},
			{[]string{"guests", "--output", "json"}, guestsAsJSON},
			{[]string{"host"}, hostAsYAML},
			{[]string{"welcome"}, "Welcome ada\n"},
		} {
			party.run(t, "", test.words...).check(t, 0, test.out, "")
		}
	})

	t.Run("a table with columns shows only the values at their places in the declared order", func(t *testing.T) {
		party.run(t, "", "seats").check(t, 0, "SEAT ROW   GUEST\n2          ada\n<none>     8080\n", "")
		party.run(t, "", "seats", "--with-side").check(t, 0, "SEAT ROW   SIDE     GUEST\n2          <none>   ada\n<none>     <none>   8080\n", "")
		party.run(t, "", "seats", "--crowd=none").check(t, 0, "", "")
		party.run(t, "", "seats", "-o", "name").check(t, 0, "ada\n8080\n", "")
	})

	t.Run("an empty list has a form in each format", func(t *testing.T) {
		for format, out := range map[string]string{"json": "[]\n", "yaml": "[]\n", "table": "", "name": ""} {
			party.run(t, "", "guests", "--crowd=none", "--output="+format).check(t, 0, out, "")
		}
	})

	t.Run("one typed value of the selecting argument gives one object, and every other number gives a list", func(t *testing.T) {
		const (
			ada = "- person:\n    name: ada\n"
			bob = "- person:\n    name: bob\n"
			eve = "- person:\n    name: eve\n"
		)

		party.run(t, "", "cards", "-o", "yaml").check(t, 0, ada+bob+bob+eve, "")
		party.run(t, "", "cards", "ada", "-o", "yaml").check(t, 0, "person:\n  name: ada\n", "")
		party.run(t, "", "cards", "ada", "eve", "-o", "yaml").check(t, 0, ada+eve, "")
		party.run(t, "", "cards", "ada", "nobody", "-o", "yaml").check(t, 0, ada, "")
		party.run(t, "", "cards", "ada", "-o", "json").check(t, 0, "{\n  \"person\": {\n    \"name\": \"ada\"\n  }\n}\n", "")

		for name, count := range map[string]string{"bob": "2", "nobody": "0"} {
			party.run(t, "", "cards", name, "-o", "json").check(t, 1, "",
				"party: one value in cardNames selects one item, and the answer holds "+count+"\n")
		}
	})

	t.Run("a value of the variable selects like a typed value", func(t *testing.T) {
		party.env = []string{"PARTY_CARD_NAMES=eve"}
		party.run(t, "", "cards", "-o", "yaml").check(t, 0, "person:\n  name: eve\n", "")
		party.env = nil
	})

	t.Run("the format name prints the place of the column NAME", func(t *testing.T) {
		party.run(t, "", "cards", "-o", "name").check(t, 0, "ada\nbob\nbob\neve\n", "")
		party.run(t, "", "cards", "ada", "-o", "name").check(t, 0, "ada\n", "")
		party.run(t, "", "cards", "ada").check(t, 0, "NAME\nada\n", "")
	})

	t.Run("JSON refuses an infinite number, and YAML shows the number", func(t *testing.T) {
		party.run(t, "", "guests", "--crowd=endless", "-o", "json").check(t, 1, "",
			"party: writing JSON: JSON has no form for an infinite number and for NaN\n")

		if got := party.run(t, "", "guests", "--crowd=endless", "-o", "yaml"); got.code != 0 || !strings.Contains(got.out, "\n  weight: .inf\n") {
			t.Errorf("YAML gives %+v", got)
		}
	})

	t.Run("no format shows a part of a secret, also when the format changes the letters", func(t *testing.T) {
		for password, visits := range map[string]string{
			"-----BEGIN KEY-----\nMIIEvQ==\n-----END KEY-----\n": "0",
			"pass\nword\"1":        "0",
			"pass\tword\\1":        "0",
			"\u001b[31mpass\"word": "0",
			"password\u007f1":      "0",
			"12345678":             "hidden",
		} {
			for format, want := range map[string]string{
				"json": `{"drinks":[{"title":"hidden"}],"isNew":true,"marks":{"hidden":1},"mood":"very-loud","name":"hidden","note":"the password is hidden.\u009b` + "\u202e" + `","seat":{"row":2},"visits":` + strings.ReplaceAll(visits, "hidden", `"hidden"`) + `,"weight":1.5}`,
				"yaml": "drinks:\n- title: hidden\nisNew: true\nmarks:\n  hidden: 1\nmood: very-loud\nname: hidden\nnote: \"the password is hidden.\\x9B\u202e\"\nseat:\n  row: 2\nvisits: " + visits + "\nweight: 1.5\n",
				"name": "hidden\n",
				"table": "IS NEW   MOOD        NAME     NOTE                                    VISITS   WEIGHT\n" +
					`true     very-loud   hidden   the password is hidden.\u{9b}\u{202e}   ` + fmt.Sprintf("%-6s   1.5\n", visits),
			} {
				party.env = []string{"PARTY_PASSWORD=" + password}
				got := party.run(t, "", "badge", "--output="+format)

				out := got.out
				if format == "json" {
					out = withoutSpaces(t, out)
				}

				if got.code != 0 || out != want {
					t.Errorf("%s with the password %q prints\n%s\nwant\n%s", format, password, out, want)
				}
			}
		}

		party.env = nil
	})

	t.Run("a wrong format and a wrong place of the flag are refused by name", func(t *testing.T) {
		for _, test := range []struct {
			words []string
			want  string
		}{
			{[]string{"guests", "-o", "xml"}, "invalid value 'xml' for '--output <FORMAT>'\n  [possible values: json, name, table, yaml]"},
			{[]string{"host", "-o", "table"}, "invalid value 'table' for '--output <FORMAT>'\n  [possible values: json, yaml]"},
			{[]string{"welcome", "-o", "json"}, "party: unknown argument, see --help. The argument is not shown because it may contain a secret"},
			{[]string{"--output", "json", "guests"}, "party: --output is a flag of the command guests, so put it after guests"},
			{[]string{"--output=json", "guests"}, "party: --output is a flag of the command guests, so put it after guests"},
			{[]string{"-o", "json", "guests"}, "party: --output is a flag of the command guests, so put it after guests"},
			{[]string{"-ojson", "guests"}, "party: --output is a flag of the command guests, so put it after guests"},
			{[]string{"guests", "-o", "json", "-o", "yaml"}, "the argument '--output <FORMAT>' cannot be used multiple times"},
		} {
			if got := party.run(t, "", test.words...); got.code != 2 || got.out != "" || !strings.Contains(got.err, test.want) {
				t.Errorf("party %v gives %+v, want %s", test.words, got, test.want)
			}
		}
	})

	t.Run("the help shows the formats and the default", func(t *testing.T) {
		got := party.run(t, "", "guests", "--help")
		if want := "  -o, --output <FORMAT>            Format of the output [default: table] [possible values: json, name, table, yaml]\n"; !strings.Contains(got.out, want) {
			t.Errorf("the help misses %q\n%s", want, got.out)
		}
	})
}
