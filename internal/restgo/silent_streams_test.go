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
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	streamOfTheGuest = "/authors/" + guest + "/notes/stream"
	lengthOfAnEvent  = 1000
)

var startOfAnID = regexp.MustCompile(`(?m)^id: [0-9a-f]{16}-`)

func nextFrame(t *testing.T, p *program, events *bufio.Reader) string {
	t.Helper()

	frame := ""

	for !strings.HasSuffix(frame, "\n\n") {
		line, err := events.ReadString('\n')
		if err != nil {
			t.Fatalf("%s ends the stream after %q: %v", p.language, frame, err)
		}

		frame += line
	}

	return startOfAnID.ReplaceAllString(frame, "id: START-")
}

func streamAfter(t *testing.T, p *program, position string) *bufio.Reader {
	t.Helper()

	headers := []string{}
	if position != "" {
		headers = append(headers, "Last-Event-ID: "+position)
	}

	client := dial(t, p.notes)
	t.Cleanup(func() { _ = client.Close() })

	if _, err := io.WriteString(client, request("GET", streamOfTheGuest, "", headers...)); err != nil {
		t.Fatal(err)
	}

	response, err := http.ReadResponse(bufio.NewReader(client), nil)
	if err != nil {
		t.Fatal(err)
	}

	return bufio.NewReader(response.Body)
}

func positionIn(t *testing.T, events *bufio.Reader) string {
	t.Helper()

	first, err := events.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}

	position, isPosition := strings.CutPrefix(strings.TrimSpace(first), "id: ")
	if !isPosition {
		t.Fatalf("a stream starts with %q, want its position", first)
	}

	return position
}

func compareTheStreamsThatContinue(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const line = "the stream watchNotes is %s and must read the state again\n"

	seen := map[*program]string{}

	for _, p := range []*program{inGo, inRust} {
		p.start(t, "--note-event-memory-feed-kept-events=12kB")

		first := positionIn(t, streamAfter(t, p, ""))
		start := strings.TrimSuffix(first, "0")

		writeEvents(t, p, 8, lengthOfAnEvent)

		for _, position := range []string{first, start + "7", start + "9", "7f3a-1"} {
			seen[p] += nextFrame(t, p, streamAfter(t, p, position))
		}

		writeEvents(t, p, 40, lengthOfAnEvent)

		late := streamAfter(t, p, first)
		seen[p] += nextFrame(t, p, late)

		writeEvents(t, p, 8, lengthOfAnEvent)

		seen[p] += nextFrame(t, p, late)

		awaitTheLines(t, p, `\A(`+fmt.Sprintf(line, "an unknown number of events behind")+`){2}`+fmt.Sprintf(line, "48 events behind")+`\z`)
	}

	if seen[inGo] != seen[inRust] {
		t.Errorf("the streams differ\nGo\n%s\nRust\n%s", seen[inGo], seen[inRust])
	}

	t.Log(seen[inGo])
}

func writeEvents(t *testing.T, p *program, count, length int) {
	t.Helper()

	const writers = 8

	raw := request("POST", "/notes", `{"links":{},"tone":"calm","text":"`+strings.Repeat("a", length)+`"}`)

	var running sync.WaitGroup

	for range writers {
		running.Go(func() {
			for range count / writers {
				if answer := send(t, p.notes, raw); !strings.HasPrefix(answer, "201 ") {
					t.Errorf("%s answers a note with %.200s and prints %q", p.language, answer, p.printed(t))

					return
				}
			}
		})
	}

	running.Wait()
}

func dialerWithASmallBuffer() *net.Dialer {
	const (
		partOfARealNetwork = 1400
		smallestBuffer     = 4096
	)

	return &net.Dialer{Control: func(_, _ string, raw syscall.RawConn) (failed error) {
		err := raw.Control(func(file uintptr) {
			failed = syscall.SetsockoptInt(int(file), syscall.IPPROTO_TCP, syscall.TCP_MAXSEG, partOfARealNetwork)
			if failed == nil {
				failed = syscall.SetsockoptInt(int(file), syscall.SOL_SOCKET, syscall.SO_RCVBUF, smallestBuffer)
			}
		})
		if err != nil {
			return err
		}

		return failed
	}}
}

func openASilentStream(t *testing.T, p *program) {
	t.Helper()

	client, err := dialerWithASmallBuffer().DialContext(t.Context(), "tcp", p.notes)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = client.Close() })

	if err := client.SetDeadline(time.Now().Add(longestAnswer)); err != nil {
		t.Fatal(err)
	}

	if _, err := io.WriteString(client, request("GET", streamOfTheGuest, "")); err != nil {
		t.Fatal(err)
	}

	start := make([]byte, len("HTTP/1.1 200"))
	if _, err := io.ReadFull(client, start); err != nil || string(start) != "HTTP/1.1 200" {
		t.Fatalf("%s starts a stream with %q and the error %v", p.language, start, err)
	}
}

func compareTheMemoryOfSilentStreams(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const (
		clients = 1000
		now     = "VmRSS:"
	)

	withoutTheRaceDetector := *inGo
	withoutTheRaceDetector.bin = filepath.Join(t.TempDir(), "players")
	goprogramtest.Go(t, inGo.root, "build", "-o", withoutTheRaceDetector.bin, "./cmd/players")

	for _, p := range []*program{&withoutTheRaceDetector, inRust} {
		p.start(t, "--note-event-memory-feed-kept-events=1MB")

		for range clients {
			openASilentStream(t, p)
		}

		before := p.megabytes(t, now)

		for _, written := range []struct{ events, length, most int }{
			{events: 6000, length: 1000, most: 60},
			{events: 96, length: 50_000, most: 200},
		} {
			writeEvents(t, p, written.events, written.length)

			after := p.megabytes(t, now)
			if after-before > written.most {
				t.Errorf("%s needs %d megabytes more after %d events with %d letters that %d clients do not read, want at most %d",
					p.language, after-before, written.events, written.length, clients, written.most)
			}

			t.Logf("%s needs %d megabytes before and %d megabytes after %d events with %d letters for %d silent clients", p.language, before, after, written.events, written.length, clients)
		}

		_ = p.process.Kill()
	}
}

type pausedConnection struct {
	net.Conn
	pause *sync.RWMutex
}

func (c pausedConnection) Read(into []byte) (int, error) {
	c.pause.RLock()
	defer c.pause.RUnlock()

	return c.Conn.Read(into)
}

func TestTwoStreamsOfOneConnectionBothContinueAfterAPauseOfTheClient(t *testing.T) {
	t.Parallel()

	const last = "the-last-note"

	p := buildRust(t)
	programtest.Change(t, p.root, "Cargo.toml", `axum = { version = "0.8", optional = true }`, `axum = { version = "0.8", features = ["http2"], optional = true }`)
	p.compile(t)
	p.start(t, "--note-event-memory-feed-kept-events=1MB")

	var (
		pause       sync.RWMutex
		connections atomic.Int32
	)

	transport := &http.Transport{Protocols: new(http.Protocols), DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		connections.Add(1)

		connection, err := dialerWithASmallBuffer().DialContext(ctx, network, address)

		return pausedConnection{Conn: connection, pause: &pause}, err
	}}
	transport.Protocols.SetUnencryptedHTTP2(true)

	streams := []*bufio.Reader{}

	for range 2 {
		asked, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+p.notes+streamOfTheGuest, nil)
		if err != nil {
			t.Fatal(err)
		}

		asked.Header.Set("Authorization", "Bearer "+ticket)

		response, err := transport.RoundTrip(asked)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = response.Body.Close() })

		if response.ProtoMajor != 2 || response.StatusCode != http.StatusOK {
			t.Fatalf("a stream has the version %s and the status %s", response.Proto, response.Status)
		}

		streams = append(streams, bufio.NewReader(response.Body))
	}

	if count := connections.Load(); count != 1 {
		t.Fatalf("the two streams use %d connections, want 1", count)
	}

	pause.Lock()
	writeEvents(t, p, 6000, lengthOfAnEvent)
	pause.Unlock()

	awaitInEveryStream(t, streams, "event: reset")

	if answer := send(t, p.notes, request("POST", "/notes", `{"links":{},"tone":"calm","text":"`+last+`"}`)); !strings.HasPrefix(answer, "201 ") {
		t.Fatalf("the last note gets the answer %.200s", answer)
	}

	awaitInEveryStream(t, streams, last)
}

func awaitInEveryStream(t *testing.T, streams []*bufio.Reader, text string) {
	t.Helper()

	arrived := make([]chan error, len(streams))

	for index, stream := range streams {
		arrived[index] = make(chan error, 1)

		go func() {
			for {
				line, err := stream.ReadString('\n')
				if err != nil || strings.Contains(line, text) {
					arrived[index] <- err

					return
				}
			}
		}()
	}

	late := time.After(longestAnswer)

	for index := range streams {
		select {
		case err := <-arrived[index]:
			if err != nil {
				t.Fatalf("stream %d of the connection ends before %q: %v", index, text, err)
			}
		case <-late:
			t.Fatalf("stream %d of the connection never gives %q", index, text)
		}
	}
}
