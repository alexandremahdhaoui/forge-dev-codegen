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

package caserun

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

const server = `encoding=positionEncoding
list=diagnostics
file="file://$HOME/a"
at='"start":{"line":0,"character":2},"end":{"line":0,"character":4}'
%s
send() { printf 'Content-Length: %%d\r\n\r\n%%s' "${#1}" "$1"; }
while read -r length; do
  length=${length#*: }
  length=${length%%$'\r'}
  [ -z "$deaf" ] || [ "$length" -lt 100000 ] || exec sleep 30
  read -r
  read -r -N "$length" text
  [[ $text =~ ^\{\"id\":([0-9]+) ]] && id=${BASH_REMATCH[1]}
  case $text in
    *'"method":"initialize"'*) send "{\"id\":$id,\"result\":{\"capabilities\":{\"$encoding\":\"utf-8\"}}}" ;;
    *didOpen*) send "{\"method\":\"textDocument/publishDiagnostics\",\"params\":{\"uri\":\"$file\",\"version\":1,\"$list\":[{\"range\":{$at},\"code\":\"tea\",\"message\":\"no tea\"}]}}" ;;
    *codeAction*) sleep "${late:-0}"; send "{\"id\":$id,\"result\":[]}" ;;
    *definition*) send "{\"id\":$id,\"result\":[{\"uri\":\"$file\",\"range\":{$at}}]}" ;;
    *shutdown*) send "{\"id\":$id,\"result\":null}" ;;
    *'"method":"exit"'*) exit 0 ;;
  esac
done`

func TestTheEditorUnderstandsOnlyWhatARealEditorUnderstands(t *testing.T) {
	open := vectorcase.Step{Action: vectorcase.ActionOpen, File: "homeDir/a", Findings: []string{"1:3-4 tea: no tea"}}
	jump := vectorcase.Step{Action: vectorcase.ActionJump, File: "homeDir/a", Line: 1, Column: 1, Targets: []string{"homeDir/a:1:3-4"}}
	silent := vectorcase.Step{Action: vectorcase.ActionChange, File: "homeDir/a", Text: "tea\n", Findings: []string{}}
	long := vectorcase.Step{Action: vectorcase.ActionChange, File: "homeDir/a", Text: strings.Repeat("tea\n", 1<<18)}
	casesThatWaitForTheLimit := []string{"a change without new findings", "two answers that need more than the limit of one step", "a server that stops reading"}

	for name, test := range map[string]struct {
		change string
		steps  []vectorcase.Step
		want   string
	}{
		"a server that keeps its promises":                      {"", []vectorcase.Step{open, jump}, ""},
		"an encoding under another key":                         {"encoding=PositionEncoding", []vectorcase.Step{open}, "  starting the editor: the server sends {\"capabilities\":{\"PositionEncoding\":\"utf-8\"}}, and the editor does not understand it: the key PositionEncoding has another spelling than positionEncoding"},
		"findings under another key":                            {"list=Diagnostics", []vectorcase.Step{open}, "  step 1 of editor, open in homeDir/a: the server sends "},
		"an address with a query":                               {`file="$file?old#x"`, []vectorcase.Step{open}, "  step 1 of editor, open in homeDir/a: the server sends findings of homeDir/a?old#x, and no step opened this file"},
		"an address of another machine":                         {`file="file://otherhost$HOME/a"`, []vectorcase.Step{open}, "  step 1 of editor, open in homeDir/a: the server names \"file://otherhost/tmp/cases/a/homeDir/a\", and this is no address of a file"},
		"an address of a page":                                  {`file="https://$HOME/a"`, []vectorcase.Step{open}, "  step 1 of editor, open in homeDir/a: the server names "},
		"a line before the first line":                          {`at='"start":{"line":-1,"character":0},"end":{"line":-1,"character":0}'`, []vectorcase.Step{open}, "  step 1 of editor, open in homeDir/a: the server sends "},
		"a column before the first column":                      {`at='"start":{"line":0,"character":-1},"end":{"line":0,"character":0}'`, []vectorcase.Step{open}, "  step 1 of editor, open in homeDir/a: the server sends "},
		"a line after the last line":                            {`at='"start":{"line":9,"character":0},"end":{"line":9,"character":0}'`, []vectorcase.Step{open}, "  step 1 of editor, open in homeDir/a: the findings of homeDir/a are:\n    10:1-1 tea: no tea"},
		"a length below zero":                                   {`printf 'Content-Length: -1\r\n\r\n'`, []vectorcase.Step{open}, "  starting the editor: the server sends a message without its length"},
		"a change without new findings":                         {"", []vectorcase.Step{open, silent}, "  step 2 of editor, change in homeDir/a: the server sends no findings of homeDir/a"},
		"two answers that need more than the limit of one step": {"late=1.2", []vectorcase.Step{open}, "  step 1 of editor, open in homeDir/a: the server gives no answer to textDocument/codeAction within 2s"},
		"a server that stops reading":                           {"deaf=yes", []vectorcase.Step{open, long}, "  step 2 of editor, change in homeDir/a: the server reads no message within 2s"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s := stageWith(t, fmt.Sprintf(server, test.change), vectorcase.Case{
				Name:   "a",
				Files:  []vectorcase.File{{Path: "homeDir/a", Text: "x €\n"}},
				Editor: test.steps,
			})

			if slices.Contains(casesThatWaitForTheLimit, name) {
				s.StepLimit = 2 * time.Second
			}

			got := reasonsOf(t, s)
			if !strings.HasPrefix(got, test.want) || (test.want == "") != (got == "") {
				t.Fatalf("got\n%s\nwant\n%s", got, test.want)
			}
		})
	}
}
