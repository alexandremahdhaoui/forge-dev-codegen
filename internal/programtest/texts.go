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
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	RequestWithAText = "POST /words/404 HTTP/1.1\r\nHost: a\r\n"

	lengthOfALongText    = 1_900_000
	clientsWithALongText = 300
	pauseBetweenLetters  = time.Second
	longestWaitForAText  = 5 * time.Minute

	lifeOfAHealthyClient        = 50 * time.Second
	pauseBeforeAText            = 50 * time.Millisecond
	pauseBetweenHealthyRequests = 500 * time.Millisecond

	establishedConnection = 1
)

func SendManyLongTextsThatWaitForTheirLastLetter(t *testing.T, address string) {
	t.Helper()

	request := fmt.Appendf(nil, "%sContent-Length: %d\r\n\r\n%s", RequestWithAText, lengthOfALongText+1, strings.Repeat("a", lengthOfALongText))

	var sending, clients sync.WaitGroup

	sending.Add(clientsWithALongText)

	isRead := make(chan struct{})

	for range clientsWithALongText {
		clients.Go(func() {
			client, err := net.Dial("tcp", address)
			if err != nil {
				t.Error(err)
				sending.Done()

				return
			}

			defer func() { _ = client.Close() }()

			_, _ = client.Write(request)

			sending.Done()
			<-isRead

			_, _ = client.Write([]byte("a"))
			checkThatTheServerEnds(t, client)
		})
	}

	sending.Wait()
	awaitTheServerToReadEverything(t, address)
	close(isRead)
	clients.Wait()
}

func awaitTheServerToReadEverything(t *testing.T, address string) {
	t.Helper()

	server, err := netip.ParseAddrPort(address)
	if err != nil {
		t.Fatal(err)
	}

	for end := time.Now().Add(longestWaitForAText); bytesInTheKernel(t, server.Port()) > 0; time.Sleep(pauseBetweenQuestions) {
		if time.Now().After(end) {
			t.Errorf("the server does not read the long texts within %s", longestWaitForAText)

			return
		}
	}
}

func bytesInTheKernel(t *testing.T, port uint16) uint64 {
	t.Helper()

	connections, err := os.ReadFile("/proc/net/tcp")
	if err != nil {
		t.Fatal(err)
	}

	var count uint64

	for line := range strings.Lines(string(connections)) {
		var (
			number                                                string
			from, to, fromPort, toPort, state, unsent, unreceived uint64
		)

		if _, err := fmt.Sscanf(line, "%s %x:%x %x:%x %x %x:%x", &number, &from, &fromPort, &to, &toPort, &state, &unsent, &unreceived); err != nil {
			continue
		}

		if state == establishedConnection && (fromPort == uint64(port) || toPort == uint64(port)) {
			count += unsent + unreceived
		}
	}

	return count
}

func checkThatTheServerEnds(t *testing.T, client net.Conn) {
	t.Helper()

	if err := client.SetReadDeadline(time.Now().Add(longestWaitForAText)); err != nil {
		t.Error(err)
	}

	answer, err := http.ReadResponse(bufio.NewReader(client), nil)

	switch {
	case errors.Is(err, os.ErrDeadlineExceeded):
		t.Errorf("the server neither answers a long text nor ends its connection within %s", longestWaitForAText)
	case err == nil && answer.StatusCode != http.StatusNotFound && answer.StatusCode != http.StatusRequestTimeout:
		t.Errorf("one of many long texts gets %s, want 404, or 408 on a slow machine", answer.Status)
	}
}

func CheckTheAnswersToTextsWithoutAnEnd(t *testing.T, address string) (finish func()) {
	t.Helper()

	var answered []chan struct{}

	for asked, letter := range map[string]string{"a client that stops": "", "a client that sends one letter each second": "a"} {
		client, err := net.DialTimeout("tcp", address, longestWait)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = client.Close() })

		if _, err := io.WriteString(client, RequestWithAText+"Content-Length: 1000\r\n\r\na"); err != nil {
			t.Fatal(err)
		}

		done := make(chan struct{})
		answered = append(answered, done)

		go func() {
			defer close(done)

			answer := bufio.NewReader(client)
			sendUntilTheAnswer(client, answer, letter)
			checkTheAnswerOf(t, client, answer, asked, http.StatusRequestTimeout, "Request Timeout")
		}()
	}

	return func() {
		for _, done := range answered {
			<-done
		}
	}
}

func CheckTheEndOfRequestsWithoutAnEnd(t *testing.T, address string) (finish func()) {
	t.Helper()

	const complete = "GET /words/404 HTTP/1.1\r\nHost: a\r\n"

	var clients sync.WaitGroup

	for asked, test := range map[string]struct {
		sent, later string
		answers     int
	}{
		"a client that sends nothing":                       {},
		"a client that stops inside the headers":            {sent: complete},
		"a client that sends one header letter each second": {sent: complete, later: "a"},
		"a client that stops inside the second headers":     {sent: complete + "\r\n" + complete, answers: 1},
		"a client that stops inside the text":               {sent: complete + "Content-Length: 100\r\n\r\na", answers: 1},
	} {
		client, err := net.Dial("tcp", address)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = client.Close() })

		if _, err := io.WriteString(client, test.sent); err != nil {
			t.Fatal(err)
		}

		clients.Go(func() {
			said, isEnded := allAnswers(client, test.later)
			if got := strings.Count(said, "HTTP/1.1 "); !isEnded || got != test.answers {
				t.Errorf("%s gets %d answers and the end of the connection is %t, want %d answers and an end\n%s", asked, got, isEnded, test.answers, said)
			}
		})
	}

	return clients.Wait
}

func allAnswers(client net.Conn, letter string) (said string, isEnded bool) {
	var answers strings.Builder

	for end := time.Now().Add(longestWaitForAText); time.Now().Before(end); {
		_ = client.SetReadDeadline(time.Now().Add(pauseBetweenLetters))

		if _, err := io.Copy(&answers, client); !errors.Is(err, os.ErrDeadlineExceeded) {
			return answers.String(), true
		}

		_, _ = io.WriteString(client, letter)
	}

	return answers.String(), false
}

func CheckTheAnswerToATextThatBreaksOff(t *testing.T, address string) {
	t.Helper()

	client, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = client.Close() }()

	if _, err := io.WriteString(client, RequestWithAText+"Content-Length: 100\r\n\r\nabc"); err != nil {
		t.Fatal(err)
	}

	if err := client.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}

	checkTheAnswerOf(t, client, bufio.NewReader(client), "a text that breaks off", http.StatusBadRequest, "Bad Request")
}

func sendUntilTheAnswer(client net.Conn, answer *bufio.Reader, letter string) {
	for end := time.Now().Add(longestWaitForAText); time.Now().Before(end); {
		_ = client.SetReadDeadline(time.Now().Add(pauseBetweenLetters))

		if _, err := answer.Peek(1); !errors.Is(err, os.ErrDeadlineExceeded) {
			return
		}

		_, _ = io.WriteString(client, letter)
	}
}

func checkTheAnswerOf(t *testing.T, client net.Conn, text *bufio.Reader, asked string, status int, title string) {
	t.Helper()

	if err := client.SetReadDeadline(time.Now().Add(longestWait)); err != nil {
		t.Error(err)
	}

	answer, err := http.ReadResponse(text, nil)
	if err != nil {
		t.Errorf("%s gets no answer: %v", asked, err)

		return
	}

	defer func() { _ = answer.Body.Close() }()

	checkTheForm(t, asked, answer, status, title, "")
}

func CheckThatHealthyClientsKeepTheirConnection(t *testing.T, address string) (finish func()) {
	t.Helper()

	var clients sync.WaitGroup

	for asked, test := range map[string]struct {
		parts []string
		pause time.Duration
	}{
		"a client that sends headers and text in two packets": {parts: []string{"hello"}, pause: pauseBeforeAText},
		"a client that sends one letter each second":          {parts: strings.Split("ten letters", ""), pause: pauseBetweenLetters},
	} {
		client, err := net.Dial("tcp", address)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = client.Close() })

		clients.Go(func() {
			started, answers := time.Now(), bufio.NewReader(client)

			for count := 0; time.Since(started) < lifeOfAHealthyClient; count++ {
				if err := sendInParts(client, answers, test.parts, test.pause); err != nil {
					t.Errorf("%s loses its connection after %d answers and %s: %v", asked, count, time.Since(started).Round(time.Second), err)

					return
				}

				time.Sleep(pauseBetweenHealthyRequests)
			}
		})
	}

	return clients.Wait
}

func sendInParts(client net.Conn, answers *bufio.Reader, parts []string, pause time.Duration) error {
	if err := client.SetDeadline(time.Now().Add(longestWait)); err != nil {
		return err
	}

	if _, err := fmt.Fprintf(client, "%sContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n", RequestWithAText, len(strings.Join(parts, ""))); err != nil {
		return fmt.Errorf("sending the headers: %w", err)
	}

	for _, part := range parts {
		time.Sleep(pause)

		if _, err := io.WriteString(client, part); err != nil {
			return fmt.Errorf("sending the text: %w", err)
		}
	}

	answer, err := http.ReadResponse(answers, nil)
	if err != nil {
		return fmt.Errorf("reading the answer: %w", err)
	}

	defer func() { _ = answer.Body.Close() }()

	if _, err := io.Copy(io.Discard, answer.Body); err != nil {
		return fmt.Errorf("reading the text of the answer: %w", err)
	}

	if answer.StatusCode != http.StatusNotFound {
		return fmt.Errorf("the answer has the status %s, want 404", answer.Status)
	}

	return nil
}
