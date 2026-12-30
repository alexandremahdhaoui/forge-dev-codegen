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
	"encoding/json"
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

	standard := func(status int, title string) map[string]any {
		return map[string]any{"type": "about:blank", "title": title, "status": float64(status)}
	}

	with := func(fields map[string]any, detail string) map[string]any {
		fields["detail"] = detail

		return fields
	}

	const text = "the status \"\\\n\u0001ü🎉"

	for _, test := range []struct {
		method, path string
		status       int
		want         map[string]any
		header, held string
	}{
		{"GET", "/words/404", 404, with(standard(404, "Not Found"), text), "", ""},
		{"POST", "/words/404", 404, standard(404, "Not Found"), "", ""},
		{"GET", "/words/401", 401, with(standard(401, "Unauthorized"), text), "Www-Authenticate", "Bearer"},
		{"GET", "/words/413", 413, with(standard(413, "Content Too Large"), text), "", ""},
		{"GET", "/words/503", 503, with(standard(503, "Service Unavailable"), text), "", ""},
		{"GET", "/words/499", 500, standard(500, "Internal Server Error"), "", ""},
		{"GET", "/words/700", 500, standard(500, "Internal Server Error"), "", ""},
		{"GET", "/words/a-crash", 500, standard(500, "Internal Server Error"), "", ""},
		{"GET", "/other", 404, standard(404, "Not Found"), "", ""},
		{"DELETE", "/words/404", 405, standard(405, "Method Not Allowed"), "Allow", "GET"},
		{"DELETE", "/words/404", 405, standard(405, "Method Not Allowed"), "Allow", "POST"},
	} {
		request, err := http.NewRequestWithContext(t.Context(), test.method, "http://"+address+test.path, nil)
		if err != nil {
			t.Fatal(err)
		}

		answer, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}

		var fields map[string]any

		err = json.NewDecoder(answer.Body).Decode(&fields)
		_ = answer.Body.Close()

		contentType, _, _ := mime.ParseMediaType(answer.Header.Get("Content-Type"))
		if err != nil || answer.StatusCode != test.status || contentType != "application/problem+json" || !reflect.DeepEqual(fields, test.want) {
			t.Errorf("%s %s answers %d with the type %q, %v and the error %v, want %d and %v", test.method, test.path, answer.StatusCode, contentType, fields, err, test.status, test.want)
		}

		if held := strings.Split(strings.ReplaceAll(answer.Header.Get(test.header), " ", ""), ","); test.header != "" && !slices.Contains(held, test.held) {
			t.Errorf("%s %s answers the header %s with %q, want %s", test.method, test.path, test.header, held, test.held)
		}
	}
}
