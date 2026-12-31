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

package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

func holdHalfARequestForever(t *testing.T, address string) func(t *testing.T) {
	t.Helper()

	connection, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := connection.Write([]byte("GET /words HTTP/1.1\r\n")); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = connection.Close() })

	return func(*testing.T) {}
}

func checkThatTheServerReadsTheTextAfterItsAnswer(t *testing.T, address string) {
	t.Helper()

	const (
		longestPause = 10 * time.Second
		asked        = programtest.RequestWithAText + "Content-Type: application/json\r\n"
	)

	limit, rest := strings.Repeat("a", 2<<20), strings.Repeat("a", 4<<20)
	length := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(rest))
	chunk := fmt.Sprintf("%x\r\n%s\r\n", len(rest), rest)

	for name, test := range map[string]struct {
		before, after string
		status        int
	}{
		"a text above the limit":                       {asked + length, rest, http.StatusRequestEntityTooLarge},
		"the last text above the limit":                {asked + "Connection: close\r\n" + length, rest, http.StatusRequestEntityTooLarge},
		"parts of a text above the limit":              {asked + "Transfer-Encoding: chunked\r\n\r\n" + fmt.Sprintf("%x\r\n%sa\r\n", len(limit)+1, limit), chunk + "0\r\n\r\n", http.StatusRequestEntityTooLarge},
		"the last text of a method without operation":  {"PUT /words/404 HTTP/1.1\r\nHost: a\r\nConnection: close\r\n" + length, rest, http.StatusMethodNotAllowed},
		"a text above the limit without a known place": {"POST /other HTTP/1.1\r\nHost: a\r\nContent-Type: application/json\r\n" + length, rest, http.StatusRequestEntityTooLarge},
	} {
		client, err := net.Dial("tcp", address)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = client.Close() })

		if err := client.SetDeadline(time.Now().Add(longestPause)); err != nil {
			t.Fatal(err)
		}

		if _, err := io.WriteString(client, test.before); err != nil {
			t.Errorf("%s: sending the request: %v", name, err)
		}

		text := bufio.NewReader(client)

		answer, err := http.ReadResponse(text, nil)
		if err != nil {
			t.Errorf("%s gets no answer: %v", name, err)

			continue
		}

		if _, err := io.Copy(io.Discard, answer.Body); err != nil || answer.StatusCode != test.status || !answer.Close {
			t.Errorf("%s gets %s, the last answer of the connection is %t and the error is %v, want %d and the last answer", name, answer.Status, answer.Close, err, test.status)
		}

		if _, err := io.WriteString(client, test.after); err != nil {
			t.Errorf("%s: the server does not read the text after its answer: %v", name, err)
		}

		if _, err := text.ReadByte(); !errors.Is(err, io.EOF) {
			t.Errorf("%s: the connection ends with %v after the text, want an end without an error", name, err)
		}
	}
}

func checkTheAnswersBeforeABrokenRequest(t *testing.T, address string) {
	t.Helper()

	const right = "GET /words HTTP/1.1\r\nHost: a\r\n\r\n"

	for name, broken := range map[string]string{
		"an unknown method": "FOO /words HTTP/1.1\r\nHost: a\r\n\r\n",
		"a broken text":     programtest.RequestWithAText + "Content-Type: application/json\r\nTransfer-Encoding: chunked\r\n\r\nno length\r\n",
	} {
		client, err := net.Dial("tcp", address)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = client.Close() })

		if err := client.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
			t.Fatal(err)
		}

		if _, err := io.WriteString(client, right+right+broken); err != nil {
			t.Fatal(err)
		}

		text := bufio.NewReader(client)

		for place, status := range []int{http.StatusOK, http.StatusOK, http.StatusBadRequest} {
			answer, err := http.ReadResponse(text, nil)
			if err != nil {
				t.Errorf("%s after two right requests: answer %d does not arrive: %v", name, place+1, err)

				break
			}

			if _, err := io.Copy(io.Discard, answer.Body); err != nil || answer.StatusCode != status {
				t.Errorf("%s after two right requests: answer %d is %s with the error %v, want %d", name, place+1, answer.Status, err, status)
			}
		}

		if _, err := text.ReadByte(); !errors.Is(err, io.EOF) {
			t.Errorf("%s after two right requests: the connection ends with %v, want an end without an error", name, err)
		}
	}
}

func checkTheEndOfARefusedTextWithoutAnEnd(t *testing.T, address string) (finish func()) {
	t.Helper()

	const longestText = time.Minute

	client, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = client.Close() })

	if _, err := io.WriteString(client, programtest.RequestWithAText+"Content-Type: application/json\r\nContent-Length: 4000000\r\n\r\n"); err != nil {
		t.Fatal(err)
	}

	isEnded := make(chan bool, 1)

	go func() {
		for end := time.Now().Add(longestText); time.Now().Before(end); time.Sleep(time.Second) {
			if _, err := client.Write([]byte("a")); err != nil {
				isEnded <- true

				return
			}
		}

		isEnded <- false
	}()

	return func() {
		if !<-isEnded {
			t.Errorf("a client that sends one letter of a refused text each second keeps its connection for %s", longestText)
		}
	}
}

func serverOfWords(t *testing.T) programtest.Server {
	t.Helper()

	out, err := generate(GenerateInput{Kind: "rest-api", Language: "typescript", Name: "words", Version: "0.1.0", OpenapiSpec: programtest.OperationsOfTheLog})
	if err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("testdata")); err != nil {
		t.Fatal(err)
	}

	programtest.Write(t, root, "server.ts", strings.Replace(out.Files[0].Content, `"./handlers"`, `"./handlers.ts"`, 1))
	programtest.Install(t, root, "pnpm-lock.yaml", "pnpm", "install", "--frozen-lockfile")

	return programtest.Server{
		Command: func() *exec.Cmd {
			return exec.Command("node", "--experimental-strip-types", filepath.Join(root, "server.ts"))
		},
		Prefix: "WORDS",
		Hold: func(t *testing.T, address string) func(t *testing.T) {
			finishTheHealthyClients := programtest.CheckThatHealthyClientsKeepTheirConnection(t, address)
			finishTheRequestsWithoutAnEnd := programtest.CheckTheEndOfRequestsWithoutAnEnd(t, address)
			finishTheRefusedText := checkTheEndOfARefusedTextWithoutAnEnd(t, address)
			finishTheReaders := programtest.CheckTheReadersOfALargeText(t, address, 120*time.Second)

			programtest.CheckTheErrorsOfTheWords(t, address)
			checkThatTheServerReadsTheTextAfterItsAnswer(t, address)
			checkTheAnswersBeforeABrokenRequest(t, address)
			programtest.CheckTheRawAnswer(t, address, fmt.Sprintf("%sContent-Type: application/json\r\nConnection: close\r\nContent-Length: %d\r\n\r\n%q", programtest.RequestWithAText, 2<<20, strings.Repeat("a", 2<<20-len(`""`))), 404, "Not Found")
			programtest.CheckTheRawAnswer(t, address, "FOO /words HTTP/1.1\r\nHost: a\r\n\r\n", 400, "Bad Request")
			programtest.CheckTheRawAnswer(t, address, "GET /words HTTP/1.1\r\nno header\r\n\r\n", 400, "Bad Request")
			programtest.CheckTheRawAnswer(t, address, "GET /words HTTP/1.1\r\n\r\n", 400, "Bad Request")
			programtest.CheckTheRawAnswer(t, address, "GET /words HTTP/1.1\r\nHost: a\r\nX-Text: "+strings.Repeat("a", 100_000)+"\r\n\r\n", 431, "Request Header Fields Too Large")

			finishTheRefusedText()
			finishTheRequestsWithoutAnEnd()
			finishTheHealthyClients()
			finishTheReaders()

			return holdHalfARequestForever(t, address)
		},
		Log: []string{
			"ending a connection: a request did not arrive within 30s",
			"ending a connection: the client did not read its answer within 60s",
			"refusing a request: the header Host is missing",
			"refusing a request: Parse Error: Invalid method encountered",
			"refusing a request: Parse Error: Invalid header token",
			"refusing a request: Parse Error: Header overflow",
			"refusing a request: the text is longer than the limit of 2097152 bytes",
		},

		StartsSlowly: true,
	}
}

func TestTheServerAnswersEveryErrorInOneFormAndTheHealthChecksUntilItEndsAlsoWhenARequestNeverEnds(t *testing.T) {
	t.Parallel()
	serverOfWords(t).Check(t)
}

func TestTheServerWritesEachLogLineAsJSON(t *testing.T) {
	t.Parallel()
	serverOfWords(t).CheckTheLog(t)
}
