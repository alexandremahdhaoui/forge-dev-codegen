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

package grpcrust_test

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/observability"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/weavertest"
)

const (
	traceOfTheCall, parentOfTheCall = "4bf92f3577b34da6a3ce929d0e0e4736", "00f067aa0ba902b7"

	longestWaitForALine = time.Minute
)

type server struct {
	command  *exec.Cmd
	address  string
	health   string
	recorded string
	stderr   logOfAServer
}

type logOfAServer struct {
	mutex   sync.Mutex
	written strings.Builder
}

func (l *logOfAServer) Write(part []byte) (int, error) {
	l.mutex.Lock()
	defer l.mutex.Unlock()

	return l.written.Write(part)
}

func (l *logOfAServer) String() string {
	l.mutex.Lock()
	defer l.mutex.Unlock()

	return l.written.String()
}

func (s *server) await(t *testing.T, text string, count int) {
	t.Helper()

	for end := time.Now().Add(longestWaitForALine); strings.Count(s.stderr.String(), text) < count; time.Sleep(time.Second / 10) {
		if time.Now().After(end) {
			t.Fatalf("the server prints\n%s\nwant %d times %q", s.stderr.String(), count, text)
		}
	}
}

func start(t *testing.T, target string, settings ...string) *server {
	t.Helper()

	s := &server{command: exec.Command(filepath.Join(target, "debug", "ledger")), health: programtest.FreeAddress(t), recorded: t.TempDir()}
	s.command.Env = append(settings, "HOME="+t.TempDir(), "LEDGER_HEALTH_ADDR="+s.health, "LEDGER_OBSERVABILITY_DIRECTORY_PATH="+s.recorded)
	s.command.Stderr = &s.stderr

	stdout, err := s.command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := s.command.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = s.command.Process.Kill() })

	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}

	s.address = "127.0.0.1:" + strings.TrimSpace(strings.TrimPrefix(line, "LISTENING_GRPC "))

	programtest.AwaitHealth(t, s.health, "/healthz", programtest.HealthyAnswer)
	programtest.AwaitHealth(t, s.health, "/readyz", programtest.HealthyAnswer)

	return s
}

func TestTheProgramAnswersAnOpenCallAfterTheSignalAndPausesWithoutAFreeFile(t *testing.T) {
	root := programtest.Copy(t, program)
	programtest.Build(t, root)
	shortenThePings(t, root)
	programtest.Write(t, root, fileOfTheConnection, programtest.Read(t, root, fileOfTheConnection)+programtest.Read(t, "testdata", "connection_tests.rs"))
	target := t.TempDir()
	programtest.MustCargo(t, root, target, "test", "--lib", "zz_generated_connection")
	programtest.MustCargo(t, root, target, "build")

	t.Run("an open call gets its answer after the signal", func(t *testing.T) {
		s := start(t, target)
		checkAnOpenCall(t, s)
		checkTheRecordedCall(t, s.recorded)
	})
	t.Run("the list of measurements", func(t *testing.T) {
		weaver := weavertest.Start(t, programtest.Read(t, root, observability.CatalogFile))
		checkAnOpenCall(t, start(t, target, "LEDGER_OBSERVABILITY=observability_collector", "LEDGER_OBSERVABILITY_COLLECTOR_URL="+weaver.URL))

		for _, fault := range weaver.Faults(t, "rpc.server.call.duration") {
			t.Error(fault)
		}
	})
	t.Run("the log line of a call names the call", func(t *testing.T) { checkTheLogLineOfALongMessage(t, start(t, target)) })
	t.Run("a call that the stop cuts off gives its line", func(t *testing.T) { checkACallThatTheStopCutsOff(t, start(t, target)) })
	t.Run("a message that arrives too slowly ends its call", func(t *testing.T) { checkTheTimeLimitOfAMessage(t, target) })
	t.Run("a connection that never speaks HTTP/2 ends", func(t *testing.T) { checkTheConnectionsWithoutHTTP2(t, target) })
	t.Run("a connection ends when its client answers no ping", func(t *testing.T) { checkThePings(t, start(t, target)) })
	t.Run("a connection ends when its client stops to read", func(t *testing.T) { checkTheReadersOfALargeAnswer(t, target) })
	t.Run("a server without a free file pauses and logs each pause", func(t *testing.T) { checkPauses(t, start(t, target)) })
}

func checkPauses(t *testing.T, s *server) {
	t.Helper()

	used := programtest.CPUWithoutAFreeFile(t, s.command.Process.Pid, s.address)
	if used > programtest.TimeWithoutAFreeFile/10 {
		t.Errorf("the server uses the CPU for %s in %s", used, programtest.TimeWithoutAFreeFile)
	}

	_ = s.command.Process.Signal(syscall.SIGTERM)
	_ = s.command.Wait()

	pauses := strings.Count(programtest.BodiesOf(t, s.stderr.String()), "accepting no connection for 1s: Too many open files (os error 24)\n")
	if wanted := int(programtest.TimeWithoutAFreeFile / time.Second); pauses < wanted-1 || pauses > wanted+1 {
		t.Errorf("the server logs %d pauses in %s and prints %q", pauses, programtest.TimeWithoutAFreeFile, s.stderr.String())
	}
}

func transportOfHTTP2() *http.Transport {
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)

	return &http.Transport{Protocols: protocols}
}

func callList(t *testing.T, s *server, body io.Reader) (*http.Response, error) {
	t.Helper()

	return callListOver(t, transportOfHTTP2(), s, body)
}

func callListOver(t *testing.T, transport *http.Transport, s *server, body io.Reader) (*http.Response, error) {
	t.Helper()

	request, err := http.NewRequest(http.MethodPost, "http://"+s.address+"/sample.ledger.v1.Ledger/List", body)
	if err != nil {
		t.Fatal(err)
	}

	request.Header.Set("Content-Type", "application/grpc")
	request.Header.Set("TE", "trailers")
	request.Header.Set("Traceparent", "00-"+traceOfTheCall+"-"+parentOfTheCall+"-01")

	return transport.RoundTrip(request)
}

func checkACallThatTheStopCutsOff(t *testing.T, s *server) {
	t.Helper()

	const longestStop = 5 * time.Second

	body, message := io.Pipe()
	defer func() { _ = message.Close() }()

	go func() {
		_, _ = message.Write([]byte{0})

		time.Sleep(time.Second)

		_ = s.command.Process.Signal(syscall.SIGTERM)
	}()

	if answer, err := callList(t, s, body); err == nil {
		t.Errorf("a call without its whole message gets the answer %s", answer.Status)
		_ = answer.Body.Close()
	}

	if err := s.command.Wait(); err != nil {
		t.Error(err)
	}

	if got := programtest.BodiesOf(t, s.stderr.String()); got != "ending List: it still runs 5s after the stop signal\n" {
		t.Errorf("the server prints %q", got)
	}

	ends := programtest.LinesAboutTheUse(t, s.stderr.String())
	if len(ends) != 1 || ends[0].Body != "request ended" || ends[0].DurationMs == nil || *ends[0].DurationMs < float64(longestStop.Milliseconds()) ||
		ends[0].TraceID != traceOfTheCall || ends[0].Text("operation") != "List" || ends[0].Text("error.type") != "_OTHER" || ends[0].Attributes["rpc.status_code"] != nil {
		t.Errorf("the call gives not exactly one line about its end\n%s", s.stderr.String())
	}
}

func checkTheLogLineOfALongMessage(t *testing.T, s *server) {
	t.Helper()

	const startOfAMessageWithFiveMillionBytes = "\x00\x00\x4c\x4b\x40"

	answer, err := callList(t, s, strings.NewReader(startOfAMessageWithFiveMillionBytes))
	if err != nil {
		t.Fatal(err)
	}

	_ = answer.Body.Close()
	_ = s.command.Process.Signal(syscall.SIGTERM)
	_ = s.command.Wait()

	lines := programtest.LogLines(t, s.stderr.String())
	if len(lines) != 1 || lines[0].Body != "refusing List: the message is longer than the limit of 4194304 bytes" || lines[0].SeverityText != "WARN" ||
		lines[0].TraceID != traceOfTheCall || lines[0].Text("operation") != "List" || lines[0].Text("request.id") != answer.Header.Get("X-Request-Id") {
		t.Errorf("the call with the request id %q gives not exactly one line with its ids\n%s", answer.Header.Get("X-Request-Id"), s.stderr.String())
	}

	ends := programtest.LinesAboutTheUse(t, s.stderr.String())
	if len(ends) != 1 || ends[0].Body != "request ended" || ends[0].SeverityText != "INFO" || ends[0].DurationMs == nil || ends[0].TraceID != traceOfTheCall ||
		ends[0].Text("operation") != "List" || ends[0].Text("rpc.status_code") != "OUT_OF_RANGE" || ends[0].Text("request.id") != answer.Header.Get("X-Request-Id") {
		t.Errorf("the call gives not exactly one line about its end\n%s", s.stderr.String())
	}
}

func statusOfACall(t *testing.T, s *server, message io.Reader) string {
	t.Helper()

	answer, err := callList(t, s, message)
	if err != nil {
		return err.Error()
	}

	defer func() { _ = answer.Body.Close() }()

	_, _ = io.Copy(io.Discard, answer.Body)

	return strings.TrimSpace(answer.Header.Get("Grpc-Status") + answer.Trailer.Get("Grpc-Status") + " " + answer.Header.Get("Grpc-Message"))
}

func checkTheTimeLimitOfAMessage(t *testing.T, target string) {
	t.Helper()

	const (
		empty   = "\x00\x00\x00\x00\x00"
		limit   = 2 * time.Second
		refused = "refusing List: the message did not arrive within 2s\n"
		full    = "refusing List: the limit of 1 openRequests is reached\n"
	)

	s := start(t, target, "LEDGER_GRPC_OPEN_REQUESTS=1", "LEDGER_GRPC_REQUEST_TIME_LIMIT="+limit.String())

	if status := statusOfACall(t, s, strings.NewReader(empty)); status != "0" {
		t.Errorf("a complete message gets the status %q", status)
	}

	held, holder := io.Pipe()
	defer func() { _ = holder.Close() }()

	first, started := make(chan string, 1), time.Now()

	go func() { first <- statusOfACall(t, s, held) }()

	if _, err := io.WriteString(holder, empty[:1]); err != nil {
		t.Fatal(err)
	}

	time.Sleep(limit / 4)

	if status := statusOfACall(t, s, strings.NewReader(empty)); status != "14 Service%20Unavailable" {
		t.Errorf("a call beside an unfinished message gets the status %q", status)
	}

	if status := <-first; status != "4 Request%20Timeout" || time.Since(started) < limit {
		t.Errorf("a message that never ends gets the status %q after %s", status, time.Since(started))
	}

	slow, sender := io.Pipe()

	go func() {
		_, _ = io.WriteString(sender, empty[:1])

		time.Sleep(limit / 2)

		_, _ = io.WriteString(sender, empty[1:])
		_ = sender.Close()
	}()

	if status := statusOfACall(t, s, slow); status != "0" {
		t.Errorf("a slow message that arrives in time gets the status %q", status)
	}

	_ = s.command.Process.Signal(syscall.SIGTERM)
	_ = s.command.Wait()

	if printed := programtest.BodiesOf(t, s.stderr.String()); printed != full+refused {
		t.Errorf("the server prints\n%s\nwant\n%s", printed, full+refused)
	}
}

func checkAnOpenCall(t *testing.T, s *server) {
	t.Helper()

	body, message := io.Pipe()

	request, err := http.NewRequest(http.MethodPost, "http://"+s.address+"/sample.ledger.v1.Ledger/List", body)
	if err != nil {
		t.Fatal(err)
	}

	go func() {
		empty := make([]byte, 5)
		_, _ = message.Write(empty[:1])

		time.Sleep(time.Second)

		_ = s.command.Process.Signal(syscall.SIGTERM)

		time.Sleep(time.Second)

		_, _ = message.Write(empty[1:])
		_ = message.Close()
	}()

	request.Header.Set("Content-Type", "application/grpc")
	request.Header.Set("TE", "trailers")
	request.Header.Set("Traceparent", "00-"+traceOfTheCall+"-"+parentOfTheCall+"-01")
	request.Header.Set("Authorization", "Bearer secret-ticket")

	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)

	answer, err := (&http.Transport{Protocols: protocols}).RoundTrip(request)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = answer.Body.Close() }()

	if _, err := io.Copy(io.Discard, answer.Body); err != nil {
		t.Fatal(err)
	}

	if status := answer.Trailer.Get("Grpc-Status"); status != "0" {
		t.Errorf("the open call ends with the status %q", status)
	}

	if id := answer.Header.Get("X-Request-Id"); !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(id) {
		t.Errorf("the answer has the request id %q", id)
	}

	if err := s.command.Wait(); err != nil {
		t.Error(err)
	}
}

func checkTheRecordedCall(t *testing.T, directory string) {
	t.Helper()

	const method = "sample.ledger.v1.Ledger/List"

	attributes := map[string]any{"operation": "List", "rpc.system.name": "grpc", "rpc.method": method, "rpc.status_code": "OK"}

	for file, want := range map[string]map[string]any{
		"metrics.jsonl": {"name": "rpc.server.call.duration", "service": "ledger", "attributes": attributes},
		"traces.jsonl":  {"name": method, "service": "ledger", "attributes": attributes, "traceId": traceOfTheCall, "parentSpanId": parentOfTheCall},
	} {
		content, err := os.ReadFile(filepath.Join(directory, file))
		if err != nil {
			t.Fatal(err)
		}

		var got map[string]any
		if err := json.Unmarshal(content, &got); err != nil {
			t.Fatalf("%s holds not exactly one line: %v\n%s", file, err, content)
		}

		for field, value := range want {
			if !reflect.DeepEqual(got[field], value) {
				t.Errorf("%s has the %s %v, want %v", file, field, got[field], value)
			}
		}
	}
}
