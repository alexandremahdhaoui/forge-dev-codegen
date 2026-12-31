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
	longestText               = 2_097_152
	longestHeaders            = 65_536
	longestWaitForAFullServer = 30 * time.Second
	pauseOfAReader            = 5 * time.Second
	pauseOfAFullServer        = 2 * time.Second
	mostOpenFiles             = 64
)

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
			finishTheReaders := programtest.CheckTheReadersOfALargeText(t, address, 30*time.Second)
			lateTexts := programtest.LateTextsOfTheWords(http.StatusRequestEntityTooLarge)
			finishTheLateText := programtest.CheckTheEndOfALateTextWithoutAnEnd(t, address, lateTexts["a text above the limit"])
			programtest.CheckTheAnswerToATextThatBreaksOff(t, address)
			programtest.CheckThatTheServerReadsTheTextAfterItsAnswer(t, address, lateTexts)
			programtest.CheckTheLongestText(t, address)
			programtest.CheckThatTheServerAwaitsNoTextWithoutItsPermission(t, address)
			checkTheLimitOfTheHeaders(t, address)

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
			finishTheReaders()
			finishTheLateText()

			return programtest.SlowRequest("/words", "200 OK: slow")(t, address)
		},
		Log: []string{
			programtest.LineAboutALongText,
			"ending a connection: a request did not arrive within 30s",
			"refusing a request: the text did not arrive within 30s",
			"ending a connection: the headers of a request did not arrive within 30s",
			"refusing a request: its headers are longer than the limit of 65536 bytes",
			programtest.LineAboutAReader,
			"refusing a request: reading the text: Invalid chunk size line: missing size digit",
			"refusing a request: reading the text: end of file before message length reached",
		},
	}

	server.Check(t)
	server.CheckTheLog(t)
	server.CheckRareRequests(t)
	server.CheckTheAddressOfLocalhost(t)

	checkAServerWithoutAFreeFileHandle(t, filepath.Join(target, "debug", "words"))
	checkTheEndAfterATakenAddress(t, filepath.Join(target, "debug", "words"))
}

func checkTheEndAfterATakenAddress(t *testing.T, program string) {
	t.Helper()

	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = taken.Close() }()

	address := taken.Addr().String()

	for name, body := range map[string]string{
		"WORDS_ADDR":        "words: binding " + address + ": Address already in use",
		"WORDS_HEALTH_ADDR": "words: starting the health checks on WORDS_HEALTH_ADDR: Address already in use",
	} {
		var stderr strings.Builder

		command := exec.Command(program)
		command.Env = []string{"WORDS_HEALTH_ADDR=" + programtest.FreeAddress(t), name + "=" + address}
		command.Stderr = &stderr

		if err := command.Run(); command.ProcessState.ExitCode() != 1 {
			t.Errorf("a server with a taken %s ends with %v, want the exit code 1", name, err)
		}

		if lines := programtest.LogLines(t, stderr.String()); len(lines) != 1 || lines[0].SeverityText != "ERROR" || !strings.HasPrefix(lines[0].Body, body) {
			t.Errorf("a server with a taken %s prints\n%s\nwant one ERROR with %q", name, stderr.String(), body)
		}
	}
}

func checkTheLimitOfTheHeaders(t *testing.T, address string) {
	t.Helper()

	const start, end = "GET /none HTTP/1.1\r\nHost: a\r\nConnection: close\r\nX-Text: ", "\r\n\r\n"

	for length, want := range map[int]string{
		longestHeaders:      "HTTP/1.1 404 ",
		longestHeaders + 1:  "HTTP/1.1 431 ",
		20 * longestHeaders: "HTTP/1.1 431 ",
	} {
		client, err := net.Dial("tcp", address)
		if err != nil {
			t.Fatal(err)
		}

		defer func() { _ = client.Close() }()

		if err := client.SetDeadline(time.Now().Add(pauseOfAReader)); err != nil {
			t.Fatal(err)
		}

		go func() { _, _ = io.WriteString(client, start+strings.Repeat("a", length-len(start)-len(end))+end) }()

		if answer, err := io.ReadAll(client); err != nil || !strings.HasPrefix(string(answer), want) {
			t.Errorf("%d bytes of headers get %q and the error %v, want %q", length, answer, err, want)
		}
	}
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
			client := programtest.AskForALargeText(t, address, "Connection: close\r\n")
			others := useEveryFileHandle(t, address, started[0].Process.Pid)

			time.Sleep(pauseOfAReader)

			if count, err := io.Copy(io.Discard, client); count <= programtest.LengthOfALargeText {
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

	for end := time.Now().Add(longestWaitForAFullServer); time.Now().Before(end); time.Sleep(time.Second / 10) {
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
