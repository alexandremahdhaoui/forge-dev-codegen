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

package controllers_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
)

const program = `settings:
  noteDir:
    type: string
    format: directory
    default: "{homeDir}/notes"
    description: Directory that holds the notes
types:
  AcceptRequest:
    id: string
  Chat:
    id: string
    reference: string
    openedAt:
      type: string
      format: date-time
    topic:
      optional: string
  ChatEvent:
    id: string
    topic:
      optional: string
  Finding:
    path: string
    line: integer
    mood: Mood
  Instant:
    millis: integer
  Mood:
    enum:
      - calm
      - very-loud
  Note:
    title: string
    text: string
  OpenChat:
    reference: string
    memberAccountIds:
      list: string
  Pass:
    id: string
    code:
      type: string
      x-secret: true
  Span:
    millis: integer
stores:
  ChatStore:
    storage: friendList
    row: Chat
    key: id
    lookups:
      - by:
          - reference
        answers: page
    order: openedAt
    publishes:
      event: ChatEvent
      key: reference
      adapters:
        - memory
    adapters:
      - sqlite
      - memory
  PassStore:
    storage: friendList
    row: Pass
    key: id
    lookups:
      - by:
          - code
        answers: one
    adapters:
      - memory
      - sqlite
controllers:
  Friend:
    ports:
      - ChatStore
      - ChatEventSubscribe
      - PassStore
      - IdentityClient
      - name: Clock
        kind: readClock
        adapters:
          - system
        spec:
          instant: Instant
          span: Span
    methods:
      accept:
        subject: true
        input: AcceptRequest
        answer: Chat
      dropOldRequests: {}
      openChat:
        input: OpenChat
        answer: Chat
      watch:
        input: AcceptRequest
        stream: ChatEvent
  Note:
    ports:
      - Clock
      - kind: readFile
        spec:
          directory: noteDir
      - kind: writeFile
        spec:
          directory: noteDir
    methods:
      check:
        answer:
          list: Finding
      write:
        input: Note
        changes: true
errors:
  chatIsUnknown:
    httpStatus: 404
    message: 'no chat has the reference "{reference}"'
login:
  adapters:
    - client
  spec:
    client:
      port: IdentityClient
      rpc: VerifyTicket
      request:
        secret: token
      reply:
        id: account_id
`

func parsed(t *testing.T) controllers.Spec {
	t.Helper()

	spec, err := controllers.Parse([]byte(program))
	if err != nil {
		t.Fatalf("reading the program: %v", err)
	}

	return spec
}

func TestTheSpecHoldsEveryDeclarationOfTheFile(t *testing.T) {
	spec := parsed(t)

	if !spec.NeedsSubject() || !spec.Changes() || spec.Login.Client.Rpc != "VerifyTicket" {
		t.Errorf("the login is %+v and the program needs a subject %t and changes something %t", spec.Login, spec.NeedsSubject(), spec.Changes())
	}

	if len(spec.KindPorts) != 1 || spec.KindPorts[0].Name != "Clock" {
		t.Errorf("the ports of a kind are %+v", spec.KindPorts)
	}

	if spec.Errors[0].HTTPStatus != 404 {
		t.Errorf("the error chatIsUnknown has the status %d", spec.Errors[0].HTTPStatus)
	}

	chat, _ := spec.Type("Chat")
	if topic, _ := chat.Field("topic"); topic.Shape.String() != "optional of string" {
		t.Errorf("the topic is %s", topic.Shape)
	}

	if mood, _ := spec.Type("Mood"); !mood.IsEnum() {
		t.Error("Mood is no enum")
	}

	if pass, _ := spec.Type("Pass"); !pass.HoldsSecret() {
		t.Error("Pass holds no secret")
	}

	if store, _ := spec.Store("ChatStore"); store.Prefix() != "Chat" || store.Publishes.Port() != "ChatEventSubscribe" {
		t.Errorf("the store is %+v", store)
	}

	if ports := spec.PortsOfClients(spec.Controllers[0]); !slices.Equal(ports, []string{"IdentityClient"}) {
		t.Errorf("the ports that a client cell provides are %v", ports)
	}

	functions, err := spec.Functions("note")
	if err != nil || !functions.Command("Note").Changes || functions.Command("Friend").Reads {
		t.Errorf("the functions are %+v and the error is %v", functions, err)
	}
}

func TestACallFindsItsMethodOrNamesTheOnesThatExist(t *testing.T) {
	spec := parsed(t)

	c, m, err := spec.Call("Friend.openChat")
	if err != nil || c.Name != "Friend" || m.Ident != "open_chat" || m.Input != "OpenChat" || m.Answer.String() != "Chat" {
		t.Fatalf("the call finds %+v of %s and the error is %v", m, c.Name, err)
	}

	for call, want := range map[string]string{
		"Friend.openChatt": "controller Friend has no method openChatt, the methods are accept, dropOldRequests, openChat, watch",
		"Freind.openChat":  "controllers.yaml has no controller Freind, the controllers are Friend, Note",
		"openChat":         `"openChat" names no method, write Controller.method`,
	} {
		if _, _, err := spec.Call(call); err == nil || err.Error() != want {
			t.Errorf("the call %s gives the error %v, want %s", call, err, want)
		}
	}
}

func TestTheCallsOfADriverNameEachControllerOnceAndASubjectAddsTheLogin(t *testing.T) {
	spec := parsed(t)

	traits, err := spec.Traits([]string{"Note.check", "Friend.openChat", "Friend.accept"})
	if err != nil || !slices.Equal(traits, []string{"AuthenticationController", "FriendController", "NoteController"}) {
		t.Errorf("the controllers are %v and the error is %v", traits, err)
	}

	if traits, err := spec.Traits([]string{"Note.check"}); err != nil || !slices.Equal(traits, []string{"NoteController"}) {
		t.Errorf("a driver without a login gets %v and the error is %v", traits, err)
	}

	if _, err := spec.Traits([]string{"Note.chek"}); err == nil {
		t.Error("an unknown method is no call")
	}
}

func TestADriverFindsTheFileAtTheRootAndRefusesAWrongPlace(t *testing.T) {
	root := t.TempDir()

	withoutAServer := strings.Replace(program, statusOfTheChat, "", 1)

	for name, content := range map[string]string{"Cargo.toml": "[package]\n", "controllers.yaml": withoutAServer} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if got, err := controllers.RootOf(filepath.Join(root, "src", "driver", "rest"), goldenpath.DriverDirectory); err != nil || got != root {
		t.Fatalf("the root of the driver is %s and the error is %v", got, err)
	}

	if spec, err := controllers.Read(root); err != nil || len(spec.Controllers) != 2 {
		t.Fatalf("the driver reads %d controllers and the error is %v", len(spec.Controllers), err)
	}

	for cell, want := range map[string]string{
		"src/rest":         "src/rest is not a directory of the layout, move its files to src/driver/rest",
		"src/adapter/rest": "this generator fills a directory of src/driver and not src/adapter/rest",
	} {
		if _, err := controllers.RootOf(filepath.Join(root, cell), goldenpath.DriverDirectory); err == nil || err.Error() != want {
			t.Errorf("the cell %s gives the error %v, want %s", cell, err, want)
		}
	}

	if got, err := controllers.RootOf(filepath.Join(root, "src", "adapter", "identity_client"), goldenpath.AdapterDirectory); err != nil || got != root {
		t.Errorf("the root of the client is %s and the error is %v", got, err)
	}

	if err := os.Remove(filepath.Join(root, "controllers.yaml")); err != nil {
		t.Fatal(err)
	}

	if _, err := controllers.Read(root); err == nil || !strings.Contains(err.Error(), "has no controllers.yaml, the file stands beside Cargo.toml") {
		t.Errorf("a missing file gives the error %v", err)
	}
}
