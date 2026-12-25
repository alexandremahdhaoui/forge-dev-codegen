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

package commands_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/commands"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const (
	guests = `
types:
  Guest:
    name: string
    mood: Mood
    seat:
      optional: Seat
  Mood:
    enum:
      - calm
      - loud
  Picture:
    name: string
    content: bytes
  Room:
    guests:
      list: Guest
  Seat:
    row: integer
  Ticket:
    name: string
    holder: Holder
  Holder:
    code:
      type: string
      x-secret: true
controllers:
  Guests:
    methods:
      clear: {}
      list:
        answer:
          list: Guest
      picture:
        answer: Picture
      room:
        answer: Room
      ticket:
        answer: Ticket
`

	listing = `
commands:
  guests:
    description: Print the guests
    calls: Guests.list
    formatting:
      default: table
      formats:
        - yaml
        - table
        - json
        - name
`

	allFormats = "      formats:\n        - yaml\n        - table\n        - json\n        - name\n"
)

func declared(t *testing.T, doc, program string) ([]commands.Command, cellmanifest.Tool, error) {
	t.Helper()

	spec, err := controllers.Parse([]byte(program))
	if err != nil {
		t.Fatalf("reading the controllers: %v", err)
	}

	return commands.OfCell([]byte(doc), "party", "Plan a party", spec)
}

func TestTheFormatsOfACommandReachTheManifestInTheOrderOfTheAlphabet(t *testing.T) {
	_, tool, err := declared(t, listing, guests)
	if err != nil {
		t.Fatal(err)
	}

	want := &cellmanifest.Formatting{Default: "table", Formats: []string{"json", "name", "table", "yaml"}}
	if got := tool.Commands[0].Formatting; !reflect.DeepEqual(got, want) {
		t.Errorf("the manifest holds %+v, want %+v", got, want)
	}
}

func TestAFormattedAnswerNamesEachTypeThatItReaches(t *testing.T) {
	found, _, err := declared(t, listing, guests)
	if err != nil {
		t.Fatal(err)
	}

	names := []string{}
	for _, one := range found[0].Formatted {
		names = append(names, one.Name)
	}

	if want := []string{"Guest", "Mood", "Seat"}; !reflect.DeepEqual(names, want) {
		t.Errorf("the types are %v, want %v", names, want)
	}
}

func TestAWrongFormattingIsRefusedByName(t *testing.T) {
	const (
		known = "the formats are json, name, table, yaml"
		calls = "    calls: Guests.list\n"
	)

	for name, tc := range map[string]struct{ old, replacement, want string }{
		"no default":                      {"      default: table\n", "", "formatting names no default, write one of the formats below default, such as default: table"},
		"no format":                       {allFormats, "", "formatting names no format, " + known},
		"an empty list of formats":        {allFormats, "      formats: []\n", "formatting: formats lists no value"},
		"an unknown format":               {"        - json\n", "        - xml\n", `formatting names the format "xml", ` + known},
		"a format that stands twice":      {"        - json\n", "        - yaml\n", `formatting names the format "yaml" twice`},
		"a default that is no format":     {"        - table\n", "", "the default is table, and formats does not list it, the listed formats are json, name, yaml"},
		"an unknown key":                  {"      default: table\n", "      default: table\n      short: o\n", `unknown key "short", the keys are default, formats`},
		"a text instead of the block":     {"    formatting:\n      default: table\n" + allFormats, "    formatting: table\n", "formatting: it holds a text, it takes a map with the keys default, formats"},
		"a line beside the formats":       {calls, calls + "    print: \"{name}\"\n", "it carries print and formatting, print writes one fixed line and formatting lets the user choose, keep one of them"},
		"an exit code beside the formats": {calls, calls + "    exitCodeWhenPrinted: 1\n", "it carries exitCodeWhenPrinted and formatting, and a format such as json prints an empty list too, so remove exitCodeWhenPrinted"},
		"a method without an answer":      {"Guests.list", "Guests.clear", "it carries formatting, and Guests.clear answers nothing"},
		"a secret in a type below":        {"Guests.list", "Guests.ticket", "a format shows every field of the answer, and Holder.code is a secret"},
		"bytes in the answer":             {"Guests.list", "Guests.picture", "a format shows every field of the answer, and Picture.content is bytes, which no format can show"},
		"a name that does not exist":      {"Guests.list", "Guests.room", "the format name prints the field name, and Room has no field name of the type string"},
		"a preview beside the formats":    {calls, "    preview: guests\n", `it carries preview, so everything else than the description comes from the command "guests"`},
		"a parameter with the same name":  {"\ncommands:\n", "\nparameters:\n  output:\n    type: string\n    default: a\n    description: Place\ncommands:\n", `parameter "output": the name is reserved, the generator adds the flag --output to every command with formatting`},
	} {
		t.Run(name, func(t *testing.T) {
			doc := strings.Replace(listing, tc.old, tc.replacement, 1)
			if doc == listing {
				t.Fatalf("the commands never held %q", tc.old)
			}

			_, _, err := declared(t, doc, guests)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want a refusal with %q, got %v", tc.want, err)
			}
		})
	}
}

func TestATableNeedsAFieldWithOneValue(t *testing.T) {
	doc := strings.Replace(strings.Replace(listing, "Guests.list", "Guests.room", 1), "        - name\n", "", 1)

	_, _, err := declared(t, doc, guests)

	want := "the format table prints one column for each field with one value, and Room has only lists, maps and types"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("want a refusal with %q, got %v", want, err)
	}
}

func TestASettingWithTheNameOfTheFlagIsRefused(t *testing.T) {
	program := "settings:\n  output:\n    type: string\n    default: a\n    description: Place\n" + guests

	_, _, err := declared(t, listing, program)

	want := `the setting output of controllers.yaml has the name of the flag --output, which the generator adds to every command with formatting, rename the setting`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("want a refusal with %q, got %v", want, err)
	}
}

func TestAProgramWithoutFormattingMayNameAParameterOutput(t *testing.T) {
	doc := "parameters:\n  output:\n    type: string\n    default: a\n    description: Place\ncommands:\n  clear:\n    description: Clear\n    calls: Guests.clear\n    parameters:\n      - output\n"
	program := strings.Replace(guests, "      clear: {}\n", "      clear:\n        input: Place\n", 1)
	program = strings.Replace(program, "types:\n", "types:\n  Place:\n    output: string\n", 1)

	if _, tool, err := declared(t, doc, program); err != nil || tool.Commands[0].Formatting != nil {
		t.Errorf("a parameter output without formatting gives %v", err)
	}
}
