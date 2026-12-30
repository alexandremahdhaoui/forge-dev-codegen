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

func TestTheServerAnswersEveryErrorInOneFormAndTheHealthChecksUntilItsLastRequestEnds(t *testing.T) {
	out, err := generate(GenerateInput{
		Kind: "rest-api", Language: "python", Name: "words",
		OpenapiSpec: programtest.DocumentOfTheWords,
	})
	if err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("testdata")); err != nil {
		t.Fatal(err)
	}

	programtest.Write(t, root, out.Files[0].Path, out.Files[0].Content)

	programtest.Server{
		Command: func() *exec.Cmd { return exec.Command("python3", filepath.Join(root, out.Files[0].Path)) },
		Prefix:  "WORDS",
		Hold: func(t *testing.T, address string) func(t *testing.T) {
			programtest.CheckTheErrorsOfTheWords(t, address)

			return programtest.SlowRequest("/words", "200 OK: slow")(t, address)
		},

		StartsSlowly: true,
	}.Check(t)
}
