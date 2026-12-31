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
	"context"
	"io"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	firstBytesOfHTTP2 = "PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n"
	emptySettings     = "\x00\x00\x00\x04\x00\x00\x00\x00\x00"

	pauseBeforeAPing       = 2 * time.Second
	longestWaitForAnAnswer = time.Second
	fileOfTheConnection    = "src/driver/grpc/zz_generated_connection.rs"
	pauseBeforeAPingInRust = "pub const PAUSE_BEFORE_A_PING: std::time::Duration = std::time::Duration::from_secs("
	longestWaitInRust      = "pub const LONGEST_WAIT_FOR_AN_ANSWER: std::time::Duration = std::time::Duration::from_secs("
)

func shortenThePings(t *testing.T, root string) {
	t.Helper()

	programtest.Change(t, root, fileOfTheConnection, pauseBeforeAPingInRust+"60)", pauseBeforeAPingInRust+"2)")
	programtest.Change(t, root, fileOfTheConnection, longestWaitInRust+"20)", longestWaitInRust+"1)")
}

func checkThePings(t *testing.T, s *server) {
	t.Helper()

	const (
		longest = pauseBeforeAPing + longestWaitForAnAnswer
		line    = "ending a connection: the client did not answer a ping within 1s\n"
	)

	checkThatASilentClientKeepsItsConnection(t, s, 2*longest)

	silent := []string{firstBytesOfHTTP2, firstBytesOfHTTP2 + emptySettings}
	for _, sent := range silent {
		if took := untilTheServerEndsTheConnection(t, s, sent, 3*longest); took < longest || took > 2*longest {
			t.Errorf("the connection of a client that only sends %q ends after %s, want about %s", sent, took, longest)
		}
	}

	_ = s.command.Process.Signal(syscall.SIGTERM)
	_ = s.command.Wait()

	if printed, want := programtest.BodiesOf(t, s.stderr.String()), strings.Repeat(line, len(silent)); printed != want {
		t.Errorf("the server prints\n%s\nwant\n%s", printed, want)
	}
}

func checkThatASilentClientKeepsItsConnection(t *testing.T, s *server, silence time.Duration) {
	t.Helper()

	connections, transport := 0, transportOfHTTP2()
	defer transport.CloseIdleConnections()

	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		connections++

		return new(net.Dialer).DialContext(ctx, network, address)
	}

	for i := range 2 {
		time.Sleep(time.Duration(i) * silence)

		answer, err := callListOver(t, transport, s, strings.NewReader("\x00\x00\x00\x00\x00"))
		if err != nil {
			t.Fatal(err)
		}

		_, _ = io.Copy(io.Discard, answer.Body)
		_ = answer.Body.Close()

		if status := answer.Trailer.Get("Grpc-Status"); status != "0" {
			t.Errorf("a call after a silence of %s gets the status %q", time.Duration(i)*silence, status)
		}
	}

	if connections != 1 {
		t.Errorf("a client that stays silent for %s needs %d connections, want 1", silence, connections)
	}
}

func untilTheServerEndsTheConnection(t *testing.T, s *server, sent string, longest time.Duration) time.Duration {
	t.Helper()

	client, err := net.Dial("tcp", s.address)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = client.Close() }()

	began := time.Now()

	if err := client.SetDeadline(began.Add(longest)); err != nil {
		t.Fatal(err)
	}

	if _, err := io.WriteString(client, sent); err != nil {
		t.Fatal(err)
	}

	if _, err := io.Copy(io.Discard, client); err != nil {
		t.Errorf("the connection of a client that only sends %q ends with %v", sent, err)
	}

	return time.Since(began)
}

func checkTheConnectionsWithoutHTTP2(t *testing.T, target string) {
	t.Helper()

	const (
		limit = 2 * time.Second
		line  = "ending a connection: the first bytes of HTTP/2 did not arrive within 2s\n"
	)

	s := start(t, target, "LEDGER_GRPC_REQUEST_TIME_LIMIT="+limit.String())

	for _, sent := range []string{"", firstBytesOfHTTP2[:len(firstBytesOfHTTP2)-1]} {
		if took := untilTheServerEndsTheConnection(t, s, sent, 3*limit); took < limit || took > 2*limit {
			t.Errorf("the connection of a client that only sends %q ends after %s, want about %s", sent, took, limit)
		}
	}

	_ = s.command.Process.Signal(syscall.SIGTERM)
	_ = s.command.Wait()

	if printed := programtest.BodiesOf(t, s.stderr.String()); printed != line+line {
		t.Errorf("the server prints\n%s\nwant\n%s", printed, line+line)
	}
}
