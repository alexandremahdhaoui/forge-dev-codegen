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
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/taxonomy"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
)

const (
	unauthenticated = "Unauthenticated"
	firstSuccess    = 200
	firstRedirect   = 300
)

type restView struct {
	Method   string
	URI      string
	Body     string
	Bearer   string
	Status   int
	Stream   bool
	Expected string
	Message  string
}

type request struct {
	vector

	op      restrust.Operation
	call    wire.BoundCall
	refused string
	input   string
}

func (p program) requestOf(test testView, d driver, v vector) (testView, error) {
	r := request{vector: v, op: d.operations[v.Operation], call: d.calls[v.Operation]}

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

func (r request) isRefusedTicket() bool { return r.ExpectedError == unauthenticated }

func (r request) checkForm() error {
	succeeds := r.ExpectedStatus >= firstSuccess && r.ExpectedStatus < firstRedirect

	switch {
	case r.ExpectedStatus == 0:
		return errors.New("it needs expectedStatus, the status of HTTP that the driver answers")
	case r.replies() && r.ExpectedError != "":
		return errors.New("controllerReply and expectedError exclude each other, a controller answers or refuses")
	case !r.replies() && r.ExpectedErrorSubstring == "":
		return errors.New("it needs controllerReply, or expectedErrorSubstring for a refusal")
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
	case r.isRefusedTicket() && r.ExpectedStatus != http.StatusUnauthorized:
		return fmt.Errorf("expectedError %s answers %d and expectedStatus is %d", unauthenticated, http.StatusUnauthorized, r.ExpectedStatus)
	case r.op.Auth && r.ExpectedStatus == http.StatusUnauthorized && r.ExpectedError == "":
		return fmt.Errorf("a 401 of %s has two possible reasons, name one in expectedError: %s when the ticket is refused, Authentication when the controller refuses", r.op.ID, unauthenticated)
	case r.op.Auth && !r.isRefusedTicket() && r.Subject == "":
		return fmt.Errorf("%s reads a ticket, so it needs bearer and subject, the id of the person that the ticket names", r.op.ID)
	case r.replies() && r.op.Stream && len(r.ExpectedBody) == 0:
		return errors.New("it needs expectedBody, the first event of the stream")
	case r.ExpectedError != "" && !r.isRefusedTicket():
		_, err := kindNamed(r.ExpectedError)

		return err
	default:
		return nil
	}
}

func (r request) fields(document *restrust.Spec) ([]wire.Field, map[string]json.RawMessage, error) {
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
	v := restView{Method: r.op.Method, URI: r.op.Path, Bearer: r.Bearer, Status: r.ExpectedStatus, Stream: r.op.Stream, Message: r.ExpectedErrorSubstring}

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

func (r *request) readInput(v values, document *restrust.Spec, fields []wire.Field, held map[string]json.RawMessage) error {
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
	if r.refused != "" {
		return neverCalled(r.call), r.checkRefusal()
	}

	called := p.calledWith(r.call, r.Subject, r.input)

	if r.replies() {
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

	kind, err := r.kind()
	if err != nil {
		return called, err
	}

	called.Answer, err = p.refusalOf(kind, r.ExpectedErrorSubstring)

	return called, err
}

func (r request) checkRefusal() error {
	refused := "the driver refuses the input before the controller runs, because " + r.refused

	switch {
	case r.replies():
		return refusal.At(errors.New(refused+", drop controllerReply"), "controllerReply")
	case r.ExpectedError != "":
		return refusal.At(errors.New(refused+", drop expectedError"), "expectedError")
	case r.ExpectedStatus != r.op.InvalidStatus:
		return refusal.At(fmt.Errorf("%s, so expectedStatus is %d, not %d", refused, r.op.InvalidStatus, r.ExpectedStatus), "expectedStatus")
	default:
		return nil
	}
}

func (r request) statusOf(kind taxonomy.Member) int {
	if kind.RestStatus == 0 {
		return r.op.InvalidStatus
	}

	return kind.RestStatus
}

func (r request) kind() (taxonomy.Member, error) {
	if r.ExpectedError != "" {
		kind, err := kindNamed(r.ExpectedError)
		if err == nil && r.statusOf(kind) != r.ExpectedStatus {
			return kind, refusal.At(fmt.Errorf("expectedError %s answers %d and expectedStatus is %d", r.ExpectedError, r.statusOf(kind), r.ExpectedStatus), "expectedStatus")
		}

		return kind, err
	}

	if r.ExpectedStatus == r.op.InvalidStatus {
		return taxonomy.Member{}, fmt.Errorf("the driver accepts the input, so the controller refuses it, add expectedError: %s", taxonomy.Invalid().Variant)
	}

	kinds := taxonomy.Detailed("")

	at := slices.IndexFunc(kinds, func(kind taxonomy.Member) bool { return r.statusOf(kind) == r.ExpectedStatus })
	if at == -1 {
		return taxonomy.Member{}, refusal.At(fmt.Errorf("expectedStatus %d belongs to no kind of an error, the kinds are %s", r.ExpectedStatus, taxonomy.RestStatusList()), "expectedStatus")
	}

	return kinds[at], nil
}
