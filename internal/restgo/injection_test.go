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
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
)

const (
	startLineOfTheInjection = "players: a test can make the ports of this program fail, because GAME_INJECT_ERRORS is true\n"
	refusalOfAWish          = `400 "{\"detail\":\"reading the injection: `
	endOfARefusal           = `\",\"status\":400,\"title\":\"Request not valid\",\"type\":\"/errors/requestNotValid\"}" Content-Type="application/problem+json"`
	newNote                 = `{"links":{},"text":"wished","tone":"calm"}`
	wishedNote              = "/notes/guest-wished"
)

var (
	onlyInRust      = regexp.MustCompile(` at line \d+ column \d+|TokenSource\.token, |Content-Length="\d+"`)
	debugTextOfRust = regexp.MustCompile(`ControllerError\(Port\((".*")\)\)`)

	callWithoutARequest = regexp.MustCompile(`^(NotesClient\..*|PlacesClient\.watchPlaces)$`)
)

func wish(id string, rules ...string) string {
	return `{"id": "` + id + `", "rules": [` + strings.Join(rules, ", ") + `]}`
}

func declareTheInjection(t *testing.T, root string) {
	t.Helper()

	goprogramtest.Change(t, root, "wiring.yaml", "envPrefix: GAME\n", "envPrefix: GAME\ninjectErrors:\n  default: false\n")
}

func ruleFor(call, more string) string { return `{"port": "` + call + `", ` + more + `}` }

func (p *program) wished(t *testing.T, call, wish string) string {
	t.Helper()

	header := "forge-injection: " + wish

	switch call {
	case "NoteStore.get":
		return send(t, p.notes, request("GET", wishedNote, "", header))
	case "NoteStore.delete":
		return send(t, p.notes, request("DELETE", wishedNote, "", header))
	case "NoteStore.pageByAuthor":
		return send(t, p.notes, request("GET", "/authors/guest/notes", "", header))
	case "NoteEventSubscribe.subscribe":
		return send(t, p.notes, request("GET", "/authors/guest/notes/stream", "", header))
	case "PlacesClient.getPlace":
		return send(t, p.players, request("GET", "/places/home", "", header))
	case "GoogleVerifier.verify":
		return send(t, p.players, request("POST", "/tokens", `{"token":"a"}`, header))
	case "NoteStore.put", "NoteEventSubscribe.publish", "TicketVerifier.verify":
		return send(t, p.notes, request("POST", "/notes", newNote, header))
	default:
		t.Fatalf("no request of this test reaches the call %q", call)

		return ""
	}
}

func (p *program) namesAfter(t *testing.T, text, wish string) []string {
	t.Helper()

	answer := p.wished(t, "NoteStore.get", wish)

	_, names, isPresent := strings.Cut(answer, text)
	if !isPresent {
		t.Fatalf("the %s program answers %s without %q", p.language, answer, text)
	}

	names, _, _ = strings.Cut(names, `\"`)

	return strings.Split(names, ", ")
}

func (p *program) logAfter(t *testing.T, earlier string) string {
	t.Helper()

	content, err := os.ReadFile(p.stderr)
	if err != nil {
		t.Fatal(err)
	}

	return strings.TrimPrefix(string(content), earlier)
}

func plainText(log string) string {
	if text, err := strconv.Unquote(strings.TrimSpace(log)); err == nil {
		return text + "\n"
	}

	debugText := debugTextOfRust.FindStringSubmatch(log)
	if debugText == nil {
		return log
	}

	text, err := strconv.Unquote(debugText[1])
	if err != nil {
		return log
	}

	return strings.Replace(log, debugText[0], text, 1)
}

func compareTheInjection(t *testing.T, inGo, inRust *program) {
	t.Helper()

	places := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"name":"home"}`)
	}))
	t.Cleanup(places.Close)

	for _, p := range []*program{inGo, inRust} {
		p.start(t, "--places-client-base-url="+places.URL)

		if answer := p.wished(t, "NoteStore.put", "no wish"); !strings.HasPrefix(answer, "201 ") || p.logAfter(t, "") != "" {
			t.Errorf("the %s program without the switch gives %s and the log %q", p.language, answer, p.logAfter(t, ""))
		}

		p.env = []string{"GAME_INJECT_ERRORS=true"}
		p.start(t, "--places-client-base-url="+places.URL)
		p.env = nil

		if log := p.logAfter(t, ""); log != startLineOfTheInjection {
			t.Errorf("the %s program with the switch prints %q", p.language, log)
		}
	}

	compared := comparison{}
	both := func(what, call, wish string) string {
		answers := [2]string{}

		for i, p := range []*program{inGo, inRust} {
			earlier := p.logAfter(t, "")
			answers[i] = textOfALibrary.ReplaceAllString(p.wished(t, call, wish), "$1")
			answers[i] += "\nthe log " + plainText(p.logAfter(t, earlier)) + "\nafterwards " + send(t, p.notes, request("GET", wishedNote, ""))
		}

		compared.check(t, what+" "+wish, answers[0], answers[1])

		return answers[0]
	}

	calls := inGo.namesAfter(t, "the calls are ", wish("a", ruleFor("none", `"delay": "1s", "calls": "every"`)))
	for _, call := range calls {
		if callWithoutARequest.MatchString(call) {
			continue
		}

		names := []string{"failure", "serviceUnavailable", "placeIsUnknown", ""}
		if !strings.HasPrefix(call, "PlacesClient.") {
			names = inGo.namesAfter(t, "its errors are ", wish("a", ruleFor(call, `"error": "none", "when": "beforeCall", "calls": "every"`)))
		}

		for _, name := range names {
			for _, when := range []string{"beforeCall", "afterCall"} {
				id := call + " " + name + " " + when
				got := both("an error", call, wish(id, ruleFor(call, `"error": "`+name+`", "when": "`+when+`", "calls": "every"`)))

				isAccepted := strings.HasPrefix(got, "2")
				if isAccepted || call == "NoteStore.put" && !strings.Contains(got, "\nafterwards 404 ") {
					t.Errorf("%s gives %s", id, got)
				}

				t.Log(id, got)
			}
		}

		if call == "NoteEventSubscribe.subscribe" {
			continue
		}

		both("the same call without a wish for it", call, wish("other", ruleFor("GoogleVerifier.verify", `"error": "failure", "when": "beforeCall", "calls": {"first": 1}`)))
		both("a clean start", "NoteStore.delete", wish("clean", ruleFor("NoteStore.put", `"delay": "1ms", "calls": "every"`)))
	}

	for _, calls := range []string{`{"first": 2}`, `{"rate": 0.5, "seed": 7}`, `{"rate": 0.1, "seed": 18446744073709551615}`, `{"rate": 1, "seed": 0}`} {
		seen := map[string]bool{}

		for range 12 {
			answer := both("a part of the calls", "NoteStore.put", wish(strings.ReplaceAll(calls, `"`, ""), ruleFor("NoteStore.put", `"error": "failure", "when": "beforeCall", "calls": `+calls)))
			seen[answer[:3]] = true
			both("a clean start", "NoteStore.delete", wish("clean", ruleFor("NoteStore.put", `"delay": "1ms", "calls": "every"`)))
		}

		t.Log(calls, seen)
	}

	started := time.Now()
	if got := both("a delay", "NoteStore.put", wish("slow", ruleFor("NoteStore.put", `"delay": "400ms", "calls": "every"`))); !strings.HasPrefix(got, "201 ") || time.Since(started) < 800*time.Millisecond {
		t.Errorf("a slow port answers %s after %s", got, time.Since(started))
	}

	compareTheRefusalsOfWishes(t, inGo, inRust)
}

func compareTheInjectionIntoClients(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const (
		stream = "HTTP/1.1 200 OK\r\nconnection: close\r\ncontent-type: text/event-stream\r\n\r\ndata: "
		note   = `{"id":"1","author":"bob","links":{},"text":"t","pages":1,"tone":"calm"}`
	)

	compared := comparison{}

	for operation, played := range map[string]struct {
		call   clientCall
		answer string
	}{
		"NotesClient.writeNote":    {call("writeNote", "t"), answer("201 Created", note)},
		"NotesClient.findNote":     {call("findNote", "1"), answer("200 OK", foundNote)},
		"NotesClient.dropNote":     {call("dropNote", "1"), answer("204 No Content", "")},
		"NotesClient.listNotes":    {call("listNotes", "bob"), answer("200 OK", `{"notes":[`+note+`]}`)},
		"NotesClient.watchNotes":   {call("watchNotes", "bob"), stream + `{"id":"1","tone":"calm"}` + "\n\n"},
		"NotesClient.refuse":       {call("refuse", "x"), answer("204 No Content", "")},
		"PlacesClient.getPlace":    {call("getPlace", "home"), answer("200 OK", `{"name":"home"}`)},
		"PlacesClient.watchPlaces": {call("watchPlaces"), stream + `{"name":"home"}` + "\n\n"},
	} {
		play := func(port, name, when string) (string, string) {
			told, requests := [2]string{}, [2]string{}
			wished := played.call
			wished.env = []string{"GORACE=atexit_sleep_ms=0", "FORGE_INJECTION=" + wish("a", ruleFor(port, `"error": "`+name+`", "when": "`+when+`", "calls": "every"`))}

			for i, p := range []*program{inGo, inRust} {
				server := startFake(t, 0, played.answer)
				told[i], requests[i] = p.ask(t, server.url, wished), server.requests()
			}

			what := fmt.Sprintf("%s with the error %q %s of %s", operation, name, when, port)
			compared.check(t, what, told[0]+requests[0], told[1]+requests[1])
			t.Log(what, told[0]+requests[0])

			return told[0], requests[0]
		}

		if told, requests := play("NoteStore.get", "failure", "beforeCall"); strings.Contains(told, "with a cause") || requests == "" {
			t.Errorf("%s without a wish for it gives %s after the requests %q", operation, told, requests)
		}

		for _, name := range []string{"failure", "serviceUnavailable", "noteIsUnknown", ""} {
			for _, when := range []string{"beforeCall", "afterCall"} {
				told, requests := play(operation, name, when)
				if !strings.Contains(told, "with a cause") || (requests == "") != (when == "beforeCall") {
					t.Errorf("%s with the error %q %s gives %s after the requests %q", operation, name, when, told, requests)
				}
			}
		}
	}
}

func compareTheRefusalsOfWishes(t *testing.T, inGo, inRust *program) {
	t.Helper()

	const every = `"calls": "every"`

	put := func(more string) string { return wish("a", ruleFor("NoteStore.put", more)) }
	compared := comparison{}

	for _, sent := range []string{
		wish("a"), wish("", ruleFor("NoteStore.put", `"delay": "1s", `+every)), wish("a", "{}"), `{}`, `{"id": "a"}`,
		`{"id": "a", "rules": [], "more": 1}`, put(`"delay": "1s", "calls": "every", "times": 1`),
		wish("a", ruleFor("NoteStore.save", `"delay": "1s", `+every)), wish("a", ruleFor(`quoted\"`, `"delay": "1s", `+every)),
		put(`"error": "missing", "when": "beforeCall", ` + every), put(`"error": "", "when": "beforeCall", ` + every), put(`"error": "failure", ` + every),
		put(`"delay": "1s", "when": "afterCall", ` + every), put(every), put(`"delay": "1s"`), put(`"error": null, "when": null, ` + every),
		put(`"error": "failure", "when": "now", ` + every), put(`"error": "failure", "when": "", ` + every),
		put(`"delay": "1", ` + every), put(`"delay": "0s", ` + every), put(`"delay": "", ` + every), put(`"delay": "s", ` + every),
		put(`"delay": "1.5s", ` + every), put(`"delay": "-1s", ` + every), put(`"delay": "1m", ` + every), put(`"delay": "1 s", ` + every),
		put(`"delay": "1s", "calls": "once"`), put(`"delay": "1s", "calls": null`), put(`"delay": "1s", "calls": 1`), put(`"delay": "1s", "calls": {}`),
		put(`"delay": "1s", "calls": {"rate": 0.5}`), put(`"delay": "1s", "calls": {"seed": 1}`), put(`"delay": "1s", "calls": {"first": 1, "seed": 1}`),
		put(`"delay": "1s", "calls": {"first": -1}`), put(`"delay": "1s", "calls": {"first": 1.5}`), put(`"delay": "1s", "calls": {"rate": "1", "seed": 1}`),
		put(`"delay": "1s", "calls": {"first": 1, "first": 1}`), put(`"delay": "1s", "calls": {"first": null, "rate": 0.5, "seed": 1}`),
		put(`"delay": "1s", "delay": "2s", ` + every), put(`"port": "NoteStore.get", "delay": "1s", ` + every), put(`"error": null, "error": "failure", ` + every),
		`{"id": "a", "id": "b", "rules": []}`, `{"id": "a", "rules": [], "rules": []}`, `{"more": 1, "id": "a", "id": "b"}`, `{"id": "a", "id": "b", "more": 1}`,
		put(`"delay": "1s", "calls": {"first": 0}`), put(`"delay": "1s", "calls": {"rate": 0, "seed": 1}`), put(`"delay": "1s", "calls": {"rate": 1.5, "seed": 1}`),
	} {
		answers := [2]string{}

		for i, p := range []*program{inGo, inRust} {
			answers[i] = onlyInRust.ReplaceAllString(p.wished(t, "NoteStore.get", sent), "")
		}

		compared.check(t, sent, answers[0], answers[1])

		if !strings.HasPrefix(answers[0], refusalOfAWish) || !strings.Contains(answers[0], endOfARefusal) {
			t.Errorf("%s gives %s", sent, answers[0])
		}

		t.Log(sent, answers[0])
	}

	for _, sent := range []string{"", "tea", "[]", "null", "1", put(`"delay": "1s", ` + every)[1:], `{"id": 1, "rules": []}`, `{"id": "a", "rules": 1}`, `{"id": null, "rules": []}`, `{"id": "a", "rules": [1]}`, put(`"error": 1, ` + every), put(`"delay": null, ` + every), put(`"delay": 1, ` + every)} {
		for _, p := range []*program{inGo, inRust} {
			if answer := p.wished(t, "NoteStore.get", sent); !strings.HasPrefix(answer, refusalOfAWish) {
				t.Errorf("the wish %q in the %s program gives %s", sent, p.language, answer)
			}
		}
	}

	if last := fmt.Sprint(inGo.wished(t, "NoteStore.get", put(`"delay": "1ms", `+every))); !strings.HasPrefix(last, "200 ") {
		t.Errorf("a correct wish after the wrong ones gives %s", last)
	}
}
