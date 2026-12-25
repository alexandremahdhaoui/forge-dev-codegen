// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package caserun

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	document "gopkg.in/yaml.v3"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/apidocument"
)

const aUUID = "0b0f4b3e-1c1d-4f7e-9a51-5f1c9a1f2e3d"

func TestATextWithMarksReturnsTheNamedValues(t *testing.T) {
	known := values{"ADDR": "127.0.0.1:80", "dot": "a.c"}

	for name, test := range map[string]struct {
		want, got string
		returned  values
	}{
		"the same text":                  {"a (b)\n", "a (b)\n", values{}},
		"a known value":                  {"to {ADDR}\n", "to 127.0.0.1:80\n", values{}},
		"a known value is no pattern":    {"{dot}", "abc", nil},
		"a name that nobody knows":       {"{other}", "{other}", values{}},
		"a uuid with a name":             {"id <uuid:id>\n", "id " + aUUID + "\n", values{"id": aUUID}},
		"a text that is no uuid":         {"id <uuid:id>\n", "id 5\n", nil},
		"a number with a name":           {"<number:n> notes", "-1.5 notes", values{"n": json.Number("-1.5")}},
		"any text ends with the line":    {"<any:first>\nb\n", "a\nb\n", values{"first": "a"}},
		"any text holds no line":         {"<any>", "a\nb", nil},
		"two marks beside a word":        {"<any:a> of <any:b>", "1 of 2", values{"a": "1", "b": "2"}},
		"more text than the case names":  {"a", "a\n", nil},
		"a dot of the case is no letter": {"a.c", "abc", nil},
	} {
		t.Run(name, func(t *testing.T) {
			if returned, _ := known.match(test.want, test.got); !reflect.DeepEqual(returned, test.returned) {
				t.Fatalf("got %v, want %v", returned, test.returned)
			}
		})
	}
}

func TestAnInputKeepsTheTypeOfItsValue(t *testing.T) {
	known := values{"count": json.Number("9007199254740993"), "name": "ann"}
	got := known.filled(map[string]any{"a": "{count}", "b": "{count} notes", "c": []any{"{name}", json.Number("1")}, "d": "{other}"})

	want := `{"a":9007199254740993,"b":"9007199254740993 notes","c":["ann",1],"d":"{other}"}`
	if shownJSON(got) != want {
		t.Fatalf("got  %s\nwant %s", shownJSON(got), want)
	}
}

func expectedBody(t *testing.T, text string) *document.Node {
	t.Helper()

	var root document.Node
	if err := document.Unmarshal([]byte(text), &root); err != nil {
		t.Fatal(err)
	}

	return root.Content[0]
}

func comparedWith(t *testing.T, want, got string) (values, string) {
	t.Helper()

	decoder := json.NewDecoder(strings.NewReader(got))
	decoder.UseNumber()

	var held any
	if err := decoder.Decode(&held); err != nil {
		t.Fatal(err)
	}

	b := body{known: values{"id": "a5", "count": json.Number("5")}, returned: values{}}
	b.compare("body", expectedBody(t, want), held, apidocument.Schema{})

	return b.returned, strings.Join(b.differences, "\n")
}

func TestABodyComparesOnlyTheNamedFieldsAndKeepsTheirTypes(t *testing.T) {
	const answer = `{"big":9007199254740993,"count":5.0,"five":5,"half":0.5,"id":"a5","list":[1,"b"],"no":null,"text":"5","yes":true,"deep":{"uuid":"` + aUUID + `"}}`

	returned, differences := comparedWith(t, `big: 9007199254740993
count: "{count}"
five: 5.0
half: 0.50
id: "{id}"
list:
  - <number:first>
  - b
no: null
text: "5"
yes: true
deep:
  uuid: <uuid:deep>
`, answer)

	if want := (values{"first": json.Number("1"), "deep": aUUID}); differences != "" || !reflect.DeepEqual(returned, want) {
		t.Fatalf("the values are %v, the differences\n%s", returned, differences)
	}

	for want, expected := range map[string]string{
		`line 1: body.big is 9007199254740993, the case expects 9007199254740992`: "big: 9007199254740992",
		`line 1: body.text is "5", the case expects 5`:                            "text: 5",
		`line 1: body.half is 0.5, the case expects "0.5"`:                        `half: "0.5"`,
		`line 1: body.yes is true, the case expects "true"`:                       `yes: "true"`,
		`line 1: body.yes is true, the case expects false`:                        "yes: false",
		`line 1: body.id is "a5", the case expects "<uuid>"`:                      "id: <uuid>",
		`line 1: body.text is "5", the case expects "<number>"`:                   "text: <number>",
		`line 1: body.no is null, the case expects "<any>"`:                       "no: <any>",
		`line 1: body.text is "5", the case expects "a5"`:                         `text: "{id}"`,
		`line 2: body.text is "5", the case expects 5`:                            "yes: true\ntext: \"{count}\"",
		"line 1: body.title is missing, the answer holds big, count, deep, five,": "title: a",
		"line 2: body.list holds 2 values, the case expects 1":                    "list:\n  - 1",
		`line 2: body.id is "a5", the case expects a list`:                        "id:\n  - 1",
		`line 2: body.id is "a5", the case expects an object`:                     "id:\n  a: 1",
	} {
		if _, got := comparedWith(t, expected, answer); !strings.HasPrefix(got, want) {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
}
