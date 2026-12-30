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
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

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

func checkTheLogLineOfACrash(t *testing.T, inGo, inRust *program) {
	t.Helper()

	answers := map[string]string{}

	for _, p := range []*program{inGo, inRust} {
		p.start(t)

		answers[p.language] = send(t, p.notes, request("POST", "/refusals?reason=crash", "", "Traceparent: 00-"+sentTrace+"-"+parentOfTraces+"-01"))

		_ = p.end(t)

		checkTheEndOfEachRequest(t, p)

		lines := programtest.LogLines(t, string(must(os.ReadFile(p.stderr))))
		if len(lines) != 1 {
			t.Fatalf("a crash in %s prints %d lines, want 1\n%+v", p.language, len(lines), lines)
		}

		line := lines[0]
		if line.SeverityText != "ERROR" || !strings.Contains(line.Body, "the first line\nthe second line") || strings.Contains(line.Body, "127.0.0.1") {
			t.Errorf("a crash in %s prints\n%+v\nwant ERROR, the text of the crash and no address", p.language, line)
		}

		if line.TraceID != sentTrace || !requestID.MatchString(line.SpanID) || !requestID.MatchString(line.Text("request.id")) || line.Text("operation") != "refuse" {
			t.Errorf("a crash in %s prints the ids\n%+v\nwant the trace %s and the operation refuse", p.language, line, sentTrace)
		}
	}

	if want := "no answer: unexpected EOF"; answers["Go"] != want || answers["Rust"] != want {
		t.Errorf("a client gets %v after a crash, want %q", answers, want)
	}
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
				line.Text("request.id") != want.requestID || line.Text("operation") != want.operation || line.DurationMs != nil {
				t.Errorf("the %s server prints the ids\n%+v\nwant the trace %s and %+v", p.language, line, sentTrace, want)
			}
		}
	}
}

func checkTheEndOfEachRequest(t *testing.T, p *program) {
	t.Helper()

	printed := string(must(os.ReadFile(p.stderr)))
	spans := map[string]map[string]any{}

	for text := range strings.Lines(string(must(os.ReadFile(filepath.Join(p.observability, "traces.jsonl"))))) {
		var span map[string]any
		if err := json.Unmarshal([]byte(text), &span); err != nil {
			t.Fatal(err)
		}

		spans[span["spanId"].(string)] = span
	}

	ends := programtest.LinesAboutTheUse(t, printed)
	if len(ends) != len(spans) || len(ends) == 0 {
		t.Errorf("the %s server records %d requests and prints %d lines about their end", p.language, len(spans), len(ends))
	}

	for _, end := range ends {
		span := spans[end.SpanID]
		isRight := end.SeverityText == "INFO" && end.Body == "request ended" && end.TraceID == span["traceId"] && requestID.MatchString(end.Text("request.id")) &&
			end.DurationMs != nil && span != nil && *end.DurationMs >= span["durationMs"].(float64)

		delete(end.Attributes, "request.id")

		if !isRight || !reflect.DeepEqual(end.Attributes, span["attributes"]) {
			t.Errorf("the %s server prints the end\n%+v\nof the span\n%v", p.language, end, span)
		}
	}

	for _, secret := range []string{secretInAPath, secretInAQuery, secretInAText, ticket, "guest", "Linus"} {
		if strings.Contains(printed, secret) {
			t.Errorf("the log of %s contains %q", p.language, secret)
		}
	}
}

func checkTheUserOfARequest(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const user = "0193f0a2-6f0e-7c55-9a3b-1f2e3d4c5b6a"

	for _, p := range []*program{inGo, inRust} {
		p.start(t, idOfTheUser+user)

		written := request("POST", "/notes", `{"links":{},"text":"a","tone":"calm"}`)
		send(t, p.notes, written)
		send(t, p.notes, strings.Replace(written, login, "Authorization: Bearer another", 1))
		send(t, p.notes, request("GET", "/notes/a", ""))
		p.end(t)

		users := []string{}
		for _, end := range programtest.LinesAboutTheUse(t, string(must(os.ReadFile(p.stderr)))) {
			users = append(users, end.Text("user.id"))
		}

		if want := []string{user, "", ""}; !slices.Equal(users, want) {
			t.Errorf("the %s server names the users %q, want %q", p.language, users, want)
		}
	}
}

func checkTheEndOfAStream(t *testing.T, inGo, inRust *program) {
	t.Helper()

	for _, p := range []*program{inGo, inRust} {
		p.start(t)

		finish := openStream(t, p.notes)

		time.Sleep(time.Second)

		if ends := programtest.LinesAboutTheUse(t, string(must(os.ReadFile(p.stderr)))); len(ends) != 0 {
			t.Errorf("the %s server prints the end of an open stream\n%+v", p.language, ends)
		}

		if err := p.process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}

		finish(t)

		_, _ = p.process.Wait()

		ends := programtest.LinesAboutTheUse(t, string(must(os.ReadFile(p.stderr))))
		if len(ends) != 1 || ends[0].Text("operation") != "watchNotes" || ends[0].Attributes["http.response.status_code"] != 200.0 || *ends[0].DurationMs < 1000 {
			t.Errorf("the %s server does not print the end of the stream\n%+v", p.language, ends)
		}
	}
}
