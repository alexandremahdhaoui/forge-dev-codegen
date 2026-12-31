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

			programtest.CheckTheErrorsOfTheWords(t, address)
			programtest.CheckThatTheServerReadsTheTextAfterItsAnswer(t, address, lateTexts)
			programtest.CheckTheLongestText(t, address)
			programtest.CheckTheRawAnswer(t, address, "FOO /words HTTP/1.1\r\nHost: a\r\n\r\n", 400, "Bad Request")
			programtest.CheckTheRawAnswer(t, address, "GET /words HTTP/1.1\r\nno header\r\n\r\n", 400, "Bad Request")
			programtest.CheckTheRawAnswer(t, address, "GET /words HTTP/1.1\r\nHost: a\r\nX-Text: "+strings.Repeat("a", 100_000)+"\r\n\r\n", 431, "Request Header Fields Too Large")

			finishTheLateText()
			finishTheRequestsWithoutAnEnd()
			finishTheHealthyClients()
			finishTheReaders()

			return holdHalfARequestForever(t, address)
		},
		Log: []string{
			"ending a connection: a request did not arrive within 30s",
			"ending a connection: the client did not read its answer within 60s",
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
