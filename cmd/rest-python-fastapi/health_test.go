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
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

func serverOfWords(t *testing.T, operations string) programtest.Server {
	t.Helper()

	out, err := generate(GenerateInput{Kind: "rest-api", Language: "python", Name: "words", Version: "0.1.0", OpenapiSpec: operations})
	if err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("testdata")); err != nil {
		t.Fatal(err)
	}

	programtest.Write(t, root, out.Files[0].Path, out.Files[0].Content)

	return programtest.Server{
		Command: func() *exec.Cmd { return exec.Command("python3", filepath.Join(root, out.Files[0].Path)) },
		Prefix:  "WORDS",
		Hold:    programtest.SlowRequest("/words", "200 OK: slow"),

		StartsSlowly: true,
	}
}

func TestTheServerAnswersTheHealthChecksUntilItsLastRequestEnds(t *testing.T) {
	serverOfWords(t, "paths:\n  /words:\n    get:\n      operationId: words\n").Check(t)
}

func TestTheServerWritesEachLogLineAsJSON(t *testing.T) {
	serverOfWords(t, programtest.OperationsOfTheLog).CheckTheLog(t)
}
