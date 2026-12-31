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
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/weavertest"
)

const (
	secretInAPath  = "secret-in-a-path"
	secretInAQuery = "secret-in-a-query"
	secretInAText  = "secret-in-a-text"
	parentOfTraces = "00f067aa0ba902b7"

	longestEnd = 30 * time.Second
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

	p.end(t)
	checkTheEndOfEachRequest(t, p)

	recorded := []string{}

	for _, file := range []string{"metrics.jsonl", "traces.jsonl"} {
		content := string(must(os.ReadFile(filepath.Join(p.observability, file))))

		for _, secret := range []string{secretInAPath, secretInAQuery, secretInAText, ticket, guest, "Linus"} {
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

func checkTheTraceOfAClient(t *testing.T, inGo, inRust *program) {
	t.Helper()

	for _, p := range []*program{inGo, inRust} {
		var sent atomic.Value

		behind := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sent.Store(r.Header.Get("Traceparent"))
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"name":"home"}`)
		}))
		t.Cleanup(behind.Close)

		p.start(t, "--places-client-base-url="+behind.URL)

		if answer := send(t, p.players, request("GET", "/places/home", "", "Traceparent: 00-"+sentTrace+"-"+parentOfTraces+"-00")); !strings.HasPrefix(answer, "200 ") {
			t.Fatalf("the %s server answers %s", p.language, answer)
		}

		p.end(t)

		var span map[string]any
		if err := json.Unmarshal(must(os.ReadFile(filepath.Join(p.observability, "traces.jsonl"))), &span); err != nil {
			t.Fatalf("the %s server records not exactly one span: %v", p.language, err)
		}

		if got, want := sent.Load(), fmt.Sprintf("00-%s-%s-00", sentTrace, span["spanId"]); got != want {
			t.Errorf("the %s client sends the traceparent %v, want %s", p.language, got, want)
		}
	}
}

func (p *program) end(t *testing.T) string {
	t.Helper()

	p.askToEnd(t)

	return p.ended(t)
}

func (p *program) askToEnd(t *testing.T) {
	t.Helper()

	if err := p.process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
}

func (p *program) ended(t *testing.T) string {
	t.Helper()

	timer := time.AfterFunc(longestEnd, func() { _ = p.process.Kill() })
	defer timer.Stop()

	if state, err := p.process.Wait(); err != nil || !state.Success() {
		t.Errorf("%s ends with %v and %v", p.language, state, err)
	}

	return p.bodiesOf(t, p.log())
}

func checkTheSentData(t *testing.T, inGo, inRust *program) {
	t.Helper()

	for _, p := range []*program{inGo, inRust} {
		var (
			lock sync.Mutex
			sent = map[string]string{}
		)

		collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)

			lock.Lock()
			defer lock.Unlock()

			sent[r.URL.Path] += string(body)

			w.Header().Set("Content-Type", "application/x-protobuf")
		}))
		t.Cleanup(collector.Close)

		p.start(t, "--observability=observability_collector", "--observability-collector-url="+collector.URL)

		for _, request := range requestsWithSecrets() {
			send(t, p.notes, request)
		}

		askForALogin(t, p.players)

		log := p.end(t)

		lock.Lock()

		for path, names := range map[string][]string{
			"/v1/metrics": {"http.server.request.duration", "http.server.active_requests", "writeNote", "/notes/{noteId}", "0.1.0"},
			"/v1/traces":  {"POST /notes", "writeNote", "0.1.0"},
		} {
			for _, name := range names {
				if !strings.Contains(sent[path], name) {
					t.Errorf("the %s server sends no %q to %s", p.language, name, path)
				}
			}
		}

		for place, content := range map[string]string{"the metrics": sent["/v1/metrics"], "the traces": sent["/v1/traces"], "the log": log} {
			for _, secret := range []string{secretInAPath, secretInAQuery, secretInAText, ticket, guest} {
				if strings.Contains(content, secret) {
					t.Errorf("%s of the %s server contain %q", place, p.language, secret)
				}
			}
		}

		lock.Unlock()
	}
}

func checkAServerWithASilentCollector(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const (
		timeLimit = 4 * time.Second
		margin    = 2 * time.Second

		longestQuickEnd = 4 * time.Second
	)

	quick := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/x-protobuf")
	}))
	t.Cleanup(quick.Close)

	for _, p := range []*program{inGo, inRust} {
		p.startWithCollector(t, "http://"+programtest.SilentServer(t), "10m")
		p.answersWithoutItsCollector(t)
		_ = p.process.Kill()

		measure := *p
		measure.startWithCollector(t, quick.URL, timeLimit.String())
		p.startWithCollector(t, "http://"+programtest.SilentServer(t), timeLimit.String())

		for _, server := range []*program{&measure, p} {
			server.answersWithoutItsCollector(t)
		}

		asked := time.Now()

		for _, server := range []*program{&measure, p} {
			server.askToEnd(t)
		}

		if log := measure.ended(t); strings.Contains(log, "losing") {
			t.Errorf("the %s server with a quick collector loses data\n%s", p.language, log)
		}

		quickEnd := time.Since(asked)
		log := p.ended(t)
		silentEnd := time.Since(asked)

		if quickEnd > longestQuickEnd {
			t.Errorf("the %s server with a quick collector stops after %s", p.language, quickEnd)
		}

		if silentEnd > quickEnd+timeLimit+margin {
			t.Errorf("the %s server without a collector stops after %s, and with a quick collector after %s", p.language, silentEnd, quickEnd)
		}

		t.Logf("the %s server stops after %s without a collector and after %s with a quick collector", p.language, silentEnd, quickEnd)

		for _, lost := range []string{`losing the last metrics, because .*`, `losing (?:\d+ )?spans, because .*`} {
			lines := regexp.MustCompile(lost).FindAllString(log, -1)
			if len(lines) != 1 || !strings.Contains(lines[0], "no answer came within the timeLimit of 4s") {
				t.Errorf("the log of the %s server has not one line %q with the timeLimit of 4s\n%s", p.language, lost, log)
			}
		}
	}
}

func (p *program) startWithCollector(t *testing.T, url, timeLimit string) {
	t.Helper()

	p.start(t, "--observability=observability_collector", "--observability-collector-url="+url, "--observability-collector-default-operation-time-limit="+timeLimit)
}

func (p *program) answersWithoutItsCollector(t *testing.T) {
	t.Helper()

	if answer := send(t, p.notes, request("GET", "/notes/unknown", "")); !strings.HasPrefix(answer, "404 ") {
		t.Errorf("the %s server without a collector answers %s", p.language, answer)
	}
}

func checkTheMeasurements(t *testing.T, inGo, inRust *program) {
	t.Helper()

	_, listOfGo, _ := strings.Cut(inGo.measurements, "\n")
	if _, listOfRust, _ := strings.Cut(inRust.measurements, "\n"); listOfGo != listOfRust {
		t.Errorf("the lists differ\nGo\n%s\nRust\n%s", listOfGo, listOfRust)
	}

	for _, p := range []*program{inGo, inRust} {
		weaver := weavertest.Start(t, p.measurements)
		p.start(t, "--observability=observability_collector", "--observability-collector-url="+weaver.URL)

		for _, sent := range requestsForPlayers() {
			send(t, p.players, sent)
		}

		for _, sent := range append(requestsForNotes(), requestsWithSecrets()...) {
			send(t, p.notes, sent)
		}

		p.end(t)

		for _, fault := range weaver.Faults(t, "http.server.request.duration", "http.server.active_requests") {
			t.Errorf("the %s server: %s", p.language, fault)
		}
	}
}
