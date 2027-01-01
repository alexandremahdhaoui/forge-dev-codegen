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

package agenttools_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	desk          = "../../demo/desk"
	secretPin     = "4711-secret-4711"
	fixedTime     = "2026-01-02T03:04:05Z"
	longestAnswer = time.Minute

	endOfAMissingValueInGo = ": required config key has no value"

	mailInTheControllers = `  Mail:
    ports:
      - kind: callEngineTool
        spec:
          directory: engineDir
    methods:
      ask:
        input: Question
        answer: Answer
`
	typesOfTheMail = `  Question:
    engine: string
    title: string
`
	answerOfTheMail = `  Answer:
    text: string
`
	settingOfTheMail = `  engineDir:
    type: string
    format: directory
    default: "{homeDir}"
    description: Directory in which an engine starts
`
	parameterOfTheMail = `  engine:
    type: string
    format: program
    description: Program of the engine
`
	commandOfTheMail = `  ask:
    description: Ask the tool show of an engine for a note
    parameters:
      - engine
    arguments:
      - title
    calls: Mail.ask
    print: "{text}"
`

	listOfTheWriteInGo      = "	changes.WriteFileInNoteDir("
	failureOfTheWriteInGo   = "	if input.Importance == 13 {\n		changes.FailAfter(\"the other desk does not answer\\nthe pin is \" + input.Pin)\n	}\n\n	if input.Importance == 14 {\n		panic(\"no room for \" + input.Title)\n	}\n\n"
	listOfTheWriteInRust    = "        changes.write_file_in_note_dir("
	failureOfTheWriteInRust = "        if input.importance == 13 {\n            changes.fail_after(format!(\"the other desk does not answer\\nthe pin is {}\", input.pin));\n        }\n\n        if input.importance == 14 {\n            panic!(\"no room for {}\", input.title);\n        }\n\n"

	aboutTheAgent = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`
	greeting      = `{"jsonrpc":"2.0","id":"greeting","method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`
)

type program struct {
	language string
	bin      string
}

func buildDesks(t *testing.T, change func(inGo, inRust string)) []program {
	t.Helper()

	built := t.TempDir()
	inGo := goprogramtest.Copy(t, desk)

	inRust := programtest.Copy(t, "testdata/desk")
	for source, target := range map[string]string{
		"controllers.yaml": "controllers.yaml", "wiring.yaml": "wiring.yaml", "internal/driver/clidriver/cli.yaml": "src/driver/cli/cli.yaml",
	} {
		programtest.Write(t, inRust, target, programtest.Read(t, desk, source))
	}

	for _, removed := range []string{mailInTheControllers, typesOfTheMail, answerOfTheMail, settingOfTheMail} {
		programtest.Change(t, inRust, "controllers.yaml", removed, "")
	}

	for _, removed := range []string{parameterOfTheMail, commandOfTheMail} {
		programtest.Change(t, inRust, "src/driver/cli/cli.yaml", removed, "")
	}

	goprogramtest.Change(t, inGo, "internal/controller/notecontroller/note.go", listOfTheWriteInGo, failureOfTheWriteInGo+listOfTheWriteInGo)
	programtest.Change(t, inRust, "src/controller/note_controller.rs", listOfTheWriteInRust, failureOfTheWriteInRust+listOfTheWriteInRust)
	change(inGo, inRust)
	goprogramtest.Build(t, inGo)
	goprogramtest.Go(t, inGo, "build", "-o", filepath.Join(built, "go", "desk"), "./cmd/desk")
	programtest.Build(t, inRust)

	target := t.TempDir()
	programtest.MustCargo(t, inRust, target, "clippy", "--", "-D", "warnings")
	programtest.MustCargo(t, inRust, target, "build")
	programtest.CheckLayers(t, inRust)

	return []program{{"Go", filepath.Join(built, "go", "desk")}, {"Rust", filepath.Join(target, "debug", "desk")}}
}

func (p program) command(home string, environment ...string) *exec.Cmd {
	command := exec.Command(p.bin, "--mcp")
	command.Dir = home
	command.Env = append(environment, "HOME="+home, "PATH="+os.Getenv("PATH"))

	return command
}

func (p program) connect(t *testing.T, home string, environment ...string) *mcp.ClientSession {
	t.Helper()

	command := p.command(home, environment...)
	command.Stderr = os.Stderr

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)

	session, err := client.Connect(context.Background(), &mcp.CommandTransport{Command: command}, nil)
	if err != nil {
		t.Fatalf("the agent cannot start the %s program: %v", p.language, err)
	}

	t.Cleanup(func() { _ = session.Close() })

	return session
}

type conversation struct {
	input   io.WriteCloser
	answers *bufio.Reader
	errors  *strings.Builder
	command *exec.Cmd
}

func (p program) talk(t *testing.T, home string, environment ...string) *conversation {
	t.Helper()

	c := &conversation{command: p.command(home, environment...), errors: &strings.Builder{}}
	c.command.Stderr = c.errors

	input, err := c.command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}

	output, err := c.command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := c.command.Start(); err != nil {
		t.Fatal(err)
	}

	c.input, c.answers = input, bufio.NewReader(output)
	stop := time.AfterFunc(longestAnswer, func() { _ = c.command.Process.Kill() })

	t.Cleanup(func() {
		stop.Stop()

		_ = c.command.Process.Kill()
		_ = c.command.Wait()
	})

	return c
}

func (c *conversation) say(t *testing.T, line string) {
	t.Helper()

	if _, err := io.WriteString(c.input, line+"\n"); err != nil {
		t.Fatal(err)
	}
}

func (c *conversation) hear(t *testing.T) map[string]any {
	t.Helper()

	line, err := c.answers.ReadString('\n')
	if err != nil {
		t.Fatalf("no answer: %v", err)
	}

	var answer map[string]any
	if err := json.Unmarshal([]byte(line), &answer); err != nil {
		t.Fatalf("the program prints %q: %v", line, err)
	}

	return answer
}

func (c *conversation) end(t *testing.T) string {
	t.Helper()

	_ = c.input.Close()

	rest, err := io.ReadAll(c.answers)
	if err != nil {
		t.Fatal(err)
	}

	if err := c.command.Wait(); err != nil {
		t.Errorf("the program ends with %v", err)
	}

	return string(rest)
}

func TestAnAgentUsesAProgramInRustLikeAProgramInGo(t *testing.T) {
	t.Parallel()

	desks := buildDesks(t, func(string, string) {})

	t.Run("the list of the tools", func(t *testing.T) {
		compareTheListOfTheTools(t, desks, []string{"lines", "preview", "show"}, []string{"open", "write"})
	})
	t.Run("the answers of the tools", func(t *testing.T) { compareTheAnswersOfTheTools(t, desks) })
	t.Run("a question with a mistake", func(t *testing.T) { checkTheQuestionsWithAMistake(t, desks) })
	t.Run("a question that is not valid UTF-8", func(t *testing.T) { checkAQuestionThatIsNotValidUTF8(t, desks) })
	t.Run("two questions at the same time", func(t *testing.T) { checkTwoQuestionsAtTheSameTime(t, desks) })
	t.Run("a canceled question", func(t *testing.T) { checkACanceledQuestion(t, desks) })
	t.Run("a list of questions", func(t *testing.T) { checkAListOfQuestions(t, desks) })
	t.Run("a line that is too long", func(t *testing.T) { checkALineThatIsTooLong(t, desks) })
	t.Run("a config file from a pipe", func(t *testing.T) { checkAConfigFileFromAPipe(t, desks) })
	t.Run("the secrets after the repair of a stopped command", func(t *testing.T) { checkTheSecretsOfTheRepairedConfigFile(t, desks) })
	t.Run("words behind the flag", func(t *testing.T) { compareTheWordsBehindTheFlag(t, desks) })
}

func TestAToolInRustAsksAnotherServerAndAnswersEachShapeOfAValue(t *testing.T) {
	t.Parallel()

	root, target := programtest.Copy(t, "testdata/shelf"), t.TempDir()
	programtest.Build(t, root)
	programtest.MustCargo(t, root, target, "clippy", "--", "-D", "warnings")
	programtest.MustCargo(t, root, target, "build")
	programtest.CheckLayers(t, root)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/books/lost" {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusNotFound)
		}

		_, _ = io.WriteString(w, `{"type":"/errors/bookIsUnknown","detail":"no book is lost","price":1.5}`)
	}))
	defer server.Close()

	shelf := program{"Rust", filepath.Join(target, "debug", "shelf")}
	c := shelf.talk(t, t.TempDir(), "SHELF_BOOKS_CLIENT_BASE_URL="+server.URL)

	const (
		found = `{"authors":["Ada","Linus"],"isLent":false,"moods":[["calm","very-loud"],[]],"note":null,"price":1.5,"shelves":{"left":{"row":9007199254740993},"right":null}}`
		about = `"_meta":{"io.modelcontextprotocol/serverInfo":{"name":"shelf","version":"0.1.0"}}`
	)

	failed := func(text string) string {
		return `"result":{` + about + `,"content":[{"text":` + strconv.Quote(text) + `,"type":"text"}],"isError":true,"resultType":"complete"}`
	}
	answered := func(text string) string {
		return `"result":{` + about + `,"content":[{"text":` + strconv.Quote(text) + `,"type":"text"}],"resultType":"complete","structuredContent":` + text + `}`
	}

	for _, test := range []struct{ tool, input, want string }{
		{"look-up", `{"title":"a book"}`, answered(found)},
		{"look-up", `{"title":"lost"}`, failed(`calling "getBook": refused with bookIsUnknown: no book is lost`)},
		{"look-up", `[]`, failed("reading the input of look-up: the input is no JSON object")},
		{"divide", `{}`, failed("writing the answer: JSON has no form for the number NaN")},
		{"rest", `{}`, answered(`{}`)},
		{"panic", `{}`, `"error":{"code":-32603,"message":"the tool panic stopped with a panic"}`},
		{"rest", `{}`, answered(`{}`)},
	} {
		c.say(t, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"`+test.tool+`","arguments":`+test.input+`,`+aboutTheAgent+`}}`)

		line, err := c.answers.ReadString('\n')
		if err != nil {
			t.Fatalf("%s gives no answer: %v\n%s", test.tool, err, c.errors)
		}

		if !strings.Contains(line, test.want) || !strings.Contains(line, `"id":7`) {
			t.Errorf("%s %s answers %s\nwant %s", test.tool, test.input, line, test.want)
		}
	}

	c.say(t, `{"jsonrpc":"2.0","id":8,"method":"server/discover","params":{`+aboutTheAgent+`}}`)

	if want := `{"id":8,"jsonrpc":"2.0","result":{` + about + `,"cacheScope":"private","capabilities":{"tools":{}},"resultType":"complete",` +
		`"supportedVersions":["2026-07-28","2025-11-25","2025-06-18","2025-03-26","2024-11-05"],"ttlMs":0}}` + "\n"; c.end(t) != want {
		t.Errorf("the program does not answer %s", want)
	}
}

func compareTheListOfTheTools(t *testing.T, desks []program, readers, changers []string) {
	t.Helper()

	const (
		reads   = `{"destructiveHint":false,"idempotentHint":true,"openWorldHint":true,"readOnlyHint":true}`
		changes = `{"destructiveHint":true,"idempotentHint":false,"openWorldHint":true,"readOnlyHint":false}`
	)

	want := map[string]string{}
	for _, tool := range readers {
		want[tool] = reads
	}

	for _, tool := range changers {
		want[tool] = changes
	}

	lists := map[string]string{}

	for _, p := range desks {
		offered, err := p.connect(t, t.TempDir()).ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}

		hints := map[string]string{}

		for _, tool := range offered.Tools {
			text, err := json.Marshal(tool.Annotations)
			if err != nil {
				t.Fatal(err)
			}

			hints[tool.Name] = string(text)
		}

		if !maps.Equal(hints, want) {
			t.Errorf("the agent reads %v from the %s program\nwant %v", hints, p.language, want)
		}

		slices.SortFunc(offered.Tools, func(a, b *mcp.Tool) int { return strings.Compare(a.Name, b.Name) })

		list, err := json.Marshal(offered.Tools)
		if err != nil {
			t.Fatal(err)
		}

		lists[p.language] = string(list)
	}

	if lists["Go"] != lists["Rust"] {
		t.Errorf("Go   %s\nRust %s", lists["Go"], lists["Rust"])
	}
}

func compareTheAnswersOfTheTools(t *testing.T, desks []program) {
	t.Helper()

	const (
		created = `{"changes":["create the directory HOME/notes","create HOME/notes/a.txt\n  + written: ` + fixedTime +
			`\n  + mood: calm\n  + importance: 1\n  + remind: 90000\n  + pin: hidden\n  + tags: \n  + hello"],"warnings":[]}`
		notComplete = "The command stopped before its end: the files are written and start false -n notes/a.txt, with the variables DESK_NOTE failed, " +
			"start the command again: false ended with exit status: 1\nThe command stopped during these changes:\nstart false -n notes/a.txt, with the variables DESK_NOTE"
	)

	const failure = "the other desk does not answer\nthe pin is hidden\n"

	hello := map[string]any{"title": "a", "text": "hello"}
	failsAfter := map[string]any{"title": "a", "text": "hello", "importance": 13}
	withPin, withAWrongEditor := []string{"DESK_PIN=" + secretPin, "DESK_CLOCK=clock_fixed"}, []string{"DESK_EDITOR_PROGRAM=false"}
	homes, sessions := map[string]string{}, map[string]*mcp.ClientSession{}

	for _, p := range desks {
		homes[p.language] = t.TempDir()
	}

	for _, call := range []struct {
		environment []string
		tool        string
		input       map[string]any
		want        string
		isError     bool
		written     bool
	}{
		{nil, "write", hello, "missing pin: set it with", true, false},
		{nil, "write", map[string]any{"title": "a", "text": "hello", "pin": secretPin}, `unknown parameter "pin", the parameters are`, true, false},
		{withPin, "write", map[string]any{"title": "a"}, `noteIsEmpty: Nothing changed: the note "a" has no text`, true, false},
		{withPin, "write", map[string]any{"title": 3}, "the parameter title takes a value of the type string", true, false},
		{withPin, "write", map[string]any{"title": "a", "labels": map[string]any{"a=b": "c"}}, "this character ends a name", true, false},
		{withPin, "write", map[string]any{"title": "a", "tags": []any{""}}, "the parameter tags holds an empty text", true, false},
		{withPin, "write", map[string]any{"title": "a", "mood": "wild"}, "mood", true, false},
		{withPin, "show", map[string]any{"title": "a"}, `noteIsUnknown: no note has the title "a"`, true, false},
		{withPin, "preview", hello, created, false, false},
		{withPin, "write", hello, created, false, true},
		{withPin, "write", hello, `{"changes":[],"warnings":[]}`, false, true},
		{withPin, "open", map[string]any{"title": "a"}, `{"changes":["start cat -n notes/a.txt, with the variables DESK_NOTE"],"warnings":[]}`, false, true},
		{withAWrongEditor, "open", map[string]any{"title": "a"}, notComplete, true, true},
		{nil, "show", map[string]any{"title": "a"}, `"pin":"hidden"`, false, true},
		{nil, "lines", map[string]any{"title": "a"}, `{"items":[{"line":1,"text":"written: ` + fixedTime + `"}`, false, true},
		{withPin, "write", map[string]any{"title": "a", "text": "other", "labels": map[string]any{"z": "1", "b": "2"}, "tags": []any{"x", "y"}, "importance": 7}, `3 lines are not shown because they may contain a secret`, false, true},
		{nil, "show", map[string]any{"title": "a"}, `"tags":["x","y"]`, false, true},
		{withPin, "preview", failsAfter, failure + "The command would make these changes:\nchange HOME/notes/a.txt\n", true, true},
		{withPin, "write", failsAfter, failure + "The command made these changes:\nchange HOME/notes/a.txt\n", true, true},
		{withPin, "write", failsAfter, strings.TrimSuffix(failure, "\n"), true, true},
		{nil, "show", map[string]any{"title": "a"}, `"importance":13`, false, true},
	} {
		told, readsWithoutTheSecret := map[string]string{}, call.environment == nil && !call.isError

		for _, p := range desks {
			home, name := homes[p.language], p.language+strings.Join(call.environment, " ")
			if sessions[name] == nil {
				sessions[name] = p.connect(t, home, call.environment...)
			}

			result, err := sessions[name].CallTool(context.Background(), &mcp.CallToolParams{Name: call.tool, Arguments: call.input})
			if err != nil {
				t.Fatalf("%s %v in %s: %v", call.tool, call.input, p.language, err)
			}

			text := strings.ReplaceAll(result.Content[0].(*mcp.TextContent).Text, home, "HOME")
			if result.IsError != call.isError || !strings.Contains(text, call.want) || !readsWithoutTheSecret && strings.Contains(text, secretPin) {
				t.Errorf("%s %v in %s answers %s\nwant %s", call.tool, call.input, p.language, text, call.want)
			}

			if _, missing := os.Stat(home + "/notes/a.txt"); (missing == nil) != call.written {
				t.Errorf("after %s %v in %s the note has the state %v", call.tool, call.input, p.language, missing)
			}

			structured, err := json.Marshal(result.StructuredContent)
			if err != nil {
				t.Fatal(err)
			}

			told[p.language] = strings.TrimSuffix(text, endOfAMissingValueInGo) + "\n" + strings.ReplaceAll(string(structured), home, "HOME")
		}

		if told["Go"] != told["Rust"] {
			t.Errorf("%s %v\nGo   %s\nRust %s", call.tool, call.input, told["Go"], told["Rust"])
		}
	}
}

func checkTheQuestionsWithAMistake(t *testing.T, desks []program) {
	t.Helper()

	for name, test := range map[string]struct {
		greets bool
		line   string
		code   float64
		says   string
	}{
		"an unknown new version":             {false, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2099-01-01","io.modelcontextprotocol/clientCapabilities":{}}}}`, -32022, "protocol version"},
		"a new version without capabilities": {false, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`, -32602, "clientCapabilities"},
		"an unknown method":                  {false, `{"jsonrpc":"2.0","id":1,"method":"tools/sing","params":{` + aboutTheAgent + `}}`, -32601, "tools/sing"},
		"an unknown method after a greeting": {true, `{"jsonrpc":"2.0","id":1,"method":"tools/sing"}`, -32601, "tools/sing"},
		"a greeting in the new version":      {false, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2026-07-28",` + aboutTheAgent + `}}`, -32601, "initialize"},
		"discover in the old version":        {false, `{"jsonrpc":"2.0","id":1,"method":"server/discover"}`, -32601, "server/discover"},
		"a list before the greeting":         {false, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, -32600, "tools/list"},
		"a call before the greeting":         {false, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"show"}}`, -32600, "tools/call"},
		"an unknown tool":                    {true, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"sing","arguments":{}}}`, -32602, `unknown tool "sing"`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for _, p := range desks {
				c := p.talk(t, t.TempDir())
				if test.greets {
					c.say(t, greeting)
					c.hear(t)
				}

				c.say(t, test.line)
				answer := c.hear(t)

				failure, _ := answer["error"].(map[string]any)
				if text, _ := failure["message"].(string); answer["id"] != 1.0 || failure["code"] != test.code || !strings.Contains(text, test.says) {
					t.Errorf("the %s program answers %v, want the code %v and %q", p.language, answer, test.code, test.says)
				}

				if data, _ := failure["data"].(map[string]any); test.code == -32022 && (data["requested"] != "2099-01-01" || len(data["supported"].([]any)) != 5) {
					t.Errorf("the %s program answers the data %v", p.language, data)
				}
			}
		})
	}

	t.Run("a message that is no question", func(t *testing.T) {
		t.Parallel()

		c := desks[1].talk(t, t.TempDir())

		for _, test := range []struct {
			line string
			code float64
			id   any
		}{
			{`no JSON`, -32700, nil},
			{`[]`, -32600, nil},
			{`{"jsonrpc":"2.0","id":4,"method":"tools/list","params":{"cursor":"b",` + aboutTheAgent + `}}`, -32602, 4.0},
			{`7`, -32600, nil},
			{`{"id":1,"method":"ping"}`, -32600, 1.0},
			{`{"jsonrpc":"2.0","id":1}`, -32600, 1.0},
			{`{"jsonrpc":"2.0","id":null,"method":"ping"}`, -32600, nil},
			{`{"jsonrpc":"2.0","id":1.5,"method":"ping"}`, -32600, nil},
		} {
			c.say(t, test.line)
			answer := c.hear(t)

			if failure, _ := answer["error"].(map[string]any); failure["code"] != test.code || answer["id"] != test.id {
				t.Errorf("%s gets %v, want the code %v and the id %v", test.line, answer, test.code, test.id)
			}
		}

		c.say(t, `{"jsonrpc":"2.0","method":"notifications/unknown"}`)
		c.say(t, `{"jsonrpc":"2.0","id":9,"result":{}}`)
		c.say(t, "")

		if rest := c.end(t); rest != "" {
			t.Errorf("a message that needs no answer gets %q", rest)
		}
	})

	t.Run("a greeting with each version", func(t *testing.T) {
		t.Parallel()

		for asked, want := range map[string]string{"2024-11-05": "2024-11-05", "2025-11-25": "2025-11-25", "1999-01-01": "2025-11-25", "2026-07-28": "2025-11-25"} {
			for _, p := range desks {
				c := p.talk(t, t.TempDir())
				c.say(t, strings.Replace(greeting, "2025-06-18", asked, 1))

				result, _ := c.hear(t)["result"].(map[string]any)
				if result["protocolVersion"] != want {
					t.Errorf("the %s program greets %s with %v, want %s", p.language, asked, result["protocolVersion"], want)
				}
			}
		}
	})
}

func waitingEditor(t *testing.T) (string, string) {
	t.Helper()

	directory := t.TempDir()
	editor, gate := filepath.Join(directory, "editor"), filepath.Join(directory, "gate")
	script := "#!/bin/sh\necho a line for the terminal\ntouch " + gate + ".reached\nwhile [ ! -e " + gate + " ]; do sleep 0.02; done\n"

	if err := os.WriteFile(editor, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	return editor, gate
}

func waitFor(t *testing.T, file string) {
	t.Helper()

	for end := time.Now().Add(longestAnswer); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(file); err == nil {
			return
		}
	}

	t.Fatalf("%s does not appear", file)
}

func talkWithAWaitingTool(t *testing.T, p program, about string) (*conversation, string) {
	t.Helper()

	home := t.TempDir()
	programtest.Write(t, home, "notes/a.txt", "importance: 1\n")

	editor, gate := waitingEditor(t)
	c := p.talk(t, home, "DESK_EDITOR_PROGRAM="+editor)

	if about == "" {
		c.say(t, greeting)
		c.hear(t)
		c.say(t, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	}

	c.say(t, `{"jsonrpc":"2.0","id":"slow","method":"tools/call","params":{"name":"open","arguments":{"title":"a"}`+about+`}}`)
	waitFor(t, gate+".reached")

	return c, gate
}

func checkAQuestionThatIsNotValidUTF8(t *testing.T, desks []program) {
	t.Helper()

	for text, isRight := range map[string]bool{"a\xffb": false, `a\ud800b`: false, "a\u00e9b": true} {
		for _, p := range desks {
			home := t.TempDir()
			c := p.talk(t, home, "DESK_PIN="+secretPin, "DESK_CLOCK=clock_fixed")
			c.say(t, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"write","arguments":{"title":"a","text":"`+text+`"},`+aboutTheAgent+`}}`)

			answer := c.hear(t)
			result, _ := answer["result"].(map[string]any)
			isAccepted := result != nil && result["isError"] != true

			if _, missing := os.Stat(home + "/notes/a.txt"); isAccepted != isRight || (missing == nil) != isRight {
				t.Errorf("the %s program answers the text %q with %v, and the note has the state %v", p.language, text, answer, missing)
			}
		}
	}
}

func checkTwoQuestionsAtTheSameTime(t *testing.T, desks []program) {
	t.Helper()

	for _, p := range desks {
		c, gate := talkWithAWaitingTool(t, p, "")

		c.say(t, `{"jsonrpc":"2.0","id":"quick","method":"ping"}`)

		if answer := c.hear(t); answer["id"] != "quick" || answer["result"] == nil {
			t.Errorf("the %s program answers %v while a tool runs", p.language, answer)
		}

		c.say(t, `{"jsonrpc":"2.0","id":"reader","method":"tools/call","params":{"name":"lines","arguments":{"title":"a"}}}`)

		if answer := c.hear(t); answer["id"] != "reader" || answer["result"] == nil {
			t.Errorf("the %s program answers %v to a second tool", p.language, answer)
		}

		programtest.Write(t, filepath.Dir(gate), "gate", "")

		if answer := c.hear(t); answer["id"] != "slow" || answer["result"] == nil {
			t.Errorf("the %s program answers %v after the slow tool", p.language, answer)
		}

		if rest := c.end(t); rest != "" || !strings.Contains(c.errors.String(), "a line for the terminal\n") {
			t.Errorf("the %s program prints %q at its end and the errors %q", p.language, rest, c.errors)
		}
	}
}

func checkACanceledQuestion(t *testing.T, desks []program) {
	t.Helper()

	inGo, inRust := desks[0], desks[1]

	for _, test := range []struct {
		program program
		about   string
	}{{inGo, aboutTheAgent}, {inRust, aboutTheAgent}, {inRust, ""}} {
		p, about := test.program, test.about
		if about != "" {
			about = "," + about
		}

		c, gate := talkWithAWaitingTool(t, p, about)

		c.say(t, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"slow","reason":"too slow"}}`)
		c.say(t, `{"jsonrpc":"2.0","id":"quick","method":"tools/list","params":{`+test.about+`}}`)

		if answer := c.hear(t); answer["id"] != "quick" || answer["result"] == nil {
			t.Errorf("the %s program answers %v after it reads the cancellation", p.language, answer)
		}

		programtest.Write(t, filepath.Dir(gate), "gate", "")

		for isActive := true; isActive; {
			c.say(t, `{"jsonrpc":"2.0","id":"next","method":"tools/call","params":{"name":"open","arguments":{"title":"a"}`+about+`}}`)

			line, err := c.answers.ReadString('\n')
			if err != nil || !strings.Contains(line, `"next"`) {
				t.Fatalf("the %s program answers %q after a canceled question: %v", p.language, line, err)
			}

			isActive = strings.Contains(line, "another run is active")
		}

		if rest := c.end(t); rest != "" {
			t.Errorf("the %s program answers the canceled question with %q", p.language, rest)
		}
	}
}

func checkAListOfQuestions(t *testing.T, desks []program) {
	t.Helper()

	for _, p := range desks {
		home := t.TempDir()
		programtest.Write(t, home, "notes/a.txt", "importance: 1\n")

		c := p.talk(t, home)
		c.say(t, strings.Replace(greeting, "2025-06-18", "2025-03-26", 1))
		c.hear(t)
		c.say(t, `[{"jsonrpc":"2.0","method":"notifications/initialized"}]`)
		c.say(t, `[{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lines","arguments":{"title":"a"}}},{"jsonrpc":"2.0","id":2,"method":"ping"},{"jsonrpc":"2.0","id":3,"method":"tools/sing"},{"jsonrpc":"2.0","id":4,"method":"tools/list","params":{"cursor":""}}]`)

		line, err := c.answers.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}

		var answers []map[string]any
		if err := json.Unmarshal([]byte(line), &answers); err != nil {
			t.Fatalf("the %s program prints %q: %v", p.language, line, err)
		}

		kinds := map[any]string{}

		for _, answer := range answers {
			for _, kind := range []string{"result", "error"} {
				if answer[kind] != nil {
					kinds[answer["id"]] = kind
				}
			}
		}

		if want := map[any]string{1.0: "result", 2.0: "result", 3.0: "error", 4.0: "result"}; len(answers) != len(want) || !maps.Equal(kinds, want) {
			t.Errorf("the %s program answers a list with %q", p.language, line)
		}

		if rest := c.end(t); rest != "" {
			t.Errorf("the %s program prints %q after the list", p.language, rest)
		}
	}
}

func checkALineThatIsTooLong(t *testing.T, desks []program) {
	t.Helper()

	const reason = "a line of the agent has more than 16777216 bytes"

	for _, p := range desks {
		shortLine := p.talk(t, t.TempDir())
		shortLine.say(t, "no JSON")
		_ = shortLine.input.Close()
		_, _ = io.ReadAll(shortLine.answers)
		_ = shortLine.command.Wait()

		if text := shortLine.errors.String(); strings.Contains(text, reason) {
			t.Errorf("the %s program calls a short line too long: %q", p.language, text)
		}

		c := p.talk(t, t.TempDir())
		_, _ = io.WriteString(c.input, `{"jsonrpc":"2.0","id":1,"method":"`+strings.Repeat("a", 17<<20))
		_ = c.input.Close()

		rest, _ := io.ReadAll(c.answers)
		_ = c.command.Wait()

		if code, text := c.command.ProcessState.ExitCode(), c.errors.String(); code != 1 || len(rest) > 0 || !strings.HasPrefix(text, "desk: serving the tools: "+reason) {
			t.Errorf("the %s program ends with %d after a long line and prints %q and %q", p.language, code, rest, text)
		}
	}
}

func compareTheWordsBehindTheFlag(t *testing.T, desks []program) {
	t.Helper()

	const (
		behind = "desk: --mcp takes no words behind it, put a flag of the whole tool in front of it\n"
		dashes = "desk: unknown argument \"--\", see --help\n"
	)

	for _, test := range []struct {
		words []string
		want  string
	}{
		{[]string{"--mcp", "show"}, behind},
		{[]string{"--mcp", "--mcp"}, behind},
		{[]string{"--mcp", "--"}, behind},
		{[]string{"--note-dir=/notes", "--mcp", "--help"}, behind},
		{[]string{"--", "--mcp"}, dashes},
	} {
		words, want := test.words, test.want
		told := map[string]string{}

		for _, p := range desks {
			command := exec.Command(p.bin, words...)
			command.Env = []string{"HOME=" + t.TempDir()}

			printed, _ := command.CombinedOutput()
			told[p.language] = string(printed)

			if code := command.ProcessState.ExitCode(); code != 2 {
				t.Errorf("%v ends the %s program with %d, want 2", words, p.language, code)
			}
		}

		if told["Go"] != want || told["Rust"] != want {
			t.Errorf("%v\nGo   %s\nRust %s\nwant %s", words, told["Go"], told["Rust"], want)
		}
	}
}
