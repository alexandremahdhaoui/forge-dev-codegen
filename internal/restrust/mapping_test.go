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
	const (
		writeNote  = "paths /notes post"
		listNotes  = "paths /authors/{author}/notes get"
		watchNotes = "paths /authors/{author}/notes/stream get"
	)

	for what, tc := range map[string]struct{ cell, file, at, to, want string }{
		"an operation without an entry":               {"driver/rest", restCell, "layout calls refuse", "", "refuse"},
		"an entry without an operation":               {"driver/rest", restCell, "layout calls refuse", "=> reject", "reject"},
		"a controller that nobody declares":           {"driver/rest", restCell, "layout calls refuse method", "Refusal.refuse", "Refusal"},
		"a method that nobody declares":               {"driver/rest", restCell, "layout calls refuse method", "Note.reject", "reject"},
		"a parameter that the controller lacks":       {"driver/rest", restCell, "layout calls dropNote request", "", "noteId"},
		"a field that no parameter fills":             {"driver/rest", callsFile, "types Refusal code", "string", "code"},
		"a mapping of an unknown controller field":    {"driver/rest", restCell, "layout calls dropNote request name", "noteId", "name"},
		"a mapping of an unknown outside field":       {"driver/rest", restCell, "layout calls dropNote request id", "key", "key"},
		"a property that the answer lacks":            {"driver/rest", restCell, "layout calls findNote reply", "", "noteId"},
		"another type of a field":                     {"driver/rest", callsFile, "types WriteNote pages", "optional: string", "pages"},
		"a required field for an optional property":   {"driver/rest", callsFile, "types WriteNote pages", "integer", "pages"},
		"a value that the type lacks":                 {"driver/rest", callsFile, "types Mood enum 1", "", `outside it can be "very-loud", and Mood has only calm`},
		"a value that the document lacks":             {"driver/rest", callsFile, "types Mood enum 2", "wild", `Mood has the value "wild", and outside it is one of very-loud, calm`},
		"an enum of the document that is any text":    {"driver/players", callsFile, "types Slip mood", "optional: string", "declare a type with enum there"},
		"a login without a subject":                   {"driver/rest", callsFile, "controllers Note methods write subject", "", "writeNote"},
		"a subject without a login":                   {"driver/rest", notesFile, writeNote + " x-auth", "", "writeNote"},
		"a stream without a stream of the document":   {"driver/rest", callsFile, "controllers Note methods watch stream", "=> answer", "watchNotes"},
		"a stream that the controller does not give":  {"driver/rest", notesFile, watchNotes + " responses 200 content text/event-stream", "=> application/json", "watchNotes"},
		"an answer that the controller does not give": {"driver/rest", callsFile, "controllers Note methods find answer", "", "findNote"},
		"an unknown key of an entry":                  {"driver/rest", restCell, "layout calls refuse answer", "{}", "answer"},
		"a key of the old layout":                     {"driver/rest", restCell, "layout side", "server", "side"},
		"another name than the directory":             {"driver/players", playersCell, "layout cell", "slips", "slips"},
		"two parameters with one name in Rust":        {"driver/rest", notesFile, listNotes + " parameters 2 name", "Author", `operation listNotes: path parameter "author" and query parameter "Author" have the same name`},
		"calls of a client":                           {"adapter/notes_client", notesClient, "layout calls", "refuse:\n  method: Note.refuse", "calls"},
	} {
		t.Run(what, func(t *testing.T) {
			root := programtest.Copy(t, program)
			programtest.Set(t, root, tc.file, tc.at, tc.to)

			_, err := programtest.GenerateCell(t, root, tc.cell)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("wanted a refusal that names %q, got %v", tc.want, err)
			}

			t.Log(err)
		})
	}
}

func TestASchemaWithTheNameOfARequestIsRefusedInAClient(t *testing.T) {
	root := programtest.Copy(t, program)
	programtest.Set(t, root, notesFile, "components schemas FindNoteRequest", "type: object\nproperties:\n  id:\n    type: string")
	programtest.Set(t, root, notesFile, "components schemas NoteEvent properties last", "$ref: \"#/components/schemas/FindNoteRequest\"")

	const want = "the generator writes the message FindNoteRequest, and components.schemas has a schema with this name"
	if _, err := programtest.GenerateCell(t, root, "adapter/notes_client"); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("wanted a refusal that names %q, got %v", want, err)
	}
}

func TestAnEnumOfOneOperationNeverLimitsAnotherOperation(t *testing.T) {
	const operation = `post:
  operationId: plainNote
  requestBody:
    content:
      application/json:
        schema:
          $ref: "#/components/schemas/WriteNoteRequest"
  responses:
    "204":
      description: The note is known`

	for tone, want := range map[string]string{
		"Mood":   "",
		"string": "the property WriteNoteRequest.tone is any text, and one operation gives it to an enum of controllers.yaml with the values calm, very-loud, and another operation gives it to a type without an enum",
		"Volume": "the property WriteNoteRequest.tone is any text, and the operations give it to two enums of controllers.yaml with different values",
	} {
		for _, address := range []string{"/a-plain-note", "/plain-note"} {
			root := programtest.Copy(t, program)
			programtest.Set(t, root, notesFile, "components schemas WriteNoteRequest properties tone enum", "")
			programtest.Set(t, root, notesFile, "paths "+address, operation)
			programtest.Set(t, root, restCell, "layout calls plainNote", "method: Note.plain")
			programtest.Set(t, root, callsFile, "types Volume", "enum:\n  - loud")
			programtest.Set(t, root, callsFile, "types PlainNote", "links:\n  map: string\ntext: string\npages:\n  optional: integer\ntone: "+tone)
			programtest.Set(t, root, callsFile, "controllers Note methods plain", "input: PlainNote")

			_, err := programtest.GenerateCell(t, root, "driver/rest")
			if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
				t.Errorf("the tone as %s below %s gives %v, want %q", tone, address, err, want)
			}
		}
	}
}

func TestAMethodThatChangesSomethingIsRefusedInADriver(t *testing.T) {
	root := programtest.Copy(t, program)
	programtest.Set(t, root, callsFile, "controllers Player ports", "- kind: writeFile\n  spec:\n    directory: homeDir")
	programtest.Set(t, root, callsFile, "controllers Player methods put answer", "")
	programtest.Set(t, root, callsFile, "controllers Player methods put changes", "true")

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

	if got := strings.Count(driver, `compiled("^[A-Z]")`); got != 1 {
		t.Errorf("the pattern of Home, which two properties carry, is compiled %d times", got)
	}

	const lengthBeforePattern = `"cursor", true, &Shape::Text(&[("must have 2 to 4 characters", |text| (2..=4).contains(&text.chars().count())), ("must match`
	if !strings.Contains(driver, lengthBeforePattern) {
		t.Errorf("the driver never holds %s\n%s", lengthBeforePattern, driver)
	}
}

func TestADriverWithoutAnyJSONImportsNoTypeForJSON(t *testing.T) {
	const onlyADelete = `openapi: 3.1.0
info:
  title: Notes
  version: 1.0.0
paths:
  /notes/{noteId}:
    delete:
      operationId: dropNote
      x-auth: bearer
      parameters:
        - name: noteId
          in: path
          required: true
          schema:
            type: string
      responses:
        "204":
          description: The note is gone
`

	root := programtest.Copy(t, program)
	programtest.Write(t, root, notesFile, onlyADelete)
	programtest.Set(t, root, restCell, "layout calls", "dropNote:\n  method: Note.remove\n  request:\n    id: noteId")

	files, err := programtest.GenerateCell(t, root, "driver/rest")
	if err != nil {
		t.Fatal(err)
	}

	if driver := files["src/driver/rest/mod.rs"]; driver == "" || strings.Contains(driver, "Json") {
		t.Errorf("a driver without any JSON names Json, and the compiler refuses the unused import\n%s", driver)
	}
}

func TestADriverWritesOnlyTheHelpersThatItsDocumentNeeds(t *testing.T) {
	root := programtest.Copy(t, program)

	withoutTheStream := changed(t, document(t, "places"), "paths /places", "")
	onlyTheName := changed(t, withoutTheStream, schemas+" Place properties", "name:\n  type: string")
	programtest.Write(t, root, "api/places.v1.yaml", onlyTheName)
	programtest.Write(t, root, "src/driver/places/forge-dev.yaml", "name: players\nkind: rest\nopenapi:\n  specPath: ../../../api/places.v1.yaml\nlayout:\n  calls:\n    getPlace:\n      method: Slip.findPlace\n")

	server, err := programtest.GenerateCell(t, root, "driver/places")
	if err != nil {
		t.Fatal(err)
	}

	client, err := programtest.GenerateCell(t, root, "adapter/places_client")
	if err != nil {
		t.Fatal(err)
	}

	for file, helpers := range map[string][]string{
		server["src/driver/places/mod.rs"]:         {"fn authenticate", "fn event_stream", "fn text", "fn integer", "fn end", "fn read_value", "fn is_uuid", "fn query_of", "Shape", "Regex"},
		client["src/adapter/places_client/mod.rs"]: {"fn is_uuid", "fn is_date", "TokenSource", "fn with_query", "fn stream_events"},
	} {
		for _, helper := range helpers {
			if file == "" || strings.Contains(file, helper) {
				t.Errorf("the file holds %q and nothing uses it", helper)
			}
		}
	}
}
