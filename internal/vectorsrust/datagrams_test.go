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

package vectorsrust_test

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorsrust"
)

const (
	arena   = "../udprust/testdata/arena"
	udpCell = "src/driver/udp/forge-dev.yaml"
)

func datagramsOf(t *testing.T, cases string, changes ...string) (string, error) {
	t.Helper()

	root := programtest.Copy(t, arena)
	programtest.Write(t, root, vectorsFile, "cases:\n  - "+cases+"\n")

	for i := 0; i < len(changes); i += 3 {
		programtest.Change(t, root, changes[i], changes[i+1], changes[i+2])
	}

	files, err := programtest.GenerateVectors(t, root)

	return files["tests/"+vectorsrust.VectorsFile], err
}

func TestAVectorOfADatagramThatCannotHappenIsRefusedByName(t *testing.T) {
	const (
		id      = "input: { sessionId: 0123456789abcdef }"
		hello   = "hello: { secret: open }"
		measure = "operation: udp_measure, " + id
		leave   = "operation: udp_leave, " + id
		count   = "operation: udp_count, " + id
		open    = "operation: udp_hello, input: { sessionId: 0123456789abcdef, secret: open }, controllerReply: { greeting: hi }"
	)

	for what, tc := range map[string]struct{ vector, want string }{
		"a short session id":                    {"operation: udp_leave, " + hello + ", input: { sessionId: short }, controllerReply: {}", "input: sessionId has 5 characters, and a session id has 16 characters of ASCII"},
		"a session id with an accent":           {`operation: udp_leave, ` + hello + `, input: { sessionId: "0123456789abcd\u00e9" }, controllerReply: {}`, "a session id has 16 characters of ASCII"},
		"no session id":                         {"operation: udp_leave, " + hello + ", input: {}, controllerReply: {}", "input: sessionId has 0 characters"},
		"no input":                              {"operation: udp_leave, " + hello + ", controllerReply: {}", "input: it is no object with the key sessionId"},
		"an event of an unknown session":        {count + ", session: unknown", "an unknown session receives no event, add hello and drop session"},
		"an event without a session":            {count + ", controllerReply: { total: 1, place: {} }", "it needs hello, the fields of Hello that open the session, or session: unknown"},
		"an event with an input":                {"operation: udp_count, " + hello + ", input: { sessionId: 0123456789abcdef, total: 1 }, controllerReply: { total: 1, place: {} }", "the server sends Count, so the input holds only sessionId, and controllerReply holds the event"},
		"an answer of a silent rpc":             {leave + ", " + hello + ", controllerReply: { total: 1 }", `controllerReply: no field has the name "total", there are no fields`},
		"no answer":                             {leave + ", " + hello, "it needs controllerReply or expectedError"},
		"an answer for an unknown session":      {leave + ", session: unknown, controllerReply: {}", "the driver drops a datagram of an unknown session before a controller runs"},
		"another value of session":              {leave + ", session: known, controllerReply: {}", `session is "known", the only value is unknown`},
		"a hello before the hello":              {open + ", " + hello, "Hello opens the session itself, drop session and hello"},
		"a status":                              {measure + ", " + hello + ", controllerReply: {}, expectedStatus: 200", "a datagram has no expectedStatus"},
		"a body":                                {measure + ", " + hello + ", controllerReply: {}, expectedBody: {}", "a datagram has no expectedBody, the test compares the answer with controllerReply"},
		"a message of a refusal":                {measure + ", " + hello + ", expectedError: Semantic, expectedErrorSubstring: closed", "a refusal sends no datagram, so nobody reads its message"},
		"a ticket":                              {measure + ", " + hello + ", controllerReply: {}, bearer: open", "a datagram has no bearer"},
		"the seed of a counter":                 {count + ", " + hello + ", seed: 7, controllerReply: { total: 7, place: {} }", `unknown key "seed"`},
		"another error of a refused input":      {"operation: udp_move, " + hello + ", input: { sessionId: 0123456789abcdef, mood: wild, place: {} }, expectedError: Semantic", "so expectedError is Invalid, not Semantic"},
		"a reply after a refusal of the driver": {"operation: udp_move, " + hello + ", input: { sessionId: 0123456789abcdef, mood: wild, place: {} }, controllerReply: {}", "drop controllerReply"},
		"a hello that the message lacks":        {leave + ", hello: { word: open }, controllerReply: {}", `hello: no field has the name "word", the fields are secret`},
	} {
		t.Run(what, func(t *testing.T) {
			content, err := datagramsOf(t, "{ case: a, "+tc.vector+" }")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got  %v\nwant %s\n%s", err, tc.want, content)
			}

			t.Log(err)
		})
	}
}

func TestADriverWithoutSessionsTakesAVectorWithoutHello(t *testing.T) {
	const (
		vector = "{ case: a, operation: udp_leave, input: { sessionId: 0123456789abcdef }, controllerReply: {}"
		count  = "    Count: { method: Game.count }\n"
		rpc    = "  rpc Count(Count) returns (Nothing);\n"
	)

	changes := []string{udpCell, "  hello: Hello\n  goodbye: Goodbye\n", "", udpCell, count, "", "api/arena.v1.proto", rpc, ""}

	content, err := datagramsOf(t, vector+" }", changes...)
	if err != nil || strings.Contains(content, "HELLO_HASH, &") {
		t.Fatalf("the vector of a driver without sessions sends a hello: %v\n%s", err, content)
	}

	if _, err := datagramsOf(t, vector+", hello: { secret: open } }", changes...); err == nil || !strings.Contains(err.Error(), "the driver udp has no layout.hello, so it knows no sessions, drop session and hello") {
		t.Fatalf("a hello was accepted: %v", err)
	}
}

func TestTheKeysOfASessionAreRefusedForEveryOtherDriver(t *testing.T) {
	for _, vector := range []string{
		"operation: grpc_Close, controllerReply: {}, session: unknown",
		"operation: listGreetings, input: { name: Ada }, controllerReply: { greetings: [] }, expectedStatus: 200, expectedBody: { greetings: [] }, hello: {}",
	} {
		if _, err := vectorsOf(t, "{ case: a, "+vector+" }"); err == nil || !strings.Contains(err.Error(), "the keys hello and session belong to a driver of the kind udp") {
			t.Errorf("a key of a session was accepted: %v", err)
		}
	}
}
