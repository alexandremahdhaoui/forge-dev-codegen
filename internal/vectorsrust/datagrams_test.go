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

func datagramsOf(t *testing.T, vector string, changes ...string) (string, error) {
	t.Helper()

	root := programtest.Copy(t, arena)
	programtest.Write(t, root, vectorsFile, casesList("case: a\n"+vector))

	for i := 0; i < len(changes); i += 3 {
		programtest.Change(t, root, changes[i], changes[i+1], changes[i+2])
	}

	files, err := programtest.GenerateVectors(t, root)

	return files["tests/"+vectorsrust.VectorsFile], err
}

func TestAVectorOfADatagramThatCannotHappenIsRefusedByName(t *testing.T) {
	const (
		id       = "\ninput:\n  sessionId: 0123456789abcdef"
		hello    = "\nhello:\n  secret: open"
		noReply  = "\ncontrollerReply: {}"
		total    = "\ncontrollerReply:\n  total: 1"
		event    = total + "\n  place: {}"
		silent   = "operation: udp_leave" + hello
		measure  = "operation: udp_measure" + id + hello
		leave    = "operation: udp_leave" + id
		count    = "operation: udp_count" + id
		open     = "operation: udp_hello" + id + "\n  secret: open\ncontrollerReply:\n  greeting: hi"
		wildMove = "operation: udp_move" + hello + id + "\n  mood: wild\n  place: {}"
	)

	for what, tc := range map[string]struct{ vector, want string }{
		"a short session id":                    {silent + "\ninput:\n  sessionId: short" + noReply, "input: sessionId has 5 characters, and a session id has 16 characters of ASCII"},
		"a session id with an accent":           {silent + "\ninput:\n  sessionId: \"0123456789abcd\\u00e9\"" + noReply, "a session id has 16 characters of ASCII"},
		"no session id":                         {silent + "\ninput: {}" + noReply, "input: sessionId has 0 characters"},
		"no input":                              {silent + noReply, "input: it is no object with the key sessionId"},
		"an event of an unknown session":        {count + "\nsession: unknown", "an unknown session receives no event, add hello and drop session"},
		"an event without a session":            {count + event, "it needs hello, the fields of Hello that open the session, or session: unknown"},
		"an event with an input":                {count + "\n  total: 1" + hello + event, "the server sends Count, so the input holds only sessionId, and controllerReply holds the event"},
		"an answer of a silent rpc":             {leave + hello + total, `controllerReply: no field has the name "total", there are no fields`},
		"no answer":                             {leave + hello, "it needs controllerReply or expectedError"},
		"an answer for an unknown session":      {leave + "\nsession: unknown" + noReply, "the driver drops a datagram of an unknown session before a controller runs"},
		"another value of session":              {leave + "\nsession: known" + noReply, `session is "known", the only value is unknown`},
		"a hello before the hello":              {open + hello, "Hello opens the session itself, drop session and hello"},
		"a status":                              {measure + noReply + "\nexpectedStatus: 200", "a datagram has no expectedStatus"},
		"a body":                                {measure + noReply + "\nexpectedBody: {}", "a datagram has no expectedBody, the test compares the answer with controllerReply"},
		"a message of a refusal":                {measure + "\nexpectedError: placeIsClosed\nexpectedErrorSubstring: closed", "a refusal sends no datagram, so nobody reads its message"},
		"a ticket":                              {measure + noReply + "\nbearer: open", "a datagram has no bearer"},
		"the seed of a counter":                 {count + hello + "\nseed: 7" + event, `unknown key "seed"`},
		"another error of a refused input":      {wildMove + "\nexpectedError: placeIsClosed", "so expectedError is requestNotValid, not placeIsClosed"},
		"a reply after a refusal of the driver": {wildMove + noReply, "drop controllerReply"},
		"a hello that the message lacks":        {leave + "\nhello:\n  word: open" + noReply, `hello: no field has the name "word", the fields are secret`},
	} {
		t.Run(what, func(t *testing.T) {
			content, err := datagramsOf(t, tc.vector)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got  %v\nwant %s\n%s", err, tc.want, content)
			}

			t.Log(err)
		})
	}
}

func TestADriverWithoutSessionsTakesAVectorWithoutHello(t *testing.T) {
	const (
		vector = "operation: udp_leave\ninput:\n  sessionId: 0123456789abcdef\ncontrollerReply: {}"
		count  = "    Count:\n      method: Game.count\n"
		rpc    = "  rpc Count(Count) returns (Nothing);\n"
	)

	changes := []string{udpCell, "  hello: Hello\n  goodbye: Goodbye\n", "", udpCell, count, "", "api/arena.v1.proto", rpc, ""}

	content, err := datagramsOf(t, vector, changes...)
	if err != nil || strings.Contains(content, "HELLO_HASH, &") {
		t.Fatalf("the vector of a driver without sessions sends a hello: %v\n%s", err, content)
	}

	if _, err := datagramsOf(t, vector+"\nhello:\n  secret: open", changes...); err == nil || !strings.Contains(err.Error(), "the driver udp has no layout.hello, so it knows no sessions, drop session and hello") {
		t.Fatalf("a hello was accepted: %v", err)
	}
}

func TestTheKeysOfASessionAreRefusedForEveryOtherDriver(t *testing.T) {
	for _, vector := range []string{
		"operation: grpc_Close\ncontrollerReply: {}\nsession: unknown",
		list + "\ninput:\n  name: Ada\n" + noneFound + "\nexpectedStatus: 200\nexpectedBody:\n  greetings: []\nhello: {}",
	} {
		if _, err := vectorsOf(t, "case: a\n"+vector); err == nil || !strings.Contains(err.Error(), "the keys hello and session belong to a driver of the kind udp") {
			t.Errorf("a key of a session was accepted: %v", err)
		}
	}
}
