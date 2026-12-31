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
	"os"
	"path/filepath"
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
		"an unknown key":                  {"      default: table\n", "      default: table\n      short: o\n", `unknown key "short", the keys are columns, default, formats, selectedBy`},
		"a text instead of the block":     {"    formatting:\n      default: table\n" + allFormats, "    formatting: table\n", "formatting: it holds a text, it takes a map with the keys columns, default, formats, selectedBy"},
		"a line beside the formats":       {calls, calls + "    print: \"{name}\"\n", "it carries print and formatting, print writes one fixed line and formatting lets the user choose, keep one of them"},
		"an exit code beside the formats": {calls, calls + "    exitCodeWhenPrinted: 1\n", "it carries exitCodeWhenPrinted and formatting, and a format such as json prints an empty list too, so remove exitCodeWhenPrinted"},
		"a method without an answer":      {"Guests.list", "Guests.clear", "it carries formatting, and Guests.clear answers nothing"},
		"a secret in a type below":        {"Guests.list", "Guests.ticket", "a format shows every field of the answer, and Holder.code is a secret"},
		"bytes in the answer":             {"Guests.list", "Guests.picture", "a format shows every field of the answer, and Picture.content is bytes, which no format can show"},
		"a name that does not exist":      {"Guests.list", "Guests.room", "the format name prints the field name, and Room has no field name of the type string"},
		"a preview beside the formats":    {calls, "    preview: guests\n", `it carries preview, so everything else than the description and mcp comes from the command "guests"`},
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

const seating = listing + `      columns:
        - name: ROW
          value: seat.row
        - name: GUEST
          value: name
        - name: MOOD
          value: mood
`

func TestAWrongSelectionAndAWrongPlaceOfTheNameAreRefusedByName(t *testing.T) {
	const (
		program = "types:\n  Card:\n    person: Person\n  Person:\n    age: integer\n    name: string\n    nick:\n      optional: string\n  Wanted:\n    names:\n      list: string\n    town: string\ncontrollers:\n  Cards:\n    methods:\n      first:\n        input: Wanted\n        answer: Card\n      list:\n        input: Wanted\n        answer:\n          list: Card\n"
		cards   = "parameters:\n  names:\n    type: array\n    items:\n      type: string\n    default: []\n    description: Names on the cards\n  town:\n    type: string\n    description: Town of the people\ncommands:\n  cards:\n    description: Print the cards\n    arguments:\n      - town\n      - names\n    calls: Cards.list\n    formatting:\n      default: table\n      selectedBy: names\n      formats:\n        - json\n        - name\n        - table\n      columns:\n        - name: NAME\n          value: person.name\n"
	)

	_, tool, err := declared(t, cards, program)
	if err != nil {
		t.Fatal(err)
	}

	if got := tool.Commands[0].Formatting; got.SelectedBy != "names" || got.ColumnOfTheName().Value != "person.name" {
		t.Errorf("the manifest holds %+v", got)
	}

	withoutTable := strings.Replace(strings.Replace(cards, "        - table\n", "", 1), "default: table", "default: json", 1)
	if _, _, err := declared(t, withoutTable, program); err != nil {
		t.Errorf("the format name reads the column NAME also without the format table: %v", err)
	}

	for name, tc := range map[string]struct{ old, replacement, want string }{
		"an argument that does not exist":   {"selectedBy: names", "selectedBy: name", `selectedBy names "name", which is no argument of the command, the arguments are town, names`},
		"an argument that is no list":       {"selectedBy: names", "selectedBy: town", `selectedBy names the argument "town", which is no list, declare the argument with type: array`},
		"a method that answers one object":  {"Cards.list", "Cards.first", `selectedBy names "names", and Cards.first answers one Card, so every run gives one object, remove selectedBy`},
		"only formats without an object":    {"        - json\n", "", `selectedBy names "names", and only json and yaml can show one object without a list, add one of them to formats or remove selectedBy`},
		"a name that is a number":           {"person.name", "person.age", "the format name prints the column NAME, and Card has no text at person.age in every answer"},
		"a name that can be absent":         {"person.name", "person.nick", "the format name prints the column NAME, and Card has no text at person.nick in every answer"},
		"a name without a column NAME":      {"name: NAME", "name: PERSON", "the format name prints the field name, and Card has no field name of the type string, name the place of the text in a column with the name NAME"},
		"a default that holds a name":       {"    default: []\n", "    default:\n      - ada\n", `selectedBy names "names", and the default of this argument holds a value, so a run without a typed value would not give every object, write default: []`},
		"a column that no format reads":     {"      default: table\n      selectedBy: names\n      formats:\n        - json\n        - name\n        - table\n      columns:\n", "      default: json\n      formats:\n        - json\n        - name\n      columns:\n        - name: AGE\n          value: person.age\n", "no format reads the column AGE, table reads every column and name reads the column NAME, add one of them to formats or remove the column"},
		"a selection by a second parameter": {"    arguments:\n      - town\n      - names\n", "    parameters:\n      - names\n    arguments:\n      - town\n", `selectedBy names "names", which is no argument of the command, the arguments are town`},
	} {
		t.Run(name, func(t *testing.T) {
			doc := strings.Replace(cards, tc.old, tc.replacement, 1)
			if doc == cards {
				t.Fatalf("the commands never held %q", tc.old)
			}

			_, _, err := declared(t, doc, program)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want a refusal with %q, got %v", tc.want, err)
			}
		})
	}
}

func TestAColumnIsShownOnlyWithABooleanParameterOfItsCommand(t *testing.T) {
	const (
		program = "types:\n  Guest:\n    name: string\n    town: string\n  Choice:\n    allTowns: boolean\n    floor: string\ncontrollers:\n  Guests:\n    methods:\n      list:\n        input: Choice\n        answer:\n          list: Guest\n"
		guests  = "parameters:\n  allTowns:\n    type: boolean\n    default: false\n    description: Show the guests of every town\n  floor:\n    type: string\n    description: Floor of the guests\ncommands:\n  guests:\n    description: Print the guests\n    parameters:\n      - allTowns\n    arguments:\n      - floor\n    calls: Guests.list\n    formatting:\n      default: name\n      formats:\n        - name\n        - table\n      columns:\n        - name: NAME\n          value: name\n        - name: TOWN\n          value: town\n          shownWith: allTowns\n"
	)

	_, tool, err := declared(t, guests, program)
	if err != nil {
		t.Fatal(err)
	}

	if got := tool.Commands[0].Formatting.Columns[1].ShownWith; got != "allTowns" {
		t.Errorf("the manifest shows the column with %q", got)
	}

	for name, tc := range map[string]struct{ old, replacement, want string }{
		"an unknown parameter":             {"shownWith: allTowns", "shownWith: allTown", "the column TOWN has shownWith: allTown, which is no parameter of the command, the parameters are allTowns, floor"},
		"a text":                           {"shownWith: allTowns", "shownWith: floor", "the column TOWN has shownWith: floor, and this parameter has the type string, only a boolean shows or hides a column"},
		"the flag --force":                 {"shownWith: allTowns", "shownWith: force", "the column TOWN has shownWith: force, and --force chooses no columns, declare another boolean"},
		"no value":                         {"shownWith: allTowns", "shownWith: \"\"", "shownWith"},
		"no column that is always there":   {"          value: name\n", "          value: name\n          shownWith: allTowns\n", "every column carries shownWith, and a table needs one column that is always there, remove shownWith from one of them"},
		"no table":                         {"        - table\n      columns:\n        - name: NAME\n          value: name\n        - name: TOWN\n          value: town\n          shownWith: allTowns\n", "      columns:\n        - name: NAME\n          value: name\n          shownWith: allTowns\n        - name: TOWN\n          value: town\n", "the column NAME carries shownWith, and only the format table can hide a column, add table to formats or remove shownWith"},
		"a parameter of no command at all": {"shownWith: allTowns", "shownWith: homeDir", "the column TOWN has shownWith: homeDir, which is no parameter of the command"},
	} {
		t.Run(name, func(t *testing.T) {
			doc := strings.Replace(guests, tc.old, tc.replacement, 1)
			if doc == guests {
				t.Fatalf("the commands never held %q", tc.old)
			}

			if _, _, err := declared(t, doc, program); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want a refusal with %q, got %v", tc.want, err)
			}
		})
	}
}

func TestTheColumnsOfATableReachTheManifestInTheirDeclaredOrder(t *testing.T) {
	_, tool, err := declared(t, seating, guests)
	if err != nil {
		t.Fatal(err)
	}

	want := []cellmanifest.Column{{Name: "ROW", Value: "seat.row"}, {Name: "GUEST", Value: "name"}, {Name: "MOOD", Value: "mood"}}
	if got := tool.Commands[0].Formatting.Columns; !reflect.DeepEqual(got, want) {
		t.Errorf("the manifest holds %+v, want %+v", got, want)
	}
}

func TestATypeWithoutAFieldOfOneValueGetsATableWhenTheColumnsNameTheirPlaces(t *testing.T) {
	program := strings.Replace(guests, "  Room:\n", "  Room:\n    seat: Seat\n", 1)
	doc := "commands:\n  room:\n    description: Print the room\n    calls: Guests.room\n    formatting:\n      default: table\n      formats:\n        - table\n      columns:\n        - name: ROW\n          value: seat.row\n"

	if _, _, err := declared(t, doc, program); err != nil {
		t.Error(err)
	}
}

func columnOf(value string) string {
	return "    formatting:\n      default: table\n      formats:\n        - table\n      columns:\n        - name: HEAD\n          value: " + value + "\n"
}

func shelf(t *testing.T, output string) ([]commands.Command, error) {
	t.Helper()

	const program = "settings:\n  shelfDir:\n    type: string\n    format: directory\n    description: Directory of the files\ncontrollers:\n  Library:\n    ports:\n      - kind: readTypedDocuments\n        spec:\n          directory: shelfDir\n          schema: Medium\n    methods:\n      list:\n        answer:\n          list: Medium\n"

	const document = "components:\n  schemas:\n    Medium:\n      oneOf:\n        - $ref: \"#/components/schemas/Book\"\n        - $ref: \"#/components/schemas/Film\"\n      discriminator:\n        propertyName: kind\n    Head:\n      type: object\n      properties:\n        name:\n          type: string\n    Book:\n      type: object\n      required:\n        - kind\n        - title\n      properties:\n        kind:\n          type: string\n        head:\n          $ref: \"#/components/schemas/Head\"\n        pages:\n          type: integer\n        title:\n          type: string\n    Film:\n      type: object\n      required:\n        - kind\n      properties:\n        kind:\n          type: string\n        head:\n          $ref: \"#/components/schemas/Head\"\n        title:\n          type: string\n"

	root := t.TempDir()

	for name, content := range map[string]string{"controllers.yaml": program, "forge-dev.yaml": "openapi:\n  specPath: media.yaml\n", "media.yaml": document} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	spec, err := controllers.Read(root)
	if err != nil {
		t.Fatal(err)
	}

	doc := "commands:\n  media:\n    description: Print the media\n    calls: Library.list\n" + output
	found, _, err := commands.OfCell([]byte(doc), "library", "Shows media", spec)

	return found, err
}

func TestAColumnReadsAPlaceThatEachChoiceOfASchemaHas(t *testing.T) {
	found, err := shelf(t, columnOf("head.name"))
	if err != nil {
		t.Fatal(err)
	}

	names := []string{}
	for _, one := range found[0].Formatted {
		names = append(names, one.Name)
	}

	if want := []string{"Book", "Film", "Head", "Medium"}; !reflect.DeepEqual(names, want) {
		t.Errorf("the types are %v, want %v", names, want)
	}

	want := `the column HEAD reads pages, and Film has no field "pages", the fields are head, kind, title`
	if _, err := shelf(t, columnOf("pages")); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want a refusal with %q, got %v", want, err)
	}
}

func TestTheNameIsATextInEachChoiceOfASchema(t *testing.T) {
	nameAt := func(place string) string {
		return "    formatting:\n      default: name\n      formats:\n        - name\n      columns:\n        - name: NAME\n          value: " + place + "\n"
	}

	if _, err := shelf(t, nameAt("kind")); err != nil {
		t.Errorf("each choice has the text kind: %v", err)
	}

	want := "the format name prints the column NAME, and Medium has no text at title in every answer"
	if _, err := shelf(t, nameAt("title")); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want a refusal with %q, got %v", want, err)
	}
}

func TestAnAnswerWithSeveralFormsAsksForFormattingAndNeverForALine(t *testing.T) {
	want := "formatting is missing, Library.list answers list of Medium, which has several forms, and only a format such as yaml shows each form"

	for _, output := range []string{"", "    print: \"done\"\n"} {
		if _, err := shelf(t, output); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want a refusal with %q, got %v", want, err)
		}
	}
}

func TestAWrongColumnIsRefusedByName(t *testing.T) {
	for name, tc := range map[string]struct{ old, replacement, want string }{
		"a place that does not exist":      {"seat.row", "seat.rwo", `the column ROW reads seat.rwo, and Seat has no field "rwo", the fields are row`},
		"a first name that does not exist": {"seat.row", "place.row", `the column ROW reads place.row, and Guest has no field "place", the fields are mood, name, seat`},
		"a place that ends at a type":      {"seat.row", "seat", "the column ROW reads seat, and Guest.seat has the type optional of Seat, a column shows one value"},
		"a place below a text":             {"value: name", "value: name.first", `the column GUEST reads name.first, and Guest.name has the type string, which has no field "first"`},
		"a place below an enum":            {"value: mood", "value: mood.kind", `the column MOOD reads mood.kind, and Guest.mood has the type Mood, which has no field "kind"`},
		"a place with an empty name":       {"seat.row", "seat.", `the column ROW reads seat., and Seat has no field "", the fields are row`},
		"no value":                         {"          value: seat.row\n", "", "the column ROW has no value, write the place of the value below value, such as value: metadata.name"},
		"no name":                          {"        - name: ROW\n          value", "        - value", "column 1 has no name, write the title of the column below name, such as name: NAME"},
		"two columns with one name":        {"name: GUEST", "name: ROW", `two columns have the title "ROW"`},
		"a name with a space at the end":   {"name: ROW", `name: "ROW "`, `the title "ROW " of a column has a space at its start or end or a letter that no terminal shows`},
		"a name with a line break":         {"name: ROW", `name: "R\nW"`, `the title "R\nW" of a column has a space at its start or end or a letter that no terminal shows`},
		"an unknown key":                   {"          value: name\n", "          value: name\n          width: 3\n", `column 2: unknown key "width", the keys are name, shownWith, value`},
		"an empty list of columns":         {seating[strings.Index(seating, "      columns:"):], "      columns: []\n", "formatting: columns lists no value"},
		"columns without the format table": {"      default: table\n      formats:\n        - yaml\n        - table\n", "      default: yaml\n      formats:\n        - yaml\n", "no format reads the column ROW, table reads every column and name reads the column NAME, add one of them to formats or remove the column"},
	} {
		t.Run(name, func(t *testing.T) {
			doc := strings.Replace(seating, tc.old, tc.replacement, 1)
			if doc == seating {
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

	want := "the format table prints one column for each field with one value, and Room has only lists, maps and types, so write the place of each column below columns"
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
