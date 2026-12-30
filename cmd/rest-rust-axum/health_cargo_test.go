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
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

func TestTheServerAnswersTheHealthChecksAndWritesEachLogLineAsJSON(t *testing.T) {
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
		Hold:    programtest.SlowRequest("/words", "200 OK: slow"),
	}

	server.Check(t)
	server.CheckTheLog(t)
}
