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

package hexgo_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const mainOfAPerson = `package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "old" {
		fmt.Println("the command of a person")

		return
	}

	os.Exit(runCommands(os.Args[1:]))
}
`

func TestAHandwrittenMainCallsTheGeneratedCommands(t *testing.T) {
	t.Parallel()

	root := goprogramtest.Copy(t, hello)
	goprogramtest.Change(t, root, "wiring.yaml", "binary: hello\n", "binary: hello\nmain: handwritten\n")
	goprogramtest.Write(t, root, "cmd/hello/main.go", mainOfAPerson)
	goprogramtest.Build(t, root)
	goprogramtest.Go(t, root, "vet", "./...")

	bin, home := filepath.Join(t.TempDir(), "hello"), t.TempDir()
	goprogramtest.Go(t, root, "build", "-o", bin, "./cmd/hello")

	for _, s := range []step{
		{words: "old", stdout: "the command of a person\n"},
		{words: "greet ada", stdout: "hello ada, this is "},
		{words: "greet", stderr: "hello: ", code: 1},
		{words: "new", stderr: "hello: unknown command \"new\", see --help\n", code: 2},
	} {
		stdout, stderr, code := play(t, bin, home, "", strings.Fields(s.words)...)
		if code != s.code || !strings.HasPrefix(stdout, s.stdout) || !strings.HasPrefix(stderr, s.stderr) {
			t.Errorf("hello %s gives the exit code %d\n%s%s\nwant %d\n%s%s", s.words, code, stdout, stderr, s.code, s.stdout, s.stderr)
		}
	}
}

func TestAMainThatNoPersonCanWriteIsRefusedByName(t *testing.T) {
	const handwritten = "main: handwritten\n"

	for name, test := range map[string]struct{ program, added, want string }{
		"another value": {hello, "main: generated\n", `main is "generated", the only value is handwritten, and without the key the generator writes main`},
		"no value":      {hello, "main:\n", `main is empty, the only value is handwritten, and without the key the generator writes main`},
		"an operator":   {website, handwritten, `main: handwritten needs a program with commands, and this program has a reconciler`},
	} {
		t.Run(name, func(t *testing.T) {
			root := goprogramtest.Copy(t, test.program)
			goprogramtest.Write(t, root, "wiring.yaml", goprogramtest.Read(t, root, "wiring.yaml")+test.added)

			if test.program == hello {
				if _, err := goprogramtest.GenerateCommands(t, root); err != nil {
					t.Fatal(err)
				}
			}

			if _, err := goprogramtest.GenerateRoot(t, root); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got  %v\nwant %s", err, test.want)
			}
		})
	}

	t.Run("a program in Rust", func(t *testing.T) {
		root := programtest.Copy(t, partyInRust)
		programtest.Write(t, root, "wiring.yaml", programtest.Read(t, root, "wiring.yaml")+handwritten)

		const want = "main: handwritten exists only for a program in Go, remove the key"
		if _, err := programtest.GenerateRoot(t, root); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	})
}
