// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package livecall_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/commands"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/livecall"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

const notes = `paths:
  /notes:
    post:
      operationId: createNote
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Note"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Note"
  /notes/{id}:
    get:
      operationId: getNote
      parameters:
        - name: id
          in: path
        - name: language
          in: query
      responses:
        "200":
          description: Found
        "404":
          description: Unknown
components:
  schemas:
    Note:
      type: object
      properties:
        text:
          type: string
        parts:
          type: array
          items:
            type: object
            properties:
              line:
                type: integer
        labels:
          type: object
          additionalProperties:
            type: string
`

const story = `a_note:
  steps:
    - call: createNote
      input:
        text: bread
        parts:
          - line: 1
        labels:
          any: name
      expect:
        status: 201
        body:
          text: bread
          parts:
            - line: 1
    - call: getNote
      input:
        id: a
      within: 5s
      expect:
        status: 404
`

func targetsOf(t *testing.T, names ...string) livecall.Targets {
	t.Helper()

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "notes.yaml"), []byte(notes), 0o600); err != nil {
		t.Fatal(err)
	}

	declared := map[string]livecall.Declared{}
	for _, name := range names {
		declared[name] = livecall.Declared{Document: "notes.yaml", TLS: "none"}
	}

	targets, err := livecall.Read(root, declared)
	if err != nil {
		t.Fatal(err)
	}

	return targets
}

func checked(t *testing.T, doc string, targets livecall.Targets) error {
	t.Helper()

	cases, err := vectorcase.Read([]byte(doc), commands.Declaration{})
	if err != nil {
		t.Fatal(err)
	}

	return targets.Check(cases)
}

func TestACallFindsItsTargetByItsOperation(t *testing.T) {
	if err := checked(t, story, targetsOf(t, "NOTES")); err != nil {
		t.Fatalf("the story is refused: %v", err)
	}

	both := strings.ReplaceAll(strings.ReplaceAll(story, "call: createNote\n", "call: createNote\n      at: OTHER\n"), "call: getNote\n", "call: getNote\n      at: NOTES\n")
	if err := checked(t, both, targetsOf(t, "NOTES", "OTHER")); err != nil {
		t.Fatalf("the story with two targets is refused: %v", err)
	}
}

func TestACallThatDoesNotFitTheDocumentIsRefusedByNameAndLine(t *testing.T) {
	for name, test := range map[string]struct {
		find, replace, want string
		targets             []string
	}{
		"an unknown operation": {"call: getNote", "call: findNote", `line 16: case "a_note": call findNote: no target has this operation, the operations are createNote, getNote`, []string{"NOTES"}},
		"no target":            {"", "", "line 3: case \"a_note\": call createNote: the stage names no targets, so no call finds its server", nil},
		"two targets":          {"", "", "line 3: case \"a_note\": call createNote: the targets NOTES and OTHER have this operation, name one of them with at", []string{"NOTES", "OTHER"}},
		"an unknown target":    {"call: getNote\n", "call: getNote\n      at: NOTE\n", "at names NOTE, the targets with this operation are NOTES", []string{"NOTES"}},
		"a target that is clear already": {
			"call: getNote\n", "call: getNote\n      at: NOTES\n", "only NOTES has this operation, so remove at", []string{"NOTES"},
		},
		"an unknown field of the input": {"        text: bread\n        parts", "        txt: bread\n        parts", "input.txt is no field, the fields are labels, parts, text", []string{"NOTES"}},
		"an unknown field in a list":    {"          - line: 1\n        labels", "          - row: 1\n        labels", "input.parts[0].row is no field, the fields are line", []string{"NOTES"}},
		"an input without a place":      {"        id: a\n", "        id: a\n        text: b\n", "input.text is no field, the fields are id, language", []string{"NOTES"}},
		"a missing part of the path":    {"        id: a\n", "        language: a\n", "input has no id, and the path /notes/{id} needs the value", []string{"NOTES"}},
		"a list as a part of the path":  {"        id: a\n", "        id:\n          - a\n", "input.id holds a list or a map, and a path takes one value", []string{"NOTES"}},
		"an unknown field of the body":  {"          text: bread\n", "          title: bread\n", "expect.body.title is no field, the fields are labels, parts, text", []string{"NOTES"}},
		"an undeclared status":          {"status: 404", "status: 409", "the document declares no answer 409 for this operation, the answers are 200, 404", []string{"NOTES"}},
		"a body that nobody declares":   {"status: 404\n", "status: 404\n        body:\n          a: b\n", "expect.body stands beside the status 404, and the document declares no body for this answer", []string{"NOTES"}},
		"a call that changes something": {"      expect:\n        status: 201\n", "      within: 5s\n      expect:\n        status: 201\n", "within repeats the step, and POST changes something", []string{"NOTES"}},
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(story, test.find) {
				t.Fatalf("the story holds no %q", test.find)
			}

			err := checked(t, strings.Replace(story, test.find, test.replace, 1), targetsOf(t, test.targets...))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}

func TestATargetThatNobodyCanCallIsRefusedByName(t *testing.T) {
	root := t.TempDir()

	for name, test := range map[string]struct {
		declared livecall.Declared
		want     string
	}{
		"an unknown way to encrypt": {livecall.Declared{Document: "a.yaml", TLS: "mutual"}, `targets.NOTES.tls is "mutual", the only value is none so far, and none means without encryption`},
		"a missing document":        {livecall.Declared{Document: "a.yaml", TLS: "none"}, "targets.NOTES: reading the API document"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := livecall.Read(root, map[string]livecall.Declared{"NOTES": test.declared}); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}
