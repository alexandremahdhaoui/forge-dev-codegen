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

package forgelint_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/forgelint"
)

const (
	forgeOfAServer = `name: notes
artifactStorePath: .forge/store.yaml
test:
  - name: unit
    runner: forge://go-test
  - name: e2e
    runner: forge://e2e-test-runner
    spec:
      cases: e2e/cases.yaml
      targets:
        NOTES_ADDR:
          document: api/notes.yaml
          tls: none
      stepLimit:
        default: 5s
      expect:
        default:
          exit: 0
          stdout: ""
          stderr: ""
          mode: "644"
`
	documentOfAServer = `paths:
  /notes:
    post:
      operationId: createNote
      requestBody:
        content:
          application/json:
            schema:
              required:
                - text
              properties:
                text:
                  type: string
                mood:
                  type: string
      responses:
        "201":
          description: Created
        default:
          description: Another failure
          content:
            application/json:
              schema:
                properties:
                  title:
                    type: string
  /notes/{id}:
    get:
      operationId: getNote
      parameters:
        - name: id
          in: path
        - name: words
          in: query
      responses:
        "200":
          description: Found
        "404":
          description: Unknown
`
	storyOfAServer = `a_note:
  steps:
    - call: createNote
      input:
        text: bread
      expect:
        status: 201
    - call: getNote
      input:
        id: a
      expect:
        status: 200
another_note:
  steps:
    - call: createNote
      input:
        text: ""
      expect:
        status: 422
    - call: getNote
      input:
        id: b
      expect:
        status: 404
`
	lastStepOfTheStory = "    - call: getNote\n      input:\n        id: b\n      expect:\n        status: 404\n"
	failedCreate       = "        text: \"\"\n      expect:\n        status: 422\n"
)

func serverWith(t *testing.T, edits ...edit) string {
	t.Helper()

	root := t.TempDir()

	for file, text := range map[string]string{"forge.yaml": forgeOfAServer, "api/notes.yaml": documentOfAServer, cases: storyOfAServer} {
		for _, e := range edits {
			if e.file != file {
				continue
			}

			if !strings.Contains(text, e.before) {
				t.Fatalf("%s holds no %q", file, e.before)
			}

			text = strings.Replace(text, e.before, e.after, 1)
		}

		path := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return root
}

func findingsIn(t *testing.T, root string) []forgelint.Finding {
	t.Helper()

	findings, err := forgelint.Check(forgelint.Options{RootDir: root})
	if err != nil {
		t.Fatalf("checking the server: %v", err)
	}

	return findings
}

func TestTheAnswersCountOverAllStoriesTogether(t *testing.T) {
	if findings := findingsIn(t, serverWith(t)); len(findings) != 0 {
		t.Fatalf("the server has gaps: %+v", findings)
	}
}

func TestAMissingAnswerProposesAStepForTheStoryThatUsesTheOperation(t *testing.T) {
	root := serverWith(t, edit{cases, lastStepOfTheStory, ""})

	const want = `no step proves the answer 404 of the operation getNote
    Only a call to the real server shows that the server gives this answer.
    Add this step to the story a_note in e2e/cases.yaml after the step at line 8, and replace every <REPLACE ...>:

    - call: getNote
      input:
        id: "<REPLACE id>"
      expect:
        status: 404
`

	findings := findingsIn(t, root)
	if len(findings) != 1 || findings[0].Rule != "forge-lint-answer-missing" || findings[0].Path != "api/notes.yaml:38:9" || findings[0].Message != want {
		t.Fatalf("got %+v\nwant %s", findings, want)
	}

	step := strings.ReplaceAll(want[strings.Index(want, "    - call"):], "<REPLACE id>", "c")
	if left := findingsIn(t, serverWith(t, edit{cases, lastStepOfTheStory, ""}, edit{cases, "another_note:\n", step + "another_note:\n"})); len(left) != 0 {
		t.Fatalf("the proposed step leaves %+v", left)
	}
}

func TestTheAnswerDefaultNeedsAnotherStatus(t *testing.T) {
	root := serverWith(t, edit{cases, failedCreate, "        text: a\n      expect:\n        status: 201\n"})

	const want = `    - call: createNote
      input:
        text: "<REPLACE text>"
      expect:
        status: <REPLACE a status other than 201>
        body:
          title: <any>
`

	findings := findingsIn(t, root)
	if len(findings) != 1 || !strings.HasPrefix(findings[0].Message, "no step proves the answer default of the operation createNote\n") || !strings.HasSuffix(findings[0].Message, want) {
		t.Fatalf("got %+v\nwant %s", findings, want)
	}
}

func TestAnOperationThatNoStoryUsesNeedsANewCase(t *testing.T) {
	root := serverWith(t, edit{cases, lastStepOfTheStory, ""}, edit{cases, "    - call: getNote\n      input:\n        id: a\n      expect:\n        status: 200\n", ""})

	const want = `no step proves the answer 200 of the operation getNote
    Only a call to the real server shows that the server gives this answer.
    No story uses the operation. Add this case to e2e/cases.yaml, and replace every <REPLACE ...>:

get_note_answers_200:
  steps:
    - call: getNote
      input:
        id: "<REPLACE id>"
      expect:
        status: 200
`

	findings := findingsIn(t, root)
	if len(findings) != 2 || findings[0].Message != want || !strings.Contains(findings[1].Message, "get_note_answers_404:\n") {
		t.Fatalf("got %+v\nwant %s", findings, want)
	}
}

func TestACleanupStepIsALiveStepToo(t *testing.T) {
	root := serverWith(t, edit{cases, lastStepOfTheStory, "  cleanup:\n" + lastStepOfTheStory})
	if findings := findingsIn(t, root); len(findings) != 0 {
		t.Fatalf("the cleanup proves nothing: %+v", findings)
	}
}

func TestTwoStagesWithOneDocumentCountTogether(t *testing.T) {
	second := strings.NewReplacer("name: e2e", "name: go", "e2e/cases.yaml", "go/cases.yaml", "NOTES_ADDR", "GO_ADDR", "document: api", "document: ./api").Replace(forgeOfAServer[strings.Index(forgeOfAServer, "  - name: e2e"):])
	root := serverWith(t, edit{"forge.yaml", "          mode: \"644\"\n", "          mode: \"644\"\n" + second}, edit{cases, lastStepOfTheStory, ""})

	if err := os.MkdirAll(filepath.Join(root, "go"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, "go/cases.yaml"), []byte("a:\n  steps:\n"+lastStepOfTheStory), 0o600); err != nil {
		t.Fatal(err)
	}

	if findings := findingsIn(t, root); len(findings) != 0 {
		t.Fatalf("the second stage proves nothing: %+v", findings)
	}

	if err := os.WriteFile(filepath.Join(root, "go/cases.yaml"), []byte("a:\n  steps:\n"+strings.Replace(lastStepOfTheStory, "404", "200", 1)), 0o600); err != nil {
		t.Fatal(err)
	}

	if findings := findingsIn(t, root); len(findings) != 1 {
		t.Fatalf("one missing answer of a document of two stages gives %+v", findings)
	}
}

func TestACallProvesNothingForAnotherServerWithTheSameOperation(t *testing.T) {
	const target = "          document: api/notes.yaml\n          tls: none\n"

	root := serverWith(t, edit{"forge.yaml", target, target + "        OTHER_ADDR:\n          document: api/other.yaml\n          tls: none\n"},
		edit{cases, lastStepOfTheStory, strings.Replace(lastStepOfTheStory, "getNote\n", "getNote\n      at: OTHER_ADDR\n", 1)},
		edit{cases, "getNote\n      input:\n        id: a\n", "getNote\n      at: NOTES_ADDR\n      input:\n        id: a\n"})

	other := documentOfAServer[strings.Index(documentOfAServer, "  /notes/{id}:"):]
	if err := os.WriteFile(filepath.Join(root, "api/other.yaml"), []byte("paths:\n"+other), 0o600); err != nil {
		t.Fatal(err)
	}

	findings := findingsIn(t, root)
	if len(findings) != 2 ||
		!strings.HasPrefix(findings[0].Path, "api/notes.yaml:") || !strings.Contains(findings[0].Message, "the answer 404") || !strings.Contains(findings[0].Message, "      at: NOTES_ADDR\n") ||
		!strings.HasPrefix(findings[1].Path, "api/other.yaml:") || !strings.Contains(findings[1].Message, "the answer 200") || !strings.Contains(findings[1].Message, "      at: OTHER_ADDR\n") {
		t.Fatalf("got %+v", findings)
	}
}

func TestAProposalNamesAValueOnceWhenThePathAndTheBodyHoldIt(t *testing.T) {
	const parameters = "        - name: words\n          in: query\n"

	root := serverWith(t, edit{cases, lastStepOfTheStory, ""}, edit{"api/notes.yaml", parameters, parameters +
		"      requestBody:\n        content:\n          application/json:\n            schema:\n              required:\n                - id\n                - text\n"})

	const want = "      input:\n        id: \"<REPLACE id>\"\n        text: \"<REPLACE text>\"\n      expect:\n"
	if findings := findingsIn(t, root); len(findings) != 1 || !strings.Contains(findings[0].Message, want) {
		t.Fatalf("got %+v", findings)
	}
}

func TestTheProposedStepFollowsTheLastUseInTheStory(t *testing.T) {
	const firstRead = "        id: a\n      expect:\n        status: 200\n"

	findings := findingsIn(t, serverWith(t, edit{cases, lastStepOfTheStory, ""}, edit{cases, firstRead, firstRead + "    - call: getNote\n      input:\n" + firstRead}))
	if len(findings) != 1 || !strings.Contains(findings[0].Message, "Add this step to the story a_note in e2e/cases.yaml after the step at line 13,") {
		t.Fatalf("got %+v", findings)
	}
}

func TestAWrongCallStopsTheLinterWithItsPlace(t *testing.T) {
	root := serverWith(t, edit{cases, "call: getNote", "call: findNote"})

	const want = `the stage e2e: reading e2e/cases.yaml: line 8: case "a_note": call findNote: no target has this operation`
	if _, err := forgelint.Check(forgelint.Options{RootDir: root}); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got  %v\nwant %s", err, want)
	}
}
