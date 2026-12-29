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

package testenvsqlite

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const ticketSpec = `
types:
  Pass:
    id: string
    secret:
      type: string
      x-secret: true
stores:
  TicketStore:
    storage: tickets
    row: Pass
    key: id
    lookups:
      - by:
          - secret
        answers: one
    adapters:
      - sqlite
controllers:
  Ticket:
    ports:
      - TicketStore
    methods:
      forget: {}
`

const (
	ticketSecret = "5f0c6c1e-6f0d-4c57-9a55-0a8f9f1c2d3e"
	ticketDigest = "sha256:5a37ae15b1daa8dee37008a52a984b5b1e7cf100aae71209afaf8e7d7f10da50"
)

func TestASeedWritesTheDigestOfASecretAndNeverThePlainTextOfTheCaseFile(t *testing.T) {
	vectors := `{"cases":[{"case":"c","operation":"createTicket","controllerReply":{"secret":"` + ticketSecret + `","id":"t1"}}]}`

	databases, err := Plan([]byte(ticketSpec), []string{"tickets"}, []byte(vectors))
	if err != nil {
		t.Fatalf("planning: %v", err)
	}

	if want := `{"id":"t1","secret":"` + ticketDigest + `"}`; databases[0].Tables[0].Rows[0].Body != want {
		t.Errorf("wanted the row %s, got %s", want, databases[0].Tables[0].Rows[0].Body)
	}

	writer, err := DetectWriter()
	if err != nil {
		t.Fatalf("detecting the writer: %v", err)
	}

	path := filepath.Join(t.TempDir(), "ticket.db")
	if err := writer.Write(context.Background(), path, databases[0].Script); err != nil {
		t.Fatalf("writing: %v", err)
	}

	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the file: %v", err)
	}

	if strings.Contains(string(file), ticketSecret) || !strings.Contains(string(file), ticketDigest) {
		t.Error("the seeded file holds the plain text or lacks the digest")
	}
}

func TestASeedWhoseSecretIsNoTextIsRefusedNamingTheCaseAndThePropertyAndNeverTheValue(t *testing.T) {
	vectors := `{"cases":[{"case":"c","operation":"createTicket","controllerReply":{"secret":4711,"id":"t1"}}]}`

	_, err := Plan([]byte(ticketSpec), []string{"tickets"}, []byte(vectors))
	if want := `planning the seed rows: digesting property "secret" of case "c": a secret is a string`; err == nil || err.Error() != want {
		t.Fatalf("wanted the refusal %q, got %v", want, err)
	}
}

func TestASeedWritesPersonalDataIntoItsTableAndNeverIntoTheAuditTable(t *testing.T) {
	const guests = `
types:
  Address:
    street:
      type: string
      personalData: true
  Guest:
    id: string
    address:
      optional: Address
    email:
      type: string
      personalData: true
    room: string
stores:
  GuestStore:
    storage: hotel
    row: Guest
    key: id
    lookups: []
    adapters:
      - sqlite
controllers:
  Guest:
    ports:
      - GuestStore
    methods:
      forget: {}
`

	stores, err := Stores([]byte(guests), []string{"hotel"})
	if err != nil {
		t.Fatal(err)
	}

	const body = `{"id":"g1","address":{"street":"Rue Haute"},"email":"ada@example.org","room":"7"}`

	writer, err := DetectWriter()
	if err != nil {
		t.Skip(err)
	}

	path := filepath.Join(t.TempDir(), "guest.db")
	if err := writer.Write(context.Background(), path, Script(stores[0], []Row{{ID: "g1", Body: body}})); err != nil {
		t.Fatal(err)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	for text, count := range map[string]int{body: 1, "ada@example.org": 1, "Rue Haute": 1, `{"id":"g1","address":{},"room":"7"}`: 1} {
		if got := strings.Count(string(content), text); got != count {
			t.Errorf("the file holds %s %d times, want %d", text, got, count)
		}
	}
}
