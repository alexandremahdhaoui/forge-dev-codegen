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

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
)

type serviceView struct {
	Cell    string
	Package string
	Source  string
}

type callView struct {
	Cell    string
	Path    string
	Request string
	Reply   string
	Type    string
	Code    string
	Error   string
	Message string
}

func (v vector) checkFormOfACall() error {
	for _, key := range []struct {
		name, why string
		given     bool
	}{
		{"expectedStatus", "use expectedError for a refusal", v.ExpectedStatus != 0},
		{"expectedBody", "the test compares the reply with controllerReply", len(v.ExpectedBody) > 0},
		{"bearer", "a gRPC request carries no ticket", v.Bearer != ""},
		{"subject", "a gRPC request carries no ticket", v.Subject != ""},
	} {
		if key.given {
			return refusal.At(fmt.Errorf("an rpc has no %s, %s", key.name, key.why), key.name)
		}
	}

	if err := v.refuseSession(); err != nil {
		return err
	}

	return v.checkAnswer()
}

func (v vector) refuseSession() error {
	if v.Session != "" || len(v.Hello) > 0 {
		return errors.New("the keys hello and session belong to a driver of the kind udp")
	}

	return nil
}

func (v vector) checkAnswer() error {
	switch {
	case len(v.ControllerReply) == 0 && v.ExpectedError == "":
		return errors.New("it needs controllerReply or expectedError")
	case len(v.ControllerReply) > 0 && (v.ExpectedError != "" || v.ExpectedErrorSubstring != ""):
		return errors.New("controllerReply and expectedError exclude each other, a controller answers or refuses")
	default:
		return nil
	}
}

func (p program) callOf(test testView, d driver, v vector) (testView, error) {
	if err := v.checkFormOfACall(); err != nil {
		return test, err
	}

	rpc := d.rpcOf(v.Operation)
	call := d.calls[rpc.Name]
	literals := p.valuesOf(d)

	service := d.service.Name
	if d.protocol != "" {
		service = d.protocol + "." + service
	}

	test.Call = callView{Cell: d.cell, Path: "/" + service + "/" + rpc.Name, Type: d.messages[rpc.Response].Rust, Message: v.ExpectedErrorSubstring}

	var err error
	if test.Call.Request, err = literals.message(v.Input, rpc.Request); err != nil {
		return test, below("input", err)
	}

	fields := d.messages[rpc.Request].Fields

	held, err := fieldsHeld(v.Input, fields)
	if err != nil {
		return test, below("input", err)
	}

	input, refused, err := literals.inputOf(held, fields, call)
	if err != nil {
		return test, below("input", err)
	}

	called, err := p.outcomeOf(d, v, call, rpc.Response, input, refused)
	if err != nil {
		return test, err
	}

	test.Controllers = p.controllersOf(d, "None", called)

	if v.ExpectedError != "" {
		expected, err := p.errorNamed(v.ExpectedError, controllers.RequestNotValid)
		test.Call.Error = expected.Name
		test.Call.Code, _ = controllers.GRPCCodeOf(expected.HTTPStatus)

		return test, err
	}

	test.Call.Reply, err = literals.message(v.ControllerReply, rpc.Response)

	return test, err
}

func (v values) inputOf(held map[string]json.RawMessage, fields []wire.Field, call wire.BoundCall) (input, refused string, err error) {
	if call.Method.Input == "" {
		return "", "", nil
	}

	input, err = v.record(held, fields, call.Method.Input, call.Request)
	if reason, stops := refusalIn(err); stops {
		return "", reason, nil
	}

	return input, "", err
}

func (p program) outcomeOf(d driver, v vector, call wire.BoundCall, message, input, refused string) (expectation, error) {
	if v.ExpectedError != "" {
		expected, err := p.errorNamed(v.ExpectedError, controllers.RequestNotValid)
		if err != nil {
			return expectation{}, err
		}

		return p.refusedOutcome(v, expected, call, input, refused)
	}

	if refused != "" {
		return expectation{}, refusal.At(fmt.Errorf("the driver refuses the input before the controller runs, because %s, drop controllerReply", refused), "controllerReply")
	}

	reply, err := p.valuesOf(d).reply(v.ControllerReply, call, message)
	if err != nil {
		return expectation{}, below("controllerReply", err)
	}

	called := p.calledWith(call, "", input)
	called.Answer = "Ok(" + reply + ")"

	if call.Method.Stream != "" {
		called.Answer = "Ok(support::stream_of(" + reply + "))"
	}

	return called, nil
}

func (p program) refusedOutcome(v vector, expected controllers.DeclaredError, call wire.BoundCall, input, refused string) (expectation, error) {
	notValid := controllers.RequestNotValid.Type

	switch {
	case refused != "" && expected.Name != notValid:
		return expectation{}, refusal.At(fmt.Errorf("the driver refuses the input before the controller runs, because %s, so expectedError is %s, not %s", refused, notValid, expected.Name), "expectedError")
	case refused != "":
		return neverCalled(call), nil
	case expected.Name == notValid:
		return expectation{}, refusal.At(fmt.Errorf("the driver accepts the input, so expectedError names an error below errors in %s, not %s", controllers.File, notValid), "expectedError")
	}

	called := p.calledWith(call, v.Subject, input)

	var err error
	called.Answer, err = p.refusalOf(expected, v.ExpectedErrorSubstring)

	return called, err
}
