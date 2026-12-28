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
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restapi"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
)

const (
	firstSuccess  = 200
	firstRedirect = 300
)

type restView struct {
	Method   string
	URI      string
	Body     string
	Bearer   string
	Status   int
	Stream   bool
	Expected string
	Error    string
	Message  string
}

type request struct {
	vector

	op       restapi.Operation
	call     wire.BoundCall
	expected controllers.DeclaredError
	refused  string
	input    string
}

func (p program) requestOf(test testView, d driver, v vector) (testView, error) {
	r := request{vector: v, op: d.operations[v.Operation], call: d.calls[v.Operation]}

	if v.ExpectedError != "" {
		expected, err := p.errorNamed(v.ExpectedError, controllers.RequestNotValid, controllers.LoginMissing, controllers.LoginRefused)
		if err != nil {
			return test, err
		}

		r.expected = expected
	}

	if err := errors.Join(r.refuseSession(), r.checkForm()); err != nil {
		return test, err
	}

	fields, held, err := r.fields(d.document)
	if err != nil {
		return test, below("input", err)
	}

	if test.Rest, err = r.view(held); err != nil {
		return test, below("input", err)
	}

	if r.isRefusedTicket() {
		reason := v.ExpectedErrorSubstring
		if reason == "" {
			reason = filler
		}

		login := fmt.Sprintf("Some((%s, Err(%s)))", configgen.Quote(v.Bearer), configgen.Quote(reason))
		if v.Bearer == "" {
			login = "None"
		}

		test.Controllers = p.controllersOf(d, login, neverCalled(r.call))

		return test, nil
	}

	if err := r.readInput(p.valuesOf(d), d.document, fields, held); err != nil {
		return test, below("input", err)
	}

	called, err := r.answer(p, d)
	if err != nil {
		return test, err
	}

	login := "None"
	if r.op.Auth {
		login = fmt.Sprintf("Some((%s, Ok(%s)))", configgen.Quote(v.Bearer), configgen.Quote(v.Subject))
	}

	test.Controllers = p.controllersOf(d, login, called)

	return test, nil
}

func (r request) replies() bool {
	return len(r.ControllerReply) > 0 && string(r.ControllerReply) != "null"
}

func (r request) isRefusedTicket() bool {
	return r.ExpectedError == controllers.LoginMissing.Type || r.ExpectedError == controllers.LoginRefused.Type
}

func (r request) checkForm() error {
	succeeds := r.ExpectedStatus >= firstSuccess && r.ExpectedStatus < firstRedirect

	switch {
	case r.ExpectedStatus == 0:
		return errors.New("it needs expectedStatus, the status of HTTP that the driver answers")
	case r.replies() && r.ExpectedError != "":
		return errors.New("controllerReply and expectedError exclude each other, a controller answers or refuses")
	case !r.replies() && r.ExpectedError == "":
		return errors.New("it needs controllerReply, or expectedError for a refusal")
	case r.replies() && !succeeds:
		return fmt.Errorf("controllerReply is present and expectedStatus is %d, a refusal has no reply", r.ExpectedStatus)
	case !r.replies() && succeeds:
		return fmt.Errorf("expectedStatus is %d and the case has no controllerReply", r.ExpectedStatus)
	case !r.op.Auth && (r.Bearer != "" || r.Subject != "" || r.isRefusedTicket()):
		return fmt.Errorf("%s reads no ticket, it has no x-auth in the API document", r.op.ID)
	case r.Subject != "" && r.Bearer == "":
		return errors.New("subject belongs to the ticket in bearer, and bearer is missing")
	case r.isRefusedTicket() && r.Subject != "":
		return errors.New("a refused ticket has no subject, drop subject or name another error")
	case r.ExpectedError == controllers.LoginMissing.Type && r.Bearer != "":
		return fmt.Errorf("the request has a ticket, so expectedError is %s, not %s", controllers.LoginRefused.Type, r.ExpectedError)
	case r.ExpectedError == controllers.LoginRefused.Type && r.Bearer == "":
		return fmt.Errorf("the request has no ticket, so expectedError is %s, not %s", controllers.LoginMissing.Type, r.ExpectedError)
	case r.op.Auth && !r.isRefusedTicket() && r.Subject == "":
		return fmt.Errorf("%s reads a ticket, so it needs bearer and subject, the id of the person that the ticket names", r.op.ID)
	case r.replies() && r.op.Stream && len(r.ExpectedBody) == 0:
		return errors.New("it needs expectedBody, the first event of the stream")
	case !r.replies() && r.ExpectedStatus != r.expected.HTTPStatus:
		return refusal.At(fmt.Errorf("expectedError %s answers %d and expectedStatus is %d", r.ExpectedError, r.expected.HTTPStatus, r.ExpectedStatus), "expectedStatus")
	default:
		return nil
	}
}

func (r request) fields(document *restapi.Spec) ([]wire.Field, map[string]json.RawMessage, error) {
	sources, err := document.Sources(r.op, func(what, _ string) string { return what })
	if err != nil {
		return nil, nil, err
	}

	fields := make([]wire.Field, 0, len(sources))
	for _, source := range sources {
		fields = append(fields, source.Field)
	}

	held, err := fieldsHeld(r.Input, fields)

	return fields, held, err
}

func (r request) view(held map[string]json.RawMessage) (restView, error) {
	v := restView{Method: r.op.Method, URI: r.op.Path, Bearer: r.Bearer, Status: r.ExpectedStatus, Stream: r.op.Stream, Error: r.ExpectedError, Message: r.ExpectedErrorSubstring}

	query := url.Values{}
	body := map[string]json.RawMessage{}

	for name, raw := range held {
		body[name] = raw
	}

	for _, param := range r.op.Params {
		text, err := textOf(held, param.Name, param.Kind)
		if err != nil {
			return v, err
		}

		v.URI = strings.ReplaceAll(v.URI, "{"+param.Name+"}", url.PathEscape(text))
		delete(body, param.Name)
	}

	for _, param := range r.op.Query {
		delete(body, param.Name)

		if _, given := held[param.Name]; !given {
			continue
		}

		text, err := textOf(held, param.Name, param.Kind)
		if err != nil {
			return v, err
		}

		query.Set(param.Name, text)
	}

	if len(query) > 0 {
		v.URI += "?" + query.Encode()
	}

	if r.op.Body != "" {
		sent, err := json.Marshal(body)
		if err != nil {
			return v, fmt.Errorf("writing the body: %w", err)
		}

		if v.Body, err = readableJSON(sent); err != nil {
			return v, fmt.Errorf("writing the body: %w", err)
		}
	}

	if len(r.ExpectedBody) == 0 {
		return v, nil
	}

	var err error
	if v.Expected, err = readableJSON(r.ExpectedBody); err != nil {
		return v, fmt.Errorf("writing expectedBody: %w", err)
	}

	return v, nil
}

func readableJSON(raw json.RawMessage) (string, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()

	var held any
	if err := decoder.Decode(&held); err != nil {
		return "", err
	}

	var out strings.Builder

	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	err := encoder.Encode(held)

	return strings.TrimSpace(out.String()), err
}

func textOf(held map[string]json.RawMessage, name, kind string) (string, error) {
	raw, given := held[name]
	if !given {
		return "", fmt.Errorf("the field %q has no value", name)
	}

	if kind != string(controllers.String) {
		text, err := integerOf(raw, "")
		if err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}

		return text, nil
	}

	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return "", fmt.Errorf("%s: it is no string", name)
	}

	return text, nil
}

func (r *request) readInput(v values, document *restapi.Spec, fields []wire.Field, held map[string]json.RawMessage) error {
	reasons := []string{}

	for _, param := range r.op.Query {
		if _, given := held[param.Name]; param.Required && !given {
			reasons = append(reasons, fmt.Sprintf("the query parameter %q is missing", param.Name))
		}
	}

	for _, place := range document.BrokenBounds(r.op, held) {
		reasons = append(reasons, "the bound of the "+place+" is broken")
	}

	if len(reasons) > 0 || r.call.Method.Input == "" {
		r.refused = strings.Join(reasons, " and ")

		return nil
	}

	input, err := v.record(held, fields, r.call.Method.Input, r.call.Request)

	if reason, refused := refusalIn(err); refused {
		r.refused = reason

		return nil
	}

	r.input = input

	return err
}

func (r request) answer(p program, d driver) (expectation, error) {
	if !r.replies() {
		return p.refusedOutcome(r.vector, r.expected, r.call, r.input, r.refused)
	}

	called := p.calledWith(r.call, r.Subject, r.input)

	if r.refused != "" {
		return called, refusal.At(fmt.Errorf("the driver refuses the input before the controller runs, because %s, drop controllerReply", r.refused), "controllerReply")
	}

	if r.ExpectedStatus != r.op.Status {
		return called, refusal.At(fmt.Errorf("%s answers %d, not %d", r.op.ID, r.op.Status, r.ExpectedStatus), "expectedStatus")
	}

	reply, err := p.valuesOf(d).reply(r.ControllerReply, r.call, r.op.Response)
	if err != nil {
		return called, below("controllerReply", err)
	}

	called.Answer = "Ok(" + reply + ")"
	if r.op.Stream {
		called.Answer = "Ok(support::stream_of(" + reply + "))"
	}

	return called, nil
}
