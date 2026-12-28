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

package commands

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
)

func TestTheHintsOfEveryPortKindAreKnown(t *testing.T) {
	kinds, err := portkinds.Embedded()
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range kinds.Names() {
		if _, known := factsOfKinds[name]; !known {
			t.Errorf("factsOfKinds says nothing about the port kind %s", name)
		}
	}

	if len(factsOfKinds) != len(kinds.Names()) {
		t.Errorf("factsOfKinds names %d kinds, and %d exist", len(factsOfKinds), len(kinds.Names()))
	}
}

func TestThePortsOfAControllerDecideTheHintsOfATool(t *testing.T) {
	const program = `
settings:
  noteDir:
    type: string
    format: directory
    default: /notes
    description: Directory of the notes
types:
  Guest:
    id: string
stores:
  GuestStore:
    storage: hotel
    row: Guest
    key: id
    lookups: []
    adapters:
      - memory
controllers:
  Copy:
    ports:
      - kind: writeFile
        spec:
          directory: noteDir
    methods:
      save:
        changes: true
      show:
        answer: Guest
  Hotel:
    ports:
      - GuestStore
    methods:
      check:
        answer: Guest
  Join:
    ports:
      - kind: readFile
        spec:
          directory: noteDir
      - kind: writeFile
        spec:
          directory: noteDir
    methods:
      save:
        changes: true
  Portal:
    ports:
      - DoorClient
    methods:
      open: {}
`

	spec, err := controllers.Parse([]byte(program))
	if err != nil {
		t.Fatal(err)
	}

	for name, test := range map[string]struct {
		keys string
		want MCP
	}{
		"writing one text twice changes nothing more": {
			"calls: Copy.save\n    mcp:\n      enabled: true\n      readOnly: false",
			MCP{Enabled: true, IsDestructive: true, IsIdempotent: true},
		},
		"a method without changes never writes a file": {
			"calls: Copy.show\n    print: \"{id}\"\n    mcp:\n      enabled: true\n      readOnly: false",
			MCP{Enabled: true},
		},
		"a file that a command reads first can grow with each call": {
			"calls: Join.save\n    mcp:\n      enabled: true\n      readOnly: false",
			MCP{Enabled: true, IsDestructive: true},
		},
		"a store replaces rows and stays inside of the program": {
			"calls: Hotel.check\n    print: \"{id}\"\n    mcp:\n      enabled: true\n      readOnly: false",
			MCP{Enabled: true, IsDestructive: true},
		},
		"a command that only reads a store": {
			"calls: Hotel.check\n    print: \"{id}\"\n    mcp:\n      enabled: true\n      readOnly: true",
			MCP{Enabled: true, ReadOnly: true, IsIdempotent: true},
		},
		"a client of another server can do everything": {
			"calls: Portal.open\n    mcp:\n      enabled: false\n      readOnly: false",
			MCP{IsDestructive: true, IsOpenWorld: true},
		},
	} {
		t.Run(name, func(t *testing.T) {
			read, err := parse([]byte("commands:\n  play:\n    description: Play\n    "+test.keys+"\n"), "hotel", spec)
			if err != nil {
				t.Fatal(err)
			}

			if got := *read.Commands[0].MCP; got != test.want {
				t.Errorf("got  %+v\nwant %+v", got, test.want)
			}
		})
	}
}

func TestTheNameOfTheFlagForAgentsIsReservedInAProgramWithATool(t *testing.T) {
	const program = `
settings:
  mcp:
    type: string
    default: a
    description: Text
controllers:
  Reader:
    methods:
      read: {}
`

	spec, err := controllers.Parse([]byte(program))
	if err != nil {
		t.Fatal(err)
	}

	const tool = "    mcp:\n      enabled: true\n      readOnly: true\n"

	_, err = parse([]byte("parameters:\n  mcp:\n    type: string\n    default: a\n    description: Text\ncommands:\n  read:\n    description: Read\n    calls: Reader.read\n"+tool), "hotel", spec)

	for _, want := range []string{
		`parameter "mcp": the name is reserved, the generator adds the flag --mcp to every program with a tool for agents`,
		`the setting mcp of controllers.yaml has the name of the flag --mcp, which the generator adds to every program with a tool for agents, rename the setting`,
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}

func TestAWrongReadOnlyNamesTheMethodAndWhatItDoes(t *testing.T) {
	const program = `
settings:
  editorProgram:
    type: string
    format: program
    default: vi
    description: Program that edits a note
  noteDir:
    type: string
    format: directory
    default: /notes
    description: Directory of the notes
controllers:
  Editor:
    ports:
      - kind: runProgram
        spec:
          program: editorProgram
    methods:
      open:
        changes: true
  Note:
    ports:
      - kind: writeFile
        spec:
          directory: noteDir
    methods:
      write:
        changes: true
`

	spec, err := controllers.Parse([]byte(program))
	if err != nil {
		t.Fatal(err)
	}

	for call, want := range map[string]string{
		"Editor.open": `command "play": readOnly is true, but Editor.open starts a program. Write readOnly: false`,
		"Note.write":  `command "play": readOnly is true, but Note.write changes files. Write readOnly: false`,
	} {
		_, err := parse([]byte("commands:\n  play:\n    description: Play\n    calls: "+call+"\n    mcp:\n      enabled: false\n      readOnly: true\n"), "hotel", spec)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}

func TestAnAgentCallsNoCommandThatOpensAnEditor(t *testing.T) {
	const program = `
settings:
  shellProgram:
    type: string
    format: program
    default: sh
    description: Shell that starts the editor
  noteDir:
    type: string
    format: directory
    default: /notes
    description: Directory of the notes
controllers:
  Note:
    ports:
      - kind: editFile
        spec:
          directory: noteDir
          program: shellProgram
      - kind: writeFile
        spec:
          directory: noteDir
    methods:
      edit:
        changes: true
`

	spec, err := controllers.Parse([]byte(program))
	if err != nil {
		t.Fatal(err)
	}

	const commands = `commands:
  edit:
    description: Edit a note
    calls: Note.edit
    mcp:
      enabled: false
      readOnly: false
  show:
    description: Show the edit
    preview: edit
    mcp:
      enabled: false
      readOnly: true
`

	if _, err := parse([]byte(commands), "hotel", spec); err != nil {
		t.Errorf("enabled: false gives %v", err)
	}

	for _, name := range []string{"edit", "show"} {
		above, below, _ := strings.Cut(commands, "  "+name+":\n")
		content := above + "  " + name + ":\n" + strings.Replace(below, "enabled: false", "enabled: true", 1)
		want := `command "` + name + `": enabled is true, but the controller of Note.edit uses editFile, and an agent has no editor and no terminal. Write enabled: false, or move the method to a controller without editFile`

		if _, err := parse([]byte(content), "hotel", spec); err == nil || err.Error() != want {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}
