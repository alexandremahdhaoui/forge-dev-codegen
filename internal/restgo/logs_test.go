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

		answers[p.language] = send(t, p.notes, request("POST", "/refusals?reason=crash-"+ticket, "", "Traceparent: 00-"+sentTrace+"-"+parentOfTraces+"-01"))

		_ = p.end(t)

		checkTheEndOfEachRequest(t, p)

		lines := programtest.LogLines(t, string(must(os.ReadFile(p.stderr))))
		if len(lines) != 1 {
			t.Fatalf("a crash in %s prints %d lines, want 1\n%+v", p.language, len(lines), lines)
		}

		line := lines[0]
		if line.SeverityText != "ERROR" || !strings.Contains(line.Body, "the first line\nthe second line: crash-hidden") || strings.Contains(line.Body, "127.0.0.1") || strings.Contains(line.Body, ticket) {
			t.Errorf("a crash in %s prints\n%+v\nwant ERROR, the text of the crash, no address and the word hidden for the secret", p.language, line)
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
		delete(end.Attributes, "user.id")

		if !isRight || !reflect.DeepEqual(end.Attributes, span["attributes"]) {
			t.Errorf("the %s server prints the end\n%+v\nof the span\n%v", p.language, end, span)
		}
	}

	withoutTheUser := strings.ReplaceAll(printed, `"user.id":"`+guest+`"`, "")

	for _, secret := range []string{secretInAPath, secretInAQuery, secretInAText, ticket, guest, "Linus"} {
		if strings.Contains(withoutTheUser, secret) {
			t.Errorf("the log of %s contains %q", p.language, secret)
		}
	}
}

func checkTheUserOfARequest(t *testing.T, inGo, inRust *program) {
	t.Helper()

	for _, p := range []*program{inGo, inRust} {
		p.start(t)

		written := request("POST", "/notes", `{"links":{},"text":"a","tone":"calm"}`)

		for i, sent := range []string{written, strings.Replace(written, login, "Authorization: Bearer another", 1), request("GET", "/notes/a", "")} {
			send(t, p.notes, sent)

			for end := time.Now().Add(longestEnd); len(programtest.LinesAboutTheUse(t, string(must(os.ReadFile(p.stderr))))) <= i && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			}
		}

		p.end(t)

		users := []string{}
		for _, end := range programtest.LinesAboutTheUse(t, string(must(os.ReadFile(p.stderr)))) {
			users = append(users, end.Text("user.id"))
		}

		if want := []string{guest, "", ""}; !slices.Equal(users, want) {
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

const ownLinesTest = `package logs

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestAnOwnLineMayHaveEveryBuiltInKeyWithAValueOfAnyType(t *testing.T) {
	var written bytes.Buffer

	own := slog.New(slog.NewJSONHandler(&written, &slog.HandlerOptions{ReplaceAttr: named}))

	for _, key := range []string{slog.TimeKey, slog.LevelKey, slog.MessageKey, slog.SourceKey} {
		for _, value := range []any{"5ms", 5, true, nil, errors.New("no answer"), time.Now(), time.Second, slog.LevelWarn, []string{"a"}, slog.GroupValue(slog.Int("a", 1))} {
			written.Reset()
			own.Info("a job is done", key, value)

			var line map[string]any
			if err := json.Unmarshal(written.Bytes(), &line); err != nil {
				t.Errorf("the key %s with the value %v gives the line %s: %v", key, value, written.String(), err)
			}

			if !strings.Contains(written.String(), "\"severityText\":\"INFO\",\"body\":\"a job is done\"") {
				t.Errorf("the key %s with the value %v gives the line %s", key, value, written.String())
			}
		}
	}
}
`

const hiddenSecretsTest = `package logs

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"example.org/players/internal/util/texts"
)

func TestAnOwnLineHidesASecretAndCutsALongText(t *testing.T) {
	var written bytes.Buffer

	HideSecrets(texts.NewSecrets("s3cret-s3cret"))
	HideSecrets(texts.NewSecrets("s3cret-s3cret-of-another-tool"))
	HideSecrets(texts.NewSecrets("a third text"))
	own := slog.New(slog.NewJSONHandler(&written, &slog.HandlerOptions{ReplaceAttr: named}))
	own.Error("no answer to s3cret-s3cret", "error", errors.New("s3cret-s3cret is wrong"), slog.Group("call", "token", "s3cret-s3cret-of-another-tool"), "answer", strings.Repeat("a", 100_000))

	line := written.String()
	if strings.Contains(line, "s3cret") || strings.Contains(line, "of-another-tool") || strings.Count(line, "hidden") != 3 || !strings.Contains(line, "... cut, the whole text has 100000 bytes") {
		t.Errorf("an own line is %s", line)
	}
}
`
