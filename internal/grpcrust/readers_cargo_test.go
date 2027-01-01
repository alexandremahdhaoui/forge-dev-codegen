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
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	lengthOfALargeMessage = 3_900_000
	countOfUnreadAnswers  = 3
	largestWindow         = 1<<31 - 1
	smallWindow           = 64 << 10
	typeOfAWindowUpdate   = 8
)

type slowConnection struct {
	net.Conn
	pause   atomic.Int64
	isBlind atomic.Bool
	left    chan struct{}
}

func (c *slowConnection) Read(into []byte) (int, error) {
	if c.isBlind.Load() {
		<-c.left

		return 0, io.EOF
	}

	time.Sleep(time.Duration(c.pause.Load()))

	return c.Conn.Read(into[:min(len(into), smallWindow/2)])
}

type reader struct {
	transport            *http.Transport
	connection           *slowConnection
	pauseAfterTheMessage time.Duration
}

type messageOf struct {
	rest   *strings.Reader
	reader *reader
}

func (m messageOf) Read(into []byte) (int, error) {
	count, err := m.rest.Read(into)
	if m.rest.Len() == 0 {
		m.reader.connection.pause.Store(int64(m.reader.pauseAfterTheMessage))
	}

	return count, err
}

func readerOf(t *testing.T, window int) *reader {
	t.Helper()

	r := &reader{transport: transportOfHTTP2()}
	r.transport.HTTP2 = &http.HTTP2Config{MaxReceiveBufferPerStream: window}
	r.transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		connection, err := new(net.Dialer).DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}

		if tcp, isTCP := connection.(*net.TCPConn); isTCP && window > 0 {
			err = tcp.SetReadBuffer(window)
		}

		r.connection = &slowConnection{Conn: connection, left: make(chan struct{})}

		return r.connection, err
	}

	t.Cleanup(func() {
		if r.connection != nil {
			close(r.connection.left)
			_ = r.connection.Close()
		}
	})

	return r
}

func largeMessage() string {
	const placeOfRaw = 2<<3 | 2

	raw := strings.Repeat("a", lengthOfALargeMessage)
	message := string(binary.AppendUvarint([]byte{placeOfRaw}, uint64(len(raw)))) + raw

	return "\x00" + string(binary.BigEndian.AppendUint32(nil, uint32(len(message)))) + message
}

func (r *reader) ask(t *testing.T, s *server) *http.Response {
	t.Helper()

	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+s.address+"/sample.ledger.v1.Ledger/Measure", messageOf{strings.NewReader(largeMessage()), r})
	if err != nil {
		t.Fatal(err)
	}

	request.Header.Set("Content-Type", "application/grpc")
	request.Header.Set("TE", "trailers")

	answer, err := r.transport.RoundTrip(request)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = answer.Body.Close() })

	return answer
}

func (r *reader) allowEverythingAndReadNothing(t *testing.T) {
	t.Helper()

	r.connection.isBlind.Store(true)

	for call := range uint32(2 * countOfUnreadAnswers) {
		if call > 0 && call%2 == 0 {
			continue
		}

		frame := append([]byte{0, 0, 4, typeOfAWindowUpdate, 0}, binary.BigEndian.AppendUint32(nil, call)...)
		frame = binary.BigEndian.AppendUint32(frame, largestWindow/2)

		if _, err := r.connection.Write(frame); err != nil {
			t.Fatal(err)
		}
	}
}

func checkTheReadersOfALargeAnswer(t *testing.T, target string) {
	t.Helper()

	const (
		limit = 5 * time.Second
		line  = "ending a connection: the client did not read its answer within 5s\n"
	)

	s := start(t, target, "LEDGER_GRPC_REQUEST_TIME_LIMIT="+limit.String())

	slow := readerOf(t, 0)
	slow.pauseAfterTheMessage = time.Second / 8
	answer := slow.ask(t, s)
	began := time.Now()

	if count, err := io.Copy(io.Discard, answer.Body); err != nil || count < lengthOfALargeMessage || answer.Trailer.Get("Grpc-Status") != "0" || time.Since(began) < 2*limit {
		t.Errorf("a slow client gets %d bytes in %s with the error %v and the status %q, want all %d bytes after more than %s",
			count, time.Since(began), err, answer.Trailer.Get("Grpc-Status"), lengthOfALargeMessage, 2*limit)
	}

	silent := readerOf(t, smallWindow)
	unread := silent.ask(t, s)

	s.await(t, strings.TrimSpace(line), 1)

	if count, err := io.Copy(io.Discard, unread.Body); err == nil || count >= lengthOfALargeMessage {
		t.Errorf("a client that takes no part of its answer gets %d bytes and the error %v, want an answer that is cut", count, err)
	}

	blind := readerOf(t, smallWindow)
	for range countOfUnreadAnswers {
		blind.ask(t, s)
	}

	blind.allowEverythingAndReadNothing(t)
	s.await(t, strings.TrimSpace(line), 2)

	if err := blind.connection.SetReadDeadline(time.Now().Add(longestWaitForALine)); err != nil {
		t.Fatal(err)
	}

	if count, err := io.Copy(io.Discard, blind.connection.Conn); isTimeout(err) || count >= countOfUnreadAnswers*lengthOfALargeMessage {
		t.Errorf("a client that does not read its connection gets %d bytes and the error %v, want the end of the connection", count, err)
	}

	_ = s.command.Process.Signal(syscall.SIGTERM)
	_ = s.command.Wait()

	if printed := programtest.BodiesOf(t, s.stderr.String()); printed != line+line {
		t.Errorf("the server prints\n%s\nwant\n%s", printed, line+line)
	}
}

func isTimeout(err error) bool {
	failure, isOfTheNetwork := err.(net.Error)

	return isOfTheNetwork && failure.Timeout()
}
