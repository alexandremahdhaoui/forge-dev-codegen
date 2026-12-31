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
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const everyWord = "    disableFlagParsing: true\n"

func hotelThatHandsWordsOn(t *testing.T, name, more string) (goRoot, rustRoot string) {
	t.Helper()

	commands := goprogramtest.Read(t, hotel, "cli.yaml")
	before, behind, _ := strings.Cut(commands, "  rooms:\n")
	_, behind, _ = strings.Cut(behind, "\n  stay:\n")
	commands = before + "  " + name + ":\n    description: Print each word\n    arguments:\n      - texts\n    calls: Staff.listRooms\n" + more + "  stay:\n" + behind

	goRoot, rustRoot = goprogramtest.Copy(t, hotel+"/go"), programtest.Copy(t, hotel+"/rust")

	for root, file := range map[string]string{goRoot: "internal/driver/clidriver/cli.yaml", rustRoot: "src/driver/cli/cli.yaml"} {
		goprogramtest.Write(t, root, file, commands)

		for _, shared := range []string{"controllers.yaml", "wiring.yaml"} {
			goprogramtest.Write(t, root, shared, goprogramtest.Read(t, hotel, shared))
		}
	}

	return goRoot, rustRoot
}

func TestACommandHandsEveryWordOnWithoutReadingIt(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"rooms", "hotel rooms"} {
		t.Run(name, func(t *testing.T) {
			goRoot, rustRoot := hotelThatHandsWordsOn(t, name, everyWord+"    print: \"{number}\"\n")
			both := buildBoth(t, "hotel", goRoot, rustRoot)

			for _, words := range [][]string{
				{},
				{"apply", "--config", "x", "--config-file=y"},
				{"--help"},
				{"-h", "-o", "json", "--output=yaml"},
				{"--", "a", "--", "-b"},
				{"--mcp", "--version", "-V", "-"},
				{"rooms", "stay", "a,b", "a=b", "--=", "---", "🍋"},
			} {
				want := answer{}
				if len(words) > 0 {
					want.out = strings.Join(words, "\n") + "\n"
				}

				if got := both.check(t, append(strings.Fields(name), words...)...); got != want {
					t.Errorf("%q gives %+v, want %+v", words, got, want)
				}
			}

			both.check(t, append(strings.Fields(name), "a", "")...)
			both.check(t, append(strings.Fields(name), "a", "\xff")...)

			for flag, want := range map[string]answer{
				"--config-file=missing": {err: `reading config file "missing"`, code: 1},
				"--output=json":         {err: "--output", code: 2},
			} {
				for _, program := range []string{both.inGo, both.inRust} {
					words := append(append([]string{flag}, strings.Fields(name)...), "--config-file=b")

					got := both.run(t, program, words)
					if got.out != "" || got.code != want.code || !strings.Contains(got.err, want.err) {
						t.Errorf("%q gives %+v, want %+v", words, got, want)
					}
				}
			}
		})
	}
}

func TestACommandThatHandsEveryWordOnTakesOnlyOneListOfWords(t *testing.T) {
	const beforeTheCause = "reading the commands: "

	for name, test := range map[string]struct{ more, want string }{
		"false":               {"    disableFlagParsing: false\n    print: \"{number}\"\n", `key "disableFlagParsing" is false, a missing key means the same, so remove it`},
		"the flag of formats": {everyWord + "    formatting:\n      default: json\n      formats:\n        - json\n", "it carries disableFlagParsing, and formatting adds the flag --output, keep one of them"},
		"a parameter":         {everyWord + "    parameters:\n      - texts\n    print: \"{number}\"\n", "it carries disableFlagParsing, so arguments holds one list of texts and parameters is empty, because no flag reaches the command"},
	} {
		t.Run(name, func(t *testing.T) {
			goRoot, rustRoot := hotelThatHandsWordsOn(t, "rooms", test.more)

			_, inGo := goprogramtest.GenerateCommands(t, goRoot)
			_, inRust := programtest.GenerateCell(t, rustRoot, "driver/cli")

			for language, refused := range map[string]error{"Go": inGo, "Rust": inRust} {
				if refused == nil {
					t.Fatalf("%s accepts the command", language)
				}

				if _, cause, _ := strings.Cut(refused.Error(), beforeTheCause); !strings.Contains(cause, test.want) {
					t.Errorf("%s refuses with\n%v\nwant\n%s", language, refused, test.want)
				}
			}
		})
	}
}
