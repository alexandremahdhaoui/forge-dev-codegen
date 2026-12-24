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

package restrust_test

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	restCell    = "src/driver/rest/forge-dev.yaml"
	playersCell = "src/driver/players/forge-dev.yaml"
	notesClient = "src/adapter/notes_client/forge-dev.yaml"
	notesFile   = "api/notes.v1.yaml"
	playersFile = "api/players.v1.yaml"
	callsFile   = "controllers.yaml"
)

func TestADifferenceBetweenTheDocumentAndTheControllerIsRefusedUnlessTheMappingExplainsIt(t *testing.T) {
	for what, tc := range map[string]struct{ cell, file, old, replacement, want string }{
		"an operation without an entry":               {"driver/rest", restCell, "    refuse: { method: Note.refuse }\n", "", "refuse"},
		"an entry without an operation":               {"driver/rest", restCell, "    refuse: {", "    reject: {", "reject"},
		"a controller that nobody declares":           {"driver/rest", restCell, "Note.refuse", "Refusal.refuse", "Refusal"},
		"a method that nobody declares":               {"driver/rest", restCell, "Note.refuse", "Note.reject", "reject"},
		"a parameter that the controller lacks":       {"driver/rest", restCell, "Note.remove, request: { id: noteId }", "Note.remove", "noteId"},
		"a field that no parameter fills":             {"driver/rest", callsFile, "  Refusal: { reason: string }", "  Refusal: { reason: string, code: string }", "code"},
		"a mapping of an unknown controller field":    {"driver/rest", restCell, "Note.remove, request: { id: noteId }", "Note.remove, request: { id: noteId, name: noteId }", "name"},
		"a mapping of an unknown outside field":       {"driver/rest", restCell, "Note.remove, request: { id: noteId }", "Note.remove, request: { id: key }", "key"},
		"a property that the answer lacks":            {"driver/rest", restCell, ", reply: { id: noteId }", "", "noteId"},
		"another type of a field":                     {"driver/rest", callsFile, "pages: { optional: integer }, tone: Mood }", "pages: { optional: string }, tone: Mood }", "pages"},
		"a required field for an optional property":   {"driver/rest", callsFile, "pages: { optional: integer }, tone: Mood }", "pages: integer, tone: Mood }", "pages"},
		"a value that the type lacks":                 {"driver/rest", callsFile, "  Mood: { enum: [calm, very-loud] }", "  Mood: { enum: [calm] }", `outside it can be "very-loud", and Mood has only calm`},
		"a value that the document lacks":             {"driver/rest", callsFile, "  Mood: { enum: [calm, very-loud] }", "  Mood: { enum: [calm, very-loud, wild] }", `Mood has the value "wild", and outside it is one of very-loud, calm`},
		"an enum of the document that is any text":    {"driver/players", callsFile, "  Slip:\n    text: string\n    pinned: { optional: string }\n    mood: { optional: Mood }", "  Slip:\n    text: string\n    pinned: { optional: string }\n    mood: { optional: string }", "declare a type with enum there"},
		"a login without a subject":                   {"driver/rest", callsFile, "      write: { subject: true, input", "      write: { input", "writeNote"},
		"a subject without a login":                   {"driver/rest", notesFile, "      operationId: writeNote\n      x-auth: bearer\n", "      operationId: writeNote\n", "writeNote"},
		"a stream without a stream of the document":   {"driver/rest", callsFile, "stream: NoteEvent }", "answer: NoteEvent }", "watchNotes"},
		"a stream that the controller does not give":  {"driver/rest", notesFile, "            text/event-stream:\n", "            application/json:\n", "watchNotes"},
		"an answer that the controller does not give": {"driver/rest", callsFile, "find: { input: FindNote, answer: Note }", "find: { input: FindNote }", "findNote"},
		"an unknown key of an entry":                  {"driver/rest", restCell, "{ method: Note.refuse }", "{ method: Note.refuse, answer: {} }", "answer"},
		"a key of the old layout":                     {"driver/rest", restCell, "  calls:\n", "  side: server\n  calls:\n", "side"},
		"another name than the directory":             {"driver/players", playersCell, "  cell: players\n", "  cell: slips\n", "slips"},
		"a schema with the name of a request":         {"adapter/notes_client", notesFile, "    NoteEvent:\n      type: object\n      required: [id, tone]\n      properties:\n", "    FindNoteRequest:\n      type: object\n      properties:\n        id:\n          type: string\n    NoteEvent:\n      type: object\n      required:\n        - id\n        - tone\n      properties:\n        last:\n          $ref: \"#/components/schemas/FindNoteRequest\"\n", "the generator writes the message FindNoteRequest, and components.schemas has a schema with this name"},
		"two parameters with one name in Rust":        {"driver/rest", notesFile, "{ name: limit, in: query, schema: { type: integer } }", "{ name: Author, in: query, schema: { type: integer } }", `operation listNotes: path parameter "author" and query parameter "Author" have the same name`},
		"calls of a client":                           {"adapter/notes_client", notesClient, "  cell: notes_client\n", "  cell: notes_client\n  calls: { refuse: { method: Note.refuse } }\n", "calls"},
	} {
		t.Run(what, func(t *testing.T) {
			root := programtest.Copy(t, program)
			programtest.Change(t, root, tc.file, tc.old, tc.replacement)

			_, err := programtest.GenerateCell(t, root, tc.cell)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("wanted a refusal that names %q, got %v", tc.want, err)
			}

			t.Log(err)
		})
	}
}

func TestAMethodThatChangesSomethingIsRefusedInADriver(t *testing.T) {
	root := programtest.Copy(t, program)
	programtest.Change(t, root, callsFile, "    methods:\n      put: { input: PutPlayer, answer: Player }", "    ports: [{ kind: writeFile, spec: { directory: homeDir } }]\n    methods:\n      put: { input: PutPlayer, changes: true }")
	programtest.Change(t, root, callsFile, "types:\n", "settings:\n  homeDir: { type: string, format: directory, x-env: HOME, description: Home directory of the user }\ntypes:\n")

	_, err := programtest.GenerateCell(t, root, "driver/players")
	if err == nil || !strings.Contains(err.Error(), "only a command can show the changes") {
		t.Fatalf("a method that changes something was accepted: %v", err)
	}
}

func TestADirectoryOfAClientEndsWithTheWordClient(t *testing.T) {
	root := programtest.Copy(t, program)

	if err := os.Rename(filepath.Join(root, "src/adapter/places_client"), filepath.Join(root, "src/adapter/places")); err != nil {
		t.Fatal(err)
	}

	_, err := programtest.GenerateCell(t, root, "adapter/places")
	if err == nil || !strings.Contains(err.Error(), "_client") {
		t.Fatalf("the name was accepted: %v", err)
	}
}

func TestACrateThatCargoTomlLacksIsRefusedByName(t *testing.T) {
	for crate, cell := range map[string]string{"axum": "driver/rest", "http-body-util": "driver/rest", "regex": "driver/players", "reqwest": "adapter/notes_client"} {
		root := programtest.Copy(t, program)
		programtest.Change(t, root, "Cargo.toml", "\n"+crate+" = ", "\nother-"+crate+" = ")

		_, err := programtest.GenerateCell(t, root, cell)
		if err == nil || !strings.Contains(err.Error(), "Cargo.toml names no "+crate+" under [dependencies]") {
			t.Errorf("the missing crate %s was not refused by name: %v", crate, err)
		}
	}
}

func TestASharedParameterRequestBodyAndResponseGenerateTheSameFilesAsTheInlineForm(t *testing.T) {
	root := programtest.Copy(t, program)

	for _, cell := range []string{"driver/rest", "adapter/notes_client"} {
		inline, err := programtest.GenerateCell(t, root, cell)
		if err != nil {
			t.Fatal(err)
		}

		programtest.Write(t, root, notesFile, sharedForm(t))

		shared, err := programtest.GenerateCell(t, root, cell)
		if err != nil {
			t.Fatal(err)
		}

		if !maps.Equal(inline, shared) {
			t.Errorf("the shared form of %s writes other files", cell)
		}

		programtest.Write(t, root, notesFile, document(t, "notes"))
	}
}

func TestEachPatternIsCompiledOnceForTheWholeServer(t *testing.T) {
	files, err := programtest.GenerateCell(t, programtest.Copy(t, program), "driver/players")
	if err != nil {
		t.Fatal(err)
	}

	driver := files["src/driver/players/mod.rs"]

	if handlers := driver[strings.Index(driver, "async fn put_player("):]; strings.Contains(handlers, "Regex") {
		t.Errorf("a handler builds a regular expression:\n%s", handlers)
	}

	if got := strings.Count(driver, `"^[A-Z]")`); got != 1 {
		t.Errorf("the pattern of Home, which two properties carry, is compiled %d times", got)
	}

	length := strings.Index(driver, `length_within("cursor"`)
	if pattern := strings.Index(driver, `matches_pattern("cursor"`); length < 0 || pattern < length {
		t.Errorf("the driver runs the pattern at %d and the length at %d", pattern, length)
	}
}

func TestADriverWritesOnlyTheHelpersThatItsDocumentNeeds(t *testing.T) {
	root := programtest.Copy(t, program)

	programtest.Write(t, root, "src/driver/places/forge-dev.yaml", "name: players\nkind: rest\nopenapi: { specPath: ../../../api/places.v1.yaml }\nlayout: { calls: { getPlace: { method: Slip.findPlace } } }\n")

	server, err := programtest.GenerateCell(t, root, "driver/places")
	if err != nil {
		t.Fatal(err)
	}

	client, err := programtest.GenerateCell(t, root, "adapter/places_client")
	if err != nil {
		t.Fatal(err)
	}

	for file, helpers := range map[string][]string{
		server["src/driver/places/mod.rs"]:         {"fn one_of", "fn length_within", "fn matches_pattern", "fn authenticate", "fn event_stream", "fn required_query", "fn parse_integer", "Regex"},
		client["src/adapter/places_client/mod.rs"]: {"TokenSource", "fn with_query", "fn stream_events"},
	} {
		for _, helper := range helpers {
			if file == "" || strings.Contains(file, helper) {
				t.Errorf("the file holds %q and nothing uses it", helper)
			}
		}
	}
}
