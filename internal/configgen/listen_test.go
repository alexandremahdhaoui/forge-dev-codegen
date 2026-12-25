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

package configgen_test

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
)

func TestAnAddressOnWhichTheProgramListensCarriesItsProtocolAndEveryLoaderAcceptsTheKey(t *testing.T) {
	for _, protocol := range []string{"TCP", "UDP"} {
		binary, err := configgen.FromOpenAPI([]byte(specOf("gameAddr:\n  type: string\n  x-listen-protocol: "+protocol)), "arena")
		if err != nil {
			t.Fatal(err)
		}

		if got := binary.Config[0].ListenProtocol; got != protocol {
			t.Errorf("the key carries the protocol %q, want %q", got, protocol)
		}

		for _, language := range []string{"go", "python", "rust", "typescript"} {
			if _, err := configgen.Emit(language, "arena", binary); err != nil {
				t.Errorf("the %s loader refuses the key: %v", language, err)
			}
		}
	}
}

func TestAWrongProtocolAndAProtocolOnASettingThatIsNoAddressAreRefusedByName(t *testing.T) {
	const noText = `mapping key "gameAddr": x-listen-protocol needs type: string without enum, without format and without x-secret, an address is a plain text such as 0.0.0.0:7777`

	for name, test := range map[string]struct{ property, want string }{
		"another protocol": {"type: string\nx-listen-protocol: SCTP", `mapping key "gameAddr": x-listen-protocol "SCTP" is no protocol, the protocols are TCP and UDP`},
		"small letters":    {"type: string\nx-listen-protocol: udp", `x-listen-protocol "udp" is no protocol, the protocols are TCP and UDP`},
		"no value":         {"type: string\nx-listen-protocol:", `key "x-listen-protocol" has no value`},
		"a boolean":        {"type: string\nx-listen-protocol: true", `key "x-listen-protocol" holds a boolean, it takes a text`},
		"a number":         {"type: integer\ndefault: 7777\nx-listen-protocol: UDP", noText},
		"a list":           {"type: array\nitems:\n  type: string\ndefault: []\nx-listen-protocol: UDP", noText},
		"a duration":       {"type: string\nformat: duration\ndefault: 1s\nx-listen-protocol: UDP", noText},
		"an enum":          {"type: string\nenum:\n  - a\ndefault: a\nx-listen-protocol: UDP", noText},
		"a config file":    {"type: string\nformat: config-file\nx-listen-protocol: UDP", noText},
		"a secret":         {"type: string\nx-secret: true\nx-listen-protocol: UDP", noText},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := configgen.FromOpenAPI([]byte(specOf("gameAddr:\n"+indent(test.property, 2))), "arena")
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got %v, want %s", err, test.want)
			}
		})
	}
}
