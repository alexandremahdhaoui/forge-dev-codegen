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

package restrust_test

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restapi"
)

var (
	quoted = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)
	row    = regexp.MustCompile(`(?s)\(\s*"(\w+)",\s*"[^"]*",\s*&\[(.*?)\],\s*&\[(.*?)\],\s*\)`)
)

func textsOf(t *testing.T, list string) []string {
	t.Helper()

	texts := []string{}

	for _, literal := range quoted.FindAllString(strings.ReplaceAll(list, "ID", `"0b7c6a52-94DE-4e0f-9c3b-0123456789ab"`), -1) {
		text, err := strconv.Unquote(literal)
		if err != nil {
			t.Fatal(err)
		}

		texts = append(texts, text)
	}

	return texts
}

func brokenBy(t *testing.T, spec *restapi.Spec, input map[string]any) []string {
	t.Helper()

	held := map[string]json.RawMessage{}

	for name, value := range input {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}

		held[name] = raw
	}

	at := slices.IndexFunc(spec.Operations, func(op restapi.Operation) bool { return op.ID == "putPlayer" })

	return spec.BrokenBounds(spec.Operations[at], held)
}

func TestTheGoCodeAndTheRustCodeJudgeEveryFormatAlike(t *testing.T) {
	spec, err := restapi.Parse([]byte(document(t, "players")))
	if err != nil {
		t.Fatal(err)
	}

	rust, err := os.ReadFile("testdata/players/tests/formats.rs")
	if err != nil {
		t.Fatal(err)
	}

	rows := row.FindAllStringSubmatch(string(rust), -1)
	if len(rows) != 4 {
		t.Fatalf("formats.rs holds %d formats of a text, want 4", len(rows))
	}

	for _, held := range rows {
		property, right, wrong := held[1], textsOf(t, held[2]), textsOf(t, held[3])
		if len(right) == 0 || len(wrong) == 0 {
			t.Fatalf("%s: no texts", property)
		}

		for _, text := range right {
			if broken := brokenBy(t, spec, map[string]any{property: text}); len(broken) > 0 {
				t.Errorf("%s %q breaks %v", property, text, broken)
			}
		}

		for _, text := range wrong {
			if broken := brokenBy(t, spec, map[string]any{property: text}); !slices.Equal(broken, []string{`body property "` + property + `"`}) {
				t.Errorf("%s %q breaks %v", property, text, broken)
			}
		}
	}
}

func TestTheGoCodeNamesTheNumberTheMapAndTheParameterThatBreakARule(t *testing.T) {
	spec, err := restapi.Parse([]byte(document(t, "players")))
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		input map[string]any
		want  []string
	}{
		{map[string]any{"level": 2147483647, "steps": 1, "rank": 9, "score": 0, "page": 0}, []string{}},
		{map[string]any{"level": 2147483648}, []string{`body property "level"`}},
		{map[string]any{"steps": 0}, []string{`body property "steps"`}},
		{map[string]any{"rank": 10}, []string{`body property "rank"`}},
		{map[string]any{"warmth": 60.5, "share": 0, "depth": -7}, []string{}},
		{map[string]any{"warmth": -300}, []string{`body property "warmth"`}},
		{map[string]any{"warmth": 60.51}, []string{`body property "warmth"`}},
		{map[string]any{"share": -0.1, "depth": -0.4}, []string{`body property "depth"`, `body property "share"`}},
		{map[string]any{"page": -1}, []string{`query parameter "page"`}},
		{map[string]any{"visitor": "x"}, []string{`query parameter "visitor"`}},
		{map[string]any{"friends": []any{nil, "x"}}, []string{`body property "friends[]"`}},
		{map[string]any{"badges": map[string]any{"a": "x"}}, []string{`body property "badges.*"`}},
	} {
		if broken := brokenBy(t, spec, tc.input); !slices.Equal(broken, tc.want) {
			t.Errorf("%v breaks %v, want %v", tc.input, broken, tc.want)
		}
	}
}

func TestAFormatOfAParameterInThePathIsChecked(t *testing.T) {
	root := programtest.Copy(t, program)
	programtest.Set(t, root, "api/players.v1.yaml", tag, "type: string\nformat: date")

	files, err := programtest.GenerateCell(t, root, "driver/players")
	if err != nil {
		t.Fatal(err)
	}

	const check = `check_parameter("tag", tag.as_str(), &Shape::Format("the value is not a date like 2026-12-25", is_date)`
	if driver := files["src/driver/players/mod.rs"]; !strings.Contains(driver, check) {
		t.Errorf("the driver never checks the date in the path:\n%s", driver)
	}
}

func TestAClientRefusesAFormatOfAnAnswerThatNoCheckReaches(t *testing.T) {
	for value, want := range map[string]string{
		"type: object\nproperties:\n  id:\n    type: string\n    format: uuid": `operation getPlace: the answer property "owner" declares format` + unnamed,
		"type: string\nallOf:\n  - type: string\n    format: uuid":             `operation getPlace: the answer property "owner" declares format` + beside,
		"type: string\npattern: \"^a$\"":                                       "",
	} {
		root := programtest.Copy(t, program)
		programtest.Set(t, root, "api/places.v1.yaml", schemas+" Place properties owner", value)

		_, err := programtest.GenerateCell(t, root, "adapter/places_client")
		if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%s gives %v, want %q", value, err, want)
		}
	}
}
