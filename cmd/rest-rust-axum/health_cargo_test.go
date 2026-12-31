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

const (
	longestText           = 2_097_152
	lengthOfALargeText    = 32 << 20
	longestWaitForAReader = 30 * time.Second
	partOfASlowReader     = 32 << 10
	pauseOfAReader        = 5 * time.Second
	pauseOfAFullServer    = 2 * time.Second
	mostOpenFiles         = 64
)

func askForALargeText(t *testing.T, address, header string) net.Conn {
	t.Helper()

	client, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = client.Close() })

	if _, err := io.WriteString(client, "GET /words/a-large-text HTTP/1.1\r\nHost: a\r\n"+header+"\r\n"); err != nil {
		t.Fatal(err)
	}

	return client
}

func readALargeTextSlowly(t *testing.T, address string) (checkThatTheAnswerIsComplete func()) {
	t.Helper()

	client := askForALargeText(t, address, "Connection: close\r\n")
	received := make(chan int64, 1)

	go func() {
		var count int64

		for end := time.Now().Add(longestWaitForAReader * 3 / 2); time.Now().Before(end); time.Sleep(time.Second) {
			part, _ := io.CopyN(io.Discard, client, partOfASlowReader)
			count += part
		}

		rest, _ := io.Copy(io.Discard, client)
		received <- count + rest
	}()

	return func() {
		t.Helper()

		if count := <-received; count <= lengthOfALargeText {
			t.Errorf("a client that reads %d bytes each second for 45 seconds gets only %d bytes of its answer", partOfASlowReader, count)
		}
	}
}

func askWithoutReading(t *testing.T, address, header string) (checkThatTheAnswerIsCut func()) {
	t.Helper()

	client := askForALargeText(t, address, header)
	end := time.Now().Add(longestWaitForAReader + 5*time.Second)

	return func() {
		t.Helper()
		time.Sleep(time.Until(end))

		if err := client.SetReadDeadline(time.Now().Add(longestWaitForAReader / 2)); err != nil {
			t.Fatal(err)
		}

		count, err := io.Copy(io.Discard, client)
		if count >= lengthOfALargeText || errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("a client with the header %q reads nothing for 30 seconds and then gets %d bytes and the error %v, want an answer that is cut", header, count, err)
		}
	}
}

func TestTheServerAnswersEveryErrorInOneFormAndTheHealthChecksUntilItsLastRequestEndsAndWritesEachLogLineAsJSON(t *testing.T) {
	out, err := generate(GenerateInput{Kind: "rest-api", Language: "rust", Name: "words", Version: "0.1.0", OpenapiSpec: programtest.OperationsOfTheLog})
	if err != nil {
		t.Fatal(err)
	}

	root, target := t.TempDir(), t.TempDir()
	programtest.Write(t, root, "Cargo.toml", programtest.Read(t, "testdata", "Cargo.toml"))
	programtest.Write(t, root, "src/main.rs", programtest.Read(t, "testdata", "main.rs"))
	programtest.Write(t, root, "src/"+out.Files[0].Path, out.Files[0].Content)
	programtest.MustCargo(t, root, target, "clippy", "--", "-D", "warnings")
	programtest.MustCargo(t, root, target, "build")

	server := programtest.Server{
		Command: func() *exec.Cmd { return exec.Command(filepath.Join(target, "debug", "words")) },
		Prefix:  "WORDS",
		Hold: func(t *testing.T, address string) func(t *testing.T) {
			finishTheTextsWithoutAnEnd := programtest.CheckTheAnswersToTextsWithoutAnEnd(t, address)
			finishTheHealthyClients := programtest.CheckThatHealthyClientsKeepTheirConnection(t, address)
			finishTheRequestsWithoutAnEnd := programtest.CheckTheEndOfRequestsWithoutAnEnd(t, address)

			programtest.CheckTheErrorsOfTheWords(t, address)
			programtest.CheckThatNoClientLosesTheAnswerToALongText(t, address)
			programtest.SendManyLongTextsThatWaitForTheirLastLetter(t, address)
			checkAKeptConnection := askWithoutReading(t, address, "")
			checkALastRequest := askWithoutReading(t, address, "Connection: close\r\n")
			checkASlowReader := readALargeTextSlowly(t, address)
			programtest.CheckTheAnswerToATextThatBreaksOff(t, address)

			const chunked = programtest.RequestWithAText + "Transfer-Encoding: chunked\r\n\r\n"

			for _, test := range []struct {
				request string
				status  int
				title   string
			}{
				{fmt.Sprintf("%sContent-Length: %d\r\n\r\n", programtest.RequestWithAText, longestText+1), http.StatusRequestEntityTooLarge, "Content Too Large"},
				{fmt.Sprintf("%sContent-Length: %d\r\nExpect: 100-continue\r\n\r\n", programtest.RequestWithAText, longestText+1), http.StatusRequestEntityTooLarge, "Content Too Large"},
				{fmt.Sprintf("%s%x\r\n%s", chunked, longestText+1, strings.Repeat("a", longestText+1)), http.StatusRequestEntityTooLarge, "Content Too Large"},
				{chunked + "ZZ\r\na\r\n", http.StatusBadRequest, "Bad Request"},
			} {
				programtest.CheckTheRawAnswer(t, address, test.request, test.status, test.title)
			}

			finishTheTextsWithoutAnEnd()
			finishTheRequestsWithoutAnEnd()
			finishTheHealthyClients()

			checkAKeptConnection()
			checkALastRequest()
			checkASlowReader()

			return programtest.SlowRequest("/words", "200 OK: slow")(t, address)
		},
		Log: []string{
			"refusing a request: the text is longer than the limit of 2097152 bytes",
			"refusing a request: the text did not arrive within 30s",
			"ending a connection: the headers of a request did not arrive within 30s",
			"ending a connection: the client did not read its answer within 30s",
			"refusing a request: reading the text: Invalid chunk size line: missing size digit",
			"refusing a request: reading the text: end of file before message length reached",
		},
	}

	server.Check(t)
	server.CheckTheLog(t)

	checkAServerWithoutAFreeFileHandle(t, filepath.Join(target, "debug", "words"))
}

func checkAServerWithoutAFreeFileHandle(t *testing.T, program string) {
	t.Helper()

	var started []*exec.Cmd

	server := programtest.Server{
		Command: func() *exec.Cmd {
			command := exec.Command("sh", "-c", fmt.Sprintf(`ulimit -n %d; exec "$0"`, mostOpenFiles), program)
			started = append(started, command)

			return command
		},
		Prefix: "WORDS",
		Hold: func(t *testing.T, address string) func(t *testing.T) {
			client := askForALargeText(t, address, "Connection: close\r\n")
			others := useEveryFileHandle(t, address, started[0].Process.Pid)

			time.Sleep(pauseOfAReader)

			if count, err := io.Copy(io.Discard, client); count <= lengthOfALargeText {
				t.Errorf("a client that pauses for %s gets only %d bytes of its answer and the error %v from a server without a free file handle", pauseOfAReader, count, err)
			}

			for _, other := range others {
				_ = other.Close()
			}

			time.Sleep(pauseOfAFullServer)

			return programtest.SlowRequest("/words", "200 OK: slow")(t, address)
		},
	}

	server.Check(t)
}

func useEveryFileHandle(t *testing.T, address string, process int) []net.Conn {
	t.Helper()

	others := make([]net.Conn, mostOpenFiles)

	for i := range others {
		other, err := net.Dial("tcp", address)
		if err != nil {
			t.Fatal(err)
		}

		others[i] = other
	}

	for end := time.Now().Add(longestWaitForAReader); time.Now().Before(end); time.Sleep(time.Second / 10) {
		open, err := os.ReadDir(fmt.Sprintf("/proc/%d/fd", process))
		if err != nil {
			t.Fatal(err)
		}

		if len(open) == mostOpenFiles {
			return others
		}
	}

	t.Fatalf("the server never has %d open files", mostOpenFiles)

	return nil
}
