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
	"io"
	"net"
	"syscall"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const firstBytesOfHTTP2 = "PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n"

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
