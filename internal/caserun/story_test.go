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
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/apidocument"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/livecall"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

const notesDocument = `paths:
  /notes:
    post:
      operationId: createNote
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Note"
      responses:
        "201":
          $ref: "#/components/responses/Note"
        "202":
          $ref: "#/components/responses/Note"
        "422":
          $ref: "#/components/responses/Problem"
  /notes/{id}:
    parameters:
      - name: id
        in: path
    get:
      operationId: getNote
      parameters:
        - name: words
          in: query
        - name: token
          in: query
          x-secret: true
        - name: x-reader
          in: header
      responses:
        "200":
          $ref: "#/components/responses/Note"
        "404":
          $ref: "#/components/responses/Problem"
    delete:
      operationId: deleteNote
      responses:
        "204":
          description: Gone
        "404":
          $ref: "#/components/responses/Problem"
components:
  responses:
    Note:
      content:
        application/json:
          schema:
            $ref: "#/components/schemas/Note"
    Problem:
      content:
        application/problem+json:
          schema:
            properties:
              title:
                type: string
  schemas:
    Note:
      properties:
        id:
          type: string
        text:
          type: string
        size:
          type: integer
        reads:
          type: integer
        reader:
          type: string
        key:
          type: string
          x-secret: true
        keys:
          type: array
          items:
            type: string
            x-secret: true
        env:
          type: object
          additionalProperties:
            type: array
            items:
              type: string
              x-secret: true
        more:
          type: array
          items:
            $ref: "#/components/schemas/Tree"
    Tree:
      type: array
      items:
        $ref: "#/components/schemas/Tree"
`

type notes struct {
	mutex sync.Mutex
	held  map[string]string
	reads int
	asked []string
	onGet func()
}

func (n *notes) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	n.mutex.Lock()
	defer n.mutex.Unlock()

	if r.Method == http.MethodGet && n.onGet != nil {
		n.onGet()
	}

	n.asked = append(n.asked, r.Method+" "+r.URL.String())
	id := strings.TrimPrefix(r.URL.Path, "/notes/")

	switch {
	case r.Method == http.MethodPost:
		text, _ := io.ReadAll(r.Body)

		var sent struct{ Text string }
		if json.Unmarshal(text, &sent) != nil || sent.Text == "" || r.Header.Get("Content-Type") != "application/json" {
			answer(w, 422, `{"title":"a note needs a text"}`)
			return
		}

		if sent.Text == "slow" {
			time.Sleep(3 * time.Second)
		}

		id = fmt.Sprintf("0b0f4b3e-1c1d-4f7e-9a51-%012d", len(n.held)+1)
		n.held[id] = sent.Text
		answer(w, 201, fmt.Sprintf(`{"id":%q,"text":%q,"size":%d,"key":"blue-key"}`, id, sent.Text, len(sent.Text)))
	case id == "huge":
		answer(w, 404, strings.Repeat(" ", largestAnswer+1))
	case id == "broken":
		panic(http.ErrAbortHandler)
	case id == "moved":
		http.Redirect(w, r, "/notes/unknown", http.StatusFound)
	case n.held[id] == "":
		answer(w, 404, `{"title":"no such note"}`)
	case r.Method == http.MethodDelete:
		delete(n.held, id)
		w.WriteHeader(204)
	default:
		n.reads++
		answer(w, 200, fmt.Sprintf(`{"id":%q,"text":%q,"reads":%d,"reader":%q,"key":"blue-key","keys":["red-key"]}`, id, n.held[id]+r.URL.Query().Get("words"), n.reads, r.Header.Get("x-reader")))
	}
}

func answer(w http.ResponseWriter, status int, body string) {
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func storyStage(t *testing.T, doc string) (Stage, *notes, map[string]string) {
	t.Helper()

	root := t.TempDir()
	write := func(path, text string, mode os.FileMode) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(root, path), []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}

	write("api/notes.yaml", notesDocument, 0o600)
	write("e2e/cases.yaml", doc, 0o600)
	write("bin/ask", "#!/bin/bash\n"+askingScript, 0o755)

	s, err := Read(Options{
		RootDir: root, Cases: "e2e/cases.yaml", StepLimit: "60s", RepeatPause: pauseFor(doc),
		Targets:  map[string]livecall.Declared{"NOTES_ADDR": {Document: "api/notes.yaml", TLS: "none"}},
		Defaults: vectorcase.Defaults{Mode: "644"},
	})
	if err != nil {
		t.Fatalf("reading the stage: %v", err)
	}

	served := &notes{held: map[string]string{}}
	server := httptest.NewServer(served)
	t.Cleanup(server.Close)

	return s, served, map[string]string{"NOTES_ADDR": strings.TrimPrefix(server.URL, "http://")}
}

func pauseFor(doc string) string {
	if strings.Contains(doc, "within:") {
		return "10ms"
	}

	return ""
}

const askingScript = `exec 3<>"/dev/tcp/${1%:*}/${1#*:}" || exit 7
printf 'GET %s HTTP/1.1\r\nHost: a\r\nConnection: close\r\n\r\n' "$2" >&3
tail -1 <&3
echo
`

const wholeStory = `a_note_lives_and_ends:
  steps:
    - call: createNote
      input:
        text: bread
      expect:
        status: 201
        body:
          id: <uuid:note>
          size: <number:size>
    - call: getNote
      input:
        id: "{note}"
        words: " and {size} eggs"
        x-reader: ann
      expect:
        status: 200
        body:
          id: "{note}"
          text: bread and 5 eggs
          reader: ann
    - call: getNote
      input:
        id: "{note}"
      within: 60s
      expect:
        status: 200
        body:
          reads: 4
    - program:
        - ./bin/ask
        - "{NOTES_ADDR}"
        - "/notes/{note}"
      expect:
        stdout: "<any>\"text\":\"bread\",\"reads\":<number:reads>,<any>\n"
    - program:
        - cat
      stdin: "{reads} reads of {note}\n"
      expect:
        stdout: "5 reads of {note}\n"
    - call: deleteNote
      input:
        id: "{note}"
      expect:
        status: 204
    - call: deleteNote
      input:
        id: "{note}"
      expect:
        status: 404
        body:
          title: no such note
`

func playedStory(t *testing.T, s Stage, env map[string]string) string {
	t.Helper()

	results, err := s.Play(context.Background(), env)
	if err != nil {
		t.Fatalf("playing the story: %v", err)
	}

	return strings.Join(results[0].Reasons, "\n")
}

func TestAStoryCreatesReadsAndDeletesANote(t *testing.T) {
	s, served, env := storyStage(t, wholeStory)

	if got := playedStory(t, s, env); got != "" {
		t.Fatalf("the story fails\n%s\nthe server got\n%s", got, strings.Join(served.asked, "\n"))
	}

	if len(served.held) != 0 {
		t.Errorf("the server still holds %v", served.held)
	}
}

const failingStory = `a_note_ends:
  steps:
    - call: createNote
      input:
        text: bread
      expect:
        status: 201
        body:
          id: <uuid:note>
    - call: getNote
      input:
        id: "{note}"
      expect:
        status: 200
        body:
          text: milk
    - program:
        - cat
      expect:
        stdout: "<any:never>"
    - program:
        - pwd
      expect:
        stdout: "<any>"
  cleanup:
    - program:
        - cat
      stdin: "{never}"
      expect:
        stdout: "a"
    - call: deleteNote
      input:
        id: "{note}"
      expect:
        status: 204
`

func TestAStepThatFailsStopsTheStoryAndTheCleanupStillRuns(t *testing.T) {
	s, served, env := storyStage(t, failingStory)

	const want = `  step 2 at line 10: call getNote at NOTES_ADDR
    line 16: body.text is "bread", the case expects "milk"
  the steps 3 to 4 did not run
  step 1 of cleanup at line 26: program cat did not run, because no step returned {never}`
	if got := playedStory(t, s, env); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}

	if len(served.held) != 0 {
		t.Errorf("the cleanup left %v on the server", served.held)
	}
}

func oneStep(step string) string {
	return "a:\n  steps:\n    - " + strings.ReplaceAll(strings.TrimSpace(step), "\n", "\n      ") + "\n"
}

func TestAStepSaysWhyItFails(t *testing.T) {
	for name, test := range map[string]struct{ step, want string }{
		"another status": {
			"call: createNote\ninput:\n  text: bread\nexpect:\n  status: 422",
			"    the status is 201, the case expects 422\n    the answer is {\"id\":\"0b0f4b3e-1c1d-4f7e-9a51-000000000001\",\"key\":\"a hidden value\",\"size\":5,\"text\":\"bread\"}",
		},
		"a secret with another value": {
			"call: createNote\ninput:\n  text: bread\nexpect:\n  status: 201\n  body:\n    key: red-key",
			"    line 9: body.key is \"a hidden value\", the case expects \"red-key\"",
		},
		"an answer without an end": {
			"call: getNote\ninput:\n  id: huge\nexpect:\n  status: 404", "    the answer is larger than 10000000 bytes",
		},
		"a value in the place of null": {
			"call: createNote\ninput:\n  text: bread\nexpect:\n  status: 201\n  body:\n    text: null",
			"    line 9: body.text is \"bread\", the case expects null",
		},
		"an answer that names another address": {
			"call: getNote\ninput:\n  id: moved\nexpect:\n  status: 404", "    the status is 302, the case expects 404",
		},
		"a body where the server sends none": {
			"call: getNote\ninput:\n  id: a\nexpect:\n  status: 404\n  body:\n    title: gone",
			"    line 9: body.title is \"no such note\", the case expects \"gone\"",
		},
		"no answer in time": {
			"call: createNote\ninput:\n  text: slow\nexpect:\n  status: 201", "    the server gave no answer within 2s",
		},
		"a result that never comes": {
			"call: getNote\ninput:\n  id: a\nwithin: 100ms\nexpect:\n  status: 200", " tries within 100ms, and the last one gives\n    the status is 404, the case expects 200",
		},
		"another output": {
			"program:\n  - echo\n  - a\nexpect:\n  stdout: \"{NOTES_ADDR}\\n\"", "    stdout is \"a\\n\"\n    the case expects \"127.0.0.1:",
		},
		"another exit code": {"program:\n  - \"false\"\nexpect:\n  stdout: a", "    the exit code is 1, the case expects 0"},
		"an address that the step does not name": {
			"program:\n  - bash\n  - -c\n  - \"exec 3<>/dev/tcp/127.0.0.1/PORT\"\nexpect:\n  stdout: a", "Connection refused",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, _, env := storyStage(t, wholeStory)
			s, _, own := storyStage(t, oneStep(strings.Replace(test.step, "PORT", portIn(env["NOTES_ADDR"]), 1)))

			if name == "no answer in time" {
				s.StepLimit = 2 * time.Second
			}

			if got := playedStory(t, s, own); !strings.Contains(got, test.want) {
				t.Fatalf("got\n%s\nwant\n%s", got, test.want)
			}
		})
	}
}

const createdNote = `call: createNote
input:
  text: bread
expect:
  status: 201
  body:
    id: <uuid:note>
    key: <any:key>`

func TestASecretOfTheDocumentStaysOutOfEveryReport(t *testing.T) {
	for name, step := range map[string]string{
		"the expected text of another field": "call: getNote\ninput:\n  id: \"{note}\"\nexpect:\n  status: 200\n  body:\n    text: \"{key}\"",
		"a part of an expected text":         "call: getNote\ninput:\n  id: \"{note}\"\nexpect:\n  status: 200\n  body:\n    key: \"x{key}\"",
		"the output of a program":            "program:\n  - echo\n  - \"{key}\"\nexpect:\n  stdout: a",
		"the expected output of a program":   "program:\n  - echo\n  - a\nexpect:\n  stdout: \"{key}\\n\"",
		"an address without an answer":       "call: getNote\ninput:\n  id: broken\n  words: \"{key}\"\nexpect:\n  status: 200",
		"a parameter of the request":         "call: getNote\ninput:\n  id: broken\n  token: red-key\nexpect:\n  status: 200",
		"a field of the request":             "call: createNote\ninput:\n  key: red-key\n  text: red-key\nexpect:\n  status: 201\n  body:\n    text: a",
		"another field of the answer":        "call: createNote\ninput:\n  text: \"{key}\"\nexpect:\n  status: 201\n  body:\n    text: a",
		"an entry of a list":                 "call: getNote\ninput:\n  id: \"{note}\"\nexpect:\n  status: 200\n  body:\n    keys:\n      - a",
		"the answer to another status":       "call: getNote\ninput:\n  id: \"{note}\"\n  words: \"{key}\"\nexpect:\n  status: 404",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, _, env := storyStage(t, oneStep(createdNote)+strings.TrimPrefix(oneStep(step), "a:\n  steps:\n"))

			got := playedStory(t, s, env)
			if !strings.HasPrefix(got, "  step 2 ") || !strings.Contains(got, hiddenValue) || strings.Contains(got, "blue-key") || strings.Contains(got, "red-key") {
				t.Fatalf("got\n%s", got)
			}
		})
	}
}

func TestASecretInsideOfAListStaysHiddenInALaterStep(t *testing.T) {
	read := "call: getNote\ninput:\n  id: \"{note}\"\nexpect:\n  status: 200\n  body:\n    keys:\n      - <any:entry>"
	show := "program:\n  - echo\n  - \"{entry}\"\nexpect:\n  stdout: a"

	s, _, env := storyStage(t, oneStep(createdNote)+strings.TrimPrefix(oneStep(read), "a:\n  steps:\n")+strings.TrimPrefix(oneStep(show), "a:\n  steps:\n"))
	if got := playedStory(t, s, env); !strings.HasPrefix(got, "  step 3 ") || !strings.Contains(got, hiddenValue) || strings.Contains(got, "red-key") {
		t.Fatalf("got\n%s", got)
	}
}

func operationOf(t *testing.T, text, name string) apidocument.Operation {
	t.Helper()

	path := filepath.Join(t.TempDir(), "api.yaml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	d, err := apidocument.Read(path)
	if err != nil {
		t.Fatal(err)
	}

	return d.Operations[slices.IndexFunc(d.Operations, func(o apidocument.Operation) bool { return o.Name == name })]
}

func TestAnAnswerThatTheCaseDoesNotExpectShowsNoSecret(t *testing.T) {
	withoutSecrets := strings.ReplaceAll(notesDocument, "x-secret: true", "nullable: true")

	for name, test := range map[string]struct {
		document string
		status   int
		text     string
		want     string
	}{
		"a status that the document does not declare": {notesDocument, 500, `{"id":"1","key":"fresh-key"}`, `{"id":"1","key":"a hidden value"}`},
		"a field that belongs to another answer":      {notesDocument, 422, `{"title":"a","key":"fresh-key"}`, `{"key":"a hidden value","title":"a"}`},
		"a value deep in an unknown field":            {notesDocument, 500, `{"more":[{"token":{"now":"fresh-key"}}]}`, `{"more":[{"token":"a hidden value"}]}`},
		"a list whose entries have the mark":          {notesDocument, 500, `{"keys":["fresh-key"]}`, `{"keys":"a hidden value"}`},
		"a map whose entries have the mark":           {notesDocument, 500, `{"env":{"TOKEN":["fresh-key"]}}`, `{"env":"a hidden value"}`},
		"a list that belongs to no field":             {notesDocument, 500, `["fresh-key"]`, "a text of 13 bytes, which stays hidden because the document has secrets"},
		"a text beside a document with secrets":       {notesDocument, 500, `fresh-key is wrong`, "a text of 18 bytes, which stays hidden because the document has secrets"},
		"a text beside a document without secrets":    {withoutSecrets, 500, `the note is wrong`, `"the note is wrong"`},
		"no text": {notesDocument, 500, "", "empty"},
	} {
		s := &story{values: values{}}

		tried := s.compare(&vectorcase.Call{Status: 201}, operationOf(t, test.document, "createNote"), test.status, []byte(test.text))
		if got := tried.reasons[len(tried.reasons)-1]; got != "the answer is "+test.want {
			t.Errorf("%s: got %s", name, got)
		}
	}
}

func TestASecretNumberAndAPartOfASecretStayHidden(t *testing.T) {
	document := strings.Replace(notesDocument, "        keys:\n", "        pins:\n          type: array\n          x-secret: true\n        keys:\n", 1)
	o := operationOf(t, document, "createNote")

	want := expectedBody(t, "key: \"blue-<any:part>\"\n")
	s := &story{values: values{}}

	tried := s.compare(&vectorcase.Call{Status: 201, Body: want}, o, 201, []byte(`{"key":"blue-key","pins":[{"now":4711}]}`))
	if len(tried.reasons) != 0 || tried.returned["part"] != "key" {
		t.Fatalf("the step returns %v and says %v", tried.returned, tried.reasons)
	}

	if got := s.secrets.hide("the key 4711 is blue-key"); got != "the a hidden value a hidden value is a hidden value" {
		t.Errorf("got %s", got)
	}
}

func TestALongAnswerNeverEndsInsideOfASecret(t *testing.T) {
	s := &story{secrets: secrets{"blue-key"}}

	for length := range 20 {
		if got := s.shortened(strings.Repeat("a", largestQuote-length) + "blue-key"); strings.Contains(got, "ab") {
			t.Fatalf("the answer ends with %s", got[largestQuote-20:])
		}
	}
}

func TestAReportHidesASecretThatOnlyALaterStepShows(t *testing.T) {
	s, _, env := storyStage(t, oneStep("program:\n  - echo\n  - blue-key\nexpect:\n  stdout: a")+`  cleanup:
    - call: createNote
      input:
        text: bread
      expect:
        status: 201
`)

	if got := playedStory(t, s, env); !strings.Contains(got, "stdout is \"a hidden value\\n\"") || strings.Contains(got, "blue-key") {
		t.Fatalf("got\n%s", got)
	}
}

func TestASecretIsHiddenInEveryFormOfAText(t *testing.T) {
	s := secrets{"a", "a \"b\"<\n/é"}

	for _, format := range []string{"%s", "%q"} {
		if got := s.hide(fmt.Sprintf(format, s[1])); strings.Trim(got, `"`) != hiddenValue {
			t.Errorf("got %s", got)
		}
	}

	for _, text := range []string{shownJSON(s[1]), url.QueryEscape(s[1]), url.PathEscape(s[1])} {
		if got := s.hide(text); strings.Trim(got, `"`) != hiddenValue {
			t.Errorf("got %s", got)
		}
	}
}

func TestTheCleanupKnowsTheValuesOfAFailedStepAndPlaysEachOfItsSteps(t *testing.T) {
	for name, find := range map[string][2]string{
		"another text":   {"    key: <any:key>", "    text: milk"},
		"another status": {"status: 201", "status: 202"},
	} {
		t.Run(name, func(t *testing.T) {
			step := oneStep(strings.Replace(createdNote, find[0], find[1], 1))
			s, served, env := storyStage(t, strings.Replace(step, "<any:key>", "<any>", 1)+`  cleanup:
    - program:
        - "false"
      expect:
        stdout: a
    - call: deleteNote
      input:
        id: "{note}"
      expect:
        status: 204
`)

			got := playedStory(t, s, env)
			if !strings.HasPrefix(got, "  step 1 ") || !strings.Contains(got, "\n  step 1 of cleanup ") || strings.Contains(got, "step 2 of cleanup") {
				t.Fatalf("got\n%s", got)
			}

			if len(served.held) != 0 {
				t.Errorf("the cleanup left %v on the server", served.held)
			}
		})
	}
}

func TestTheCleanupStillRunsAfterTheStageIsStopped(t *testing.T) {
	s, served, env := storyStage(t, oneStep(strings.Replace(createdNote, "    key: <any:key>", "", 1))+`    - call: getNote
      input:
        id: "{note}"
      expect:
        status: 200
  cleanup:
    - call: deleteNote
      input:
        id: "{note}"
      expect:
        status: 204
`)

	ctx, stop := context.WithCancel(context.Background())
	served.onGet = stop

	if _, err := s.Play(ctx, env); err != nil {
		t.Fatal(err)
	}

	served.mutex.Lock()
	defer served.mutex.Unlock()

	if len(served.held) != 0 {
		t.Errorf("the cleanup left %v on the server", served.held)
	}
}

func TestADoorIsOpenOnlyForTheStepThatGivesTheAddressToItsProgram(t *testing.T) {
	const open = "program:\n  - bash\n  - -c\n  - \"exec 3<>/dev/tcp/127.0.0.1/PORT && echo open\"\n  - \"{NOTES_ADDR}\"\nexpect:\n  stdout: \"open\\n\""

	for name, later := range map[string]string{
		"no address":                     strings.Replace(open, "\n  - \"{NOTES_ADDR}\"", "", 1),
		"an address in the expectations": strings.Replace(strings.Replace(open, "\n  - \"{NOTES_ADDR}\"", "", 1), "\"open\\n\"", "\"{NOTES_ADDR}\"", 1),
	} {
		t.Run(name, func(t *testing.T) {
			s, _, env := storyStage(t, oneStep(open)+strings.TrimPrefix(oneStep(later), "a:\n  steps:\n"))
			port := portIn(env["NOTES_ADDR"])

			for i := range s.Cases[0].Steps {
				words := s.Cases[0].Steps[i].Program.Run
				words[2] = strings.Replace(words[2], "PORT", port, 1)
			}

			if got := playedStory(t, s, env); !strings.HasPrefix(got, "  step 2 ") || !strings.Contains(got, "Connection refused") {
				t.Fatalf("got\n%s", got)
			}
		})
	}
}

func TestTwoStepsGiveTheSameAddressToTheirPrograms(t *testing.T) {
	const ask = "program:\n  - ./bin/ask\n  - \"{NOTES_ADDR}\"\n  - /notes/unknown\nexpect:\n  stdout: \"{\\\"title\\\":\\\"no such note\\\"}\\n\""

	s, _, env := storyStage(t, oneStep(ask)+strings.TrimPrefix(oneStep(ask), "a:\n  steps:\n"))
	if got := playedStory(t, s, env); got != "" {
		t.Fatalf("got\n%s", got)
	}
}

func TestLocalhostIsThisMachine(t *testing.T) {
	for _, address := range []string{"localhost:80", "http://localhost:80/notes", "127.0.0.1:80"} {
		if port, err := portOn(address); port != "80" || err != nil {
			t.Errorf("%s leads to the port %q, %v", address, port, err)
		}
	}
}

func portIn(address string) string { return address[strings.LastIndex(address, ":")+1:] }

func TestEachValueOfTheInputTravelsInOnePlace(t *testing.T) {
	o := apidocument.Operation{Method: http.MethodPut, Path: "/notes/{id}", Parameters: []apidocument.Parameter{{Name: "id", In: "path"}}, Body: &apidocument.Schema{}}
	call := &vectorcase.Call{Input: map[string]any{"id": "a/b?c", "text": "bread"}}

	r, err := requestOf(call, o, values{})
	if err != nil {
		t.Fatal(err)
	}

	if got, want := r.address("here:1")+" "+string(r.body), `http://here:1/notes/a%2Fb%3Fc {"text":"bread"}`; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestANameOfThePathAndOfTheBodyGetsTheValueInBothPlaces(t *testing.T) {
	text := strings.Replace(notesDocument, "    get:\n", "    put:\n      operationId: putNote\n      requestBody:\n        content:\n          application/json:\n            schema:\n              $ref: \"#/components/schemas/Note\"\n    get:\n", 1)
	put := operationOf(t, text, "putNote")

	r, err := requestOf(&vectorcase.Call{Input: map[string]any{"id": "a", "text": "bread"}}, put, values{})
	if got, want := r.path+" "+string(r.body), `/notes/a {"id":"a","text":"bread"}`; got != want || err != nil {
		t.Fatalf("got  %s, %v\nwant %s", got, err, want)
	}
}

func TestAnAddressMayStartWithItsScheme(t *testing.T) {
	s, _, env := storyStage(t, oneStep("call: getNote\ninput:\n  id: a\nexpect:\n  status: 404"))
	env["NOTES_ADDR"] = "http://" + env["NOTES_ADDR"]

	if got := playedStory(t, s, env); got != "" {
		t.Fatalf("the story fails\n%s", got)
	}
}

func TestAServerThatIsGoneFailsTheStep(t *testing.T) {
	s, _, _ := storyStage(t, oneStep("call: getNote\ninput:\n  id: a\nexpect:\n  status: 404"))

	for address, want := range map[string]string{
		"127.0.0.1:1": "the server gave no answer: ",
		"nowhere":     `NOTES_ADDR is "nowhere", an address looks like 127.0.0.1:8080`,
	} {
		if got := playedStory(t, s, map[string]string{"NOTES_ADDR": address}); !strings.Contains(got, want) {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
	}
}

func TestAnAddressOfAnotherMachineIsRefusedForAProgram(t *testing.T) {
	s, _, env := storyStage(t, oneStep("program:\n  - cat\n  - \"{FAR}\"\nexpect:\n  stdout: a"))
	env["FAR"] = "10.0.0.1:80"

	const want = "FAR is 10.0.0.1:80, and a program in the sandbox reaches only addresses on 127.0.0.1"
	if got := playedStory(t, s, env); !strings.Contains(got, want) {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestNoStepRunsWhenANameIsWrong(t *testing.T) {
	for name, test := range map[string]struct {
		find, replace, want string
		env                 map[string]string
	}{
		"a name that nobody provides": {
			`- "{NOTES_ADDR}"`, `- "{NOTE_ADDR}"`, `line 30: case "a_note_lives_and_ends": nothing provides {NOTE_ADDR}, the names are NOTES_ADDR`, nil,
		},
		"a target that nobody provides": {"", "", "targets.NOTES_ADDR: nothing provides {NOTES_ADDR}, the names are OTHER", map[string]string{"OTHER": "a"}},
		"no environment":                {"", "", "nothing provides {NOTES_ADDR}, the test environment of the stage provides no value", map[string]string{}},
		"a name that exists already":    {"", "", "the test environment already provides {size}, give the value of the step another name", map[string]string{"NOTES_ADDR": "a", "size": "1"}},
		"a program that is missing":     {"./bin/ask", "./bin/asks", "/bin/asks", nil},
		"a program outside of the path": {"- cat\n", "- no-such-program\n", "the program no-such-program is missing, the runner looked for /usr/bin/no-such-program and /bin/no-such-program", nil},
	} {
		t.Run(name, func(t *testing.T) {
			s, served, env := storyStage(t, strings.Replace(wholeStory, test.find, test.replace, 1))
			if test.env != nil {
				env = test.env
			}

			if _, err := s.Play(context.Background(), env); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}

			if len(served.asked) > 0 {
				t.Errorf("the server got %v", served.asked)
			}
		})
	}
}

func TestTheSandboxOfAStoryLeavesNothingBehind(t *testing.T) {
	doorsNow := func() []string {
		found, err := filepath.Glob(directoryOfTheDoors + "/doors*")
		if err != nil {
			t.Fatal(err)
		}

		return found
	}

	before := doorsNow()
	s, _, env := storyStage(t, wholeStory)

	if got := playedStory(t, s, env); got != "" {
		t.Fatalf("the story fails\n%s", got)
	}

	for _, left := range doorsNow() {
		if !slices.Contains(before, left) {
			t.Errorf("%s is still there", left)
		}
	}
}

func TestAnExplanationOfAStoryShowsEachStepAndItsCommands(t *testing.T) {
	s, _, env := storyStage(t, wholeStory+`  cleanup:
    - program:
        - cat
      stdin: "{size}"
      expect:
        stdout: "<number>"
`)

	explained, _, err := s.Explain("a_note_lives_and_ends")
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"\n1. call createNote, line 3\n   sends POST /notes to {NOTES_ADDR}, the document is api/notes.yaml\n     body {\"text\":\"bread\"}\n   stops after 1m0s\n   expects the status 201\n   expects \"<uuid:note>\" in body.id\n",
		"   by hand:\n     curl -i -X POST -H 'Content-Type: application/json' -d '{\"text\":\"bread\"}' http://\"${NOTES_ADDR#http://}\"/notes\n",
		"   sends GET /notes/{note} to {NOTES_ADDR}",
		"     header x-reader is ann\n",
		"3. call getNote, line 22\n   repeats the step for 1m0s with a pause of 10ms until the result is right\n",
		"\nthe cleanup runs after the last step, and also after a step that fails\n\n8. program cat, line 54\n",
		"/bin/ask in a sandbox that reaches only the addresses in {NOTES_ADDR} and with an empty home directory\n     word 1  \"{NOTES_ADDR}\"\n",
	} {
		if !strings.Contains(explained, want) {
			t.Errorf("the explanation\n%s\nholds no\n%s", explained, want)
		}
	}

	script := "set -e\nNOTES_ADDR=http://" + env["NOTES_ADDR"] + "\nnote=a%20b\nsize=5\nreads=4\n"
	for line := range strings.Lines(explained) {
		if command := strings.TrimSpace(line); strings.HasPrefix(command, "curl ") {
			script += command + " -s\n"
		}
	}

	output, err := exec.Command("sh", "-c", script).CombinedOutput()
	if err != nil || !strings.Contains(string(output), "201 Created") || !strings.Contains(string(output), "no such note") {
		t.Errorf("the commands give %v\n%s\n%s", err, script, output)
	}
}
