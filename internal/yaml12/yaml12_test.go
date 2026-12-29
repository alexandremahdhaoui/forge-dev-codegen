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

package yaml12_test

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
)

func TestAWordOfYAML11StaysAText(t *testing.T) {
	for _, word := range []string{
		"y", "Y", "n", "N", "yes", "Yes", "YES", "no", "No", "NO", "on", "On", "ON", "off", "Off", "OFF",
		"1_000", "0b11", "-0o14", "0o18", "1:30", "2026-12-29", "2026-12-29T10:00:00Z", "tRUE", "=",
	} {
		for document, want := range map[string]string{
			"held: " + word + "\n":      `{"held":"` + word + `"}`,
			word + ": 5\n":              `{"` + word + `":5}`,
			"? " + word + "\n: 5\n":     `{"` + word + `":5}`,
			"- " + word + "\n- true\n":  `["` + word + `",true]`,
			"[" + word + ", 5]\n":       `["` + word + `",5]`,
			"{" + word + ": 5}\n":       `{"` + word + `":5}`,
			"a: &a " + word + "\nb: *a": `{"a":"` + word + `","b":"` + word + `"}`,
		} {
			requireJSON(t, document, want)
		}
	}
}

func TestAKeyIsAlwaysAText(t *testing.T) {
	requireJSON(t, ".inf: 5\n", `{".inf":5}`)

	for key, value := range map[string]string{
		"true": "true", "False": "false", "null": "null", "~": "null", "5": "5", "012": "12", "0o14": "12", "0x1F": "31", "1.50": "1.5",
	} {
		requireJSON(t, key+": 5\n", `{"`+key+`":5}`)
		requireJSON(t, "- &a "+key+"\n- {*a : 5}\n", `[`+value+`,{"`+key+`":5}]`)
		requireJSON(t, "b: {&a "+key+": 5}\nc: *a\n", `{"b":{"`+key+`":5},"c":`+value+`}`)
	}
}

func TestAValueWithoutQuotesHasTheTypeOfYAML12(t *testing.T) {
	for value, want := range map[string]string{
		"true": "true", "True": "true", "TRUE": "true", "false": "false", "False": "false", "FALSE": "false",
		"null": "null", "Null": "null", "NULL": "null", "~": "null", "": "null",
		"0": "0", "12": "12", "-12": "-12", "+12": "12", "012": "12", "-007": "-7", "0o14": "12", "0x1F": "31", "0xff": "255",
		"9223372036854775807": "9223372036854775807", "18446744073709551615": "18446744073709551615",
		"1.5": "1.5", "-.5": "-0.5", "5.": "5", "1e3": "1000", "1.0": "1", "012.5": "12.5",
		"100000000000000000000": "100000000000000000000",
	} {
		requireJSON(t, "held: "+value+"\n", `{"held":`+want+`}`)
	}
}

func TestAValueInQuotesStaysAText(t *testing.T) {
	for _, value := range []string{"y", "true", "null", "012", "1.5", "~", ""} {
		requireJSON(t, "held: \""+value+"\"\n", `{"held":"`+value+`"}`)
		requireJSON(t, "held: '"+value+"'\n", `{"held":"`+value+`"}`)
		requireJSON(t, "held: !!str "+value+"\n", `{"held":"`+value+`"}`)
	}

	requireJSON(t, "held: |\n  y\n", `{"held":"y\n"}`)
	requireJSON(t, "held: >-\n  012\n", `{"held":"012"}`)
}

func TestADocumentThatIsNoJSONIsRefusedWithItsLine(t *testing.T) {
	for document, want := range map[string]string{
		"a: 5\ny: 1\ny: 2\n":     "line 3: mapping key \"y\" already defined at line 2",
		"a: 5\n5: 1\n\"5\": 2\n": "line 3: mapping key \"5\" already defined at line 2",
		"a: 5\n[b]: 1\n":         "line 2: a key is a text, and this key is a list or a map",
		"a: 5\nb: .inf\n":        "line 2: .inf does not fit into JSON, write a smaller number or add quotes",
		"a: 5\nb: [.NaN]\n":      "line 2: .NaN does not fit into JSON, write a smaller number or add quotes",
		"a: 5\nb: -1e400\n":      "line 2: -1e400 does not fit into JSON, write a smaller number or add quotes",
		"a: 5\nb: !!float 1e400": "line 2: 1e400 does not fit into JSON, write a smaller number or add quotes",
		"a: [5\n":                "line 1",
	} {
		_, err := yaml12.ToJSON([]byte(document))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: want %q, got %v", document, want, err)
		}
	}
}

func TestAnEmptyDocumentIsNull(t *testing.T) {
	for _, document := range []string{"", "\n", "# nothing\n", "---\n"} {
		requireJSON(t, document, "null")
	}
}

func TestAMergeKeyStillAddsTheEntriesOfAnotherMap(t *testing.T) {
	requireJSON(t, "a: &a\n  y: 5\n  x: 1\nb:\n  <<: *a\n  x: 2\n", `{"a":{"x":1,"y":5},"b":{"x":2,"y":5}}`)
}

func TestDecodeFillsAStructAndDecodeStrictRefusesAnUnknownKey(t *testing.T) {
	var held struct {
		Y    int      `json:"y"`
		List []string `json:"list"`
	}

	document := []byte("y: 5\nlist:\n  - on\n  - no\nother: 1\n")

	if err := yaml12.Decode(document, &held); err != nil {
		t.Fatal(err)
	}

	if held.Y != 5 || strings.Join(held.List, " ") != "on no" {
		t.Errorf("got %+v", held)
	}

	if err := yaml12.DecodeStrict(document, &held); err == nil || !strings.Contains(err.Error(), `unknown field "other"`) {
		t.Errorf("want a refusal of the key other, got %v", err)
	}
}

func requireJSON(t *testing.T, document, want string) {
	t.Helper()

	got, err := yaml12.ToJSON([]byte(document))
	if err != nil {
		t.Errorf("%q: %v", document, err)

		return
	}

	if string(got) != want {
		t.Errorf("%q: want %s, got %s", document, want, got)
	}
}
