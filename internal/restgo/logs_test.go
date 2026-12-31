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
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

func requestIDOfTheAnswer(t *testing.T, method, url, token, body string) string {
	t.Helper()

	request := must(http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body)))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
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

		lines := programtest.LogLines(t, p.log())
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
			{"WARN", "putPlayer", "refusing putPlayer: the text is longer than the limit of 2097152 bytes", requestIDOfTheAnswer(t, http.MethodPut, "http://"+p.players+player, ticket, strings.Repeat("a", 2<<20+1))},
			{"ERROR", "checkToken", "googleVerifierJwksUrl", requestIDOfTheAnswer(t, http.MethodPost, "http://"+p.players+"/tokens", ticket, aLogin)},
		}

		lines := programtest.LogLines(t, programtest.CompleteLines(p.log()))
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

	printed := p.log()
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

		const note = `{"links":{},"text":"a","tone":"calm"}`

		want := map[string]string{
			requestIDOfTheAnswer(t, http.MethodPost, "http://"+p.notes+"/notes", ticket, note):    guest,
			requestIDOfTheAnswer(t, http.MethodPost, "http://"+p.notes+"/notes", "another", note): "",
			requestIDOfTheAnswer(t, http.MethodGet, "http://"+p.notes+"/notes/a", ticket, ""):     "",
		}

		p.end(t)

		users := map[string]string{}
		for _, end := range programtest.LinesAboutTheUse(t, p.log()) {
			users[end.Text("request.id")] = end.Text("user.id")
		}

		if !maps.Equal(users, want) {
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

		if ends := programtest.LinesAboutTheUse(t, programtest.CompleteLines(p.log())); len(ends) != 0 {
			t.Errorf("the %s server prints the end of an open stream\n%+v", p.language, ends)
		}

		if err := p.process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}

		finish(t)

		_, _ = p.process.Wait()

		ends := programtest.LinesAboutTheUse(t, p.log())
		if len(ends) != 1 || ends[0].Text("operation") != "watchNotes" || ends[0].Attributes["http.response.status_code"] != 200.0 || *ends[0].DurationMs < 1000 {
			t.Errorf("the %s server does not print the end of the stream\n%+v", p.language, ends)
		}
	}
}

const ownLinesTest = `package logs

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writtenBy(t *testing.T, write func()) string {
	t.Helper()

	before := os.Stderr
	defer func() { os.Stderr = before }()

	file, err := os.Create(filepath.Join(t.TempDir(), "log"))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = file.Close() }()

	os.Stderr = file
	WriteJSON("jobs", "0.1.0")
	write()

	written, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}

	return string(written)
}

func checkThatNoKeyStandsTwice(t *testing.T, line string) {
	t.Helper()

	var fields any
	if err := json.Unmarshal([]byte(line), &fields); err != nil {
		t.Fatalf("the line %s is no JSON: %v", line, err)
	}

	again, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}

	if got, want := strings.Count(line, "\":"), strings.Count(string(again), "\":"); got != want {
		t.Errorf("the line has %d keys, and %d of them differ\n%s", got, want, line)
	}
}

func TestAnOwnLineMayHaveEveryBuiltInKeyWithAValueOfAnyType(t *testing.T) {
	for _, key := range []string{slog.TimeKey, slog.LevelKey, slog.MessageKey, slog.SourceKey, "body", "severityText", "service", "version", "attributes"} {
		for _, value := range []any{"5ms", 5, true, nil, errors.New("no answer"), time.Now(), time.Second, slog.LevelWarn, []string{"a"}, slog.GroupValue(slog.Int("a", 1))} {
			line := writtenBy(t, func() { slog.Info("a job is done", key, value) })
			checkThatNoKeyStandsTwice(t, line)

			if !strings.Contains(line, "\"severityText\":\"INFO\",\"body\":\"a job is done\",\"service\":\"jobs\",\"version\":\"0.1.0\",\"attributes\":{\""+key+"\":") {
				t.Errorf("the key %s with the value %v gives the line %s", key, value, line)
			}
		}
	}
}

func TestTheLastValueOfAnOwnKeyCounts(t *testing.T) {
	for want, write := range map[string]func(){
		"{\"job\":\"b\"}":                     func() { slog.Info("a job is done", "job", "a", "job", "b") },
		"{\"job\":\"c\",\"room\":1}":          func() { slog.With("job", "a", "room", 1).With("job", "b").Info("a job is done", "job", "c") },
		"{\"job\":{\"name\":\"b\",\"no\":1}}": func() { slog.Default().WithGroup("job").With("name", "a", "no", 1).Info("a job is done", "name", "b") },
		"{\"job\":{\"name\":\"b\"}}":          func() { slog.Info("a job is done", slog.Group("job", "name", "a"), slog.Group("job", "name", "b")) },
	} {
		if line := writtenBy(t, write); !strings.HasSuffix(line, ",\"attributes\":"+want+"}\n") {
			t.Errorf("want the attributes %s, got %s", want, line)
		}
	}

	if line := writtenBy(t, func() { slog.Default().WithGroup("job").Info("a job is done") }); strings.Contains(line, "attributes") {
		t.Errorf("a line without own keys is %s", line)
	}
}
`

const hiddenSecretsTest = `package logs

import (
	"errors"
	"log/slog"
	"strings"
	"testing"

	"example.org/players/internal/util/texts"
)

func TestAnOwnLineHidesASecretAndCutsALongText(t *testing.T) {
	HideSecrets(texts.NewSecrets("s3cret-s3cret"))
	HideSecrets(texts.NewSecrets("s3cret-s3cret-of-another-tool"))
	HideSecrets(texts.NewSecrets("a third text"))

	line := writtenBy(t, func() {
		slog.Error("no answer to s3cret-s3cret", "error", errors.New("s3cret-s3cret is wrong"), slog.Group("call", "token", "s3cret-s3cret-of-another-tool"), "answer", strings.Repeat("a", 100_000))
	})
	if strings.Contains(line, "s3cret") || strings.Contains(line, "of-another-tool") || strings.Count(line, "hidden") != 3 || !strings.Contains(line, "... cut, the whole text has 100000 bytes") {
		t.Errorf("an own line is %s", line)
	}
}
`

const crashTest = `package restdriver

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestACodeThatEndsAnAnswerOnPurposeDoesNotCrash(t *testing.T) {
	before := os.Stderr
	defer func() { os.Stderr = before }()

	for cause, want := range map[error]int{http.ErrAbortHandler: 0, errors.New("no memory"): 1} {
		file, err := os.Create(filepath.Join(t.TempDir(), "log"))
		if err != nil {
			t.Fatal(err)
		}

		os.Stderr = file

		func() {
			defer func() {
				if ended := recover(); ended != http.ErrAbortHandler {
					t.Errorf("the library gets %v after %v, want %v", ended, cause, http.ErrAbortHandler)
				}
			}()

			answer := &recordedAnswer{ctx: t.Context()}
			defer answer.logACrash()

			panic(cause)
		}()

		_ = file.Close()

		written, err := os.ReadFile(file.Name())
		if err != nil {
			t.Fatal(err)
		}

		if got := strings.Count(string(written), "the code of the server crashed"); got != want {
			t.Errorf("%v gives %d lines about a crash, want %d\n%s", cause, got, want, written)
		}
	}
}
`
