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
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	commandsOfTheGoParty   = "internal/driver/clidriver/cli.yaml"
	commandsOfTheRustParty = "src/driver/cli/cli.yaml"
)

func partyWithTwoWords(t *testing.T) (goRoot, rustRoot string) {
	t.Helper()

	rustRoot = programtest.Copy(t, partyInRust)
	programtest.Change(t, rustRoot, commandsOfTheRustParty, "  guests:\n", "  guest list:\n")
	programtest.Change(t, rustRoot, commandsOfTheRustParty, "  host:\n", "  guest host:\n")
	programtest.Change(t, rustRoot, commandsOfTheRustParty, "  cards:\n", "  guest cards:\n")
	programtest.Change(t, rustRoot, commandsOfTheRustParty, "    calls: Party.host\n    print", "    mcp:\n      enabled: true\n      readOnly: true\n    calls: Party.host\n    print")
	programtest.Change(t, rustRoot, commandsOfTheRustParty, "  welcome:\n", "  guest welcome:\n")

	goRoot = goprogramtest.Copy(t, party)
	for inGo, inRust := range map[string]string{"controllers.yaml": "controllers.yaml", "wiring.yaml": "wiring.yaml", commandsOfTheGoParty: commandsOfTheRustParty} {
		goprogramtest.Write(t, goRoot, inGo, goprogramtest.Read(t, rustRoot, inRust))
	}

	return goRoot, rustRoot
}

func TestGoAndRustReadACommandWithTwoWordsInTheSameWay(t *testing.T) {
	t.Parallel()

	goRoot, rustRoot := partyWithTwoWords(t)
	both := buildBoth(t, "party", goRoot, rustRoot)

	const missing = "party: guest needs one of these words behind it: cards, host, list, welcome\n"

	for words, want := range map[string]answer{
		"guest welcome":                {out: "Welcome ada\n"},
		"guest list --crowd=none":      {},
		"guest list -c none":           {},
		"--crowd=none guest list":      {err: "party: --crowd is a flag of the command guest list, so put it after guest list\n", code: 2},
		"--output=json guest host":     {err: "party: --output is a flag of the command guest host, so put it after guest host\n", code: 2},
		"guest":                        {err: missing, code: 2},
		"guest dance":                  {err: missing, code: 2},
		"guest --crowd=none list":      {err: missing, code: 2},
		"guest -- list":                {err: missing, code: 2},
		"list guest":                   {err: "party: unknown command, see --help. The command is not shown because it may contain a secret\n", code: 2},
		"--config-file=/x guest dance": {err: missing, code: 2},
		"--config-file /x guest dance": {err: missing, code: 2},
		"guest cards ada -o name":      {out: "ada\n"},
		"guest cards -o name -- ada":   {out: "ada\n"},
		"guest list list":              {err: "party: unknown argument, see --help. The argument is not shown because it may contain a secret\n", code: 2},
	} {
		if got := both.check(t, strings.Fields(words)...); got != want {
			t.Errorf("%s gives %+v, want %+v", words, got, want)
		}
	}

	for _, words := range []string{"guest list", "guest list -o json", "guest host -o json", "guest cards ada -o yaml"} {
		if got := both.check(t, strings.Fields(words)...); got.code != 0 || got.out == "" {
			t.Errorf("%s gives %+v", words, got)
		}
	}

	both.check(t, "guest", "cards", "\xff")
	both.check(t, "guest", "list", "--crowd=\xff")
	both.check(t, "guest", "list", "-c", "\xff")

	for _, program := range []string{both.inGo, both.inRust} {
		for words, want := range map[string]string{
			"--help":            "  guest host     Print the host\n",
			"guest --help":      "  guest host     Print the host\n",
			"guest -h":          "  guest host     Print the host\n",
			"guest list --help": "Usage: party guest list [OPTIONS]\n",
		} {
			if got := both.run(t, program, strings.Fields(words)); got.code != 0 || !strings.Contains(got.out, want) {
				t.Errorf("%s %s gives %+v, want %q", program, words, got, want)
			}
		}

		result, err := connect(t, program, both.home, nil).CallTool(context.Background(), &mcp.CallToolParams{Name: "guest-welcome"})
		if err != nil || result.IsError {
			t.Errorf("the tool guest-welcome of %s answers %+v with the error %v", program, result, err)
		}
	}
}

func TestGoAndRustRefuseTheSameUnclearNameOfACommand(t *testing.T) {
	const beforeTheCause = "reading the commands: "

	for name, test := range map[string]struct{ old, replacement, want string }{
		"three words":               {"  guest list:\n", "  guest list all:\n", `command "guest list all": the name is not one or two words in kebab case`},
		"two spaces":                {"  guest list:\n", "  \"guest  list\":\n", `command "guest  list": the name is not one or two words in kebab case`},
		"a capital letter":          {"  guest list:\n", "  guest List:\n", `command "guest List": the name is not one or two words in kebab case`},
		"the first word alone":      {"  read:\n", "  guest:\n", `command "guest host": the command guest exists too, so host could also be an argument of guest`},
		"the same name with a dash": {"  read:\n", "  guest-list:\n", `command "guest-list": the command guest list gives the same name to its tool`},
		"a reserved first word":     {"  guest list:\n", "  serve list:\n", `command "serve list": the name is reserved, hexagonal-rust adds it to every tool with a server`},
	} {
		t.Run(name, func(t *testing.T) {
			goRoot, rustRoot := partyWithTwoWords(t)
			goprogramtest.Change(t, goRoot, commandsOfTheGoParty, test.old, test.replacement)
			programtest.Change(t, rustRoot, commandsOfTheRustParty, test.old, test.replacement)

			_, inGo := goprogramtest.GenerateCommands(t, goRoot)
			_, inRust := programtest.GenerateCell(t, rustRoot, "driver/cli")

			for language, refused := range map[string]error{"Go": inGo, "Rust": inRust} {
				if refused == nil {
					t.Fatalf("%s accepts the name", language)
				}

				if _, cause, _ := strings.Cut(refused.Error(), beforeTheCause); !strings.Contains(cause, test.want) {
					t.Errorf("%s refuses with\n%v\nwant\n%s", language, refused, test.want)
				}
			}
		})
	}
}
