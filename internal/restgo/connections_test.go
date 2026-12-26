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
	"os"
	"regexp"
	"strconv"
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

	const (
		clients            = 3
		longestLargeAnswer = 5 * time.Minute
	)

	for _, letter := range strings.Split("abcdefghij", "") {
		send(t, p.notes, request("POST", "/notes", `{"links":{},"text":"`+strings.Repeat(letter, 1_000_000)+`","tone":"calm"}`))
	}

	list, complete := request("GET", "/authors/guest/notes", ""), 0

	for range clients {
		client := dial(t, p.notes)
		if err := client.SetDeadline(time.Now().Add(longestLargeAnswer)); err != nil {
			t.Fatal(err)
		}

		if _, err := io.WriteString(client, list); err != nil {
			t.Fatal(err)
		}

		if err := client.CloseWrite(); err != nil {
			t.Fatal(err)
		}

		time.Sleep(200 * time.Millisecond)

		size := int64(0)

		response, err := http.ReadResponse(bufio.NewReader(client), nil)
		if err == nil {
			size, err = io.Copy(io.Discard, response.Body)
		}

		if err == nil && size > 20_000_000 {
			complete++
		} else {
			t.Logf("%s: an answer ends after %d bytes with the error %v", p.language, size, err)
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

func requestsInOneWriteOfAClientThatLeft(t *testing.T, p *program) string {
	t.Helper()

	const (
		clients  = 10
		requests = 5
	)

	first, later := []string{}, []string{}

	for c := range clients {
		raw := ""

		for r := range requests {
			text := fmt.Sprintf("write-%d-%d", c, r)
			raw += strings.Replace(request("POST", "/notes", `{"links":{},"text":"`+text+`","tone":"calm"}`), "Connection: close\r\n", "", 1)

			if r == 0 {
				first = append(first, "/notes/guest-"+text)
			} else {
				later = append(later, "/notes/guest-"+text)
			}
		}

		client := dial(t, p.notes)
		if _, err := io.WriteString(client, raw); err != nil {
			t.Fatal(err)
		}

		_ = client.Close()
	}

	lostFirst, lostLater := p.unsaved(t, first, longestAnswer), p.unsaved(t, later, 2*time.Second)
	t.Logf("%s: %d of %d later requests are lost", p.language, len(lostLater), len(later))

	return fmt.Sprintf("%d first requests are lost, later requests are lost: %t", len(lostFirst), len(lostLater) > 0)
}

var threads = regexp.MustCompile(`(?m)^Threads:\s+(\d+)$`)

func openStreamsWithoutAThread(t *testing.T, p *program) string {
	t.Helper()

	const (
		streams     = 1000
		mostThreads = 200
	)

	for range streams {
		stream := dial(t, p.notes)

		defer func() { _ = stream.Close() }()

		if _, err := io.WriteString(stream, request("GET", "/authors/guest/notes/stream", "")); err != nil {
			t.Fatal(err)
		}

		start := make([]byte, len("HTTP/1.1 200"))
		if _, err := io.ReadFull(stream, start); err != nil || string(start) != "HTTP/1.1 200" {
			t.Fatalf("%s starts a stream with %q and the error %v", p.language, start, err)
		}
	}

	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", p.process.Pid))
	if err != nil {
		t.Fatal(err)
	}

	running := threads.FindSubmatch(status)
	if running == nil {
		t.Fatalf("the status of the process names no threads\n%s", status)
	}

	count, err := strconv.Atoi(string(running[1]))
	t.Logf("%s runs %d threads for %d open streams", p.language, count, streams)

	return fmt.Sprintf("fewer than %d threads for %d open streams: %t", mostThreads, streams, err == nil && count < mostThreads)
}

func compareConnections(t *testing.T, inGo, inRust *program) {
	t.Helper()

	for _, both := range []struct {
		seen func(t *testing.T, p *program) string
		want string
	}{
		{completeAnswersAfterTheEndOfTheRequest, "3 of 3 large answers are complete"},
		{connectionsThatWait, "400 of 400 connections wait for a busy program"},
		{requestsInOneWriteOfAClientThatLeft, "0 first requests are lost, later requests are lost: true"},
		{openStreamsWithoutAThread, "fewer than 200 threads for 1000 open streams: true"},
	} {
		inGo.start(t)
		inRust.start(t)

		for _, p := range []*program{inGo, inRust} {
			if got := both.seen(t, p); got != both.want {
				t.Errorf("%s: %s, want %s", p.language, got, both.want)
			}
		}
	}
}
