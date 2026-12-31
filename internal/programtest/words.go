// Copyright 2026 Alexandre Mahdhaoui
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

package programtest

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const DocumentOfTheWords = `paths:
  /words:
    get:
      operationId: words
  /words/{status}:
    get:
      operationId: find_word
    post:
      operationId: add_word
`

func CheckTheErrorsOfTheWords(t *testing.T, address string) {
	t.Helper()

	const text = "the status \"\\\n\u0001ü🎉"

	for _, test := range []struct {
		method, path string
		status       int
		title        string
		detail       string
		header, held string
	}{
		{"GET", "/words/404", 404, "Not Found", text, "", ""},
		{"POST", "/words/404", 404, "Not Found", "", "", ""},
		{"GET", "/words/401", 401, "Unauthorized", text, "Www-Authenticate", "Bearer"},
		{"GET", "/words/413", 413, "Content Too Large", text, "", ""},
		{"GET", "/words/503", 503, "Service Unavailable", text, "", ""},
		{"GET", "/words/499", 500, "Internal Server Error", "", "", ""},
		{"GET", "/words/700", 500, "Internal Server Error", "", "", ""},
		{"GET", "/words/a-crash", 500, "Internal Server Error", "", "", ""},
		{"GET", "/other", 404, "Not Found", "", "", ""},
		{"DELETE", "/words/404", 405, "Method Not Allowed", "", "Allow", "GET"},
		{"DELETE", "/words/404", 405, "Method Not Allowed", "", "Allow", "POST"},
	} {
		answer := ask(t, test.method, address, test.path, "")
		checkTheForm(t, test.method+" "+test.path, answer, test.status, test.title, test.detail)

		if held := strings.Split(strings.ReplaceAll(answer.Header.Get(test.header), " ", ""), ","); test.header != "" && !slices.Contains(held, test.held) {
			t.Errorf("%s %s answers the header %s with %q, want %s", test.method, test.path, test.header, held, test.held)
		}
	}

	large := ask(t, http.MethodPost, address, "/words/404", `{"`+strings.Repeat("a", 1_900_000)+`":["x"]}`)
	if large.StatusCode == http.StatusRequestEntityTooLarge {
		checkTheForm(t, "a request with 1.9 MB", large, http.StatusRequestEntityTooLarge, "Content Too Large", "")
	} else {
		checkTheForm(t, "a request with 1.9 MB", large, http.StatusNotFound, "Not Found", "")
	}
}

func CheckThatNoClientLosesTheAnswerToALongText(t *testing.T, address string) {
	t.Helper()

	long := strings.Repeat("a", 1_900_000)

	for range 40 {
		checkTheForm(t, "a long text to an operation", ask(t, http.MethodPost, address, "/words/404", long), http.StatusNotFound, "Not Found", "")
		checkTheForm(t, "a long text to an unknown path", ask(t, http.MethodPost, address, "/other", long), http.StatusNotFound, "Not Found", "")
		checkTheForm(t, "a long text with a wrong method", ask(t, http.MethodPut, address, "/words/404", long), http.StatusMethodNotAllowed, "Method Not Allowed", "")
	}
}

func ask(t *testing.T, method, address, path, body string) *http.Response {
	t.Helper()

	request, err := http.NewRequestWithContext(t.Context(), method, "http://"+address+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	request.Header.Set("Content-Type", "application/json")

	if body == "" {
		request.Body, request.Header = nil, http.Header{}
	}

	answer, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = answer.Body.Close() })

	return answer
}

func CheckTheRawAnswer(t *testing.T, address, raw string, status int, title string) {
	t.Helper()

	said, _ := rawAnswer(t, address, raw, 0)

	answer, err := http.ReadResponse(bufio.NewReader(strings.NewReader(said)), nil)
	if err != nil {
		t.Errorf("%.40q gets no answer: %v\n%s", raw, err, said)

		return
	}

	defer func() { _ = answer.Body.Close() }()

	checkTheForm(t, fmt.Sprintf("%.40q", raw), answer, status, title, "")
}

func checkTheForm(t *testing.T, asked string, answer *http.Response, status int, title, detail string) {
	t.Helper()

	want := map[string]any{"type": "about:blank", "title": title, "status": float64(status)}
	if detail != "" {
		want["detail"] = detail
	}

	var fields map[string]any

	text, _ := io.ReadAll(answer.Body)
	err := json.Unmarshal(text, &fields)

	contentType, _, _ := mime.ParseMediaType(answer.Header.Get("Content-Type"))
	if err != nil || answer.StatusCode != status || contentType != "application/problem+json" || !reflect.DeepEqual(fields, want) {
		t.Errorf("%s gets %d with the type %q, the text %.500q and the error %v, want %d and %v", asked, answer.StatusCode, contentType, text, err, status, want)
	}
}
