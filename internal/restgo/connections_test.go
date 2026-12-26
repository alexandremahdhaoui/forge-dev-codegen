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
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"
)

func dial(t *testing.T, address string) *net.TCPConn {
	t.Helper()

	connection, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}

	if err := connection.SetDeadline(time.Now().Add(longestAnswer)); err != nil {
		t.Fatal(err)
	}

	tcp, isTCP := connection.(*net.TCPConn)
	if !isTCP {
		t.Fatalf("the connection is a %T", connection)
	}

	return tcp
}

func completeAnswersAfterTheEndOfTheRequest(t *testing.T, p *program) string {
	t.Helper()

	const clients = 3

	for _, letter := range strings.Split("abcdefghij", "") {
		send(t, p.notes, request("POST", "/notes", `{"links":{},"text":"`+strings.Repeat(letter, 1_000_000)+`","tone":"calm"}`))
	}

	list, complete := request("GET", "/authors/guest/notes", ""), 0

	for range clients {
		client := dial(t, p.notes)
		if _, err := io.WriteString(client, list); err != nil {
			t.Fatal(err)
		}

		if err := client.CloseWrite(); err != nil {
			t.Fatal(err)
		}

		time.Sleep(200 * time.Millisecond)

		if response, err := http.ReadResponse(bufio.NewReader(client), nil); err == nil {
			if size, err := io.Copy(io.Discard, response.Body); err == nil && size > 20_000_000 {
				complete++
			}
		}

		_ = client.Close()
	}

	return fmt.Sprintf("%d of %d large answers are complete", complete, clients)
}

func connectionsThatWait(t *testing.T, p *program) string {
	t.Helper()

	const clients = 400

	if err := p.process.Signal(syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}

	defer func() { _ = p.process.Signal(syscall.SIGCONT) }()

	waiting := 0

	for range clients {
		client, err := net.DialTimeout("tcp", p.notes, time.Second/2)
		if err != nil {
			break
		}

		defer func() { _ = client.Close() }()

		waiting++
	}

	return fmt.Sprintf("%d of %d connections wait for a busy program", waiting, clients)
}

func compareConnections(t *testing.T, inGo, inRust *program) {
	t.Helper()

	for _, compare := range []func(t *testing.T, p *program) string{completeAnswersAfterTheEndOfTheRequest, connectionsThatWait} {
		inGo.start(t)
		inRust.start(t)

		fromGo, fromRust := compare(t, inGo), compare(t, inRust)
		t.Logf("Go: %s. Rust: %s", fromGo, fromRust)

		if fromGo != fromRust {
			t.Errorf("Go: %s. Rust: %s", fromGo, fromRust)
		}
	}
}
