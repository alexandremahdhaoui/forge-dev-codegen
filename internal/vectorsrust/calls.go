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
	"errors"
	"fmt"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/taxonomy"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
)

type serviceView struct {
	Cell    string
	Package string
}

type callView struct {
	Cell    string
	Path    string
	Request string
	Reply   string
	Type    string
	Code    string
	Message string
}

func (d driver) serviceView() serviceView {
	return serviceView{Cell: d.cell, Package: d.protocol}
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
			return fmt.Errorf("an rpc has no %s, %s", key.name, key.why)
		}
	}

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

	rpc := d.rpcs[v.Operation[len(prefixOfAnRpc):]]
	call := d.calls[rpc.Name]
	literals := p.valuesOf(d)

	service := d.service.Name
	if d.protocol != "" {
		service = d.protocol + "." + service
	}

	test.Call = callView{Cell: d.cell, Path: "/" + service + "/" + rpc.Name, Type: d.messages[rpc.Response].Rust, Message: v.ExpectedErrorSubstring}

	var err error
	if test.Call.Request, err = literals.message(v.Input, rpc.Request); err != nil {
		return test, fmt.Errorf("input: %w", err)
	}

	input, refused, err := literals.inputOf(v, call, rpc.Request)
	if err != nil {
		return test, fmt.Errorf("input: %w", err)
	}

	if v.ExpectedError != "" {
		return p.refusedCall(test, d, v, call, input, refused)
	}

	if refused != "" {
		return test, fmt.Errorf("the driver refuses the input before the controller runs, because %s, drop controllerReply", refused)
	}

	if test.Call.Reply, err = literals.message(v.ControllerReply, rpc.Response); err != nil {
		return test, fmt.Errorf("controllerReply: %w", err)
	}

	reply, err := literals.reply(v.ControllerReply, call, rpc.Response)
	if err != nil {
		return test, fmt.Errorf("controllerReply: %w", err)
	}

	called := p.argumentsOf(call.Method, "", input)
	called.Answer = "Ok(" + reply + ")"
	test.Controllers = p.controllersOf(d, call, called, "None")

	return test, nil
}

func (l values) inputOf(v vector, call wire.BoundCall, message string) (input, refused string, err error) {
	if call.Method.Input == "" {
		return "", "", nil
	}

	fields := l.messages[message].Fields

	held, err := fieldsHeld(v.Input, fields)
	if err != nil {
		return "", "", err
	}

	input, err = l.record(held, fields, call.Method.Input, call.Request)
	if reason, stops := refusalIn(err); stops {
		return "", reason, nil
	}

	return input, "", err
}

func (p program) refusedCall(test testView, d driver, v vector, call wire.BoundCall, input, refused string) (testView, error) {
	kind, err := kindNamed(v.ExpectedError)
	if err != nil {
		return test, err
	}

	test.Call.Code = kind.GrpcCode

	if refused != "" {
		if kind.Variant != taxonomy.Invalid().Variant {
			return test, fmt.Errorf("the driver refuses the input before the controller runs, because %s, so expectedError is %s, not %s", refused, taxonomy.Invalid().Variant, kind.Variant)
		}

		test.Controllers = p.controllersOf(d, call, controllerView{Never: true}, "None")

		return test, nil
	}

	called := p.argumentsOf(call.Method, "", input)
	if called.Answer, err = p.refusalOf(kind, v.ExpectedErrorSubstring); err != nil {
		return test, err
	}

	test.Controllers = p.controllersOf(d, call, called, "None")

	return test, nil
}
