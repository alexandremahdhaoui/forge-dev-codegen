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
	"strings"
	"testing"
	"time"
)

const (
	LineAboutALongText = "refusing a request: the text is longer than the limit of 2097152 bytes"

	longestText            = 2_097_152
	pauseBeforeALateText   = time.Second
	longestPauseOfAServer  = 10 * time.Second
	longestTimeOfALateText = time.Minute
	lengthOfALateText      = 4 << 20
)

type LateText struct {
	Before, After string
	Status        int
}

func LateTextAfter(head string, status int) LateText {
	return LateText{fmt.Sprintf("%sContent-Length: %d\r\n\r\n", head, lengthOfALateText), strings.Repeat("a", lengthOfALateText), status}
}

func LatePartsAfter(head string, status int) LateText {
	first := fmt.Sprintf("%sTransfer-Encoding: chunked\r\n\r\n%x\r\n%s\r\n", head, longestText+1, strings.Repeat("a", longestText+1))

	return LateText{first, fmt.Sprintf("%x\r\n%s\r\n0\r\n\r\n", lengthOfALateText, strings.Repeat("a", lengthOfALateText)), status}
}

func LateTextsOfTheWords(statusWithoutOperation int) map[string]LateText {
	const asked = RequestWithAText + "Content-Type: application/json\r\n"

	return map[string]LateText{
		"a text above the limit":                       LateTextAfter(asked, http.StatusRequestEntityTooLarge),
		"the last text above the limit":                LateTextAfter(asked+lastRequest, http.StatusRequestEntityTooLarge),
		"parts of a text above the limit":              LatePartsAfter(asked, http.StatusRequestEntityTooLarge),
		"the last text of a method without operation":  LateTextAfter("PUT /words/404 HTTP/1.1\r\nHost: a\r\n"+lastRequest, statusWithoutOperation),
		"a text above the limit without a known place": LateTextAfter("POST /other HTTP/1.1\r\nHost: a\r\nContent-Type: application/json\r\n", http.StatusRequestEntityTooLarge),
	}
}

func CheckTheLongestText(t *testing.T, address string) {
	t.Helper()

	text := `"` + strings.Repeat("a", longestText-len(`""`)) + `"`
	raw := fmt.Sprintf("%sContent-Type: application/json\r\n%sContent-Length: %d\r\n\r\n%s", RequestWithAText, lastRequest, longestText, text)
	CheckTheRawAnswer(t, address, raw, http.StatusNotFound, "Not Found")
}

func CheckThatTheServerReadsTheTextAfterItsAnswer(t *testing.T, address string, texts map[string]LateText) {
	t.Helper()

	type connection struct {
		client net.Conn
		text   *bufio.Reader
	}

	answered := map[string]connection{}

	for name, sent := range texts {
		client, err := net.Dial("tcp", address)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = client.Close() })

		if err := client.SetDeadline(time.Now().Add(longestPauseOfAServer)); err != nil {
			t.Fatal(err)
		}

		if _, err := io.WriteString(client, sent.Before); err != nil {
			t.Errorf("%s: sending the request: %v", name, err)
		}

		text := bufio.NewReader(client)

		answer, err := http.ReadResponse(text, nil)
		if err == nil && answer.StatusCode == http.StatusContinue {
			answer, err = http.ReadResponse(text, nil)
		}

		if err != nil {
			t.Errorf("%s gets no answer: %v", name, err)

			continue
		}

		if _, err := io.Copy(io.Discard, answer.Body); err != nil || answer.StatusCode != sent.Status || !answer.Close {
			t.Errorf("%s gets %s, the last answer of the connection is %t and the error is %v, want %d and the last answer", name, answer.Status, answer.Close, err, sent.Status)
		}

		answered[name] = connection{client, text}
	}

	time.Sleep(pauseBeforeALateText)

	for name, open := range answered {
		if err := open.client.SetDeadline(time.Now().Add(longestPauseOfAServer)); err != nil {
			t.Fatal(err)
		}

		if _, err := io.WriteString(open.client, texts[name].After); err != nil {
			t.Errorf("%s: the server does not read the text after its answer: %v", name, err)
		}

		if _, err := open.text.ReadByte(); !errors.Is(err, io.EOF) {
			t.Errorf("%s: the connection ends with %v after the text, want an end without an error", name, err)
		}
	}
}

func CheckThatTheServerAwaitsNoTextWithoutItsPermission(t *testing.T, address string) {
	t.Helper()

	client, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = client.Close() }()

	if err := client.SetDeadline(time.Now().Add(longestPauseOfAServer)); err != nil {
		t.Fatal(err)
	}

	const head = RequestWithAText + "Content-Type: application/json\r\nExpect: 100-continue\r\n"
	if _, err := io.WriteString(client, LateTextAfter(head, 0).Before); err != nil {
		t.Fatal(err)
	}

	if answer, err := io.ReadAll(client); err != nil || !strings.HasPrefix(string(answer), "HTTP/1.1 413 ") {
		t.Errorf("a client that awaits the permission for a text above the limit gets %q and the error %v, want 413 and the end of the connection", answer, err)
	}
}

func CheckTheEndOfALateTextWithoutAnEnd(t *testing.T, address string, sent LateText) (finish func()) {
	t.Helper()

	client, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = client.Close() })

	if _, err := io.WriteString(client, sent.Before); err != nil {
		t.Fatal(err)
	}

	isEnded := make(chan bool, 1)

	go func() {
		for end := time.Now().Add(longestTimeOfALateText); time.Now().Before(end); time.Sleep(time.Second) {
			if _, err := client.Write([]byte("a")); err != nil {
				isEnded <- true

				return
			}
		}

		isEnded <- false
	}()

	return func() {
		t.Helper()

		if !<-isEnded {
			t.Errorf("a client that sends one letter of a refused text each second keeps its connection for %s", longestTimeOfALateText)
		}
	}
}
