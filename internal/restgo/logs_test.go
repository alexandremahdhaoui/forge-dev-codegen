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

package restgo_test

import (
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

func requestIDOfTheAnswer(t *testing.T, method, url, body string) string {
	t.Helper()

	request := must(http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body)))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+ticket)
	request.Header.Set("Traceparent", "00-"+sentTrace+"-"+parentOfTraces+"-01")

	response := must(http.DefaultClient.Do(request))
	defer func() { _ = response.Body.Close() }()

	_, _ = io.Copy(io.Discard, response.Body)

	return response.Header.Get("X-Request-Id")
}

func checkTheLogLinesOfRequests(t *testing.T, inGo, inRust *program) {
	t.Helper()

	_, aLogin, _ := strings.Cut(requestOfALogin(), "\r\n\r\n")

	for _, p := range []*program{inGo, inRust} {
		p.start(t, "--google-verifier-jwks-url=http://127.0.0.1:1/keys")

		wanted := []struct{ severity, operation, body, requestID string }{
			{"WARN", "putPlayer", "refusing putPlayer: the text is longer than the limit of 2097152 bytes", requestIDOfTheAnswer(t, http.MethodPut, "http://"+p.players+player, strings.Repeat("a", 2<<20+1))},
			{"ERROR", "checkToken", "googleVerifierJwksUrl", requestIDOfTheAnswer(t, http.MethodPost, "http://"+p.players+"/tokens", aLogin)},
		}

		lines := programtest.LogLines(t, string(must(os.ReadFile(p.stderr))))
		if len(lines) != len(wanted) {
			t.Fatalf("the %s server prints %d lines, want %d\n%+v", p.language, len(lines), len(wanted), lines)
		}

		for i, want := range wanted {
			line := lines[i]
			if line.Service != "players" || line.Version != "0.1.0" || line.SeverityText != want.severity || !strings.Contains(line.Body, want.body) {
				t.Errorf("the %s server prints\n%+v\nwant %+v", p.language, line, want)
			}

			if line.TraceID != sentTrace || !requestID.MatchString(line.SpanID) || !requestID.MatchString(want.requestID) ||
				line.Attributes["request.id"] != want.requestID || line.Attributes["operation"] != want.operation {
				t.Errorf("the %s server prints the ids\n%+v\nwant the trace %s and %+v", p.language, line, sentTrace, want)
			}
		}
	}
}
