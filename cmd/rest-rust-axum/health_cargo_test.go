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
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const longestText = 2_097_152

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

			return programtest.SlowRequest("/words", "200 OK: slow")(t, address)
		},
		Log: []string{
			"refusing a request: the text is longer than the limit of 2097152 bytes",
			"refusing a request: the text did not arrive within 30s",
			"ending a connection: the headers of a request did not arrive within 30s",
			"refusing a request: reading the text: Invalid chunk size line: missing size digit",
			"refusing a request: reading the text: end of file before message length reached",
		},
	}

	server.Check(t)
	server.CheckTheLog(t)
}
