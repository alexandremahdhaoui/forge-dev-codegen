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

package clirust_test

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const warningOfTheInjection = "memo: a test can make the ports of this program fail, because MEMO_INJECT_ERRORS is true\n"

func wish(id string, rules ...string) string {
	return `{"id": "` + id + `", "rules": [` + strings.Join(rules, ", ") + `]}`
}

func post(t *testing.T, address, id, wish string) (int, string) {
	t.Helper()

	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+address+"/memos", strings.NewReader(`{"id": "`+id+`", "text": "tea"}`))
	if err != nil {
		t.Fatal(err)
	}

	request.Header.Set("Content-Type", "application/json")

	if wish != "" {
		request.Header.Set("forge-injection", wish)
	}

	answer, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = answer.Body.Close() }()

	body, err := io.ReadAll(answer.Body)
	if err != nil {
		t.Fatal(err)
	}

	return answer.StatusCode, string(body)
}

func newFile(t *testing.T) *os.File {
	t.Helper()

	file, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = file.Close() })

	return file
}

func contentOf(t *testing.T, file *os.File) string {
	t.Helper()

	content, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}

	return string(content)
}

func TestAWishMakesExactlyItsOwnCallFail(t *testing.T) {
	const failure = `{"port": "MemoStore.put", "error": "failure", "when": "beforeCall", "calls": "every"}`

	m := buildMemo(t).inNewHome(t)
	withoutSwitch, withSwitch := newFile(t), newFile(t)
	m.stderr = withoutSwitch

	if code, body := post(t, m.serve(t), "a", wish("off", failure)); code != http.StatusCreated {
		t.Errorf("a program without the switch answers a wish with %d %s", code, body)
	}

	if got := programtest.BodiesOf(t, programtest.CompleteLines(contentOf(t, withoutSwitch))); got != "" {
		t.Errorf("a program without the switch prints %q", got)
	}

	m.env = []string{"MEMO_INJECT_ERRORS=true"}
	m.stderr = withSwitch
	address := m.serve(t)

	if got := programtest.BodiesOf(t, programtest.CompleteLines(contentOf(t, withSwitch))); got != warningOfTheInjection {
		t.Errorf("a program with the switch prints %q", got)
	}

	codes := func(count int, wish string) string {
		got := []string{}

		for range count {
			code, _ := post(t, address, "a", wish)
			got = append(got, fmt.Sprint(code))
		}

		return strings.Join(got, " ")
	}

	random := `{"port": "MemoStore.put", "error": "failure", "when": "beforeCall", "calls": {"rate": 0.5, "seed": 7}}`
	first, again := codes(16, wish("first", random)), codes(16, wish("again", random))

	if first != again || !strings.Contains(first, "500") || !strings.Contains(first, "201") {
		t.Errorf("a rate with one seed gives\n%s\n%s", first, again)
	}

	for want, sent := range map[string]string{
		"201 201 201": "",
		"500 500 500": wish("every", failure),
		"500 500 201": wish("twice", `{"port": "MemoStore.put", "error": "failure", "when": "beforeCall", "calls": {"first": 2}}`),
	} {
		if got := codes(3, sent); got != want {
			t.Errorf("%s gives %s, want %s", sent, got, want)
		}
	}

	started := time.Now()

	if code, body := post(t, address, "a", wish("slow", `{"port": "MemoStore.put", "delay": "400ms", "calls": "every"}`)); code != http.StatusCreated || time.Since(started) < 400*time.Millisecond {
		t.Errorf("a slow port answers %d %s after %s", code, body, time.Since(started))
	}

	lost := wish("lost", `{"port": "MemoStore.put", "error": "failure", "when": "afterCall", "calls": "every"}`)
	if code, body := post(t, address, "today", lost); code != http.StatusInternalServerError || strings.Contains(body, "lost") {
		t.Errorf("a lost answer gives %d %s", code, body)
	}

	m.env = nil
	m.run(t, "", "show").check(t, 1, "", "memo: no memo has the title \"today\"\n")

	if code, body := post(t, address, "today", ""); code != http.StatusCreated {
		t.Errorf("the same request after the lost answer gives %d %s", code, body)
	}

	m.run(t, "", "show").check(t, 0, "tea\n", "")

	var group sync.WaitGroup

	for number := range 80 {
		sent, want := "", http.StatusCreated
		if number%2 == 0 {
			sent, want = wish(fmt.Sprint("parallel ", number), failure), http.StatusInternalServerError
		}

		group.Go(func() {
			if code, body := post(t, address, fmt.Sprint(number), sent); code != want {
				t.Errorf("the request %d with the wish %q gives %d %s", number, sent, code, body)
			}
		})
	}

	group.Wait()
}

func TestAWishThatCannotComeTrueIsRefusedByName(t *testing.T) {
	m := buildMemo(t).inNewHome(t)
	m.env = []string{"MEMO_INJECT_ERRORS=true"}
	address := m.serve(t)

	for sent, want := range map[string]string{
		"tea":          "expected ident at line 1",
		wish("a"):      "the injection needs an id and at least one rule",
		wish("", "{}"): "missing field `port`",
		wish("a", `{"port": "MemoStore.save", "error": "failure", "when": "beforeCall", "calls": "every"}`): `this program has no call \"MemoStore.save\", the calls are MemoStore.put, MemoStore.get, MemoStore.delete`,
		wish("a", `{"port": "MemoStore.put", "error": "missing", "when": "beforeCall", "calls": "every"}`):  `the call MemoStore.put has no error \"missing\", its errors are failure`,
		wish("a", `{"port": "MemoStore.put", "error": "failure", "calls": "every"}`):                        "the rule of MemoStore.put has an error and no when, write beforeCall or afterCall",
		wish("a", `{"port": "MemoStore.put", "delay": "1s", "when": "afterCall", "calls": "every"}`):        "the rule of MemoStore.put has the key when and no error",
		wish("a", `{"port": "MemoStore.put", "calls": "every"}`):                                            "the rule of MemoStore.put has no error and no delay",
		wish("a", `{"port": "MemoStore.put", "error": "failure", "when": "beforeCall"}`):                    "missing field `calls`",
		wish("a", `{"port": "MemoStore.put", "error": "failure", "when": "now", "calls": "every"}`):         "unknown variant `now`, expected `beforeCall` or `afterCall`",
		wish("a", `{"port": "MemoStore.put", "delay": "1s", "calls": "once"}`):                              "calls is the word every, or holds the number first, or holds the numbers rate and seed",
		wish("a", `{"port": "MemoStore.put", "delay": "1s", "calls": {"rate": 0.5}}`):                       "calls is the word every, or holds the number first, or holds the numbers rate and seed",
		wish("a", `{"port": "MemoStore.put", "delay": "1s", "calls": {"first": 1, "seed": 1}}`):             "calls is the word every, or holds the number first, or holds the numbers rate and seed",
		wish("a", `{"port": "MemoStore.put", "delay": "1s", "calls": {"first": 0}}`):                        "the rule of MemoStore.put has first 0, so the rule never applies",
		wish("a", `{"port": "MemoStore.put", "delay": "1s", "calls": {"rate": 1.5, "seed": 1}}`):            "the rule of MemoStore.put has the rate 1.5, a rate is more than 0 and at most 1",
		wish("a", `{"port": "MemoStore.put", "delay": "1", "calls": "every"}`):                              `the delay \"1\" is no time, write a whole number with ms or s, for example 400ms`,
		wish("a", `{"port": "MemoStore.put", "delay": "0s", "calls": "every"}`):                             `the delay \"0s\" is no time`,
		wish("a", `{"port": "MemoStore.put", "delay": "1s", "calls": "every", "times": 1}`):                 "unknown field `times`",
	} {
		if code, body := post(t, address, "a", sent); code != http.StatusBadRequest || !strings.HasPrefix(body, `{"detail":"reading the injection: `) || !strings.HasSuffix(body, `","status":400,"title":"Request not valid","type":"/errors/requestNotValid"}`) || !strings.Contains(body, want) {
			t.Errorf("%s gives %d %s\nwant %s", sent, code, body, want)
		}
	}

	m.run(t, "", "show").check(t, 1, "", warningOfTheInjection+"memo: no memo has the title \"today\"\n")
}

func TestTwoRequestsOnOneThreadKeepTheirOwnWishes(t *testing.T) {
	const want = `Pending, after it None
Pending, after it None
Ready((Some("tea"), Some("tea"))), after it None
Ready((Some("bread"), Some("bread"))), after it None
panic true, after it None
`

	out, err := exec.CommandContext(t.Context(), filepath.Join(programsOfMemo(t), "examples", "two_requests")).Output()
	if err != nil || string(out) != want {
		t.Errorf("the two requests give %v\n%s\nwant\n%s", err, out, want)
	}
}

func TestAWishReachesACommandThroughItsVariable(t *testing.T) {
	m := buildMemo(t).inNewHome(t)

	if code, body := post(t, m.serve(t), "today", ""); code != http.StatusCreated {
		t.Fatalf("storing the memo gives %d %s", code, body)
	}

	failure := "FORGE_INJECTION=" + wish("bread", `{"port": "MemoStore.get", "error": "failure", "when": "beforeCall", "calls": "every"}`)

	m.env = []string{failure}
	m.run(t, "", "show").check(t, 0, "tea\n", "")

	m.env = []string{"MEMO_INJECT_ERRORS=true"}
	m.run(t, "", "show").check(t, 0, "tea\n", warningOfTheInjection)

	m.env = []string{"MEMO_INJECT_ERRORS=true", failure}
	m.run(t, "", "show").check(t, 1, "", warningOfTheInjection+`memo: getting memo "today": the test "bread" injects this error into MemoStore.get`+"\n")

	m.env = []string{"MEMO_INJECT_ERRORS=true", "FORGE_INJECTION=" + wish("bread", `{"port": "Clock.now", "delay": "1s", "calls": "every"}`)}

	if got := m.run(t, "", "show"); got.code != 1 || got.out != "" || !strings.Contains(got.err, `memo: reading the variable FORGE_INJECTION: reading the injection: this program has no call "Clock.now", the calls are MemoStore.put`) {
		t.Errorf("an unknown port gives %+v", got)
	}
}
