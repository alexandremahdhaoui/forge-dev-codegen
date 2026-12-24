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
  homeDir: { type: string, format: directory, x-env: HOME, description: Home directory of the user }
  noteDir: { type: string, format: directory, default: "{homeDir}/notes", description: Directory that holds the notes }
types:
  AcceptRequest: { id: string }
  Chat: { id: string, reference: string, openedAt: { type: string, format: date-time }, topic: { optional: string } }
  ChatEvent: { id: string, topic: { optional: string } }
  Finding: { path: string, line: integer, mood: Mood }
  Instant: { millis: integer }
  Mood: { enum: [calm, very-loud] }
  Note: { title: string, text: string }
  OpenChat: { reference: string, memberAccountIds: { list: string } }
  Pass: { id: string, code: { type: string, x-secret: true } }
  Span: { millis: integer }
stores:
  ChatStore:
    row: Chat
    key: id
    lookups: [{ by: [reference], answers: page }]
    order: openedAt
    publishes: { event: ChatEvent, key: reference, adapters: [memory] }
    adapters: [sqlite, memory]
  PassStore: { row: Pass, key: id, lookups: [{ by: [code], answers: one }], adapters: [memory] }
controllers:
  Friend:
    ports: [ChatStore, ChatEventSubscribe, PassStore, IdentityClient, { name: Clock, kind: readClock, adapters: [system], spec: { instant: Instant, span: Span } }]
    methods:
      accept: { subject: true, input: AcceptRequest, answer: Chat }
      dropOldRequests: {}
      openChat: { input: OpenChat, answer: Chat }
      watch: { input: AcceptRequest, stream: ChatEvent }
  Note:
    ports:
      - Clock
      - { kind: readFile, spec: { directory: noteDir } }
      - { kind: writeFile, spec: { directory: noteDir } }
    methods:
      check: { answer: { list: Finding } }
      write: { input: Note, changes: true }
errors:
  chatIsUnknown: { kind: notFound, message: 'no chat has the reference "{reference}"' }
login:
  adapters: [client]
  spec: { client: { port: IdentityClient, rpc: VerifyTicket, request: { secret: token }, reply: { id: account_id } } }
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

	if spec.Errors[0].Kind.RestStatus != 404 {
		t.Errorf("the kind notFound has the status %d", spec.Errors[0].Kind.RestStatus)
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

func TestAMistakeIsRefusedByName(t *testing.T) {
	for name, test := range map[string]struct{ find, replace, want string }{
		"an unknown block":                     {"errors:", "handlers: {}\nerrors:", `unknown key "handlers", the keys are controllers, errors, login, settings, stores, types`},
		"an empty block":                       {program[strings.Index(program, "errors:"):strings.Index(program, "login:")], "errors: {}\n", `errors is empty, leave the key out`},
		"a setting without a description":      {`, description: Directory that holds the notes`, ``, `setting "noteDir": it has no description`},
		"a default of an unknown setting":      {`"{homeDir}/notes"`, `"{house}/notes"`, `settings: checking the parameters: `},
		"a home directory without HOME":        {"x-env: HOME, ", "", `setting "homeDir": it needs x-env: HOME, the usual path of the config file starts with the home directory`},
		"a config file with another key":       {"  homeDir: {", "  configFile: { type: string, default: a }\n  homeDir: {", `setting "configFile": unknown key "type", the keys are default`},
		"a config file without a path":         {"  homeDir: {", "  configFile: {}\n  homeDir: {", `setting "configFile": it names no default, remove the line to keep the usual path`},
		"a second config file":                 {"  homeDir: {", "  file: { type: string, format: config-file, description: a }\n  homeDir: {", `setting "file": format "config-file" generates nothing, the formats are directory, duration, program`},
		"a config file below an unknown name":  {"  homeDir: {", "  configFile: { default: \"{house}/a\" }\n  homeDir: {", `settings: checking the parameters: mapping key "configFile": default "{house}/a" names "house"`},
		"a type name in lower case":            {"  Note: { title", "  note: { title", `type "note": the name starts with an upper case letter`},
		"a type name of the generator":         {"  Note: { title", "  Subject: { id: string }\n  Note: { title", `type "Subject": the name is reserved`},
		"a type name of Rust":                  {"  Note: { title", "  Vec: { id: string }\n  Note: { title", `type "Vec": the name already has a meaning in Rust`},
		"a type without a field":               {"AcceptRequest: { id: string }", "AcceptRequest: {}", `type "AcceptRequest": it holds {}, a type takes a map from a field to its type`},
		"a field with an unknown word":         {"line: integer", "line: int", `type "Finding": field "line": "int" is not a type, a type is one of string, integer, number, boolean, bytes or a name below types`},
		"a field with an unknown type":         {"mood: Mood", "mood: Mod", `type "Finding": field "mood": Mod is not a type, the types are AcceptRequest, Chat`},
		"a field with an unknown wrapper":      {"{ list: string }", "{ array: string }", `field "memberAccountIds": unknown key "array", the keys are list, map, optional`},
		"a field that may be null three times": {"{ list: string }", "{ optional: { optional: { optional: string } } }", `optional stands three times`},
		"a field that is not camel case":       {"memberAccountIds", "member_account_ids", `field "member_account_ids": the name is not camel case`},
		"two fields with one name in Rust":     {"path: string", "lineNo: integer, lineNO: integer, path: string", `type "Finding": "lineNO" and "lineNo" both have the name line_no in Rust`},
		"a type that holds itself":             {"{ title: string, text", "{ next: { optional: Note }, title: string, text", `type "Note": it holds itself through Note, Note, put a list or a map in between`},
		"an enum beside a field":               {"{ enum: [calm, very-loud] }", "{ enum: [calm], a: string }", `type "Mood": it carries enum and fields`},
		"an enum with one variant twice":       {"very-loud", "Calm", `type "Mood": the values "calm" and "Calm" both give the Rust variant Calm`},
		"a secret that is false":               {"x-secret: true", "x-secret: false", `field "code": x-secret is false, the only value is true`},
		"a secret number":                      {"{ type: string, x-secret: true }", "{ type: integer, x-secret: true }", `field "code": x-secret and format belong to type: string, and the type is "integer"`},
		"a long form without a reason":         {"{ type: string, x-secret: true }", "{ type: string }", `field "code": it carries only the type, write code: string`},
		"a format that generates nothing":      {"format: date-time", "format: uuid", `field "openedAt": format "uuid" generates nothing, the only format is date-time`},
		"a date that sorts no store":           {"title: string", "title: { type: string, format: date-time }", `type "Note": field "title": format date-time generates nothing here`},
		"a store without the word Store":       {"  PassStore: {", "  Passes: {", `store "Passes": the name of a store ends with Store`},
		"a store with an unknown row":          {"row: Pass,", "row: Pas,", `store "PassStore": its row Pas is not a type with fields`},
		"a store with an enum as its row":      {"row: Pass,", "row: Mood,", `store "PassStore": its row Mood is not a type with fields`},
		"a store with an unknown key field":    {"row: Pass, key: id", "row: Pass, key: number", `store "PassStore": its key names "number", the fields of Pass are code, id`},
		"a store without lookups":              {"lookups: [{ by: [code], answers: one }], ", "", `store "PassStore": it names no lookups, write an empty list`},
		"a store with an unknown adapter":      {"adapters: [memory] }\ncontrollers", "adapters: [disk] }\ncontrollers", `store "PassStore": it names the adapter "disk", the adapters are memory, sqlite`},
		"a lookup by a field that is no text":  {"by: [reference]", "by: [topic]", `store "ChatStore": lookup 0: its by names "topic", which is optional of string and has to be string`},
		"a lookup with a wrong answer":         {"answers: one", "answers: all", `lookup 0: answers is one or page`},
		"a lookup that reads the key":          {"by: [code]", "by: [id]", `lookup 0: it reads "id", which is the key and always finds a row`},
		"an order without a page":              {"answers: page", "answers: one", `store "ChatStore": it names an order, and no lookup answers a page`},
		"a secret that no lookup reads":        {"by: [code], answers: one", "by: [], answers: page", `store "PassStore": no lookup reads the secret "code"`},
		"a type with the name of the stored":   {"  Note: { title", "  StoredPass: { id: string }\n  Note: { title", `store "PassStore": the generator writes the type StoredPass`},
		"a row with a nested secret":           {"topic: { optional: string } }\n  ChatE", "topic: { optional: string }, pass: { list: Pass } }\n  ChatE", `store "ChatStore": the field "pass" holds the type Pass, which has a secret`},
		"a row with bytes":                     {"topic: { optional: string } }\n  ChatE", "topic: { optional: string }, raw: { list: bytes } }\n  ChatE", `store "ChatStore": the field "raw" holds bytes`},
		"an event with another field":          {"ChatEvent: { id: string", "ChatEvent: { id: string, size: integer", `publishes: the event ChatEvent has the field "size", and the row Chat has none`},
		"an event with another type":           {"ChatEvent: { id: string, topic: { optional: string }", "ChatEvent: { id: string, topic: string", `publishes: the field "topic" is string in the event ChatEvent and optional of string in the row Chat`},
		"a store that nobody uses":             {"PassStore, IdentityClient", "IdentityClient", `store "PassStore": no controller lists it below ports`},
		"an event that nobody uses":            {"ChatEventSubscribe, ", "", `store "ChatStore": it publishes ChatEvent and no controller lists the port ChatEventSubscribe`},
		"a store that is not declared":         {"[ChatStore,", "[ChatStore, RoomStore,", `controller "Friend": port RoomStore is not declared, the stores are ChatStore, PassStore`},
		"a port listed twice":                  {"[ChatStore,", "[ChatStore, ChatStore,", `controller "Friend": port 1: ChatStore is listed twice`},
		"a port with two declarations":         {"      - Clock\n", "      - { name: Clock, kind: readClock, adapters: [system], spec: { a: b } }\n", `controller "Note": port 0: Clock is declared a second time with other settings`},
		"a port with an unknown kind":          {"kind: readClock", "kind: readClok", `port "Clock" is of kind "readClok", the kinds are`},
		"a port with an unknown setting":       {"readFile, spec: { directory: noteDir }", "readFile, spec: { directory: nodeDir }", `controller "Note": port 0: readFile names "nodeDir" as its directory, which is no parameter of the tool, the parameters are homeDir, noteDir`},
		"a controller of the generator":        {"  Note:\n    ports", "  Changes:\n    ports", `controller "Changes": the name is reserved`},
		"a controller with the last word":      {"  Note:\n    ports", "  NoteController:\n    ports", `controller "NoteController": the generator adds the word Controller`},
		"a method that is not camel case":      {"openChat:", "OpenChat:", `controller "Friend": method "OpenChat": the name is not camel case`},
		"a method with an unknown input":       {"input: OpenChat", "input: OpenChatt", `controller "Friend": method "openChat": input OpenChatt is not a type, the types are AcceptRequest, Chat`},
		"a method that takes an enum":          {"input: OpenChat", "input: Mood", `method "openChat": input Mood is an enum`},
		"a method that answers a text":         {"input: OpenChat, answer: Chat", "input: OpenChat, answer: string", `method "openChat": answer is string, a method answers a name below types or a list of one`},
		"a method with an answer and a stream": {"stream: ChatEvent", "stream: ChatEvent, answer: Chat", `method "watch": it carries answer and stream`},
		"a method that changes and answers":    {"{ input: Note, changes: true }", "{ input: Note, changes: true, answer: Note }", `method "write": it changes something and answers`},
		"a method that changes without a port": {"dropOldRequests: {}", "dropOldRequests: { changes: true }", `method "dropOldRequests": it carries changes: true and no port of the controller changes something`},
		"a changing port without a method":     {", changes: true", "", `controller "Note": a port changes something and no method carries changes: true`},
		"a method with a name of Rust":         {"openChat:", "drop:", `method "drop": the name is reserved`},
		"a method that changes for a subject":  {"{ input: Note, changes: true }", "{ input: Note, changes: true, subject: true }", `method "write": it carries subject and changes`},
		"an error of the login":                {"chatIsUnknown", "ticketRefused", `error "ticketRefused": the name is reserved`},
		"a type with a keyword as its file":    {"  Note: { title", "  Match: { id: string }\n  Note: { title", `type "Match": the file of the type gets the name match, which has a meaning in Rust`},
		"a method with false":                  {"subject: true", "subject: false", `method "accept": key "subject" is false`},
		"an error without a kind":              {"{ kind: notFound, message", "{ message", `error "chatIsUnknown": its kind is "", a server turns the kind into a status, the kinds are authentication, authorization, notFound, invalid, semantic, rateLimited, notImplemented`},
		"an error as a text":                   {`{ kind: notFound, message: 'no chat has the reference "{reference}"' }`, "no chat", `error "chatIsUnknown": it holds a text, it takes a map with the keys kind, message`},
		"an error with the name kind":          {"chatIsUnknown", "kind", `error "kind": the name is reserved`},
		"a subject without a login":            {program[strings.Index(program, "login:"):], "", `a method carries subject: true and login is missing`},
		"a login without a subject":            {"subject: true, ", "", `login: no method carries subject: true`},
		"a login with an unknown adapter":      {"login:\n  adapters: [client]", "login:\n  adapters: [open]", `login: it names the adapter "open", the adapters are client, secret`},
		"a login with a client that is absent": {program[strings.Index(program, "  spec: { client"):], "", `login: declaring the client adapter of TicketVerifier: adapters names client and no client block is declared`},
	} {
		t.Run(name, func(t *testing.T) {
			if strings.Count(program, test.find) == 0 {
				t.Fatalf("the program does not hold %q", test.find)
			}

			_, err := controllers.Parse([]byte(strings.Replace(program, test.find, test.replace, 1)))
			if err == nil || !strings.HasPrefix(err.Error(), "reading controllers.yaml: ") || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("the error is %v, want %s", err, test.want)
			}
		})
	}
}

func TestADriverFindsTheFileAtTheRootAndRefusesAWrongPlace(t *testing.T) {
	root := t.TempDir()

	for name, content := range map[string]string{"Cargo.toml": "[package]\n", "controllers.yaml": program} {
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
