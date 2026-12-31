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
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

func serverOfWords(t *testing.T) programtest.Server {
	t.Helper()

	out, err := generate(GenerateInput{Kind: "rest-api", Language: "python", Name: "words", Version: "0.1.0", OpenapiSpec: programtest.OperationsOfTheLog})
	if err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("testdata")); err != nil {
		t.Fatal(err)
	}

	programtest.Write(t, root, out.Files[0].Path, out.Files[0].Content)
	programtest.Install(t, root, "uv.lock", "uv", "sync", "--frozen")

	return programtest.Server{
		Command: func() *exec.Cmd {
			return exec.Command(filepath.Join(root, ".venv", "bin", "python"), filepath.Join(root, out.Files[0].Path))
		},
		Prefix: "WORDS",
		Hold: func(t *testing.T, address string) func(t *testing.T) {
			finishTheHealthyClients := programtest.CheckThatHealthyClientsKeepTheirConnection(t, address)
			finishTheRequestsWithoutAnEnd := programtest.CheckTheEndOfRequestsWithoutAnEnd(t, address)
			finishTheReaders := programtest.CheckTheReadersOfALargeText(t, address, 30*time.Second)
			lateTexts := programtest.LateTextsOfTheWords(http.StatusRequestEntityTooLarge)
			finishTheLateText := programtest.CheckTheEndOfALateTextWithoutAnEnd(t, address, lateTexts["a text above the limit"])

			programtest.CheckTheErrorsOfTheWords(t, address)
			programtest.CheckThatTheServerReadsTheTextAfterItsAnswer(t, address, lateTexts)
			programtest.CheckTheLongestText(t, address)
			programtest.CheckThatTheServerAwaitsNoTextWithoutItsPermission(t, address)

			for _, wrong := range []string{"text-as-status", "bytes", "surrogate", "one-value", "no-status"} {
				programtest.CheckTheRawAnswer(t, address, "GET /words/"+wrong+" HTTP/1.1\r\nHost: a\r\nConnection: close\r\n\r\n", 500, "Internal Server Error")
			}

			finishTheRequestsWithoutAnEnd()
			finishTheHealthyClients()
			finishTheReaders()
			finishTheLateText()

			return programtest.SlowRequest("/words", "200 OK: slow")(t, address)
		},
		Log: []string{
			"ending a connection: a request did not arrive within 30s",
			"refusing a request: the text did not arrive within 30s",
			programtest.LineAboutALongText,
			programtest.LineAboutAReader,
		},

		StartsSlowly: true,
	}
}

func TestTheServerAnswersEveryErrorInOneFormAndTheHealthChecksUntilItsLastRequestEnds(t *testing.T) {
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

func TestAServerOnLocalhostOpensOnlyTheFirstIPv4AddressAndItsLogNamesIt(t *testing.T) {
	t.Parallel()
	serverOfWords(t).CheckTheAddressOfLocalhost(t)
}
