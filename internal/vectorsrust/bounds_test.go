package vectorsrust_test

import (
	"strconv"
	"strings"
	"testing"
)

const placedSpec = `
openapi: 3.1.0
info:
  title: Homes API
  version: 1.0.0
paths:
  /homes/{tag}:
    put:
      operationId: putHome
      x-controller: home
      parameters:
        - name: tag
          in: path
          required: true
          schema:
            type: string
            pattern: "^\\d{4}$"
        - name: lang
          in: query
          schema:
            type: string
            enum: [fr, en]
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Home"
      responses:
        "200":
          description: The home
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Home"
        "422":
          description: Refused
components:
  schemas:
    Home:
      type: object
      required: [alias, rooms]
      properties:
        alias:
          type: string
          pattern: "^[A-Za-z]+$"
        labels:
          type: array
          items:
            type: [string, "null"]
            maxLength: 3
        rooms:
          type: array
          items:
            $ref: "#/components/schemas/Room"
    Room:
      type: object
      required: [name]
      properties:
        name:
          type: string
          pattern: "^[a-z]"
`

func TestAVectorKnowsEveryBoundThatTheDriverChecks(t *testing.T) {
	for _, tc := range []struct{ name, input, broken string }{
		{"a path parameter", `{"tag": "42", "alias": "Songe", "rooms": []}`, `path parameter "tag"`},
		{"a query parameter", `{"tag": "0042", "lang": "de", "alias": "Songe", "rooms": []}`, `query parameter "lang"`},
		{"a body property", `{"tag": "0042", "alias": "Rêveur", "rooms": []}`, `body property "alias"`},
		{"a text of a list", `{"tag": "0042", "alias": "Songe", "labels": [null, "long"], "rooms": []}`, `body property "labels[]"`},
		{"a property inside a list", `{"tag": "0042", "alias": "Songe", "rooms": [{"name": "hall"}, {"name": "Hall"}, {"name": "7"}]}`, `body property "rooms[].name"`},
		{"two places", `{"tag": "42", "alias": "7", "rooms": []}`, `path parameter "tag", the body property "alias"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refused := `{"cases": [{"case": "a", "operation": "putHome", "input": ` + tc.input + `, "expectedStatus": 422, "expectedErrorSubstring": "validating"}]}`
			if content := generatedVectors(t, placedSpec, refused); !strings.Contains(content, "home_controller.expect_put_home().never();") {
				t.Errorf("the emitted test still arms the controller:\n%s", content)
			}

			answered := `{"cases": [{"case": "a", "operation": "putHome", "input": ` + tc.input + `, "controllerReply": {"alias": "Songe", "rooms": []}, "expectedStatus": 200}]}`
			refusedVectors(t, placedSpec, answered, `reading vector "a": input breaks the declared bound of the `+tc.broken+`, and the driver refuses before the controller answers`)
		})
	}
}

func TestAVectorInsideEveryBoundReachesTheController(t *testing.T) {
	for at, input := range []string{
		`{"tag": "0042", "alias": "Songe", "rooms": []}`,
		`{"tag": "0042", "lang": "fr", "alias": "Songe", "labels": ["éàü", null], "rooms": [{"name": "hall"}]}`,
	} {
		content := generatedVectors(t, placedSpec, `{"cases": [{"case": "c`+strconv.Itoa(at)+`", "operation": "putHome", "input": `+input+`, "controllerReply": {"alias": "Songe", "rooms": []}, "expectedStatus": 200}]}`)

		if !strings.Contains(content, ".times(1)") {
			t.Errorf("the emitted test does not arm the controller:\n%s", content)
		}
	}
}
