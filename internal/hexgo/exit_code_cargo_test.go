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

const (
	goCommands   = "internal/driver/clidriver/cli.yaml"
	rustCommands = "src/driver/cli/cli.yaml"
	callsBadge   = "    calls: Party.badge\n"
	silentLeave  = "  leave:\n    description: End with the number of visits\n    parameters:\n      - crowd\n      - password\n    calls: Party.badge\n    exitCode: \"{visits}\"\n  read:\n"
)

func partyWith(t *testing.T, changes ...string) (goRoot, rustRoot string) {
	t.Helper()

	rustRoot = programtest.Copy(t, partyInRust)
	for at := 0; at < len(changes); at += 2 {
		programtest.Change(t, rustRoot, rustCommands, changes[at], changes[at+1])
	}

	goRoot = goprogramtest.Copy(t, party)
	for inGo, inRust := range map[string]string{"controllers.yaml": "controllers.yaml", "wiring.yaml": "wiring.yaml", goCommands: rustCommands} {
		goprogramtest.Write(t, goRoot, inGo, goprogramtest.Read(t, rustRoot, inRust))
	}

	return goRoot, rustRoot
}

func TestACommandEndsWithTheExitCodeInItsAnswer(t *testing.T) {
	t.Parallel()

	goRoot, rustRoot := partyWith(t,
		callsBadge, callsBadge+"    exitCode: \"{visits}\"\n",
		"    print: \"Welcome {name}\"\n", "    print: \"Welcome {name}\"\n    exitCode: \"{visits}\"\n",
		"  read:\n", silentLeave,
	)
	both := buildBoth(t, "party", goRoot, rustRoot)

	if got := both.check(t, "welcome"); got != (answer{out: "Welcome ada\n", code: 12}) {
		t.Errorf("welcome gives %+v", got)
	}

	for password, want := range map[string]answer{
		"00000000": {},
		"00000001": {code: 1},
		"00000255": {code: 255},
		"00000256": {err: "party: the exit code 256 is not from 0 to 255\n", code: 1},
		"-0000001": {err: "party: the exit code -1 is not from 0 to 255\n", code: 1},
	} {
		both.environment = []string{"PARTY_PASSWORD=" + password}

		if got := both.check(t, "leave"); got != want {
			t.Errorf("leave with %s gives %+v, want %+v", password, got, want)
		}

		shown := both.check(t, "badge", "-o", "json")
		if shown.code != want.code || shown.err != want.err || !strings.Contains(shown.out, `"visits"`) {
			t.Errorf("badge with %s gives %+v, want the exit code %d", password, shown, want.code)
		}
	}
}

func TestAnExitCodeThatNoAnswerHoldsIsRefusedByName(t *testing.T) {
	const beforeTheCause = "reading the commands: "

	for name, test := range map[string]struct{ old, exitCode, want string }{
		"a number":          {callsBadge, `"3"`, `exitCode is "3", write one field of the answer in braces, such as exitCode: "{code}"`},
		"two fields":        {callsBadge, `"{visits}{visits}"`, `exitCode is "{visits}{visits}", write one field of the answer in braces, such as exitCode: "{code}"`},
		"an unknown field":  {callsBadge, `"{code}"`, `exitCode names {code}, the fields of Guest are `},
		"a text":            {callsBadge, `"{name}"`, `exitCode names {name}, and Guest.name is string, an exit code is an integer`},
		"a list of answers": {"    calls: Party.cards\n", `"{person}"`, `it carries exitCode, and Party.cards answers list of Card, only one answer holds one exit code`},
		"a second source":   {callsBadge, "\"{visits}\"\n    exitCodeWhenPrinted: 3", `it carries exitCode and exitCodeWhenPrinted, and a command ends with one of them, keep one`},
	} {
		t.Run(name, func(t *testing.T) {
			goRoot, rustRoot := partyWith(t, test.old, test.old+"    exitCode: "+test.exitCode+"\n")

			_, inGo := goprogramtest.GenerateCommands(t, goRoot)
			_, inRust := programtest.GenerateCell(t, rustRoot, "driver/cli")

			for language, refused := range map[string]error{"Go": inGo, "Rust": inRust} {
				if refused == nil {
					t.Fatalf("%s accepts the exit code", language)
				}

				if _, cause, _ := strings.Cut(refused.Error(), beforeTheCause); !strings.Contains(cause, test.want) {
					t.Errorf("%s refuses with\n%v\nwant\n%s", language, refused, test.want)
				}
			}
		})
	}
}
