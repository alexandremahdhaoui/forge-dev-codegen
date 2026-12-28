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
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const shelf = "testdata/shelf"

func copyOfTheShelf(t *testing.T) string {
	t.Helper()

	root := goprogramtest.Copy(t, shelf+"/go")
	goprogramtest.WriteModule(t, root, "../..", "example.org/shelf")

	for _, file := range []string{"controllers.yaml", "media.yaml", "wiring.yaml"} {
		goprogramtest.Write(t, root, file, goprogramtest.Read(t, shelf, file))
	}

	goprogramtest.Write(t, root, "internal/driver/clidriver/cli.yaml", goprogramtest.Read(t, shelf, "cli.yaml"))

	return root
}

func TestATypeWithTheNameOfASchemaIsRefusedInAGoProgram(t *testing.T) {
	root := copyOfTheShelf(t)
	declared := goprogramtest.Read(t, root, "controllers.yaml")
	goprogramtest.Write(t, root, "controllers.yaml", strings.ReplaceAll(declared, "Place", "Paper"))

	files, err := goprogramtest.GenerateCommands(t, root)
	if err != nil {
		t.Fatal(err)
	}

	for file, content := range files {
		goprogramtest.Write(t, root, file, content)
	}

	_, err = goprogramtest.GenerateRoot(t, root)
	if want := "types: the type Paper gets the Go name Paper, and the schema Paper of the OpenAPI document has the same name, rename one of them"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("got  %v\nwant %s", err, want)
	}
}

func TestAnAgentGetsEveryFormOfASchemaFromAGoProgram(t *testing.T) {
	t.Parallel()

	root := copyOfTheShelf(t)
	goprogramtest.Build(t, root)

	bin, home := filepath.Join(t.TempDir(), "shelf"), t.TempDir()
	goprogramtest.Go(t, root, "build", "-o", bin, "./cmd/shelf")
	goprogramtest.Write(t, home, "a.yaml", "kind: Book\ntitle: Tea\nkeywords: []\ncover:\n  type: paper\n")
	goprogramtest.Write(t, home, "b.yaml", "kind: Film\ntitle: Rain\ncast:\n  Ada: herself\n")

	const (
		book = `{"cover":{"type":"paper","weight":null},"keywords":[],"kind":"Book","pages":null,"title":"Tea"}`
		film = `{"cast":{"Ada":"herself"},"kind":"Film","title":"Rain"}`
	)

	session := connect(t, bin, home, []string{"SHELF_SHELF_DIR=" + home})

	for name, want := range map[string]string{"first": book, "media": `{"items":[` + book + "," + film + "]}"} {
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name})
		if err != nil {
			t.Fatal(err)
		}

		if got := textOf(result); result.IsError || got != want {
			t.Errorf("the tool %s answers\n%s\nwant\n%s", name, got, want)
		}
	}
}

func TestGoAndRustPrintEveryFormOfASchemaInTheSameWay(t *testing.T) {
	t.Parallel()

	rustRoot := programtest.Copy(t, shelf+"/rust")

	for _, file := range []string{"controllers.yaml", "media.yaml", "wiring.yaml"} {
		goprogramtest.Write(t, rustRoot, file, goprogramtest.Read(t, shelf, file))
	}

	goprogramtest.Write(t, rustRoot, "src/driver/cli/cli.yaml", goprogramtest.Read(t, shelf, "cli.yaml"))

	both := buildBoth(t, "shelf", copyOfTheShelf(t), rustRoot)
	files := filepath.Join(both.home, "files")
	both.environment = []string{"SHELF_SHELF_DIR=" + files}

	for file, content := range map[string]string{
		"books/a.yaml":  "kind: Book\ntitle: Tea\nkeywords:\n  - leaf\n  - \"7\"\npages: 0x1F\ncover:\n  type: paper\n  weight: 1.5\n",
		"books/b.yml":   "kind: Book\ntitle: Salt\nkeywords: []\ncover:\n  type: leather\n  isRed: true\n",
		"films/c.yaml":  "kind: Film\ntitle: Rain\ncast:\n  Ada: herself\n---\nkind: Film\ntitle: Snow\ncast: {}\n",
		"wrong/no.yaml": "kind: Film\ntitel: Rain\ncast:\n  Ada: 8080\n",
	} {
		goprogramtest.Write(t, files, file, content)
	}

	for _, format := range []string{"json", "name", "table", "yaml"} {
		for _, path := range []string{"books", "films"} {
			if got := both.check(t, "media", "--path", path, "--output", format); got.code != 0 || got.out == "" {
				t.Errorf("the files below %s as %s give %+v", path, format, got)
			}
		}
	}

	if got := both.check(t, "media", "--path", "films"); got.out != "NAME   KIND\nRain   Film\nSnow   Film\n" {
		t.Errorf("the table is\n%s", got.out)
	}

	for _, test := range []struct {
		words string
		want  string
	}{
		{"media", files + "/wrong/no.yaml:4:8: expected a string but found 8080, add quotes: \"8080\"\n"},
		{"first", files + "/wrong/no.yaml:2:1: unknown key \"titel\", did you mean \"title\"?\n"},
		{"media --path nowhere", "the directory " + files + "/nowhere does not exist, add the directory and start the command again\n"},
	} {
		if got := both.check(t, strings.Fields(test.words)...); got.code == 0 || got.out != "" || !strings.Contains(got.err, test.want) {
			t.Errorf("%s gives %+v, want %s", test.words, got, test.want)
		}
	}
}
