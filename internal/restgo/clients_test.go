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

package restgo_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	noAnswer   = ""
	foundNote  = `{"noteId":"1","text":"hey"}`
	silence    = "nothing for a long time"
	shortLimit = 500 * time.Millisecond

	limitOfASilentServer = 1500 * time.Millisecond
	limitOfALongStream   = 4 * time.Second
)

var formOfATraceParent = regexp.MustCompile(`^00-[0-9a-f]{32}-[0-9a-f]{16}-01$`)

type clientCall struct {
	token string
	limit time.Duration
	words []string
	env   []string
}

func call(words ...string) clientCall {
	return clientCall{token: ticket, limit: longestAnswer, words: words}
}

func (c clientCall) within(limit time.Duration) clientCall {
	c.limit = limit

	return c
}

func (c clientCall) with(token string) clientCall {
	c.token = token

	return c
}

func (c clientCall) then(next clientCall) clientCall {
	c.words = append(append(slices.Clone(c.words), "then"), next.words...)

	return c
}

func (c clientCall) times(count int) clientCall {
	repeated := c
	for range count - 1 {
		repeated = repeated.then(c)
	}

	return repeated
}

func (p *program) ask(t *testing.T, url string, c clientCall) string {
	t.Helper()

	var stdout, stderr strings.Builder

	command := exec.Command(p.probe, append([]string{url, fmt.Sprint(c.limit.Milliseconds()), c.token}, c.words...)...)
	command.Env, command.Stdout, command.Stderr = append([]string{}, c.env...), &stdout, &stderr

	if err := command.Run(); err != nil {
		t.Errorf("the %s client fails for %q: %v\n%s", p.language, c.words, err, stderr.String())
	}

	log := ""

	for line := range strings.Lines(stderr.String()) {
		if start := "reading the event stream: "; strings.HasPrefix(line, start) {
			line = start + "the cause\n"
		}

		log += line
	}

	return stdout.String() + log
}

func answer(status, body string) string {
	return fmt.Sprintf("HTTP/1.1 %s\r\nconnection: close\r\ncontent-length: %d\r\n\r\n%s", status, len(body), body)
}

func refusal(status string, fields map[string]any) string {
	return answerOfType("application/problem+json", status, string(must(json.Marshal(fields))))
}

func answerOfType(contentType, status, body string) string {
	return strings.Replace(answer(status, body), "\r\n", "\r\ncontent-type: "+contentType+"\r\n", 1)
}

type fakeServer struct {
	url  string
	lock sync.Mutex
	seen []string
}

func (s *fakeServer) requests() string {
	s.lock.Lock()
	defer s.lock.Unlock()

	return strings.Join(s.seen, "\n")
}

func (s *fakeServer) take(connection net.Conn) int {
	request, err := http.ReadRequest(bufio.NewReader(connection))
	if err != nil {
		return -1
	}

	body, _ := io.ReadAll(request.Body)

	var value any
	if json.Unmarshal(body, &value) == nil {
		body, _ = json.Marshal(value)
	}

	headers := []string{}

	for name, texts := range request.Header {
		if name == "Referer" {
			texts = []string{strings.TrimPrefix(texts[0], s.url)}
		}

		if name == "Traceparent" && len(texts) == 1 && formOfATraceParent.MatchString(texts[0]) {
			texts = []string{"a trace"}
		}

		if name != "Content-Length" {
			headers = append(headers, fmt.Sprintf("%s=%q", name, texts))
		}
	}

	slices.Sort(headers)
	s.lock.Lock()
	defer s.lock.Unlock()

	s.seen = append(s.seen, fmt.Sprintf("%s %s %s %s", request.Method, request.RequestURI, strings.Join(headers, " "), body))

	return len(s.seen) - 1
}

func startFake(t *testing.T, pause time.Duration, answers ...string) *fakeServer {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = listener.Close() })

	server := &fakeServer{url: "http://" + listener.Addr().String()}

	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}

			go func() {
				defer func() { _ = connection.Close() }()

				at := server.take(connection)
				if at < 0 {
					return
				}

				for part := range strings.SplitSeq(answers[min(at, len(answers)-1)], silence) {
					time.Sleep(pause)
					_, _ = io.WriteString(connection, part)
				}
			}()
		}
	}()

	return server
}

func callsOfAStory() []clientCall {
	texts := []string{"1", "a b/ü", "../1", "?after=1", "#1", "%2e%2e", "a+b", `\1`, `"`, "🎉"}
	calls := []clientCall{call("writeNote", ""), call("writeNote", "seven", "7"), call("dropNote", guest+"-seven")}

	for _, text := range texts {
		calls = append(calls, call("writeNote", text), call("findNote", guest+"-"+text))
	}

	for _, id := range []string{"unknown", "", ".", "..", "x/../" + guest + "-1", guest + "-1?after=1", guest + "%2D1"} {
		calls = append(calls, call("findNote", id), call("dropNote", id))
	}

	calls = append(calls,
		call("listNotes", guest), call("listNotes", guest, "none", "2"), call("listNotes", guest, guest+"-a b/ü", "1"),
		call("listNotes", guest, guest+"-#1"), call("listNotes", guest, "none", "-1"), call("listNotes", "nobody & ü/=+"),
		call("watchNotes", guest, "an event"), call("dropNote", guest+"-an event"),
		call("dropNote", guest+"-1").with("another\r\nX-Other: "+ticket), call("writeNote", "1").with("another ticket"), call("watchNotes", guest).with("another ticket"), call("dropNote", guest+"-1").with(""),
		call("writeNote", "1").with("!the file is gone"), call("dropNote", ".").with("!the file is gone"), call("findNote", guest+"-1").with("!the file is gone"),
	)

	for _, reason := range []string{"invalid", "stale", "many", "other", "", "a reason & more"} {
		calls = append(calls, call("refuse", reason))
	}

	for _, text := range texts {
		calls = append(calls, call("dropNote", guest+"-"+text))
	}

	story := []clientCall{}

	for _, next := range append(calls, call("listNotes", guest)) {
		if last := len(story) - 1; last >= 0 && story[last].token == next.token {
			story[last] = story[last].then(next)
		} else {
			story = append(story, next)
		}
	}

	return story
}

func compareTheClients(t *testing.T, inGo, inRust *program) {
	t.Helper()

	inGo.start(t)
	inRust.start(t)

	compared := comparison{}

	play := func(client, server *program) []string {
		told := ""

		for _, c := range callsOfAStory() {
			told += client.ask(t, "http://"+server.notes, c)
		}

		return strings.Split(told, "\n")
	}

	inRustAlone := play(inRust, inRust)

	for _, pair := range [][2]*program{{inGo, inGo}, {inGo, inRust}, {inRust, inGo}} {
		what := "the " + pair[0].language + " client with the " + pair[1].language + " server, and Rust alone"
		told := play(pair[0], pair[1])

		for i := range min(len(told), len(inRustAlone)) {
			compared.check(t, what, told[i], inRustAlone[i])
		}

		compared.check(t, what, fmt.Sprintf("%d lines", len(told)), fmt.Sprintf("%d lines", len(inRustAlone)))
	}

	t.Log(strings.Join(inRustAlone, "\n"))
}

type fakeCase struct {
	call    clientCall
	pause   time.Duration
	answers []string
}

func casesOfFakeServers() map[string]fakeCase {
	var (
		find   = call("findNote", "1")
		write  = call("writeNote", "secret text")
		drop   = call("dropNote", "1")
		watch  = call("watchNotes", "bob")
		places = call("watchPlaces")

		busy    = answer("503 Service Unavailable", "busy")
		tooMany = answer("429 Too Many Requests", "busy")
		missing = answer("404 Not Found", "gone")
		half    = "HTTP/1.1 200 OK\r\nconnection: close\r\ncontent-length: 90\r\n\r\n{\"noteId\""
		found   = answer("200 OK", foundNote)
		stream  = "HTTP/1.1 200 OK\r\nconnection: close\r\ncontent-type: text/event-stream\r\n\r\n"
	)

	cases := map[string]fakeCase{
		"a server that recovers":                  {find, 0, []string{busy, tooMany, found}},
		"a connection that breaks":                {find, 0, []string{noAnswer, half, found}},
		"a server that stays busy":                {find, 0, []string{busy}},
		"a server that never answers a read":      {find, 0, []string{noAnswer}},
		"an answer that breaks each time":         {find, 0, []string{half}},
		"a refusal that breaks":                   {find, 0, []string{"HTTP/1.1 500 Internal Server Error\r\nconnection: close\r\ncontent-length: 90\r\n\r\n{\"type\""}},
		"a slow server":                           {find.within(shortLimit), time.Second, []string{silence}},
		"a slow answer":                           {find.within(shortLimit), time.Second, []string{found}},
		"a slow body":                             {find.within(shortLimit), time.Second / 10, []string{half + silence + silence + silence + silence + silence + silence}},
		"slow answers that all repeat":            {find.within(10 * shortLimit), 3 * time.Second, []string{busy}},
		"a slow server for a write":               {write.within(shortLimit), time.Second, []string{found}},
		"a slow server for a stream":              {watch.within(shortLimit), time.Second, []string{stream}},
		"a stream that is longer than the limit":  {watch.within(limitOfALongStream), limitOfALongStream / 2, []string{stream + silence + silence + silence + silence + "data: {\"id\":\"late\",\"tone\":\"calm\"}\n\n"}},
		"a redirect of a read":                    {find, 0, []string{"HTTP/1.1 307 Temporary Redirect\r\nconnection: close\r\nlocation: /notes/other\r\ncontent-length: 0\r\n\r\n", found}},
		"a redirect of a write":                   {drop, 0, []string{"HTTP/1.1 308 Permanent Redirect\r\nconnection: close\r\nlocation: /notes/other\r\ncontent-length: 0\r\n\r\n", answer("204 No Content", "")}},
		"a redirect without an address":           {find, 0, []string{answer("302 Found", "")}},
		"a redirect without an end":               {drop, 0, []string{"HTTP/1.1 307 Temporary Redirect\r\nconnection: close\r\nlocation: /notes/1\r\ncontent-length: 0\r\n\r\n"}},
		"a list with a wrong note":                {call("listNotes", "bob"), 0, []string{answer("200 OK", `{"notes":[{"id":"1","author":"bob","links":{"a":1},"text":"t","pages":1,"tone":"calm"}]}`)}},
		"a list with a tone that nobody declared": {call("listNotes", "bob"), 0, []string{answer("200 OK", `{"notes":[{"id":"1","author":"bob","links":{},"text":"","pages":1,"tone":"new"}]}`)}},
		"a place with a wrong id":                 {call("getPlace", "home"), 0, []string{answer("200 OK", `{"name":"home","inside":[{"name":"b","id":"no uuid"}]}`)}},
		"a place with places inside":              {call("getPlace", "home"), 0, []string{answer("200 OK", `{"name":"home","more":1,"inside":[{"name":"b","id":"0b7c6a52-94DE-4e0f-9c3b-0123456789ab","inside":[]}]}`)}},
		"a place with a property that is null":    {call("getPlace", "home"), 0, []string{answer("200 OK", `{"name":"home","id":null}`)}},
		"an answer of an operation without one":   {drop, 0, []string{answer("200 OK", "text")}},
		"events between other lines": {places, 0, []string{
			stream + ": keep-alive\n\nevent: x\ndata: {\"name\":\"a\"}\n\ndata:{\"name\":\"b\"}\ndata:   {\"name\":\"c\"}  \n\n\n\ndata: {\"name\":\"\xff\"}\n\nid: 1\n\ndata: {\"name\":\"never\"}\n",
		}},
		"a reset between events": {places, 0, []string{
			stream + "id: 7f3a-1\n\nid: 7f3a-2\ndata: {\"name\":\"a\"}\n\nevent: reset\nid: 7f3a-9\ndata: {}\n\nevent:reset\n\ndata: {\"name\":\"b\"}\n\n",
		}},
		"wrong events": {places, 0, []string{
			stream + "data: {\"name\":1}\n\ndata: {}\n\ndata: no JSON\n\ndata: [1]\n\ndata: {\"name\":\"b\",\"id\":\"no uuid\"}\n\ndata: {\"name\":\"last\"}\n\n",
		}},
		"events in slow parts": {places, time.Second / 20, []string{stream + "data: {\"na" + silence + "me\":\"a\"}\n" + silence + "\ndata: {\"name\":\"b\"}" + silence + "\n\n"}},
		"events with other ends of a line": {places, 0, []string{
			stream + "data: {\"name\":\"a\"}\r\n\n\ndata: {\"name\":\"b\"}\r\n\r\ndata: {\"name\":\"c\"}\n\n",
		}},
		"a stream that breaks": {places, 0, []string{
			strings.Replace(stream, "content-type", "content-length: 900\r\ncontent-type", 1) + "data: {\"name\":\"a\"}\n\n",
		}},
	}

	for name, read := range map[string]clientCall{"write": write, "deletion": drop, "stream": watch} {
		cases["a busy server for a "+name] = fakeCase{read, 0, []string{busy}}
		cases["too many requests for a "+name] = fakeCase{read, 0, []string{tooMany}}
		cases["a lost connection for a "+name] = fakeCase{read, 0, []string{noAnswer}}
	}

	unusual := fakeCase{answers: []string{missing}}

	for _, body := range []string{
		"text", "", "null", "[]", `{"noteId":1,"text":"hey"}`, `{"noteId":"1"}`, "{\"noteId\":\"\xff\",\"text\":\"\"}",
		foundNote + " " + foundNote, `{"noteId":"1","noteId":"2","text":"hey"}`, `{"noteId":"\ud800","text":"hey"}`,
	} {
		unusual.answers = append(unusual.answers, answer("200 OK", body))
	}

	for _, body := range []string{
		"{}", "[]", "null", "", `"text"`, "\xff\xe4 text", `{"type":"/errors/a"}`, `{"type":1,"title":2,"status":"3","detail":[4]}`, `{"type":null,"detail":null}`,
		"{\"type\":\"/errors/a\",\"detail\":\"a\xffb\"}", `{"type":"/errors/a","title":"t","detail":"m\n\"","other":[1]}`, `{"type":"/errors/a","type":"/errors/b"}`,
		`{"type":"/errors/"}`, `{"type":""}`, `{"type":"about:blank","title":"t"}`, `{"type":"https://example.org/errors/a","title":"t"}`,
		`{"type":"/errors/a","detail":"d","errors":[{"detail":"one"},{"detail":2},{},7,null,{"detail":""},{"detail":"two"}]}`,
		`{"type":"/errors/a","detail":"d ","errors":[{"detail":""}]}`, `{"type":"/errors/a","errors":{"detail":"one"}}`, `{"type":"/errors/a","errors":[{"detail":"one"}]}`, `{"type":"/errors/a","errors":[]} x`,
	} {
		for _, contentType := range []string{"application/problem+json", "Application/Problem+JSON; charset=utf-8", "application/problem+jsonx", "application/json", ""} {
			unusual.answers = append(unusual.answers, answerOfType(contentType, "404 Not Found", body))
		}
	}

	unusual.call = find.times(len(unusual.answers))
	cases["unusual answers"] = unusual

	refusals := fakeCase{}

	for _, status := range []string{
		"300 Multiple Choices", "400 Bad Request", "401 Unauthorized", "403 Forbidden", "404 Not Found", "409 Conflict", "413 x", "414 x", "416 x", "418 x", "422 x", "429 x", "499 x", "500 x", "501 x", "503 x", "599 x",
	} {
		for _, errorType := range []string{"about:blank", "/errors/requestNotValid", "/errors/noteIsUnknown", "/errors/internalServerError", `other "ü"`} {
			refusals.answers = append(refusals.answers, refusal(status, map[string]any{"type": errorType, "title": "the title", "status": 1, "detail": "the detail"}))
		}

		refusals.answers = append(refusals.answers, refusal(status, map[string]any{}))
	}

	refusals.call = drop.times(len(refusals.answers))
	cases["every type of a refusal with every status"] = refusals

	return cases
}

func compareTheClientsWithFakeServers(t *testing.T, inGo, inRust *program) {
	t.Helper()

	for name, test := range casesOfFakeServers() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			told := map[*program]string{}

			for _, client := range []*program{inGo, inRust} {
				server, started := startFake(t, test.pause, test.answers...), time.Now()
				told[client] = client.ask(t, server.url, test.call) + server.requests()

				if strings.Contains(told[client], "\uFFFD") {
					t.Errorf("the %s client replaces bytes that are not valid UTF-8\n%s", client.language, told[client])
				}

				if waited := time.Since(started); strings.Contains(told[client], "timeLimit") && waited < test.call.limit {
					t.Errorf("the %s client waits only %s", client.language, waited)
				}
			}

			if told[inGo] != told[inRust] {
				t.Errorf("\nGo   %s\nRust %s", told[inGo], told[inRust])
			}

			t.Log(told[inGo])
		})
	}
}

func compareTheRedirectsToAnotherServer(t *testing.T, inGo, inRust *program) {
	t.Helper()

	redirect := func(address string) string {
		return "HTTP/1.1 307 Temporary Redirect\r\nconnection: close\r\nlocation: " + address + "\r\ncontent-length: 0\r\n\r\n"
	}

	other := startFake(t, 0, answer("200 OK", foundNote))
	host := strings.TrimPrefix(other.url, "http://")
	calls := call("dropNote", "1").then(call("findNote", "1")).then(call("writeNote", "a secret text")).then(call("watchNotes", "bob"))

	for address, want := range map[string]string{
		"http://" + host + "/notes/1?secret=1":     "http://" + host,
		"https://" + host + "/notes/1":             "https://" + host,
		"http://user:password@" + host + "/":       "http://" + host,
		"http://sub.example.org:80/notes/1":        "http://sub.example.org",
		"HTTPS://Sub.Example.org:443/notes/1#part": "https://sub.example.org",
		"//127.0.0.1/notes/1":                      "http://127.0.0.1",
		"http://[::1]:1/":                          "http://[::1]:1",
		"http://[::1":                              "",
		"http://a b/":                              "",
	} {
		t.Run(address, func(t *testing.T) {
			told := map[*program]string{}

			for _, client := range []*program{inGo, inRust} {
				first := startFake(t, 0, redirect("/notes/2"), redirect(address))
				told[client] = client.ask(t, first.url, calls)
				told[client] = strings.ReplaceAll(told[client]+first.requests(), first.url, "the first server")

				if stops := strings.Count(told[client], "stopped a redirect from the first server to "+want+", "); want != "" && stops != 4 {
					t.Errorf("the %s client stops %d of 4 redirects\n%s", client.language, stops, told[client])
				}
			}

			if told[inGo] != told[inRust] {
				t.Errorf("\nGo   %s\nRust %s", told[inGo], told[inRust])
			}

			t.Log(told[inGo])
		})
	}

	if other.requests() != "" {
		t.Errorf("the other server gets\n%s", other.requests())
	}

	for user, want := range map[string]string{"user:p%40ss": "Basic dXNlcjpwQHNz", "user": "Basic dXNlcjo="} {
		told := map[*program]string{}

		for _, client := range []*program{inGo, inRust} {
			server := startFake(t, 0, redirect("/notes/2"), answer("200 OK", foundNote))
			told[client] = client.ask(t, strings.Replace(server.url, "//", "//"+user+"@", 1), call("findNote", "1")) + server.requests()
		}

		if told[inGo] != told[inRust] || strings.Count(told[inGo], want) != 2 {
			t.Errorf("the client of %s\nGo   %s\nRust %s", user, told[inGo], told[inRust])
		}
	}
}

func compareTheClientsWithoutAServer(t *testing.T, inGo, inRust *program) {
	t.Helper()

	compared := comparison{}

	for _, url := range []string{"http://" + programtest.FreeAddress(t), "no address", "", "ftp://127.0.0.1", "http://[::1", "http://127.0.0.1:99999"} {
		calls := call("findNote", "1").then(call("writeNote", "1")).then(call("watchPlaces"))
		compared.check(t, fmt.Sprintf("the address %q", url), inGo.ask(t, url, calls), inRust.ask(t, url, calls))
	}
}

func onlyTheTimeLimitEndsAConnectionOfAClient(t *testing.T, inGo, inRust *program) {
	t.Helper()

	silent := programtest.SilentServer(t)

	for _, p := range []*program{inGo, inRust} {
		p.start(t, "--places-client-base-url=http://"+silent, fmt.Sprintf("--places-client-default-operation-time-limit=%.0fs", longerThanEachHiddenLimit.Seconds()))

		client := dial(t, p.players)
		if _, err := io.WriteString(client, request("GET", "/places/a", "")); err != nil {
			t.Fatal(err)
		}

		if limit := programtest.LimitOfTheConnection(t, p.process.Pid, silent); limit != longerThanEachHiddenLimit {
			t.Errorf("a connection of the %s client ends after %s without an answer, want %s", p.language, limit, longerThanEachHiddenLimit)
		}

		_ = client.Close()
	}
}

func compareTheLoginThroughAClient(t *testing.T, inGo, inRust *program) {
	t.Helper()

	refused := func(status, errorType string) string {
		return refusal(status, map[string]any{"type": errorType, "detail": "a text of the login server"})
	}

	const blank, unauthorized, internalServerError = "about:blank", "401 ", "500 "

	remove := "DELETE /notes/a HTTP/1.1\r\nhost: a\r\nconnection: close\r\nauthorization: Bearer the/ticket\r\n\r\n"

	for name, test := range map[string]struct{ answer, want string }{
		"a person":                          {answer("200 OK", `{"accountId":"`+guest+`"}`), "404 "},
		"a person without a UUID":           {answer("200 OK", `{"accountId":"linus"}`), internalServerError},
		"an answer of another form":         {answer("200 OK", `{"accountId":1}`), internalServerError},
		"a refused ticket":                  {refused("401 Unauthorized", blank), unauthorized},
		"a ticket that is not valid":        {refused("400 Bad Request", "/errors/requestNotValid"), unauthorized},
		"a refusal of the login server":     {refused("403 Forbidden", "/errors/personIsBlocked"), unauthorized},
		"a login server with no place left": {refused("503 Service Unavailable", blank), "503 "},
		"a login server with another path":  {refused("404 Not Found", blank), internalServerError},
		"a login server that is broken":     {refused("500 Internal Server Error", blank), internalServerError},
		"a login server that never answers": {silence, internalServerError},
	} {
		told, pause, limit := map[*program]string{}, time.Duration(0), longestAnswer
		if test.answer == silence {
			pause, limit = time.Second, limitOfASilentServer
		}

		for _, p := range []*program{inGo, inRust} {
			server := startFake(t, pause, test.answer)
			p.start(t, "--ticket-verifier=ticket_verifier_client", "--places-client-base-url="+server.url, fmt.Sprintf("--places-client-default-operation-time-limit=%dms", limit.Milliseconds()))
			told[p] = send(t, p.notes, remove) + server.requests()

			if !strings.HasPrefix(told[p], test.want) || strings.Contains(told[p], "a text of the login server") {
				t.Errorf("%s: the %s program tells %s, want the status %s", name, p.language, told[p], test.want)
			}

			printed := p.printed(t)
			if strings.Contains(test.answer, "a text of the login server") && !strings.Contains(printed, "a text of the login server") {
				t.Errorf("%s: the log of the %s program holds no reason\n%s", name, p.language, printed)
			}

			if strings.Contains(printed, "the/ticket") || strings.Contains(printed, "linus") {
				t.Errorf("%s: the %s program prints the ticket or the id\n%s", name, p.language, printed)
			}

			if strings.Contains(test.answer, "linus") && (!strings.Contains(printed, "getAccount") || !strings.Contains(printed, "accountId")) {
				t.Errorf("%s: the log of the %s program names not the login server and the field\n%s", name, p.language, printed)
			}
		}

		if told[inGo] != told[inRust] {
			t.Errorf("%s\nGo   %s\nRust %s", name, told[inGo], told[inRust])
		}

		t.Log(name + ": " + told[inGo])
	}
}

func aSettingWithoutAUUIDEndsTheStart(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const want = "the setting ticketVerifierSecretId holds no UUID, and an event names a user only by UUID"

	for _, p := range []*program{inGo, inRust} {
		for _, id := range []string{"linus", guest + "0", guest[1:], strings.ReplaceAll(guest, "-", ""), "g" + guest[1:], guest + "\n"} {
			command := p.command(t, "--health-addr="+programtest.FreeAddress(t))
			command.Args[slices.Index(command.Args, "--ticket-verifier-secret-id="+guest)] = "--ticket-verifier-secret-id=" + id

			var printed bytes.Buffer

			command.Env, command.Stderr = []string{"HOME=" + t.TempDir()}, &printed

			if err := command.Start(); err != nil {
				t.Fatal(err)
			}

			timer := time.AfterFunc(longestEnd, func() { _ = command.Process.Kill() })
			err := command.Wait()

			if isInTime := timer.Stop(); !isInTime {
				t.Fatalf("the %s program starts with the id %q", p.language, id)
			}

			if err == nil || !strings.Contains(printed.String(), want) || strings.Contains(printed.String(), strings.TrimSpace(id)) {
				t.Errorf("the %s program with the id %q ends with %v and prints\n%s", p.language, id, err, printed.String())
			}
		}
	}
}

func compareProgramsWithAClient(t *testing.T, inGo, inRust *program) {
	t.Helper()

	compared := comparison{}

	for name, answers := range map[string][]string{
		"a place":          {answer("200 OK", `{"name":"home"}`)},
		"a wrong place":    {answer("200 OK", `{"name":1}`)},
		"a refusal":        {refusal("404 Not Found", map[string]any{"type": "/errors/placeIsUnknown", "detail": "no place"})},
		"a busy server":    {refusal("503 Service Unavailable", map[string]any{"type": "about:blank", "title": "Service Unavailable"})},
		"no answer at all": {silence},
	} {
		told, limit := map[*program]string{}, longestAnswer
		if answers[0] == silence {
			limit = limitOfASilentServer
		}

		for _, p := range []*program{inGo, inRust} {
			server := startFake(t, time.Second, answers...)
			p.start(t, "--places-client-base-url="+server.url+"/", fmt.Sprintf("--places-client-default-operation-time-limit=%dms", limit.Milliseconds()))
			told[p] = send(t, p.players, request("GET", "/places/a%2Fb", "")) + server.requests()
		}

		compared.check(t, name, told[inGo], told[inRust])
		t.Log(name + ": " + told[inGo])
	}
}
