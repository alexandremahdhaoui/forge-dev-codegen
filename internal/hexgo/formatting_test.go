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

func TestGoAndRustRefuseTheSameMistakeInAFormatWithTheSameWords(t *testing.T) {
	const (
		commandsInGo   = "internal/driver/clidriver/cli.yaml"
		commandsInRust = "src/driver/cli/cli.yaml"
		beforeTheCause = "reading the commands: "
	)

	for name, change := range map[string][2]string{
		"an unknown format":                {"        - xml\n", "        - yaml\n"},
		"a format twice":                   {"        - json\n        - json\n", "        - json\n"},
		"no default":                       {"", "      default: yaml\n"},
		"a default that is not listed":     {"      default: name\n", "      default: yaml\n"},
		"a place that does not exist":      {"          value: person.age\n", "          value: person.name\n"},
		"a place with several values":      {"          value: person\n", "          value: person.name\n"},
		"an unknown selection":             {"      selectedBy: crowd\n", "      selectedBy: cardNames\n"},
		"print and formatting":             {"    calls: Party.host\n    print: \"{name}\"\n    formatting:\n", "    calls: Party.host\n    formatting:\n"},
		"an unknown key":                   {"      style: wide\n      default: yaml\n", "      default: yaml\n"},
		"a parameter with the name output": {"  output:\n    type: string\n    description: File\n  crowd:\n", "  crowd:\n"},
	} {
		t.Run(name, func(t *testing.T) {
			replacement, old := change[0], change[1]

			goRoot := goprogramtest.Copy(t, party)
			goprogramtest.Write(t, goRoot, "controllers.yaml", goprogramtest.Read(t, partyInRust, "controllers.yaml"))
			goprogramtest.Write(t, goRoot, commandsInGo, goprogramtest.Read(t, partyInRust, commandsInRust))
			goprogramtest.Change(t, goRoot, commandsInGo, old, replacement)

			rustRoot := programtest.Copy(t, partyInRust)
			programtest.Change(t, rustRoot, commandsInRust, old, replacement)

			_, inGo := goprogramtest.GenerateCommands(t, goRoot)
			_, inRust := programtest.GenerateCell(t, rustRoot, "driver/cli")

			if inGo == nil || inRust == nil {
				t.Fatalf("Go refuses with %v, Rust refuses with %v", inGo, inRust)
			}

			_, causeInGo, _ := strings.Cut(inGo.Error(), beforeTheCause)
			_, causeInRust, _ := strings.Cut(inRust.Error(), beforeTheCause)

			if causeInGo == "" || causeInGo != causeInRust {
				t.Errorf("Go   %v\nRust %v", inGo, inRust)
			}
		})
	}
}

func TestAFormattedCommandIsAlsoAToolInAProgramWithChanges(t *testing.T) {
	t.Parallel()

	root := goprogramtest.Copy(t, desk)
	goprogramtest.Change(t, root, "internal/driver/clidriver/cli.yaml", "    print: \"{line}: {text}\"\n    exitCodeWhenPrinted: 3\n",
		"    formatting:\n      default: table\n      formats:\n        - json\n        - table\n")
	goprogramtest.Build(t, root)
	goprogramtest.Go(t, root, "vet", "./...")

	bin, home := filepath.Join(t.TempDir(), "desk"), t.TempDir()
	goprogramtest.Go(t, root, "build", "-o", bin, "./cmd/desk")

	for _, s := range []step{
		{words: "write a --force --clock=clock_fixed --text=hello --pin=" + secretPin, stdout: "Done\n"},
		{words: "lines a", stdout: "LINE   TEXT\n1      written: " + fixedTime + "\n"},
		{words: "lines a -ojson", stdout: "[\n  {\n    \"line\": 1,\n    \"text\": \"written: " + fixedTime + "\"\n  },\n"},
		{words: "show a", stdout: "a is calm with 1\n"},
		{words: "show a -o json", stderr: "desk: unknown argument, see --help. The argument is not shown because it may contain a secret\n", code: 2},
	} {
		if stdout, stderr, code := play(t, bin, home, "", strings.Fields(s.words)...); code != s.code || stderr != s.stderr || !strings.Contains(stdout, s.stdout) {
			t.Errorf("desk %s gives the exit code %d\n%s%s\nwant %d\n%s%s", s.words, code, stdout, stderr, s.code, s.stdout, s.stderr)
		}
	}

	result, err := connect(t, bin, home, nil).CallTool(context.Background(), &mcp.CallToolParams{Name: "lines", Arguments: map[string]any{"title": "a"}})
	if err != nil {
		t.Fatal(err)
	}

	if text := textOf(result); result.IsError || !strings.HasPrefix(text, `{"items":[{"line":1,"text":"written: `) {
		t.Errorf("the tool answers %s", text)
	}
}

func TestAProgramWithTheNameOfTheGeneratedPackageIsRefused(t *testing.T) {
	root := goprogramtest.Copy(t, party)
	goprogramtest.Write(t, root, "controllers.yaml", goprogramtest.Read(t, partyInRust, "controllers.yaml"))
	goprogramtest.Write(t, root, "internal/driver/clidriver/cli.yaml", goprogramtest.Read(t, partyInRust, "src/driver/cli/cli.yaml"))
	goprogramtest.Write(t, root, "wiring.yaml", "binary: formatting\n")

	for _, file := range []string{"forge-dev.yaml", "internal/driver/clidriver/forge-dev.yaml"} {
		goprogramtest.Change(t, root, file, "name: party\n", "name: formatting\n")
	}

	commands, err := goprogramtest.GenerateCommands(t, root)
	if err != nil {
		t.Fatal(err)
	}

	for file, content := range commands {
		goprogramtest.Write(t, root, file, content)
	}

	const want = "the generator writes the package formattingtypes for the key formatting"
	if _, err := goprogramtest.GenerateRoot(t, root); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("got  %v\nwant %s", err, want)
	}
}
