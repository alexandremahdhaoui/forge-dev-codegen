// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package caserun

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/apidocument"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

const (
	largestAnswer = 10_000_000
	largestQuote  = 2_000
	typeOfABody   = "application/json"

	schemeWithoutEncryption = "http://"
)

type request struct {
	method  string
	path    string
	query   []field
	headers []field
	body    []byte
}

type field struct{ name, value string }

func requestOf(call *vectorcase.Call, o apidocument.Operation, known values) (request, error) {
	input, _ := known.filled(call.Input).(map[string]any)
	r := request{method: o.Method, path: o.Path}
	fields := o.FieldsOfTheBody()

	for _, parameter := range o.Parameters {
		held, given := input[parameter.Name]
		if !given {
			continue
		}

		if !slices.Contains(fields, parameter.Name) {
			delete(input, parameter.Name)
		}

		value := fmt.Sprint(held)

		switch parameter.In {
		case "path":
			r.path = strings.ReplaceAll(r.path, "{"+parameter.Name+"}", url.PathEscape(value))
		case "query":
			r.query = append(r.query, field{parameter.Name, value})
		case "header":
			r.headers = append(r.headers, field{parameter.Name, value})
		default:
			return request{}, fmt.Errorf("the parameter %s stands in %s, and the runner sends only path, query and header", parameter.Name, parameter.In)
		}
	}

	if o.Body != nil {
		r.body = []byte(shownJSON(input))
	}

	return r, nil
}

func (r request) address(server string) string {
	address := schemeWithoutEncryption + server + r.path

	for i, one := range r.query {
		sign := "&"
		if i == 0 {
			sign = "?"
		}

		address += sign + url.QueryEscape(one.name) + "=" + url.QueryEscape(one.value)
	}

	return address
}

func (t *story) call(ctx context.Context, call *vectorcase.Call) attempt {
	target, o, err := t.Targets.Of(call)
	if err != nil {
		return attempt{reasons: []string{err.Error()}}
	}

	status, text, err := t.ask(ctx, target.Name, call, o)
	if err != nil {
		return attempt{reasons: []string{err.Error()}}
	}

	return t.compare(call, o, status, text)
}

func (t *story) ask(ctx context.Context, name string, call *vectorcase.Call, o apidocument.Operation) (int, []byte, error) {
	server := strings.TrimPrefix(fmt.Sprint(t.values[name]), schemeWithoutEncryption)
	if _, _, err := net.SplitHostPort(server); err != nil {
		return 0, nil, fmt.Errorf("%s is %q, an address looks like 127.0.0.1:8080", name, server)
	}

	t.secrets.rememberInput(call, o, t.values)

	asked, err := requestOf(call, o, t.values)
	if err != nil {
		return 0, nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, t.StepLimit)
	defer cancel()

	sent, err := http.NewRequestWithContext(ctx, asked.method, asked.address(server), bytes.NewReader(asked.body))
	if err != nil {
		return 0, nil, fmt.Errorf("building the request: %w", err)
	}

	if asked.body != nil {
		sent.Header.Set("Content-Type", typeOfABody)
	}

	for _, header := range asked.headers {
		sent.Header.Set(header.name, header.value)
	}

	client := http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	answer, err := client.Do(sent)
	if err != nil {
		return 0, nil, t.failed(ctx, err)
	}
	defer func() { _ = answer.Body.Close() }()

	text, err := io.ReadAll(io.LimitReader(answer.Body, largestAnswer+1))
	if err != nil {
		return 0, nil, t.failed(ctx, err)
	}

	if len(text) > largestAnswer {
		return 0, nil, fmt.Errorf("the answer is larger than %d bytes", largestAnswer)
	}

	return answer.StatusCode, text, nil
}

func (t *story) failed(ctx context.Context, err error) error {
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("the server gave no answer within %s", t.StepLimit)
	}

	return fmt.Errorf("the server gave no answer: %w", err)
}

func (t *story) compare(call *vectorcase.Call, o apidocument.Operation, status int, text []byte) attempt {
	schema := o.SchemaOf(status)
	decoder := json.NewDecoder(bytes.NewReader(text))
	decoder.UseNumber()

	var held any

	isJSON := decoder.Decode(&held) == nil && !decoder.More()
	t.secrets.remember(held, schema)

	b := body{known: t.values, returned: values{}, secrets: &t.secrets}
	if isJSON && call.Body != nil {
		b.compare("body", call.Body, held, schema)
	}

	shown := t.shownText(text, o)
	if _, isObject := held.(map[string]any); isJSON && (isObject || !o.MayTextHoldASecret()) {
		shown = t.shortened(shownValue(held, schema))
	}

	switch {
	case status != call.Status:
		return attempt{returned: b.returned, reasons: []string{
			fmt.Sprintf("the status is %d, the case expects %d", status, call.Status), "the answer is " + shown,
		}}
	case call.Body != nil && !isJSON:
		return attempt{reasons: []string{fmt.Sprintf("line %d: the answer is no JSON, it is %s", call.Body.Line, shown)}}
	default:
		return attempt{reasons: b.differences, returned: b.returned}
	}
}

func (t *story) shownText(text []byte, o apidocument.Operation) string {
	switch {
	case len(text) == 0:
		return "empty"
	case o.MayTextHoldASecret():
		return fmt.Sprintf("a text of %d bytes, which stays hidden because the document has secrets", len(text))
	default:
		return t.shortened(shownJSON(string(text)))
	}
}

func (t *story) shortened(shown string) string {
	letters := []rune(t.secrets.hide(shown))
	if len(letters) > largestQuote {
		return string(letters[:largestQuote]) + " and more"
	}

	return string(letters)
}
