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

package goprogramtest

import (
	"strings"
	"testing"
)

const (
	playersInRust = "../restrust/testdata/players"

	verifierOfTokens = `    ports:
      - kind: verifyToken
        name: GoogleVerifier
        adapters:
          - jwks
        spec:
          subject: Identity
          jwks:
            url: http://127.0.0.1:1/certs
            issuers:
              - https://accounts.google.com
              - accounts.google.com
`
	methodForTokens = `      checkToken:
        input: Token
        answer: Identity
`
	typesOfTokens = `types:
  Token:
    token: string
  Identity:
    sub: string
    email: string
`
	errorOfTokens = `errors:
  tokenIsRefused:
    kind: authentication
    message: refused because {reason}
`
	pathOfTokens = `  /tokens:
    post:
      operationId: checkToken
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Token"
      responses:
        "200":
          description: The person of the token
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Identity"
components:
  schemas:
    Token:
      type: object
      required:
        - token
      properties:
        token:
          type: string
    Identity:
      type: object
      required:
        - sub
        - email
      properties:
        sub:
          type: string
        email:
          type: string
`
)

func DeclarePlayers(t *testing.T, root string) {
	t.Helper()

	declared := Read(t, playersInRust, "controllers.yaml")
	for old, replacement := range map[string]string{
		"    ports:\n      - PlacesClient\n":                              verifierOfTokens,
		"      findPlace:\n        input: Place\n        answer: Place\n": methodForTokens,
		"types:\n":  typesOfTokens,
		"errors:\n": errorOfTokens,
		"    adapters:\n      - memory\ncontrollers:\n": "    adapters:\n      - sqlite\ncontrollers:\n",
	} {
		declared = exchanged(t, declared, old, replacement)
	}

	players := Read(t, playersInRust, "api/players.v1.yaml")
	files := map[string]string{
		"controllers.yaml":    declared,
		"api/players.v1.yaml": exchanged(t, players, between(t, players, "  /places/{name}:\n", "components:\n")+"components:\n  schemas:\n", pathOfTokens),
		"api/notes.v1.yaml":   Read(t, playersInRust, "api/notes.v1.yaml"),
		"wiring.yaml":         Read(t, playersInRust, "wiring.yaml"),
	}

	for file, content := range files {
		Write(t, root, file, content)
	}
}

func exchanged(t *testing.T, text, old, replacement string) string {
	t.Helper()

	if count := strings.Count(text, old); count != 1 {
		t.Fatalf("the players hold %q %d times, want 1", old, count)
	}

	return strings.Replace(text, old, replacement, 1)
}

func between(t *testing.T, text, start, end string) string {
	t.Helper()

	from, to := strings.Index(text, start), strings.Index(text, end)
	if from < 0 || to < from {
		t.Fatalf("the text %q does not stand in front of %q", start, end)
	}

	return text[from:to]
}
