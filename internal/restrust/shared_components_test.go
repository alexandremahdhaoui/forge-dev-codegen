package restrust_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restrust"
)

const inlineNoteSpec = `
openapi: 3.1.0
info:
  title: Notes API
  version: 1.0.0
paths:
  /notes/{id}:
    put:
      operationId: putNote
      x-controller: note
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
        - name: lang
          in: query
          schema:
            type: string
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Note"
      responses:
        "200":
          description: The note
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Note"
        "422":
          description: Refused
components:
  schemas:
    Note:
      type: object
      required: [text]
      properties:
        text:
          type: string
          minLength: 1
`

const sharedNoteSpec = `
openapi: 3.1.0
info:
  title: Notes API
  version: 1.0.0
paths:
  /notes/{id}:
    put:
      operationId: putNote
      x-controller: note
      parameters:
        - $ref: "#/components/parameters/NoteId"
        - $ref: "#/components/parameters/Lang"
      requestBody:
        $ref: "#/components/requestBodies/NoteBody"
      responses:
        "200":
          $ref: "#/components/responses/NoteOk"
        "422":
          $ref: "#/components/responses/Refused"
components:
  parameters:
    NoteId:
      name: id
      in: path
      required: true
      schema:
        type: string
    Lang:
      $ref: "#/components/parameters/Language"
    Language:
      name: lang
      in: query
      schema:
        type: string
  requestBodies:
    NoteBody:
      content:
        application/json:
          schema:
            $ref: "#/components/schemas/Note"
  responses:
    NoteOk:
      description: The note
      content:
        application/json:
          schema:
            $ref: "#/components/schemas/Note"
    Refused:
      description: Refused
  schemas:
    Note:
      type: object
      required: [text]
      properties:
        text:
          type: string
          minLength: 1
`

func TestASharedParameterRequestBodyAndResponseGenerateTheSameFilesAsTheInlineForm(t *testing.T) {
	opts := restrust.Options{Service: "songe-notes", Side: restrust.SideBoth}

	inline, err := restrust.Generate([]byte(inlineNoteSpec), opts)
	if err != nil {
		t.Fatalf("generating the inline form: %v", err)
	}

	shared, err := restrust.Generate([]byte(sharedNoteSpec), opts)
	if err != nil {
		t.Fatalf("generating the shared form: %v", err)
	}

	if len(shared) != len(inline) {
		t.Fatalf("the shared form writes %d files and the inline form writes %d", len(shared), len(inline))
	}

	for i := range inline {
		if !reflect.DeepEqual(inline[i], shared[i]) {
			t.Errorf("the shared form writes %s differently\nwant\n%s\ngot\n%s", inline[i].Path, inline[i].Content, shared[i].Content)
		}
	}
}

func TestAReferenceToASharedComponentIsRefusedByNameWhenItsTargetCannotBeRead(t *testing.T) {
	for _, tc := range []struct{ name, find, replace, want string }{
		{
			"a request body that does not exist",
			`"#/components/requestBodies/NoteBody"`, `"#/components/requestBodies/Missing"`,
			`reading PUT /notes/{id}: resolving "#/components/requestBodies/Missing" of the request body: no such component`,
		},
		{
			"a success response that does not exist",
			`"#/components/responses/NoteOk"`, `"#/components/responses/Missing"`,
			`reading PUT /notes/{id}: resolving "#/components/responses/Missing" of the 200 response: no such component`,
		},
		{
			"an error response that does not exist",
			`"#/components/responses/Refused"`, `"#/components/responses/Missing"`,
			`reading PUT /notes/{id}: resolving "#/components/responses/Missing" of the 422 response: no such component`,
		},
		{
			"a parameter that does not exist",
			`        - $ref: "#/components/parameters/Lang"`, `        - $ref: "#/components/parameters/Missing"`,
			`reading PUT /notes/{id}: resolving "#/components/parameters/Missing" of a parameter: no such component`,
		},
		{
			"a request body that names a response",
			`"#/components/requestBodies/NoteBody"`, `"#/components/responses/NoteOk"`,
			`reading PUT /notes/{id}: resolving "#/components/responses/NoteOk" of the request body: only #/components/requestBodies refs are supported`,
		},
		{
			"a parameter that names itself",
			`      $ref: "#/components/parameters/Language"`, `      $ref: "#/components/parameters/Lang"`,
			`reading PUT /notes/{id}: resolving "#/components/parameters/Lang" of a parameter: the reference comes back to itself`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			broken := strings.Replace(sharedNoteSpec, tc.find, tc.replace, 1)
			if broken == sharedNoteSpec {
				t.Fatalf("%q was never found, the fixture moved", tc.find)
			}

			parseRefusal(t, broken, tc.want)
		})
	}
}

func TestAHeaderIsRefusedByNameInTheInlineAndInTheSharedFormBecauseNoGeneratedFileReadsIt(t *testing.T) {
	const parameter = `reading PUT /notes/{id}: header parameter "X-Trace" is not generated, a parameter stands in path or in query`

	const response = `reading PUT /notes/{id}: the 200 response declares the header "X-Trace", the engine generates no response header`

	for _, tc := range []struct{ name, find, replace, want string }{
		{
			"an inline header parameter",
			`        - $ref: "#/components/parameters/Lang"`, "        - name: X-Trace\n          in: header\n          schema:\n            type: string",
			parameter,
		},
		{
			"a shared header parameter",
			"      name: lang\n      in: query\n", "      name: X-Trace\n      in: header\n",
			parameter,
		},
		{
			"an inline response header",
			"    NoteOk:\n", "    NoteOk:\n      headers:\n        X-Trace:\n          schema:\n            type: string\n",
			response,
		},
		{
			"a shared response header",
			"    NoteOk:\n", "    NoteOk:\n      headers:\n        X-Trace:\n          $ref: \"#/components/headers/Trace\"\n",
			response,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			broken := strings.Replace(sharedNoteSpec, tc.find, tc.replace, 1)
			if broken == sharedNoteSpec {
				t.Fatalf("%q was never found, the fixture moved", tc.find)
			}

			parseRefusal(t, broken, tc.want)
		})
	}
}

func TestAPathThatSharesItsContentIsRefusedByNameInsteadOfLosingIt(t *testing.T) {
	for _, tc := range []struct{ name, added, want string }{
		{
			"a path that refers to a shared path",
			"  /drafts:\n    $ref: \"#/components/pathItems/Drafts\"\n",
			`reading the path "/drafts": it holds $ref, write each operation below the path`,
		},
		{
			"a path that shares parameters between its operations",
			"  /drafts:\n    parameters:\n      - name: lang\n        in: query\n        schema:\n          type: string\n",
			`reading the path "/drafts": it holds parameters, write the parameters in each operation of the path`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parseRefusal(t, strings.Replace(sharedNoteSpec, "components:\n", tc.added+"components:\n", 1), tc.want)
		})
	}
}

func TestASchemaThatIsOnlyAReferenceIsRefusedByNameInsteadOfBecomingAnEmptyType(t *testing.T) {
	parseRefusal(t, sharedNoteSpec+"    Alias:\n      $ref: \"#/components/schemas/Note\"\n",
		`reading schema "Alias": it only refers to "#/components/schemas/Note", name that schema where "Alias" is used`)
}
