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
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

const (
	secretInAPath  = "secret-in-a-path"
	secretInAQuery = "secret-in-a-query"
	secretInAText  = "secret-in-a-text"
	parentOfTraces = "00f067aa0ba902b7"
)

func requestsWithSecrets() []string {
	traced := "Traceparent: 00-" + sentTrace + "-" + parentOfTraces + "-01"

	return []string{
		request("GET", "/notes/"+secretInAPath+"?key="+secretInAQuery, "", traced),
		request("GET", "/"+secretInAPath, "", traced),
		request("PATCH", "/notes/"+secretInAPath, "", traced),
		request(secretInAPath, "/notes/a", "", traced),
		request("POST", "/notes", `{"links":{},"text":"`+secretInAText+`","tone":"calm"}`, traced),
		request("POST", "/notes", `{"links":{},"text":"`+secretInAText+`","tone":"calm"}`, "Authorization: Bearer "+secretInAText, traced),
	}
}

func recordedBy(t *testing.T, p *program) []string {
	t.Helper()

	p.start(t)

	for _, sent := range requestsForPlayers() {
		send(t, p.players, sent)
	}

	for _, sent := range append(requestsForNotes(), requestsWithSecrets()...) {
		send(t, p.notes, sent)
	}

	if err := p.process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	if state, err := p.process.Wait(); err != nil || !state.Success() {
		t.Errorf("%s ends with %v and %v", p.language, state, err)
	}

	recorded := []string{}

	for _, file := range []string{"metrics.jsonl", "traces.jsonl"} {
		content := string(must(os.ReadFile(filepath.Join(p.observability, file))))

		for _, secret := range []string{secretInAPath, secretInAQuery, secretInAText, ticket, "guest", "Linus"} {
			if strings.Contains(content, secret) {
				t.Errorf("%s of %s contains %q", file, p.language, secret)
			}
		}

		for line := range strings.Lines(content) {
			recorded = append(recorded, file+" "+comparable(t, line))
		}
	}

	slices.Sort(recorded)

	return recorded
}

func comparable(t *testing.T, line string) string {
	t.Helper()

	var fields map[string]any
	if err := json.Unmarshal([]byte(line), &fields); err != nil {
		t.Fatalf("the line %q is no JSON: %v", line, err)
	}

	if fields["instrument"] != "upDownCounter" {
		delete(fields, "value")
	}

	if fields["traceId"] != sentTrace {
		delete(fields, "traceId")
	}

	for _, field := range []string{"time", "durationMs", "spanId"} {
		delete(fields, field)
	}

	return string(must(json.Marshal(fields)))
}

func compareTheRecordedRequests(t *testing.T, inGo, inRust *program) {
	t.Helper()

	fromGo, fromRust := counted(recordedBy(t, inGo)), counted(recordedBy(t, inRust))
	compared := comparison{}

	for _, line := range slices.Compact(slices.Sorted(slices.Values(append(linesOf(fromGo), linesOf(fromRust)...)))) {
		compared.check(t, line, fmt.Sprint(fromGo[line]), fmt.Sprint(fromRust[line]))
	}

	for _, want := range []string{
		`"name":"GET /notes/{noteId}","parentSpanId":"` + parentOfTraces + `","service":"players","traceId":"` + sentTrace + `"`,
		`"http.route":"/notes/{noteId}"`, `"operation":"unknown"`, `"http.request.method":"_OTHER"`, `"http.server.active_requests"`,
	} {
		if !slices.ContainsFunc(linesOf(fromGo), func(line string) bool { return strings.Contains(line, want) }) {
			t.Errorf("no line contains %s", want)
		}
	}
}

func counted(lines []string) map[string]int {
	counts := map[string]int{}
	for _, line := range lines {
		counts[line]++
	}

	return counts
}

func linesOf(counts map[string]int) []string {
	lines := []string{}
	for line := range counts {
		lines = append(lines, line)
	}

	return lines
}
