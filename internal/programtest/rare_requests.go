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
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	requestThatCreates = "POST /words/201 HTTP/1.1\r\nHost: a\r\n"
	requestBehind      = "POST /words/202 HTTP/1.1\r\nHost: a\r\nContent-Length: 0\r\n\r\n"
	requestThatCrashes = "GET /crash HTTP/1.1\r\nHost: a\r\n\r\n"
	requestForATunnel  = "CONNECT a:80 HTTP/1.1\r\nHost: a:80\r\n" + lastRequest + "\r\n"
	unknownTransfer    = "Host: a\r\nTransfer-Encoding: foo\r\n\r\n"
)

type rareRequest struct {
	name, text string
	statuses   []int
	isCutOff   bool
}

func requestsWithEveryType() []rareRequest {
	const text = `{"text":"a"}`

	typed := func(name string) string { return "Content-Type: " + name + "\r\n" }
	created := []int{http.StatusCreated}
	all := []rareRequest{}

	for _, sent := range []struct{ name, headers, text string }{
		{"no text", "", ""},
		{"JSON without a type", "", text},
		{"broken JSON without a type", "", "{"},
		{"JSON with an empty type", typed(""), text},
		{"JSON", typed("application/json"), text},
		{"broken JSON", typed("application/json"), "{"},
		{"no text with the type JSON", typed("application/json"), ""},
		{"plain text", typed("text/plain"), text},
		{"bytes", typed("application/octet-stream"), text},
		{"a form", typed("application/x-www-form-urlencoded"), "a=b"},
		{"a problem", typed("application/problem+json"), text},
	} {
		length := ""
		if sent.text != "" {
			length = fmt.Sprintf("Content-Length: %d\r\n", len(sent.text))
		}

		all = append(all, rareRequest{name: sent.name, text: requestThatCreates + lastRequest + sent.headers + length + "\r\n" + sent.text, statuses: created})
	}

	parts := fmt.Sprintf("Transfer-Encoding: chunked\r\n\r\n%x\r\n%s\r\n0\r\n\r\n", len(text), text)

	return append(all, rareRequest{name: "JSON in parts without a type", text: requestThatCreates + lastRequest + parts, statuses: created})
}

func requestsWithRareHeads() []rareRequest {
	return []rareRequest{
		{name: "an unknown transfer to an operation", text: "GET /words/404 HTTP/1.1\r\n" + unknownTransfer, statuses: []int{400}},
		{name: "an unknown transfer to an unknown path", text: "GET /other HTTP/1.1\r\n" + unknownTransfer, statuses: []int{400}},
		{name: "an unknown transfer of a text", text: "POST /words/201 HTTP/1.1\r\n" + unknownTransfer + "a", statuses: []int{400}},
		{name: "an unknown expectation", text: requestThatCreates + lastRequest + "Expect: foo\r\nContent-Length: 1\r\n\r\na", statuses: []int{201}},
		{name: "an unknown expectation at an unknown path", text: "GET /other HTTP/1.1\r\nHost: a\r\n" + lastRequest + "Expect: foo\r\n\r\n", statuses: []int{404}},
		{name: "a question about the whole server", text: "OPTIONS * HTTP/1.1\r\nHost: a\r\n" + lastRequest + "\r\n", statuses: []int{404}},
		{name: "a text with a broken type", text: requestThatCreates + lastRequest + "Content-Type: json\r\nContent-Length: 1\r\n\r\na", statuses: []int{201}},
		{name: "a tunnel to another host", text: requestForATunnel, statuses: []int{404}},
		{name: "a tunnel to the path of an operation", text: "CONNECT /words HTTP/1.1\r\nHost: a\r\n" + lastRequest + "\r\n", statuses: []int{405}},
		{name: "half of a first line", text: "GET /wo", isCutOff: true},
		{name: "half of the headers", text: "GET /words HTTP/1.1\r\nHos", isCutOff: true},
	}
}

func requestsBehindOthers() []rareRequest {
	long := fmt.Sprintf("%sContent-Length: %d\r\n\r\n%s", requestThatCreates, longestText+1, strings.Repeat("a", longestText+1))
	short := requestThatCreates + "Content-Length: 1\r\n\r\na"

	return []rareRequest{
		{name: "a request behind a refused text", text: long + requestBehind, statuses: []int{413}},
		{name: "a tunnel behind a refused text", text: long + requestForATunnel, statuses: []int{413}},
		{name: "a request behind the last request", text: requestThatCreates + lastRequest + "Content-Length: 1\r\n\r\na" + requestBehind, statuses: []int{201}},
		{name: "a tunnel behind the last request", text: requestThatCreates + lastRequest + "Content-Length: 1\r\n\r\na" + requestForATunnel, statuses: []int{201}},
		{name: "a tunnel behind a request without a text", text: requestBehind + requestForATunnel, statuses: []int{202, 404}},
		{name: "a tunnel behind a request with a text", text: short + requestForATunnel, statuses: []int{201, 404}},
		{name: "a tunnel behind a crash", text: requestThatCrashes + requestForATunnel, statuses: []int{500, 404}},
		{name: "a tunnel behind two requests", text: requestBehind + short + requestForATunnel, statuses: []int{202, 201, 404}},
		{name: "an unknown transfer behind a request", text: requestBehind + "GET /other HTTP/1.1\r\n" + unknownTransfer, statuses: []int{202, 400}},
		{name: "an unknown transfer of a text behind two requests", text: short + requestBehind + "POST /words/201 HTTP/1.1\r\n" + unknownTransfer + "a", statuses: []int{201, 202, 400}},
	}
}

func (s Server) CheckRareRequests(t *testing.T) {
	t.Helper()

	running, output, complaints := s.launch(t, FreeAddress(t))

	announced, err := output.ReadString('\n')
	if err != nil {
		t.Fatalf("the server announces nothing: %v\n%s", err, complaints)
	}

	address := "127.0.0.1:" + strings.TrimSpace(strings.TrimPrefix(announced, "LISTENING "))
	answered := []string{}

	for _, sent := range slices.Concat(requestsWithEveryType(), requestsWithRareHeads(), requestsBehindOthers()) {
		statuses := []int{}

		for _, answer := range sent.answers(t, address) {
			statuses = append(statuses, answer.StatusCode)

			if id := answer.Header.Get("X-Request-Id"); id != "" {
				answered = append(answered, fmt.Sprintf("%s %d", id, answer.StatusCode))
			}
		}

		if !slices.Equal(statuses, sent.statuses) {
			t.Errorf("%s gets the answers %v, want %v", sent.name, statuses, sent.statuses)
		}
	}

	if err := running.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("the server does not run any more: %v\n%s", err, complaints)
	}

	_ = running.Wait()

	logged := []string{}

	for _, line := range LinesAboutTheUse(t, complaints.String()) {
		logged = append(logged, fmt.Sprintf("%s %v", line.Text("request.id"), line.Attributes["http.response.status_code"]))
	}

	slices.Sort(answered)
	slices.Sort(logged)

	if !slices.Equal(answered, logged) {
		t.Errorf("the clients get these answers\n%s\nthe log names these answers\n%s\n%s", strings.Join(answered, "\n"), strings.Join(logged, "\n"), complaints)
	}

	if strings.Contains(BodiesOf(t, complaints.String()), "refusing a request: Parse Error\n") {
		t.Errorf("a refusal has no reason\n%s", complaints)
	}
}

func (r rareRequest) answers(t *testing.T, address string) []*http.Response {
	t.Helper()

	client, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatalf("%s finds no server: %v", r.name, err)
	}

	defer func() { _ = client.Close() }()

	if err := client.SetDeadline(time.Now().Add(longestPauseOfAServer)); err != nil {
		t.Fatal(err)
	}

	if _, err := io.WriteString(client, r.text); err != nil {
		t.Errorf("%s: sending the request: %v", r.name, err)
	}

	if r.isCutOff {
		if err := client.(*net.TCPConn).CloseWrite(); err != nil {
			t.Fatal(err)
		}
	}

	said, err := io.ReadAll(client)
	if err != nil {
		t.Errorf("%s: the connection ends with %v after %q, want an end without an error", r.name, err, said)
	}

	text := bufio.NewReader(bytes.NewReader(said))
	all := []*http.Response{}

	for {
		if _, err := text.Peek(1); errors.Is(err, io.EOF) {
			return all
		}

		answer, err := http.ReadResponse(text, nil)
		if err != nil {
			t.Errorf("%s gets no right answer: %v\n%s", r.name, err, said)

			return all
		}

		if _, err := io.Copy(io.Discard, answer.Body); err != nil {
			t.Errorf("%s gets half of an answer: %v\n%s", r.name, err, said)
		}

		all = append(all, answer)
	}
}
