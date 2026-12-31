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

package observability_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

const (
	pathOfEvents = "/v1/logs"
	fileOfEvents = "events.jsonl"
	firstEvent   = `{"time":"2025-12-25T18:00:00.123Z","object":"Stay","objectId":"a \"b\" <ü>","changedFields":["checkedOutAt","room"]}`
	secondEvent  = `{"time":"2025-12-25T18:00:01.000Z","object":"Guest"}`

	tryAgain = "the port says try again after 0 ms: "
	refused  = "the port says refused: "
)

func linesOfTheEvents(t *testing.T) []map[string]any {
	t.Helper()

	wanted := []map[string]any{}

	for i, event := range []string{firstEvent, secondEvent} {
		var held map[string]any
		if err := json.Unmarshal([]byte(event), &held); err != nil {
			t.Fatal(err)
		}

		wanted = append(wanted, map[string]any{
			"id": []string{"id-1", "id-2"}[i], "position": float64(1204 + i), "service": "memo", "version": "1.4.0", "kind": "audit", "event": held,
		})
	}

	return wanted
}

func eachEventBecomesOneLine(t *testing.T, binary string) {
	directory := t.TempDir()
	succeeds(t, binary, "events", directory)

	if got, want := lines(t, directory, fileOfEvents), linesOfTheEvents(t); !reflect.DeepEqual(got, want) {
		t.Errorf("%s holds\n%v\nand not\n%v", fileOfEvents, got, want)
	}

	const start = `{"id":"id-1","position":1204,"service":"memo","version":"1.4.0","kind":"audit","event":` + firstEvent + "}\n"
	if content, err := os.ReadFile(filepath.Join(directory, fileOfEvents)); err != nil || !strings.HasPrefix(string(content), start) {
		t.Errorf("%s starts with another line than %s, and the error is %v\n%s", fileOfEvents, start, err, content)
	}

	if held, err := os.Stat(filepath.Join(directory, fileOfEvents)); err != nil || held.Mode().Perm() != 0o600 {
		t.Errorf("%s has the mode %v and the error %v", fileOfEvents, held.Mode(), err)
	}
}

func aProgramWithoutEventsWritesNoFileForThem(t *testing.T, binary string) {
	directory := t.TempDir()
	succeeds(t, binary, "values", directory)

	if _, err := os.Stat(filepath.Join(directory, fileOfEvents)); !os.IsNotExist(err) {
		t.Errorf("%s exists, and the error is %v", fileOfEvents, err)
	}
}

func aBrokenLastLineNeverTakesTheNextEventAway(t *testing.T, binary string) {
	const broken = `{"id":"id-0","positi`

	directory := t.TempDir()
	write(t, directory, fileOfEvents, broken)
	succeeds(t, binary, "events", directory)

	content, err := os.ReadFile(filepath.Join(directory, fileOfEvents))
	if err != nil {
		t.Fatal(err)
	}

	first, rest, _ := strings.Cut(string(content), "\n")
	if first != broken {
		t.Errorf("the broken line is %q now", first)
	}

	write(t, directory, fileOfEvents, rest)

	if got, want := lines(t, directory, fileOfEvents), linesOfTheEvents(t); !reflect.DeepEqual(got, want) {
		t.Errorf("after the broken line stand\n%v\nand not\n%v", got, want)
	}
}

func eventsThatNoFileTakesAreTriedAgain(t *testing.T, binary string) {
	directory := t.TempDir()
	if err := os.Symlink("/dev/full", filepath.Join(directory, fileOfEvents)); err != nil {
		t.Fatal(err)
	}

	fails(t, binary, "events", directory, tryAgain)
}

func newCollectorOfEvents(t *testing.T, answer func(writer http.ResponseWriter)) (url string, received func() [][]byte) {
	t.Helper()

	to := newCollector(t, func(_ int, writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == pathOfEvents {
			answer(writer)
		}
	})

	return to.URL, func() [][]byte { return to.received(pathOfEvents) }
}

func theEventsReachTheCollector(t *testing.T, binary string) {
	attribute := func(key, kind string, value any) map[string]any {
		return map[string]any{"key": key, "value": map[string]any{kind: value}}
	}
	record := func(nanoseconds, id, position, event string) map[string]any {
		return map[string]any{
			"timeUnixNano": nanoseconds, "eventName": "audit", "severityNumber": 9.0, "severityText": "INFO",
			"body":       map[string]any{"stringValue": event},
			"attributes": []any{attribute("log.record.uid", "stringValue", id), attribute("position", "intValue", position)},
		}
	}
	want := map[string]any{"resourceLogs": []any{map[string]any{
		"resource": map[string]any{"attributes": []any{attribute("service.name", "stringValue", "memo"), attribute("service.version", "stringValue", "1.4.0")}},
		"scopeLogs": []any{map[string]any{
			"scope": map[string]any{"name": "memo"},
			"logRecords": []any{
				record("1766685600123000000", "id-1", "1204", firstEvent),
				record("1766685601000000000", "id-2", "1205", secondEvent),
			},
		}},
	}}}

	for name, answer := range map[string]string{
		"no number": `{"partialSuccess":{"rejectedLogRecords":null}}`, "no part": `{"partialSuccess":null}`, "an empty object": "{}", "an empty part": `{"partialSuccess":{}}`, "a warning": `{"partialSuccess":{"errorMessage":"use a newer version"}}`,
		"no refused event as a number": `{"partialSuccess":{"rejectedLogRecords":0}}`, "no refused event as a text": `{"partialSuccess":{"rejectedLogRecords":"0"}}`,
	} {
		url, received := newCollectorOfEvents(t, func(writer http.ResponseWriter) { _, _ = io.WriteString(writer, answer) })

		if out := printed(t, binary, "events", url, longLimit); out != "" {
			t.Errorf("%s printed\n%s", name, out)
		}

		calls := received()
		if len(calls) != 1 {
			t.Fatalf("the events needed %d calls", len(calls))
		}

		var got map[string]any
		if err := json.Unmarshal(calls[0], &got); err != nil {
			t.Fatal(err)
		}

		if !reflect.DeepEqual(got, want) {
			t.Errorf("the collector has\n%v\nand not\n%v", got, want)
		}
	}
}

func onlyACollectorThatDislikesTheEventsRefusesThem(t *testing.T, binary string) {
	for code, want := range map[int]string{
		http.StatusBadRequest: refused, http.StatusRequestEntityTooLarge: refused, http.StatusUnprocessableEntity: refused,

		http.StatusAccepted: tryAgain, http.StatusNoContent: tryAgain, http.StatusFound: tryAgain, http.StatusUnauthorized: tryAgain, http.StatusForbidden: tryAgain, http.StatusNotFound: tryAgain,
		http.StatusTooManyRequests: tryAgain, http.StatusInternalServerError: tryAgain, http.StatusServiceUnavailable: tryAgain,
	} {
		url, received := newCollectorOfEvents(t, func(writer http.ResponseWriter) { writer.WriteHeader(code) })
		failsAt(t, binary, "events", url, longLimit, want+"sending the events: the collector answered with the status "+strconv.Itoa(code))

		if calls := len(received()); calls != 1 {
			t.Errorf("the status %d gave %d calls", code, calls)
		}
	}

	for count, answer := range map[string]string{
		"1": `{"partialSuccess":{"rejectedLogRecords":1,"errorMessage":"too old"}}`,
		"2": `{"partialSuccess":{"rejectedLogRecords":"2","errorMessage":"too old"}}`,
	} {
		url, _ := newCollectorOfEvents(t, func(writer http.ResponseWriter) { _, _ = io.WriteString(writer, answer) })
		failsAt(t, binary, "events", url, longLimit, refused+"sending the events: OTLP partial success: too old ("+count+" log records rejected)")
	}
}

func aCollectorSaysWhenTheNextTryMakesSense(t *testing.T, binary string) {
	for header, want := range map[string]string{"7": "7000", "0": "0", "soon": "0", "-3": "0", "Wed, 21 Oct 2026 07:28:00 GMT": "0", "99999999999999999999": "0"} {
		for _, code := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable} {
			url, _ := newCollectorOfEvents(t, func(writer http.ResponseWriter) {
				writer.Header().Set("Retry-After", header)
				writer.WriteHeader(code)
			})
			failsAt(t, binary, "events", url, longLimit, "the port says try again after "+want+" ms: sending the events: the collector answered with the status "+strconv.Itoa(code))
		}
	}
}

func anAnswerOfAnotherServerConfirmsNothing(t *testing.T, binary string) {
	const another = tryAgain + "sending the events: the answer is not the answer of a collector"

	for _, answer := range []string{"", "null", "<html>Welcome</html>", "[]", `"yes"`, `{"partialSuccess":{"rejectedLogRecords":"many"}}`} {
		url, _ := newCollectorOfEvents(t, func(writer http.ResponseWriter) { _, _ = io.WriteString(writer, answer) })
		failsAt(t, binary, "events", url, longLimit, another)
	}

	for _, form := range []string{"", "text/html", "application/x-protobuf"} {
		url, _ := newCollectorOfEvents(t, func(writer http.ResponseWriter) {
			writer.Header().Set("Content-Type", form)
			_, _ = io.WriteString(writer, "{}")
		})
		failsAt(t, binary, "events", url, longLimit, another)
	}

	url, _ := newCollectorOfEvents(t, func(writer http.ResponseWriter) {
		writer.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = io.WriteString(writer, "{}")
	})
	if out := printed(t, binary, "events", url, longLimit); out != "" {
		t.Errorf("an answer with a charset printed\n%s", out)
	}
}

func eventsWaitForACollectorThatIsGone(t *testing.T, binary string) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()

	failsAt(t, binary, "events", gone.URL, longLimit, tryAgain+"sending the events: ")
	failsAt(t, binary, "events", newCollectorWithoutAnswers(t).URL, shortLimit, tryAgain+"sending the events: no answer came within the timeLimit of 400ms")
}

func checksOfTheEvents() map[string]func(*testing.T, string) {
	return map[string]func(*testing.T, string){
		"each event becomes one line":               eachEventBecomesOneLine,
		"no events and no file":                     aProgramWithoutEventsWritesNoFileForThem,
		"a broken last line":                        aBrokenLastLineNeverTakesTheNextEventAway,
		"a full disk":                               eventsThatNoFileTakesAreTriedAgain,
		"the events reach the collector":            theEventsReachTheCollector,
		"a refusal and a failure are two things":    onlyACollectorThatDislikesTheEventsRefusesThem,
		"the time of the next try":                  aCollectorSaysWhenTheNextTryMakesSense,
		"an answer of another server":               anAnswerOfAnotherServerConfirmsNothing,
		"a collector that is gone or never answers": eventsWaitForACollectorThatIsGone,
	}
}
