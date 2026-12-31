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

const lineAboutASilentReader = "ending a connection: the client did not read its answer within 60s"

const secondAddressOfLocalhost = `import dns from "node:dns";

const lookup = dns.lookup;
const addresses = ["127.0.0.1", "127.0.0.2"].map((address) => ({ address, family: 4 }));

dns.lookup = (host, options, answer) => {
  if (host === "localhost" && options.all) {
    answer(null, addresses);
  } else {
    lookup(host, options, answer);
  }
};
`

func checkTheSilentClientOnTheSecondAddressOfLocalhost(t *testing.T, root string, longestSilence time.Duration) (finish func()) {
	t.Helper()

	programtest.Write(t, root, "second_address.mjs", secondAddressOfLocalhost)

	complaints, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}

	command := exec.Command("node", "--experimental-strip-types", "--import", "./second_address.mjs", "server.ts")
	command.Dir, command.Stderr = root, complaints
	command.Env = append(os.Environ(), "WORDS_ADDR=localhost:0", "WORDS_HEALTH_ADDR="+programtest.FreeAddress(t))

	printed, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = command.Process.Kill()
		_ = command.Wait()
		_ = complaints.Close()
	})

	line, err := bufio.NewReader(printed).ReadString('\n')

	port, isListening := strings.CutPrefix(strings.TrimSpace(line), "LISTENING ")
	if !isListening {
		t.Fatalf("the server on localhost prints %q and the error %v", line, err)
	}

	earlier := []string{"", "GET /words/%zz HTTP/1.1\r\nHost: a\r\n\r\n"}
	checks := []func(){}

	for _, request := range earlier {
		client := programtest.AskForALargeTextAfter(t, "127.0.0.2:"+port, request, "")
		checks = append(checks, programtest.CheckTheEndOfASilentReader(t, client, longestSilence))
	}

	return func() {
		t.Helper()

		for _, check := range checks {
			check()
		}

		if text, err := os.ReadFile(complaints.Name()); err != nil || strings.Count(string(text), lineAboutASilentReader) != len(earlier) {
			t.Errorf("silent clients on the second address of localhost give the log\n%s\nand the error %v, want %d times the line %q", text, err, len(earlier), lineAboutASilentReader)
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
			lateTexts := programtest.LateTextsOfTheWords(http.StatusMethodNotAllowed)
			finishTheLateText := programtest.CheckTheEndOfALateTextWithoutAnEnd(t, address, lateTexts["a text above the limit"])
			finishTheReaders := programtest.CheckTheReadersOfALargeText(t, address, 120*time.Second)
			finishTheSecondAddress := checkTheSilentClientOnTheSecondAddressOfLocalhost(t, root, 120*time.Second)

			programtest.CheckTheErrorsOfTheWords(t, address)
			programtest.CheckThatTheServerReadsTheTextAfterItsAnswer(t, address, lateTexts)
			programtest.CheckTheLongestText(t, address)
			leaveSomeTunnels(t, address)
			checkTheAnswersToHalfOfALongTextBehindALargeAnswer(t, address)
			programtest.CheckTheAnswerToATextThatBreaksOff(t, address)
			checkTheAnswersBeforeABrokenRequest(t, address)
			programtest.CheckTheRawAnswer(t, address, "FOO /words HTTP/1.1\r\nHost: a\r\n\r\n", 400, "Bad Request")
			programtest.CheckTheRawAnswer(t, address, "GET /words HTTP/1.1\r\nno header\r\n\r\n", 400, "Bad Request")
			programtest.CheckTheRawAnswer(t, address, "GET /words HTTP/1.1\r\n\r\n", 400, "Bad Request")
			programtest.CheckTheRawAnswer(t, address, "GET /words HTTP/1.1\r\nHost: a\r\nX-Text: "+strings.Repeat("a", 100_000)+"\r\n\r\n", 431, "Request Header Fields Too Large")

			finishTheLateText()
			finishTheRequestsWithoutAnEnd()
			finishTheHealthyClients()
			finishTheReaders()
			finishTheSecondAddress()

			return holdHalfARequestForever(t, address)
		},
		Log: []string{
			"ending a connection: a request did not arrive within 30s",
			lineAboutASilentReader,
			"refusing a request: the header Host is missing",
			"refusing a request: Parse Error: Invalid method encountered",
			"refusing a request: Parse Error: Invalid header token",
			"refusing a request: Parse Error: Header overflow",
			"refusing a request: the client ended the connection before the end of its text",
			programtest.LineAboutALongText,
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

func TestTheServerTakesEveryTypeOfTextAndItsLogNamesTheAnswerToEachRareRequest(t *testing.T) {
	t.Parallel()
	serverOfWords(t).CheckRareRequests(t)
}

func leaveSomeTunnels(t *testing.T, address string) {
	t.Helper()

	for range 20 {
		client, err := net.Dial("tcp", address)
		if err != nil {
			t.Fatalf("the server does not survive a client that leaves its tunnel: %v", err)
		}

		if err := client.(*net.TCPConn).SetLinger(0); err != nil {
			t.Fatal(err)
		}

		if _, err := io.WriteString(client, "CONNECT a:80 HTTP/1.1\r\nHost: a:80\r\n\r\n"); err != nil {
			t.Fatal(err)
		}

		if err := client.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func checkTheAnswersToHalfOfALongTextBehindALargeAnswer(t *testing.T, address string) {
	t.Helper()

	client := programtest.AskForALargeText(t, address, "")
	if err := client.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		t.Fatal(err)
	}

	if _, err := io.WriteString(client, programtest.RequestWithAText+"Content-Length: 9000000\r\n\r\na"); err != nil {
		t.Fatal(err)
	}

	if err := client.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}

	time.Sleep(time.Second)

	said, err := io.ReadAll(client)
	if err != nil {
		t.Fatal(err)
	}

	if got := strings.Count(string(said), "HTTP/1.1 "); got != 2 || !strings.Contains(string(said), "HTTP/1.1 413 ") {
		t.Errorf("half of a long text behind a large answer gets %d answers in all, want the large answer and one with the status 413\n%.200s", got, said[max(0, len(said)-600):])
	}
}
