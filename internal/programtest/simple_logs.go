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
	"fmt"
	"net"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	OperationsOfTheLog = DocumentOfTheWords + "  /crash:\n    get:\n      operationId: crash\n"

	longestLine  = 16_384
	traceOfALine = "4bf92f3577b34da6a3ce929d0e0e4736"
)

func (s Server) CheckTheLog(t *testing.T) {
	t.Helper()

	running, output, complaints := s.launch(t, FreeAddress(t))

	announced, err := output.ReadString('\n')
	if err != nil {
		t.Fatalf("the server announces nothing: %v\n%s", err, complaints)
	}

	address := "127.0.0.1:" + strings.TrimSpace(strings.TrimPrefix(announced, "LISTENING "))
	wanted := []map[string]any{
		{"operation": "words", "http.route": "/words", "http.response.status_code": 200.0},
		{"operation": "crash", "http.route": "/crash", "http.response.status_code": 500.0, "error.type": "500"},
		{"operation": "unknown", "http.response.status_code": 404.0},
		{"operation": "add_word", "http.route": "/words/{status}"},
	}

	for i, asked := range []struct{ method, path, text string }{{"GET", "/words", ""}, {"GET", "/crash", ""}, {"GET", "/secret-in-a-path", ""}, {"POST", "/words/404", "{"}} {
		id, status := answerAfter(t, address, asked.method, asked.path, asked.text)
		wanted[i]["http.request.method"], wanted[i]["url.scheme"], wanted[i]["request.id"] = asked.method, "http", id

		if status == 0 {
			delete(wanted[i], "http.response.status_code")
			wanted[i]["error.type"] = "_OTHER"
		} else if asked.text != "" {
			wanted[i]["http.response.status_code"] = float64(status)
		}
	}

	if err := running.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	_ = running.Wait()

	printed := complaints.String()
	if strings.Contains(printed, "secret-in-a-path") {
		t.Errorf("the log contains the path of a request\n%s", printed)
	}

	ends, others := LinesAboutTheUse(t, printed), LogLines(t, printed)
	if len(ends) != len(wanted) || len(others) != 2 {
		t.Fatalf("the server prints %d lines about the end of a request and %d other lines, want %d and 2\n%s", len(ends), len(others), len(wanted), printed)
	}

	ends = inTheOrderOfTheRequests(ends, wanted)
	start, crash := others[0], others[1]

	if start.SeverityText != "INFO" || start.Body != "listening on "+address {
		t.Errorf("the start gives the line %+v, want the address %s", start, address)
	}

	if crash.SeverityText != "ERROR" || !strings.Contains(crash.Body, "the first line\n") || !strings.Contains(crash.Body, "... cut, the whole text has ") ||
		crash.TraceID != traceOfALine || crash.SpanID != ends[1].SpanID || crash.Text("operation") != "crash" || crash.Text("request.id") != ends[1].Text("request.id") {
		t.Errorf("the crash gives the line %+v", crash)
	}

	for line := range strings.Lines(printed) {
		if len(line) > longestLine {
			t.Errorf("a line has %d bytes, want at most %d", len(line), longestLine)
		}
	}

	for i, end := range ends {
		if wanted[i]["request.id"] == "" {
			wanted[i]["request.id"] = end.Text("request.id")
		}

		if end.SeverityText != "INFO" || end.TraceID != traceOfALine || len(end.SpanID) != 16 || len(end.Text("request.id")) != 16 || end.DurationMs == nil || !reflect.DeepEqual(end.Attributes, wanted[i]) {
			t.Errorf("the end of a request gives\n%+v\nwant the attributes\n%v", end, wanted[i])
		}
	}
}

func inTheOrderOfTheRequests(ends []LogLine, wanted []map[string]any) []LogLine {
	placeOf := func(id string) int {
		return slices.IndexFunc(wanted, func(attributes map[string]any) bool { return attributes["request.id"] == id })
	}

	placeOfTheEnd := func(end LogLine) int {
		if place := placeOf(end.Text("request.id")); place >= 0 {
			return place
		}

		return placeOf("")
	}

	return slices.SortedStableFunc(slices.Values(ends), func(a, b LogLine) int { return placeOfTheEnd(a) - placeOfTheEnd(b) })
}

func answerAfter(t *testing.T, address, method, path, text string) (requestID string, status int) {
	t.Helper()

	connection, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = connection.Close() }()

	if err := connection.SetDeadline(time.Now().Add(longestSlowRequest)); err != nil {
		t.Fatal(err)
	}

	const form = "%s %s HTTP/1.1\r\nHost: a\r\nConnection: close\r\nTraceparent: 00-%s-00f067aa0ba902b7-01\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s"
	if _, err := fmt.Fprintf(connection, form, method, path, traceOfALine, len(text), text); err != nil {
		t.Fatal(err)
	}

	response, err := http.ReadResponse(bufio.NewReader(connection), nil)
	if err != nil {
		return "", 0
	}

	_ = response.Body.Close()

	return response.Header.Get("X-Request-Id"), response.StatusCode
}
