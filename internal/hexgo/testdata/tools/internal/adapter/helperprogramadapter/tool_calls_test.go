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

package helperprogramadapter_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"example.org/tools/internal/adapter/helperprogramadapter"
	"example.org/tools/internal/types/toolstypes"
)

const (
	list         = `answer '{"tools":[{"name":"lint"},{"name":"say-hello"},{"name":"forget"}]}'`
	greeting     = `answer '{"protocolVersion":"2025-06-18","capabilities":{},"serverInfo":{"name":"helper","version":"1.2"}}'`
	nothingFound = `answer '{"structuredContent":{"findings":[]},"isError":false}'`

	calling = "calling the tool lint of DIR/helper: "

	script = `#!/bin/sh
[ "$1" = --mcp ] || exit 4
cd "$(dirname "$0")"
echo $$ > process
answer() { printf '{"jsonrpc":"2.0","id":%s,"result":%s}\n' "$id" "$1"; }
refuse() { printf '{"jsonrpc":"2.0","id":%s,"error":{"code":-32602,"message":"%s"}}\n' "$id" "$1"; }
while read -r line; do
  id=$(printf '%.40s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  case "$line" in
    *'"method":"initialize"'*)
      GREETING
      ;;
    *'"method":"notifications/initialized"'*)
      echo said > initialized
      ;;
    *'"method":"tools/call"'*)
      printf '%s' "$line" > question
      CALL
      ;;
    *'"method":"tools/list"'*)
      LIST
      ;;
  esac
done
`
)

type helper struct {
	t         *testing.T
	directory string
	port      helperprogramadapter.HelperProgram
}

func helperThatIs(t *testing.T, content string) *helper {
	t.Helper()

	h := &helper{t: t, directory: t.TempDir()}
	if content != "" {
		h.write(content)
	}

	h.port = h.portWithin(time.Minute)

	return h
}

func (h *helper) portWithin(timeLimit time.Duration) helperprogramadapter.HelperProgram {
	h.t.Helper()

	port, err := helperprogramadapter.NewSystem(h.t.Context(), helperprogramadapter.SystemConfig{Helper: h.path("helper"), TimeLimit: timeLimit})
	if err != nil {
		h.t.Fatal(err)
	}

	return port
}

func helperWith(t *testing.T, greets, calls, lists string) *helper {
	t.Helper()

	return helperThatIs(t, strings.NewReplacer("GREETING", greets, "CALL", calls, "LIST", lists).Replace(script))
}

func helperThatRuns(t *testing.T, calls string) *helper {
	t.Helper()

	return helperWith(t, greeting, calls, list)
}

func (h *helper) path(name string) string { return filepath.Join(h.directory, name) }

func (h *helper) write(content string) {
	h.t.Helper()

	if err := os.WriteFile(h.path("helper"), []byte(content), 0o700); err != nil {
		h.t.Fatal(err)
	}
}

func (h *helper) read(name string) string {
	h.t.Helper()

	content, err := os.ReadFile(h.path(name))
	if err != nil {
		h.t.Fatal(err)
	}

	return string(content)
}

func (h *helper) lint() (toolstypes.LintAnswer, error) {
	return h.port.Lint(h.t.Context(), "a.yaml", nil)
}

func (h *helper) say() (string, error) {
	place := toolstypes.Place{Directory: "home", Levels: []toolstypes.Level{toolstypes.LevelVeryLow}}

	return h.port.SayHello(h.t.Context(), 9007199254740993, place, true, nil)
}

func (h *helper) asks(want string) {
	h.t.Helper()

	var question struct {
		Params json.RawMessage `json:"params"`
	}

	if err := json.Unmarshal([]byte(h.read("question")), &question); err != nil {
		h.t.Fatal(err)
	}

	if got := string(question.Params); got != want {
		h.t.Errorf("the program gets  %s\nand not %s", got, want)
	}
}

func (h *helper) isRunning(file string) bool {
	status, err := os.ReadFile("/proc/" + strings.TrimSpace(h.read(file)) + "/status")

	return err == nil && !strings.Contains(string(status), "State:\tZ")
}

func (h *helper) hasStopped(file string) {
	h.t.Helper()

	for end := time.Now().Add(time.Minute); h.isRunning(file); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			h.t.Fatalf("the process in the file %s still runs", file)
		}
	}
}

func (h *helper) refuses(err error, failure helperprogramadapter.HelperProgramFailure, want string) {
	h.t.Helper()

	var failed *helperprogramadapter.HelperProgramError
	if !errors.As(err, &failed) {
		h.t.Fatalf("got the error %v, and want %s", err, want)
	}

	if got := strings.ReplaceAll(err.Error(), h.directory, "DIR"); failed.Failure != failure || got != want {
		h.t.Errorf("got  %s: %s\nwant %s: %s", failed.Failure, got, failure, want)
	}
}

func TestAStructuredAnswerBecomesTheDeclaredType(t *testing.T) {
	h := helperThatRuns(t, `answer '{"content":[],"later":1,"structuredContent":{"Findings":1,"share":0.5,"levels":{"a":"high"},"findings":[{"line":9007199254740993,"level":"very-low","message":"wrong","new":true}]}}'`)

	answer, err := h.lint()
	if err != nil {
		t.Fatal(err)
	}

	share := 0.5
	levels := map[string]toolstypes.Level{"a": toolstypes.LevelHigh}
	want := toolstypes.LintAnswer{
		Findings: []toolstypes.Finding{{Line: 9007199254740993, Level: toolstypes.LevelVeryLow, Message: "wrong"}}, Levels: &levels, Share: &share,
	}

	if !reflect.DeepEqual(answer, want) {
		t.Errorf("got  %+v\nwant %+v", answer, want)
	}

	h.asks(`{"arguments":{"path":"a.yaml"},"name":"lint"}`)

	if h.read("initialized") != "said\n" {
		t.Error("the program does not hear that the greeting is over")
	}

	h.hasStopped("process")
}

func TestAnOptionalInputIsSentWhenItIsGiven(t *testing.T) {
	h, text := helperThatRuns(t, nothingFound), "a: 1\nb: é\""
	if _, err := h.port.Lint(t.Context(), "a.yaml", &text); err != nil {
		t.Fatal(err)
	}

	h.asks(`{"arguments":{"path":"a.yaml","text":"a: 1\nb: é\""},"name":"lint"}`)
}

func TestATextThatHoldsJSONBecomesTheDeclaredType(t *testing.T) {
	for _, structured := range []string{"", `"structuredContent":null,`} {
		h := helperThatRuns(t, `answer '{`+structured+`"content":[{"type":"text","text":"{\"findings\":[],\"warnings\":[\"a\"]}"}]}'`)

		answer, err := h.lint()
		if err != nil || !reflect.DeepEqual(answer.Warnings, &[]string{"a"}) {
			t.Errorf("got %+v with the error %v", answer, err)
		}
	}
}

func TestAnAnswerKeepsTheDifferenceBetweenNullAndAbsent(t *testing.T) {
	text := "a"
	given, null := &text, (*string)(nil)

	for field, want := range map[string]**string{"": nil, `,"note":null`: &null, `,"note":"a"`: &given} {
		h := helperThatRuns(t, `answer '{"structuredContent":{"findings":[]`+field+`}}'`)

		answer, err := h.lint()
		if err != nil || !reflect.DeepEqual(answer.Note, want) {
			t.Errorf("the field %q gives %v with the error %v", field, answer.Note, err)
		}
	}
}

func TestATextThatIsNoUnicodeIsNeverChanged(t *testing.T) {
	const wrong = calling + "DIR/helper printed a line that is no message of MCP: "

	for text, isRight := range map[string]bool{
		`é \ud83d\ude00 \\ud800 \u0041`: true,
		"\xff":                          false,
		`\ud800`:                        false,
		`\ud800 \ude00`:                 false,
		`\ude00`:                        false,
		`\u0041\ud800`:                  false,
		`\ud800\u0041`:                  false,
		`\ud83d\ud83d`:                  false,
		`\ud83d\ude00\ude00`:            false,
	} {
		h := helperThatRuns(t, "cat line")

		line := `{"jsonrpc":"2.0","id":2,"result":{"structuredContent":{"findings":[{"line":1,"level":"high","message":"` + text + `"}]}}}` + "\n"
		if err := os.WriteFile(h.path("line"), []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}

		answer, err := h.lint()

		var failed *helperprogramadapter.HelperProgramError

		switch {
		case isRight && (err != nil || answer.Findings[0].Message != "é 😀 \\ud800 A"):
			t.Errorf("%s gives %+v with the error %v", text, answer, err)
		case !isRight && (!errors.As(err, &failed) || failed.Failure != helperprogramadapter.HelperProgramWrongAnswer ||
			!strings.HasPrefix(strings.ReplaceAll(err.Error(), h.directory, "DIR"), wrong)):
			t.Errorf("%s gives %+v with the error %v", text, answer, err)
		}
	}
}

func TestATextAnswerJoinsItsPartsAndEachInputKeepsItsType(t *testing.T) {
	h := helperThatRuns(t, `answer '{"content":[{"type":"text","text":"hello"},{"type":"text","text":"ann"}]}'`)
	if text, err := h.say(); err != nil || text != "hello\nann" {
		t.Errorf("got %q with the error %v", text, err)
	}

	h.asks(`{"arguments":{"call":9007199254740993,"failed":{"directory":"home","levels":["very-low"],"words":{}},"isLoud":true,"names":[]},"name":"say-hello"}`)

	owner := toolstypes.Finding{Level: toolstypes.LevelHigh, Line: 1, Message: "a"}
	place := toolstypes.Place{Owner: &owner, Words: map[string]string{"b": "c"}}

	if _, err := h.port.SayHello(t.Context(), 1, place, false, []string{"d"}); err != nil {
		t.Fatal(err)
	}

	h.asks(`{"arguments":{"call":1,"failed":{"directory":"","levels":[],"owner":{"level":"high","line":1,"message":"a"},"words":{"b":"c"}},"isLoud":false,"names":["d"]},"name":"say-hello"}`)
}

func TestAToolWithoutAnAnswerOnlySucceeds(t *testing.T) {
	h := helperThatRuns(t, `answer '{"content":[]}'`)
	if err := h.port.Forget(t.Context()); err != nil {
		t.Fatal(err)
	}

	h.asks(`{"arguments":{},"name":"forget"}`)
}

func TestAProgramThatDoesNotStartIsNamed(t *testing.T) {
	h := helperThatIs(t, "")
	missing := calling + "cannot run DIR/helper: file not found or not executable"

	_, err := h.lint()
	h.refuses(err, helperprogramadapter.HelperProgramNotStarted, missing)

	if err := os.WriteFile(h.path("helper"), []byte("text"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err = h.lint()
	h.refuses(err, helperprogramadapter.HelperProgramNotStarted, missing)

	for content, want := range map[string]string{
		"#!/bin/sh\necho 'no license' >&2\nexit 3\n": "DIR/helper ended with exit status: 3 before the answer: no license",
		"#!/nowhere/sh\n": "No such file or directory (os error 2)",
	} {
		h := helperThatIs(t, content)
		_, err := h.lint()
		h.refuses(err, helperprogramadapter.HelperProgramNotStarted, calling+"starting DIR/helper: "+want)
	}

	h = helperWith(t, "refuse 'the protocol is too new'", "", "")
	_, err = h.lint()
	h.refuses(err, helperprogramadapter.HelperProgramNotStarted, calling+"starting DIR/helper: the protocol is too new")

	for name, want := range map[string]string{
		"./helper":           "./helper is not an absolute path",
		"no-such-helper-1-2": "cannot run no-such-helper-1-2: program not found in PATH",
	} {
		port, err := helperprogramadapter.NewSystem(t.Context(), helperprogramadapter.SystemConfig{Helper: name, TimeLimit: time.Minute})
		if err != nil {
			t.Fatal(err)
		}

		h.refuses(port.Forget(t.Context()), helperprogramadapter.HelperProgramNotStarted, "calling the tool forget of "+name+": "+want)
	}
}

func TestAProgramWithoutTheToolIsTooOld(t *testing.T) {
	for _, calls := range []string{"refuse 'unknown tool'", `answer '{"content":[{"type":"text","text":"unknown"}],"isError":true}'`} {
		h := helperWith(t, greeting, calls, `answer '{"tools":[{"name":"build"},"lint"]}'`)
		_, err := h.lint()
		h.refuses(err, helperprogramadapter.HelperProgramNoTool, calling+"helper 1.2 has no tool lint, update DIR/helper")
	}
}

func TestARefusalOfTheToolGivesItsText(t *testing.T) {
	for calls, want := range map[string]string{
		`answer '{"content":[{"type":"text","text":"no project here"}],"isError":true}'`:                             "no project here",
		`answer '{"content":[],"structuredContent":{"missing":"path"},"isError":true}'`:                              `{"missing":"path"}`,
		`answer '{"content":[{"type":"text","text":"no path"}],"structuredContent":{"findings":[]},"isError":true}'`: "no path",
		`answer '{"content":[],"isError":true}'`:                                                                     "the program gives no reason",
		"refuse 'path is missing'":                                                                                   "path is missing",
		`echo '{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"no JSON"}}'`:                             "no JSON",
		`echo '{"jsonrpc":"2.0","id":'$id',"error":"broken"}'`:                                                       "the program gives no reason",
	} {
		h := helperThatRuns(t, calls)
		_, err := h.lint()
		h.refuses(err, helperprogramadapter.HelperProgramRefused, calling+want)
	}
}

func TestAProgramThatEndsBeforeItsAnswerGivesItsLastWords(t *testing.T) {
	const closes = "exec >&-; sleep 100 & echo $! > child; wait"

	for calls, want := range map[string]string{
		"echo 'line 3 is wrong' >&2; exit 3":  "ended with exit status: 3 before the answer: line 3 is wrong",
		"exit 0":                              "ended with exit status: 0 before the answer",
		"kill -9 $$":                          "ended with signal: 9 (SIGKILL) before the answer",
		"kill -34 $$":                         "ended with signal: 34 before the answer",
		closes:                                "closed its output before the answer",
		`answer '{"content":[]}' >&2; exit 0`: `ended with exit status: 0 before the answer: {"jsonrpc":"2.0","id":2,"result":{"content":[]}}`,
	} {
		h := helperThatRuns(t, calls)
		_, err := h.lint()
		h.refuses(err, helperprogramadapter.HelperProgramEnded, calling+"DIR/helper "+want)
		h.hasStopped("process")

		if calls == closes {
			h.hasStopped("child")
		}
	}
}

func TestTheLastWordsHaveALimit(t *testing.T) {
	h := helperThatRuns(t, `head -c 300000 /dev/zero | tr '\0' a >&2; echo end >&2; exit 1`)
	if _, err := h.lint(); err == nil || !strings.HasSuffix(err.Error(), "aaend") || len(err.Error()) > 2400 {
		t.Errorf("got %v", err)
	}
}

func TestAnAnswerThatDoesNotFitNamesThePlace(t *testing.T) {
	const (
		noMessage = "DIR/helper printed a line that is no message of MCP: "
		reading   = "reading the answer of the tool lint: "
		noObject  = reading + "it holds no structured content, and its text is no JSON object"
	)

	for calls, want := range map[string]string{
		"echo 'starting the tool'": noMessage + "starting the tool",
		"echo 5":                   noMessage + "5",
		`answer '{"structuredContent":{"warnings":[]}}'`:                                                                             reading + "the field findings is missing",
		`answer '{"structuredContent":{"findings":null}}'`:                                                                           reading + "the field findings: it is null, and the type is list",
		`answer '{"structuredContent":{"findings":[[]]}}'`:                                                                           reading + "the field findings: entry 1: it is [], and the type is object",
		`answer '{"content":[{"type":"text","text":"all good"}]}'`:                                                                   noObject,
		`answer '{"content":[{"type":"text","text":"[1]"}]}'`:                                                                        noObject,
		`answer '{"content":[{"type":"text","text":"{\"findings\":[{\"line\":1,\"level\":\"high\",\"message\":\"a\\ud800b\"}]}"}]}'`: noObject,
		`answer '{"structuredContent":{"findings":[{"line":"four","level":"high","message":"a"}]}}'`: reading +
			`the field findings: entry 1: the field line: it is "four", and the type is integer`,
		`answer '{"structuredContent":{"findings":[{"line":4.5,"level":"high","message":"a"}]}}'`: reading +
			"the field findings: entry 1: the field line: it is 4.5, and the type is integer",
		`answer '{"structuredContent":{"findings":[{"line":4,"level":"low","message":"a"}]}}'`: reading +
			`the field findings: entry 1: the field level: it is "low", and the values are ["high" "very-low"]`,
		`answer '{"structuredContent":{"findings":[],"levels":{"a":1}}}'`: reading +
			`the field levels: entry "a": it is 1, and the type is string`,
	} {
		h := helperThatRuns(t, calls)
		_, err := h.lint()
		h.refuses(err, helperprogramadapter.HelperProgramWrongAnswer, calling+want)
		h.hasStopped("process")
	}

	for calls, want := range map[string]string{
		`answer '{"content":[{"type":"text","text":"a cat"},{"type":"image","data":"aGk="}]}'`: "1 of its 2 parts are no text",
		`answer '{"content":[]}'`: "it holds no text",
	} {
		h := helperThatRuns(t, calls)
		_, err := h.say()
		h.refuses(err, helperprogramadapter.HelperProgramWrongAnswer, "calling the tool say-hello of DIR/helper: reading the answer of the tool say-hello: "+want)
	}
}

func TestABrokenAnswerIsNoSuccessOfAToolWithoutAnAnswer(t *testing.T) {
	const forgetting = "calling the tool forget of DIR/helper: "

	bare := func(result string) string { return `printf '{"jsonrpc":"2.0","id":%s` + result + `}\n' "$id"` }

	for result, want := range map[string]string{
		"":                             "DIR/helper answered tools/call with null, and an object is right",
		`,"result":"done"`:             `DIR/helper answered tools/call with "done", and an object is right`,
		`,"result":{"isError":"true"}`: `reading the answer of the tool forget: isError is "true", and only true or false is right`,
	} {
		h := helperThatRuns(t, bare(result))
		h.refuses(h.port.Forget(t.Context()), helperprogramadapter.HelperProgramWrongAnswer, forgetting+want)
	}

	h := helperWith(t, bare(`,"result":null`), "", "")
	h.refuses(h.port.Forget(t.Context()), helperprogramadapter.HelperProgramWrongAnswer, forgetting+"DIR/helper answered initialize with null, and an object is right")
}

func TestARefusalHasALimitAndAListWithANextPageProvesNothing(t *testing.T) {
	h := helperWith(t, greeting, `refuse "$(head -c 100000 /dev/zero | tr '\0' a)"`, `answer '{"tools":[],"nextCursor":"a"}'`)

	_, err := h.lint()

	var failed *helperprogramadapter.HelperProgramError
	if !errors.As(err, &failed) || failed.Failure != helperprogramadapter.HelperProgramRefused || len(err.Error()) > 2200 {
		t.Errorf("got %v", err)
	}
}

func TestAnOutputThatIsTooLargeIsRefused(t *testing.T) {
	h := helperThatRuns(t, "exec head -c 20000000 /dev/zero")
	_, err := h.lint()
	h.refuses(err, helperprogramadapter.HelperProgramWrongAnswer, calling+"the output of DIR/helper is larger than 10000000 bytes")
	h.hasStopped("process")
}

func TestAnAnswerBeforeAFailureCounts(t *testing.T) {
	if _, err := helperThatRuns(t, nothingFound+"; exit 3").lint(); err != nil {
		t.Error(err)
	}
}

func TestAProgramThatDoesNotEndIsStoppedWithItsChildren(t *testing.T) {
	h := helperThatRuns(t, "trap '' TERM HUP; sleep 100 & echo $! > child; "+nothingFound+"; while true; do sleep 1; done")
	start := time.Now()

	if _, err := h.lint(); err != nil {
		t.Error(err)
	}

	if spent := time.Since(start); spent > 10*time.Second {
		t.Errorf("the call takes %v", spent)
	}

	h.hasStopped("process")
	h.hasStopped("child")
}

func TestAProgramGetsTheEndOfItsInputAndTimeToCleanUp(t *testing.T) {
	h := helperThatRuns(t, "trap 'sleep 0.3; echo done > cleaned' EXIT; "+nothingFound)
	if _, err := h.lint(); err != nil {
		t.Error(err)
	}

	if h.read("cleaned") != "done\n" {
		t.Error("the program did not clean up")
	}
}

func TestAProgramThatEndsLeavesNoChild(t *testing.T) {
	h := helperThatRuns(t, "sleep 100 & echo $! > child; "+nothingFound)
	if _, err := h.lint(); err != nil {
		t.Error(err)
	}

	h.hasStopped("child")
}

func TestAProgramThatNeverAnswersIsStoppedAfterTheLimit(t *testing.T) {
	const limit = 1500 * time.Millisecond

	h := helperThatRuns(t, "sleep 100 & echo $! > child; wait")
	h.port = h.portWithin(limit)

	start := time.Now()
	_, err := h.lint()
	h.refuses(err, helperprogramadapter.HelperProgramTooSlow, calling+"no answer came within the timeLimit of 1.5s")

	if spent := time.Since(start); spent < limit || spent > limit+4*time.Second {
		t.Errorf("the call takes %v", spent)
	}

	h.hasStopped("process")
	h.hasStopped("child")
}

func TestACallThatTheCallerStopsEndsTheProgram(t *testing.T) {
	h := helperThatRuns(t, "sleep 100 & echo $! > child; wait")

	ctx, stop := context.WithTimeout(t.Context(), time.Second)
	defer stop()

	_, err := h.port.Lint(ctx, "a.yaml", nil)
	h.refuses(err, helperprogramadapter.HelperProgramEnded, calling+"waiting for the answer of DIR/helper: context deadline exceeded")
	h.hasStopped("process")
	h.hasStopped("child")
}

func TestQuestionsAndNewsOfTheProgramDoNotDisturbTheAnswer(t *testing.T) {
	h := helperThatRuns(t, `echo '{"jsonrpc":"2.0","id":"p","method":"ping"}'
      echo '{"jsonrpc":"2.0","id":7,"method":"roots/list"}'
      echo '{"jsonrpc":"2.0","method":"notifications/message","params":{}}'
      echo
      echo '{"jsonrpc":"2.0","id":1,"result":{}}'
      read -r first; read -r second; printf '%s\n%s\n' "$first" "$second" > replies
      `+nothingFound)

	if _, err := h.lint(); err != nil {
		t.Fatal(err)
	}

	const want = `{"id":"p","jsonrpc":"2.0","result":{}}
{"error":{"code":-32601,"message":"this client answers only ping"},"id":7,"jsonrpc":"2.0"}
`

	if got := h.read("replies"); got != want {
		t.Errorf("the program gets\n%s", got)
	}
}

func TestALargeInputAndAProgramThatPrintsFirstDoNotBlockEachOther(t *testing.T) {
	const news = `for _ in $(seq 3000); do echo '{"jsonrpc":"2.0","method":"notifications/message","params":"a long text that fills the pipe"}'; done`

	h, text := helperWith(t, greeting+"\n      "+news, nothingFound, list), strings.Repeat("a", 1_000_000)
	if _, err := h.port.Lint(t.Context(), "a.yaml", &text); err != nil {
		t.Fatal(err)
	}

	h.asks(`{"arguments":{"path":"a.yaml","text":"` + text + `"},"name":"lint"}`)
}
