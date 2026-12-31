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
	PolicyOfThePlaces = "  PlacesClient:\n    adapters:\n      places_client:\n        adapterPolicy:\n          defaultOperation:\n            timeLimit: 5s\n"
	PolicyOfTheLogin  = "  GoogleVerifier:\n    adapters:\n      google_verifier_jwks:\n        adapterPolicy:\n          defaultOperation:\n            timeLimit: 60s\n"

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
      - PlacesClient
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
    httpStatus: 401
    message: refused because {reason}
`
	loginWithASecret = `login:
  adapters:
    - secret
`
	loginThatAsksThePlaces = `login:
  adapters:
    - client
    - secret
  spec:
    client:
      port: PlacesClient
      rpc: getAccount
      request:
        ticket: token
      reply:
        id: account_id
`
	pathOfAccounts = `  /accounts/{ticket}:
    get:
      operationId: getAccount
      parameters:
        - name: ticket
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: The account of the ticket
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Account"
`
	schemaOfAccounts = `components:
  schemas:
    Account:
      type: object
      required:
        - accountId
      properties:
        accountId:
          type: string
          format: uuid
`
	verifierWithASecret = `  TicketVerifier:
    default: ticket_verifier_secret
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
`
	schemasOfTokens = `components:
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
		"    ports:\n      - PlacesClient\n": verifierOfTokens,
		"      findPlace:\n":                 methodForTokens + "      findPlace:\n",
		"types:\n":                           typesOfTokens,
		"errors:\n":                          errorOfTokens,
		loginWithASecret:                     loginThatAsksThePlaces,
		"    adapters:\n      - memory\n":    "    adapters:\n      - memory\n      - sqlite\n",
	} {
		declared = exchanged(t, declared, old, replacement)
	}

	const prefix = "envPrefix: GAME\n"

	wiring := exchanged(t, Read(t, playersInRust, "wiring.yaml"), PolicyOfThePlaces, PolicyOfThePlaces+PolicyOfTheLogin+verifierWithASecret)

	files := map[string]string{
		"controllers.yaml":    declared,
		"api/players.v1.yaml": exchanged(t, Read(t, playersInRust, "api/players.v1.yaml"), "components:\n  schemas:\n", pathOfTokens+schemasOfTokens),
		"api/notes.v1.yaml":   Read(t, playersInRust, "api/notes.v1.yaml"),
		"api/places.v1.yaml":  exchanged(t, Read(t, playersInRust, "api/places.v1.yaml"), "components:\n  schemas:\n", pathOfAccounts+schemaOfAccounts),
		"wiring.yaml":         exchanged(t, wiring, prefix, prefix+"storage:\n  notes:\n    default: memory\n"),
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
