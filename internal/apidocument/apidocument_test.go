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

package apidocument_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/apidocument"
)

const greetings = `openapi: 3.1.0
paths:
  /greetings/{id}:
    parameters:
      - name: id
        in: path
        schema:
          type: string
    get:
      operationId: getGreeting
      parameters:
        - $ref: "#/components/parameters/Language"
      responses:
        "200":
          $ref: "#/components/responses/Found"
        4XX:
          description: A mistake of the caller
          content:
            application/problem+json:
              schema:
                $ref: "#/components/schemas/Problem"
        default:
          description: Any other failure
  /greetings:
    post:
      operationId: createGreeting
      requestBody:
        $ref: "#/components/requestBodies/Greeting"
      responses:
        "201":
          description: Created
components:
  parameters:
    Language:
      name: accept-language
      in: header
  requestBodies:
    Greeting:
      content:
        application/json:
          schema:
            $ref: "#/components/schemas/Greeting"
  responses:
    Found:
      description: Found
      content:
        application/json:
          schema:
            $ref: "#/components/schemas/Greeting"
  schemas:
    Greeting:
      allOf:
        - type: object
          required:
            - name
          properties:
            name:
              type: string
        - type: object
          properties:
            friends:
              type: array
              items:
                $ref: "#/components/schemas/Greeting"
            labels:
              type: object
              additionalProperties:
                type: string
            key:
              type: string
              x-secret: true
    Problem:
      type: object
      properties:
        title:
          type: string
`

func read(t *testing.T, text string) (apidocument.Document, error) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "api.yaml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	return apidocument.Read(path)
}

func operation(t *testing.T, name string) apidocument.Operation {
	t.Helper()

	document, err := read(t, greetings)
	if err != nil {
		t.Fatal(err)
	}

	at := slices.IndexFunc(document.Operations, func(o apidocument.Operation) bool { return o.Name == name })
	if at == -1 {
		t.Fatalf("no operation %s in %v", name, document.Operations)
	}

	return document.Operations[at]
}

func TestAnOperationHoldsItsParametersAndItsAnswers(t *testing.T) {
	get := operation(t, "getGreeting")

	if get.Method != "GET" || get.Path != "/greetings/{id}" || get.Body != nil {
		t.Fatalf("the operation is %+v", get)
	}

	want := []apidocument.Parameter{{Name: "id", In: "path"}, {Name: "accept-language", In: "header"}}
	if !reflect.DeepEqual(get.Parameters, want) {
		t.Fatalf("got  %v\nwant %v", get.Parameters, want)
	}

	statuses := []string{}
	for _, answer := range get.Answers {
		statuses = append(statuses, answer.Status)
	}

	if !slices.Equal(statuses, []string{"200", "4XX", "default"}) || get.Answers[0].Line != 14 {
		t.Fatalf("the answers are %v, the first one stands at line %d", statuses, get.Answers[0].Line)
	}
}

func TestAStatusBelongsToTheMostExactAnswer(t *testing.T) {
	get, create := operation(t, "getGreeting"), operation(t, "createGreeting")

	for status, want := range map[int]string{200: "200", 404: "4XX", 500: "default", 201: "default"} {
		if got, known := get.AnswerOf(status); !known || got.Status != want {
			t.Errorf("the status %d belongs to %q, want %q", status, got.Status, want)
		}
	}

	if got, known := create.AnswerOf(404); known {
		t.Errorf("the status 404 belongs to %q, and the operation declares only 201", got.Status)
	}
}

func TestASchemaNamesItsFieldsThroughReferencesAndLists(t *testing.T) {
	body := operation(t, "createGreeting").Body

	if fields, isOpen := body.Fields(); isOpen || !slices.Equal(fields, []string{"friends", "key", "labels", "name"}) {
		t.Fatalf("the fields are %v, open %t", fields, isOpen)
	}

	if got := body.Required(); !slices.Equal(got, []string{"name"}) {
		t.Errorf("the required fields are %v", got)
	}

	friend := body.Field("friends").Item()
	if fields, _ := friend.Fields(); len(fields) != 4 || !friend.Field("key").IsSecret() || friend.Field("name").IsSecret() {
		t.Errorf("a friend has the fields %v", fields)
	}

	if _, isOpen := body.Field("labels").Fields(); !isOpen {
		t.Error("labels holds a map, and the schema refuses its names")
	}

	if _, isOpen := body.Field("name").Fields(); !isOpen {
		t.Error("a schema without fields refuses a name")
	}
}

func TestADocumentThatNoCallCanUseIsRefusedByName(t *testing.T) {
	for name, test := range map[string]struct{ find, replace, want string }{
		"no paths":                       {"paths:", "routes:", "it declares no operation"},
		"no YAML":                        {"openapi: 3.1.0", "openapi: [", "reading the API document"},
		"an operation without a name":    {"      operationId: getGreeting\n", "", "line 9: GET /greetings/{id} has no operationId"},
		"two operations with one name":   {"operationId: getGreeting", "operationId: createGreeting", "two operations have the name createGreeting"},
		"a reference that leads nowhere": {"#/components/parameters/Language", "#/components/parameters/Country", "line 12: #/components/parameters/Country names nothing in this document"},
		"a reference to another file":    {"#/components/parameters/Language", "other.yaml#/Language", "line 12: other.yaml#/Language names nothing in this document"},
		"a schema that leads nowhere":    {"                $ref: \"#/components/schemas/Greeting\"\n            labels", "                $ref: \"#/components/schemas/Nothing\"\n            labels", "line 64: #/components/schemas/Nothing names nothing in this document"},
		"a schema of another file":       {"                $ref: \"#/components/schemas/Greeting\"\n            labels", "                $ref: \"other.yaml#/Greeting\"\n            labels", "line 64: other.yaml#/Greeting names nothing in this document"},
		"a reference to itself":          {"    Language:\n      name: accept-language\n", "    Language:\n      $ref: \"#/components/parameters/Language\"\n", "#/components/parameters/Language leads back to itself"},
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(greetings, test.find) {
				t.Fatalf("the document holds no %q", test.find)
			}

			if _, err := read(t, strings.Replace(greetings, test.find, test.replace, 1)); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}

const pets = `paths:
  /pets/{token}:
    parameters:
      - name: token
        in: path
        schema:
          $ref: "#/components/schemas/Secret"
      - name: x-key
        in: header
        x-secret: true
      - name: words
        in: query
    get:
      operationId: getPet
      responses:
        "200":
          description: Found
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Pet"
components:
  schemas:
    Secret:
      type: string
      x-secret: true
    Pet:
      oneOf:
        - $ref: "#/components/schemas/Cat"
        - properties:
            name:
              x-secret: true
            keys:
              items:
                $ref: "#/components/schemas/Secret"
            sibling:
              $ref: "#/components/schemas/Pet/oneOf/1/properties/plain"
              x-secret: true
            plain:
              type: string
    Cat:
      allOf:
        - $ref: "#/components/schemas/Pet"
        - properties:
            name:
              type: string
            claws:
              type: integer
`

func TestSchemasThatNameEachOtherEndAndKeepTheirSecrets(t *testing.T) {
	d, err := read(t, pets)
	if err != nil {
		t.Fatal(err)
	}

	pet := *d.Operations[0].Answers[0].Body
	if fields, _ := pet.Fields(); !slices.Equal(fields, []string{"claws", "keys", "name", "plain", "sibling"}) {
		t.Fatalf("the fields are %v", fields)
	}

	for name, isSecret := range map[string]bool{"claws": false, "name": true, "plain": false, "sibling": true} {
		if pet.Field(name).IsSecret() != isSecret {
			t.Errorf("%s is a secret: %t", name, !isSecret)
		}
	}

	if !pet.Field("keys").Item().IsSecret() {
		t.Error("an entry of keys is no secret")
	}

	want := []apidocument.Parameter{{Name: "token", In: "path", IsSecret: true}, {Name: "x-key", In: "header", IsSecret: true}, {Name: "words", In: "query"}}
	if got := d.Operations[0].Parameters; !slices.Equal(got, want) {
		t.Errorf("the parameters are %v", got)
	}
}
