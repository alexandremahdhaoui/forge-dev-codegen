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

package programtest

import (
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

const (
	LengthOfALargeText = 8 << 20
	LineAboutAReader   = "ending a connection: the client did not read its answer within 30s"

	pauseAfterTheEnd  = 5 * time.Second
	timeOfTheRest     = 15 * time.Second
	partOfASlowReader = 32 << 10
	lastRequest       = "Connection: close\r\n"
)

func AskForALargeText(t *testing.T, address, header string) net.Conn {
	t.Helper()

	return AskForALargeTextAfter(t, address, "", header)
}

func AskForALargeTextAfter(t *testing.T, address, earlier, header string) net.Conn {
	t.Helper()

	client, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = client.Close() })

	if _, err := io.WriteString(client, earlier+"GET /words/a-large-text HTTP/1.1\r\nHost: a\r\n"+header+"\r\n"); err != nil {
		t.Fatal(err)
	}

	return client
}

func CheckTheReadersOfALargeText(t *testing.T, address string, longestSilence time.Duration) (finish func()) {
	t.Helper()

	checks := []func(){
		CheckTheEndOfASilentReader(t, AskForALargeText(t, address, ""), longestSilence),
		CheckTheEndOfASilentReader(t, AskForALargeText(t, address, lastRequest), longestSilence),
		CheckTheEndOfASilentReader(t, AskForALargeText(t, address, "\r\n"+strings.TrimSuffix(requestForATunnel, "\r\n")), longestSilence),
		readALargeTextSlowly(t, address, longestSilence+timeOfTheRest),
	}

	return func() {
		t.Helper()

		for _, check := range checks {
			check()
		}
	}
}

func readALargeTextSlowly(t *testing.T, address string, slowly time.Duration) (checkThatTheAnswerIsComplete func()) {
	t.Helper()

	client := AskForALargeText(t, address, lastRequest)
	received := make(chan int64, 1)

	go func() {
		var count int64

		for end := time.Now().Add(slowly); time.Now().Before(end); time.Sleep(time.Second) {
			part, _ := io.CopyN(io.Discard, client, partOfASlowReader)
			count += part
		}

		rest, _ := io.Copy(io.Discard, client)
		received <- count + rest
	}()

	return func() {
		t.Helper()

		if count := <-received; count <= LengthOfALargeText {
			t.Errorf("a client that reads %d bytes each second for %s gets only %d bytes of its answer", partOfASlowReader, slowly, count)
		}
	}
}

func CheckTheEndOfASilentReader(t *testing.T, client net.Conn, longestSilence time.Duration) (checkThatTheAnswerIsCut func()) {
	t.Helper()

	end := time.Now().Add(longestSilence + pauseAfterTheEnd)

	return func() {
		t.Helper()
		time.Sleep(time.Until(end))

		if err := client.SetReadDeadline(time.Now().Add(timeOfTheRest)); err != nil {
			t.Fatal(err)
		}

		count, err := io.Copy(io.Discard, client)
		if count >= LengthOfALargeText || errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("a client of %s reads nothing for %s and then gets %d bytes and the error %v, want an answer that is cut", client.RemoteAddr(), longestSilence, count, err)
		}
	}
}
