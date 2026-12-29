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

const (
	listOfTexts = "\n  type: array\n  items:\n    type: string"
	mapOfTexts  = "\n  type: object\n  additionalProperties:\n    type: string"

	listOfRepositories = "\n  type: array\n  items:\n    type: object\n    required:\n      - address\n      - namespace\n    properties:\n      address:\n        type: string\n      namespace:\n        type: string"
)

func TestAListOfObjectsThatNoLoaderCanReadIsRefusedByName(t *testing.T) {
	const (
		file  = "file:\n  type: string\n  format: config-file\n"
		items = file + "all:\n  type: array\n  default: []\n  items:\n    type: object\n"
	)

	for _, tc := range []struct{ name, spec, want string }{
		{"no config file", "all:" + listOfRepositories + "\n  default: []", `mapping key "all": only the config file can set a list of objects, so declare a key with format: config-file`},
		{"an environment variable", file + "all:" + listOfRepositories + "\n  default: []\n  x-env: ALL", `mapping key "all": x-env is not allowed on a list of objects, only the config file can set such a list`},
		{"a flag", file + "all:" + listOfRepositories + "\n  default: []\n  x-flag: all", `mapping key "all": x-flag is not allowed on a list of objects, only the config file can set such a list`},
		{"a default with an entry", file + "all:" + listOfRepositories + "\n  default:\n    - address: a\n      namespace: b", `mapping key "all": the default of a list of objects must be []`},
		{"no default and not required", file + "all:" + listOfRepositories, `mapping key "all": a key of type records needs required: true or a default`},
		{"no properties", items, `mapping key "all": the items have type: object, so they need the key properties`},
		{"a number", items + "    required:\n      - port\n    properties:\n      port:\n        type: integer", `mapping key "all": the property "port" has the type "integer", only type: string is supported in a list of objects`},
		{"an optional property", items + "    properties:\n      address:\n        type: string", `mapping key "all": the property "address" is not in required, optional properties are not supported in a list of objects`},
		{"a required name without a property", items + "    required:\n      - address\n      - adress\n    properties:\n      address:\n        type: string", `mapping key "all": required names "adress", which properties does not declare`},
		{"a name with a dash", items + "    required:\n      - a-b\n    properties:\n      a-b:\n        type: string", `mapping key "all": the property "a-b" needs a name in camel case`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := refusalOf(t, specOf(tc.spec)); !strings.Contains(got, tc.want) {
				t.Fatalf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

func TestASpecKeyThatWouldGenerateNothingIsRefusedByName(t *testing.T) {
	const properties = "unknown key %s, the keys are additionalProperties, default, description, enum, format, items, minLength, type, x-argument-of, x-commands, x-env, x-flag, x-general, x-listen-protocol, x-required-when, x-secret"

	for _, tc := range []struct {
		name string
		spec string
		want string
	}{
		{
			"an unknown key of the Spec schema",
			specOf("addr:\n  type: string") + "      requierd:\n        - addr\n",
			`reading the Spec schema: unknown key "requierd", the keys are properties, required, type`,
		},
		{
			"an unknown key of a property",
			specOf("addr:\n  type: string\n  defualt: x"),
			`mapping key "addr": ` + strings.Replace(properties, "%s", `"defualt"`, 1),
		},
		{
			"an unknown key of a condition",
			specOf(strings.Replace(waitingKey, "equals:", "equal:", 1)),
			`mapping key "path": reading x-required-when: unknown key "equal", the keys are equals, key`,
		},
		{
			"an unknown key of the items",
			specOf("tags:\n  default: []" + listOfTexts + "\n    format: path"),
			`mapping key "tags": reading the entry type: unknown key "format", the keys are type`,
		},
		{
			"a key with no value",
			specOf("addr:\n  type: string\n  default:"),
			`mapping key "addr": key "default" has no value`,
		},
		{
			"a key written twice",
			specOf("addr:\n  type: string\naddr:\n  type: integer\n  default: 1"),
			`parsing the OpenAPI document: `,
		},
		{
			"a required name that is no property",
			specOf("addr:\n  type: string") + "      required:\n        - adr\n",
			`reading the Spec schema: required names "adr", which properties does not declare`,
		},
		{
			"a key with an empty text",
			specOf("addr:\n  type: string\n  format: \"\""),
			`mapping key "addr": key "format" has no value`,
		},
		{
			"an unknown format",
			specOf("addr:\n  type: string\n  format: directory"),
			`mapping key "addr": format "directory" generates nothing, the formats are config-file, duration`,
		},
		{
			"a format on a number",
			specOf("count:\n  type: integer\n  format: int64\n  default: 1"),
			`mapping key "count": format generates nothing on a key of type "integer"`,
		},
		{
			"an enum on a number",
			specOf("count:\n  type: integer\n  enum:\n    - a\n  default: 1"),
			`mapping key "count": enum generates nothing on a key of type "integer"`,
		},
		{
			"an enum on a duration",
			specOf("wait:\n  type: string\n  format: duration\n  enum:\n    - 5s\n  default: 5s"),
			`mapping key "wait": enum and format exclude each other`,
		},
		{
			"items on a string",
			specOf("tags:\n  type: string\n  items:\n    type: string"),
			`mapping key "tags": items generates nothing on a key of type "string"`,
		},
		{
			"additionalProperties on a list",
			specOf("tags:\n  default: []" + listOfTexts + "\n  additionalProperties:\n    type: string"),
			`mapping key "tags": additionalProperties generates nothing on a key of type "array"`,
		},
		{
			"a required key with a default",
			specOf("addr:\n  type: string\n  default: x") + "      required:\n        - addr\n",
			`mapping key "addr": it sits in required and carries a default, a required key never reads its default`,
		},
		{
			"two keys with one environment variable",
			specOf("a:\n  type: string\n  x-env: SAME\nb:\n  type: string\n  x-env: SAME"),
			`mapping key "b": the environment variable SAME already belongs to key "a"`,
		},
		{
			"two keys with one flag",
			specOf("fooBar:\n  type: string\n  x-env: A\nfoo_bar:\n  type: string\n  x-env: B"),
			`mapping key "foo_bar": the flag --foo-bar already belongs to key "fooBar"`,
		},
		{
			"a description of only spaces",
			specOf("addr:\n  type: string\n  description: \" \\n \""),
			`mapping key "addr": key "description" has no value`,
		},
		{
			"a key that says false",
			specOf("addr:\n  type: string\n  x-secret: false"),
			`mapping key "addr": key "x-secret" is false, a missing key means the same, so remove it`,
		},
		{
			"an empty list of commands",
			specOf("addr:\n  type: string\n  x-commands: []"),
			`mapping key "addr": x-commands lists no value`,
		},
		{
			"a boolean where a text belongs",
			specOf("addr:\n  type: string\n  description: true"),
			`mapping key "addr": key "description" holds a boolean, it takes a text, so put it in quotes`,
		},
		{
			"a text where a boolean belongs",
			specOf("addr:\n  type: string\n  x-secret: \"true\""),
			`mapping key "addr": key "x-secret" holds a text, it takes true`,
		},
		{
			"a text where a list belongs",
			specOf("addr:\n  type: string\n  enum: a"),
			`mapping key "addr": key "enum" holds a text, it takes a list`,
		},
		{
			"a number in a list of names",
			specOf("addr:\n  type: string") + "      required:\n        - 1\n",
			`reading the Spec schema: key "required[0]" holds a number, it takes a text, so put it in quotes`,
		},
		{
			"a text where a map belongs",
			specOf("addr: string"),
			`mapping key "addr": it holds a text, it takes a map with the keys additionalProperties, `,
		},
		{
			"a list where the properties belong",
			"components:\n  schemas:\n    Spec:\n      type: object\n      properties:\n        - a\n",
			`reading the Spec schema: key "properties" holds a list, it takes a map`,
		},
		{
			"an environment variable that no shell can set",
			specOf("addr:\n  type: string\n  x-env: 'A B=\"c'"),
			`mapping key "addr": x-env "A B=\"c" is no name of an environment variable, use letters, digits and underscores`,
		},
		{
			"a flag that no command line can hold",
			specOf("addr:\n  type: string\n  x-flag: a=b"),
			`mapping key "addr": x-flag "a=b" is no name of a flag, use letters, digits and dashes`,
		},
		{
			"a shortest length that is not one",
			specOf("addr:\n  type: string\n  minLength: 2"),
			`mapping key "addr": minLength 2 generates nothing, minLength: 1 refuses an empty text`,
		},
		{
			"a shortest length on a list",
			specOf("tags:" + listOfTexts + "\n  default: []\n  minLength: 1"),
			`mapping key "tags": minLength generates nothing on a key of type "array"`,
		},
		{
			"a shortest length on an enum",
			specOf("mode:\n  type: string\n  enum:\n    - a\n  default: a\n  minLength: 1"),
			`mapping key "mode": minLength generates nothing on an enum or a duration`,
		},
		{
			"an empty default that the loader refuses",
			specOf("addr:\n  type: string\n  default: \"\"\n  minLength: 1"),
			`mapping key "addr": default "" is empty and minLength: 1 refuses an empty text`,
		},
		{
			"a config file with a secret path",
			specOf("file:\n  type: string\n  format: config-file\n  x-secret: true\naddr:\n  type: string"),
			`mapping key "file": x-secret needs type: string without enum and without format, a config secret is a text that nobody can guess`,
		},
		{
			"a secret that may be shorter than every other secret",
			specOf("token:\n  type: string\n  minLength: 7\n  x-secret: true"),
			`mapping key "token": minLength 7 is too short, a config secret has at least 8 characters`,
		},
		{
			"a short default of a secret",
			specOf("token:\n  type: string\n  default: open\n  x-secret: true"),
			`mapping key "token": the default is shorter than 8 characters, which the loader refuses for a config secret`,
		},
		{
			"a secret number",
			specOf("pin:\n  type: integer\n  default: 1\n  x-secret: true"),
			`mapping key "pin": x-secret needs type: string without enum and without format`,
		},
		{
			"a secret boolean",
			specOf("debug:\n  type: boolean\n  default: false\n  x-secret: true"),
			`mapping key "debug": x-secret needs type: string without enum and without format`,
		},
		{
			"a secret list",
			specOf("tags:" + listOfTexts + "\n  default: []\n  x-secret: true"),
			`mapping key "tags": x-secret needs type: string without enum and without format`,
		},
		{
			"a secret map",
			specOf("labels:" + mapOfTexts + "\n  default: {}\n  x-secret: true"),
			`mapping key "labels": x-secret needs type: string without enum and without format`,
		},
		{
			"a secret choice among listed values",
			specOf("mode:\n  type: string\n  enum:\n    - fast\n    - slow\n  default: fast\n  x-secret: true"),
			`mapping key "mode": x-secret needs type: string without enum and without format`,
		},
		{
			"a secret duration",
			specOf("delay:\n  type: string\n  format: duration\n  default: 5s\n  x-secret: true"),
			`mapping key "delay": x-secret needs type: string without enum and without format`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := refusalOf(t, tc.spec); !strings.Contains(got, tc.want) {
				t.Fatalf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

func TestAWrongValueInTheSpecIsRefusedByName(t *testing.T) {
	const output = "output:\n  type: string\n  enum:\n    - yaml\n    - "

	for _, tc := range []struct {
		name string
		spec string
		want string
	}{
		{"an integer default that is no integer", "count:\n  type: integer\n  default: many", `mapping key "count": default "many" is not an integer`},
		{"an integer default that loses a digit", "count:\n  type: integer\n  default: 9007199254740993", `mapping key "count": default 9007199254740992 can lose a digit, a whole number from 2^53 on needs quotes`},
		{"a negative integer default that loses a digit", "count:\n  type: integer\n  default: -9007199254740993", `mapping key "count": default -9007199254740992 can lose a digit, a whole number from 2^53 on needs quotes`},
		{"a boolean default that is no boolean", "verbose:\n  type: boolean\n  default: maybe", `mapping key "verbose": default "maybe" is not a boolean`},
		{"a string default that YAML reads as a number", "version:\n  type: string\n  default: 1.10", `mapping key "version": default holds 1.1, which is not a string, put it in quotes`},
		{"a duration default with no unit", "wait:\n  type: string\n  format: duration\n  default: \"5\"", `mapping key "wait": default "5" is not one number with a unit among ns, us, ms, s, m, h`},
		{"an enum with no values", "output:\n  type: string\n  enum: []\n  default: a", `mapping key "output": enum lists no value`},
		{"an enum value that is no string", output + "true\n  default: yaml", `mapping key "output": enum holds true, which is not a string, put it in quotes`},
		{"two enum values that differ only in case", output + "YAML\n  default: yaml", `mapping key "output": enum values "yaml" and "YAML" are equal, letter case is ignored`},
		{"an enum default outside the enum", output + "json\n  default: xml", `mapping key "output": default "xml" is not one of yaml, json`},
		{"an enum with no value to start from", output + "json", `mapping key "output": a key of type enum needs required: true or a default`},
		{"a list with no items", "tags:\n  type: array\n  default: []", `mapping key "tags": a list needs the key items with type: string below`},
		{"a list of numbers", "tags:\n  type: array\n  default: []\n  items:\n    type: integer", `mapping key "tags": a list holds strings only, its items have the type "integer"`},
		{"a list with no value to start from", "tags:" + listOfTexts, `mapping key "tags": a key of type list needs required: true or a default`},
		{"a list default that is no list", "tags:" + listOfTexts + "\n  default: a", `mapping key "tags": default a is not a list`},
		{"a list default that holds a number", "tags:" + listOfTexts + "\n  default:\n    - 1.10", `mapping key "tags": default holds 1.1, which is not a string, put it in quotes`},
		{"a map with no entry type", "labels:\n  type: object\n  default: {}", `mapping key "labels": a map needs the key additionalProperties with type: string below`},
		{"a map of numbers", "labels:\n  type: object\n  default: {}\n  additionalProperties:\n    type: integer", `mapping key "labels": a map holds strings only, its entries have the type "integer"`},
		{"a map default that is no map", "labels:" + mapOfTexts + "\n  default:\n    - a", `mapping key "labels": default [a] is not a map`},
		{"a map default that holds a number", "labels:" + mapOfTexts + "\n  default:\n    a: 1", `mapping key "labels": default holds 1, which is not a string, put it in quotes`},
		{"a default that names an unknown key", "path:\n  type: string\n  default: \"{home}/x\"", `mapping key "path": default "{home}/x" names "home", which the Spec schema does not declare`},
		{"a default that names a number", "count:\n  type: integer\n  default: 1\npath:\n  type: string\n  default: \"{count}/x\"", `mapping key "path": default "{count}/x" names "count", which is a key of type int, a default names string keys only`},
		{"a list default that names a key", "home:\n  type: string\ntags:" + listOfTexts + "\n  default:\n    - \"{home}/x\"", `mapping key "tags": default "{home}/x" names a key, only the default of a string key can do so`},
		{"two defaults that name each other", "a:\n  type: string\n  default: \"{b}\"\nb:\n  type: string\n  default: \"{a}\"", `ordering the keys: a needs b needs a`},
		{"a choice whose default names the key that waits on it", "a:\n  type: string\n  default: \"{b}\"\nb:\n  type: string\n  x-required-when:\n    key: a\n    equals: x", `ordering the keys: a needs b needs a`},
		{"a condition on a value that the enum does not hold", "path:\n  type: string\n  x-required-when:\n    key: store\n    equals: disk\nstore:\n  type: string\n  enum:\n    - memory\n  default: memory", `mapping key "path": x-required-when waits for "disk", the values of store are memory`},
		{"two config files", "a:\n  type: string\n  format: config-file\nb:\n  type: string\n  format: config-file\nc:\n  type: string", `mapping key "b": format config-file already belongs to key "a", a binary reads one config file`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := refusalOf(t, specOf(tc.spec)); !strings.Contains(got, tc.want) {
				t.Fatalf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

func TestASecondDocumentOfTheSpecIsRefused(t *testing.T) {
	const want = "reading the OpenAPI document: the file holds a second document after ---, one file is one document"
	if got := refusalOf(t, specOf("count:\n  type: integer\n  default: 1\n")+"---\nplant: true\n"); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestAnEnumValueThatGivesNoRustVariantIsRefusedByName(t *testing.T) {
	for values, want := range map[[2]string]string{
		{`"0444"`, "x"}: `key "mode": enum value "0444" gives no Rust variant name`,
		{"self", "x"}:   `key "mode": enum value "self" gives no Rust variant name`,
		{`""`, "x"}:     `key "mode": enum value "" gives no Rust variant name`,
		{"a-b", "a_b"}:  `key "mode": enum values "a-b" and "a_b" both give the Rust variant AB`,
	} {
		mode := "mode:\n  type: string\n  enum:\n    - " + values[0] + "\n    - " + values[1] + "\n  x-env: MODE"

		_, err := emit(t, configgen.LangRust, specOf(mode)+"      required:\n        - mode\n")

		if err == nil || err.Error() != want {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}

func TestAKeyThatGivesNoRustNameIsRefusedByName(t *testing.T) {
	for properties, want := range map[string]string{
		"self:\n  type: string":  `key "self": the name gives no field of a Rust struct`,
		"Super:\n  type: string": `key "Super": the name gives no field of a Rust struct`,
		"crate:\n  type: string": `key "crate": the name gives no field of a Rust struct`,
		"1st:\n  type: string":   `key "1st": the name gives no field of a Rust struct`,
	} {
		_, err := emit(t, configgen.LangRust, specOf(properties))

		if err == nil || err.Error() != want {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}

func TestALanguageWithoutLoadersForCommandsRefusesTheKeysOfCommandsByName(t *testing.T) {
	const general = "addr:\n  type: string\n  x-general: true"

	for _, language := range languages {
		if language == configgen.LangRust || language == configgen.LangGo {
			continue
		}

		for spec, feature := range map[string]string{
			specOf(general): `key "addr" carries x-general`,
			specOf("addr:\n  type: string\n  x-commands:\n    - read") + "      x-commands:\n        - read\n": `the Spec schema names x-commands`,
		} {
			_, err := emit(t, language, spec)

			want := feature + " and the " + language + " emitter has no such rule yet"
			if err == nil || err.Error() != want {
				t.Errorf("got  %v\nwant %s", err, want)
			}
		}
	}
}

func TestTwoKeysWithOneEntryInTheConfigFileAreRefusedInEveryLanguage(t *testing.T) {
	const spec = "a1:\n  type: string\na_1:\n  type: string\n  x-env: B\n  x-flag: b\nfile:\n  type: string\n  format: config-file"

	for _, language := range languages {
		_, err := emit(t, language, specOf(spec))

		if want := `key "a_1": the entry a1 of the config file already belongs to key "a1"`; err == nil || err.Error() != want {
			t.Errorf("%s: got  %v\nwant %s", language, err, want)
		}
	}
}
