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

package vectorsrust

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/udprust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
)

const (
	unknownSession = "unknown"
	sessionKey     = "sessionId"
)

type sentView struct {
	Hash    string
	Message string
}

type datagramView struct {
	Cell      string
	Messages  string
	SessionID string
	Sent      []sentView
	Hash      string
	Type      string
	Reply     string
	IsEvent   bool
}

func (d driver) isSilent(message string) bool { return len(d.messages[message].Fields) == 0 }

func (d driver) checkFormOfADatagram(v vector, call wire.BoundCall, opens bool) error {
	for _, key := range []struct {
		name, why string
		given     bool
	}{
		{"expectedStatus", "use expectedError for a refusal", v.ExpectedStatus != 0},
		{"expectedBody", "the test compares the answer with controllerReply", len(v.ExpectedBody) > 0},
		{"expectedErrorSubstring", "a refusal sends no datagram, so nobody reads its message", v.ExpectedErrorSubstring != ""},
		{"bearer", "a datagram carries no ticket", v.Bearer != ""},
		{"subject", "a datagram carries no ticket", v.Subject != ""},
	} {
		if key.given {
			return refusal.At(fmt.Errorf("a datagram has no %s, %s", key.name, key.why), key.name)
		}
	}

	isUnknown, says := v.Session == unknownSession, len(v.ControllerReply) > 0 || v.ExpectedError != ""

	switch {
	case v.Session != "" && !isUnknown:
		return refusal.At(fmt.Errorf("session is %q, the only value is %s", v.Session, unknownSession), "session")
	case d.hello == "" && (isUnknown || len(v.Hello) > 0):
		return fmt.Errorf("the driver %s has no layout.hello, so it knows no sessions, drop session and hello", d.cell)
	case opens && (isUnknown || len(v.Hello) > 0):
		return fmt.Errorf("%s opens the session itself, drop session and hello", d.hello)
	case isUnknown && call.Method.Stream != "":
		return errors.New("an unknown session receives no event, add hello and drop session")
	case isUnknown && (says || len(v.Hello) > 0):
		return errors.New("the driver drops a datagram of an unknown session before a controller runs, drop hello, controllerReply and expectedError")
	case d.hello != "" && !opens && !isUnknown && len(v.Hello) == 0:
		return fmt.Errorf("it needs hello, the fields of %s that open the session, or session: %s", d.hello, unknownSession)
	case isUnknown:
		return nil
	default:
		return v.checkAnswer()
	}
}

func sessionOf(input json.RawMessage) (string, json.RawMessage, error) {
	held := map[string]json.RawMessage{}
	if err := json.Unmarshal(input, &held); err != nil {
		return "", nil, fmt.Errorf("it is no object with the key %s", sessionKey)
	}

	var sessionID string
	if err := json.Unmarshal(held[sessionKey], &sessionID); err != nil || !isSessionID(sessionID) {
		return "", nil, fmt.Errorf("%s has %d characters, and a session id has %d characters of ASCII", sessionKey, len(sessionID), udprust.SessionIDLength)
	}

	delete(held, sessionKey)
	rest, err := json.Marshal(held)

	return sessionID, rest, err
}

func isSessionID(text string) bool {
	return len(text) == udprust.SessionIDLength && !slices.ContainsFunc([]byte(text), func(letter byte) bool { return letter < ' ' || letter > '~' })
}

func (p program) datagramOf(test testView, d driver, v vector) (testView, error) {
	rpc := d.rpcOf(v.Operation)
	call, opens := d.calls[rpc.Name], rpc.Name == d.hello

	if err := d.checkFormOfADatagram(v, call, opens); err != nil {
		return test, err
	}

	sessionID, input, err := sessionOf(v.Input)
	if err != nil {
		return test, below("input", err)
	}

	test.Datagram = datagramView{Cell: d.cell, Messages: d.module(), SessionID: sessionID, Hash: udprust.HashConst(rpc), IsEvent: call.Method.Stream != ""}

	expected, isOpen := []expectation{}, false

	if len(v.Hello) > 0 {
		hello, err := p.openedBy(&test.Datagram, d, v.Hello)
		if err != nil {
			return test, below("hello", err)
		}

		expected, isOpen = append(expected, hello), true
	}

	if test.Datagram.IsEvent {
		event, err := p.eventOf(&test.Datagram, d, v, input)

		expected = append(expected, event)
		expected = append(expected, p.silentStreams(d, rpc.Name)...)
		test.Controllers = p.controllersOf(d, "None", expected...)

		return test, err
	}

	answer, err := p.answerOf(&test.Datagram, d, v, input)
	if err != nil {
		return test, err
	}

	if isOpen && rpc.Name == d.goodbye {
		test.Datagram.Sent = append(test.Datagram.Sent, test.Datagram.Sent[len(test.Datagram.Sent)-1])
	}

	expected = append(expected, answer)
	if isOpen || opens && len(v.ControllerReply) > 0 {
		expected = append(expected, p.silentStreams(d, "")...)
	}

	test.Controllers = p.controllersOf(d, "None", expected...)

	return test, nil
}

func (p program) openedBy(view *datagramView, d driver, fields json.RawMessage) (expectation, error) {
	rpc, call := d.rpcs[d.hello], d.calls[d.hello]
	hello := expectationOf(call)
	literals := p.valuesOf(d)

	message, err := literals.message(fields, rpc.Request)
	if err != nil {
		return hello, err
	}

	view.Sent = append(view.Sent, sentView{Hash: udprust.HashConst(rpc), Message: message})

	_, refused, err := p.datagramInput(d, call, rpc.Request, view.SessionID, fields)
	if err != nil {
		return hello, err
	}

	if refused != "" {
		return hello, fmt.Errorf("the driver refuses it, because %s, so no session opens", refused)
	}

	hello.Answer = "Ok(())"
	if call.Method.Answer != nil {
		hello.Answer = "Ok(" + literals.empty(*call.Method.Answer) + ")"
	}

	return hello, nil
}

func (p program) answerOf(view *datagramView, d driver, v vector, fields json.RawMessage) (expectation, error) {
	rpc := d.rpcOf(v.Operation)
	call, literals := d.calls[rpc.Name], p.valuesOf(d)

	message, err := literals.message(fields, rpc.Request)
	if err != nil {
		return expectation{}, below("input", err)
	}

	view.Sent = append(view.Sent, sentView{Hash: view.Hash, Message: message})

	if v.Session == unknownSession {
		return neverCalled(call), nil
	}

	input, refused, err := p.datagramInput(d, call, rpc.Request, view.SessionID, fields)
	if err != nil {
		return expectation{}, below("input", err)
	}

	called, err := p.outcomeOf(d, v, call, rpc.Response, input, refused)
	if err != nil || v.ExpectedError != "" || d.isSilent(rpc.Response) {
		return called, err
	}

	view.Type = d.messages[rpc.Response].Rust
	view.Reply, err = literals.message(v.ControllerReply, rpc.Response)

	return called, err
}

func (p program) eventOf(view *datagramView, d driver, v vector, fields json.RawMessage) (expectation, error) {
	rpc := d.rpcOf(v.Operation)
	call, literals := d.calls[rpc.Name], p.valuesOf(d)

	if held, err := fieldsHeld(fields, nil); err != nil || len(held) > 0 {
		return expectation{}, refusal.At(fmt.Errorf("input: the server sends %s, so the input holds only %s, and controllerReply holds the event", rpc.Name, sessionKey), "input")
	}

	input, _, err := p.datagramInput(d, call, "", view.SessionID, fields)
	if err != nil {
		return expectation{}, below("input", err)
	}

	called, err := p.outcomeOf(d, v, call, rpc.Request, input, "")
	if err != nil || v.ExpectedError != "" {
		view.IsEvent = false

		return called, err
	}

	view.Type = d.messages[rpc.Request].Rust
	view.Reply, err = literals.message(v.ControllerReply, rpc.Request)

	return called, err
}

func (p program) datagramInput(d driver, call wire.BoundCall, message, sessionID string, given json.RawMessage) (input, refused string, err error) {
	fields := slices.Clone(d.messages[message].Fields)

	held, err := fieldsHeld(given, fields)
	if err != nil {
		return "", "", err
	}

	if _, reads := wire.FieldFor(&p.spec, call, udprust.SessionField); reads {
		fields = append(fields, udprust.SessionField)
		if held[udprust.SessionField.Name], err = json.Marshal([]byte(sessionID)); err != nil {
			return "", "", err
		}
	}

	return p.valuesOf(d).inputOf(held, fields, call)
}

func (p program) silentStreams(d driver, tested string) []expectation {
	streams := []expectation{}

	for _, name := range d.surface() {
		if call := d.calls[name]; call.Method.Stream != "" && name != tested {
			stream := expectationOf(call)
			stream.Answer = "Ok(" + p.crate + "::" + wire.PathOfEvents + "::channel().1)"
			streams = append(streams, stream)
		}
	}

	return streams
}

func expectationOf(call wire.BoundCall) expectation {
	e := expectation{Trait: call.Controller.Name + "Controller", Method: strings.TrimPrefix(call.Method.Ident, "r#")}
	if call.Method.Input != "" {
		e.Arguments = "_"
	}

	return e
}

func neverCalled(call wire.BoundCall) expectation {
	e := expectationOf(call)
	e.Never = true

	return e
}
