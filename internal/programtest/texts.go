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
	"os"
	"strings"
	"testing"
	"time"
)

const (
	RequestWithAText = "POST /words/404 HTTP/1.1\r\nHost: a\r\n"

	lengthOfALongText    = 1_900_000
	clientsWithALongText = 200
	pauseBetweenLetters  = time.Second
	longestWaitForAText  = 2 * time.Minute
)

func CheckTheAnswersToManyLongTextsAtOnce(t *testing.T, address string) {
	t.Helper()

	request := fmt.Sprintf("%sContent-Length: %d\r\n\r\n%s", RequestWithAText, lengthOfALongText+1, strings.Repeat("a", lengthOfALongText))
	clients := make([]net.Conn, clientsWithALongText)

	for i := range clients {
		client, err := net.DialTimeout("tcp", address, longestWait)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = client.Close() })

		if _, err := io.WriteString(client, request); err != nil {
			t.Fatalf("sending the long text of client %d: %v", i, err)
		}

		clients[i] = client
	}

	for i, client := range clients {
		if _, err := io.WriteString(client, "a"); err != nil {
			t.Fatalf("sending the last letter of client %d: %v", i, err)
		}

		checkTheAnswerOf(t, client, bufio.NewReader(client), "one of many long texts", http.StatusNotFound, "Not Found")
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
