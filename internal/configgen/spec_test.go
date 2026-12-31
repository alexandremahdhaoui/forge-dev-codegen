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
	"reflect"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
)

func specOf(properties string) string {
	return "components:\n  schemas:\n    Spec:\n      type: object\n      properties:\n" + indent(properties, 8)
}

func indent(text string, by int) string {
	var b strings.Builder

	for _, line := range strings.Split(strings.Trim(text, "\n"), "\n") {
		b.WriteString(strings.Repeat(" ", by) + line + "\n")
	}

	return b.String()
}

func keysOf(t *testing.T, spec, binary string) map[string]configgen.Key {
	t.Helper()

	b, err := configgen.FromOpenAPI([]byte(spec), binary)
	if err != nil {
		t.Fatalf("FromOpenAPI: %v", err)
	}

	keys := map[string]configgen.Key{}
	for _, k := range b.Config {
		keys[k.Name] = k
	}

	return keys
}

func refusalOf(t *testing.T, spec string) string {
	t.Helper()

	_, err := configgen.FromOpenAPI([]byte(spec), "demo")
	if err == nil {
		t.Fatalf("the spec was accepted\n%s", spec)
	}

	return err.Error()
}

func TestEveryPropertyOfTheSpecSchemaBecomesOneTypedKey(t *testing.T) {
	keys := keysOf(t, specOf(`
count:
  type: integer
  default: 2
greeting:
  type: string
  default: hello
  description: The greeting.
shutdownTimeout:
  type: string
  format: duration
  default: 1500ms
token:
  type: string
  description: The required value.
verbose:
  type: boolean
  default: false
`)+tokenIsRequired, "demo-cli")

	want := map[string]configgen.Key{
		"count":           {Name: "count", Type: configgen.TypeInt, Flag: "count", Env: "DEMO_CLI_COUNT", Default: "2"},
		"greeting":        {Name: "greeting", Type: configgen.TypeString, Flag: "greeting", Env: "DEMO_CLI_GREETING", Default: "hello", Doc: "The greeting.", Help: "The greeting."},
		"shutdownTimeout": {Name: "shutdownTimeout", Type: configgen.TypeDuration, Flag: "shutdown-timeout", Env: "DEMO_CLI_SHUTDOWN_TIMEOUT", Default: "1500ms"},
		"token":           {Name: "token", Type: configgen.TypeString, Flag: "token", Env: "DEMO_CLI_TOKEN", Doc: "The required value.", Help: "The required value.", Required: true},
		"verbose":         {Name: "verbose", Type: configgen.TypeBool, Flag: "verbose", Env: "DEMO_CLI_VERBOSE", Default: "false"},
	}

	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("got  %+v\nwant %+v", keys, want)
	}
}

func TestAnExplicitEnvAndFlagOverrideTheDerivedNames(t *testing.T) {
	keys := keysOf(t, specOf(`
addr:
  type: string
  x-env: ADDR
  x-flag: listen
shutdown_timeout:
  type: string
  format: duration
  default: 5s
  x-env: SHUTDOWN
`), "demo-server")

	if k := keys["shutdown_timeout"]; k.Env != "SHUTDOWN" || k.Flag != "shutdown-timeout" {
		t.Errorf("x-env must override while the flag stays derived: %+v", k)
	}

	if k := keys["addr"]; k.Env != "ADDR" || k.Flag != "listen" {
		t.Errorf("both overrides must hold: %+v", k)
	}
}

func TestAWordOfYAML11IsAKeyAnEnumAndADefault(t *testing.T) {
	keys := keysOf(t, specOf(`
y:
  type: string
  enum:
    - yes
    - no
    - off
  default: off
mode:
  type: string
  default: 0b11
days:
  type: array
  items:
    type: string
  default:
    - on
    - 2026-12-29
`), "demo")

	if k := keys["y"]; k.Default != "off" || !reflect.DeepEqual(k.Values, []string{"yes", "no", "off"}) {
		t.Errorf("the key y is %+v", k)
	}

	if k := keys["mode"]; k.Default != "0b11" {
		t.Errorf("the key mode is %+v", k)
	}

	if k := keys["days"]; !reflect.DeepEqual(k.DefaultList, []string{"on", "2026-12-29"}) {
		t.Errorf("the key days is %+v", k)
	}
}

func TestASpecTheGeneratorCannotEmitIsRefusedByName(t *testing.T) {
	for _, tc := range []struct {
		name string
		spec string
		want string
	}{
		{
			"no Spec schema",
			"components:\n  schemas:\n    Other:\n      type: object\n",
			"looking up components.schemas.Spec: no Spec schema, nothing decides the config keys",
		},
		{
			"a type with no config form",
			specOf("blob:\n  type: number"),
			`mapping key "blob": type "number" is not a config type`,
		},
		{
			"a typed key with no value",
			specOf("count:\n  type: integer"),
			`mapping key "count": a key of type int needs required: true or a default`,
		},
		{
			"a waiting key that is also required",
			specOf(waitingKey) + "      required:\n        - path\n",
			`mapping key "path": it sits in required and carries x-required-when, a key is required always or only when a choice picks it`,
		},
		{
			"a waiting key on an unknown choice",
			specOf(strings.Replace(waitingKey, "key: store", "key: backend", 1)),
			`mapping key "path": x-required-when names "backend", which the Spec schema does not declare`,
		},
		{
			"a waiting key on a choice that waits",
			specOf(strings.Replace(waitingKey, "default: sqlite", "default: sqlite\n  x-required-when:\n    key: path\n    equals: memory", 1)),
			`mapping key "path": x-required-when names "store", which itself carries x-required-when, a choice resolves before every key that waits on it`,
		},
		{
			"a waiting key on a choice that is no string",
			specOf(strings.Replace(waitingKey, "default: sqlite", "format: duration\n  default: 5s", 1)),
			`mapping key "path": x-required-when names "store", which is a duration key, a choice is a string`,
		},
		{
			"a waiting key on an empty value",
			specOf(strings.Replace(waitingKey, "equals: sqlite", `equals: ""`, 1)),
			`mapping key "path": reading x-required-when: key "equals" has no value`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := refusalOf(t, tc.spec); !strings.Contains(got, tc.want) {
				t.Fatalf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

const (
	tokenIsRequired = "      required:\n        - token\n"
	waitingKey      = `
path:
  type: string
  x-required-when:
    key: store
    equals: sqlite
store:
  type: string
  default: sqlite
`
)
