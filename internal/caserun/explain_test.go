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
	"os/exec"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

func scriptIn(explanation string) string {
	lines := []string{}
	isScript := false

	for line := range strings.Lines(explanation) {
		switch {
		case strings.HasPrefix(line, "   by hand"):
			isScript = true
		case isScript && strings.HasPrefix(line, "     "):
			lines = append(lines, line)
		default:
			isScript = false
		}
	}

	return strings.Join(lines, "")
}

func TestThePrintedCommandsRepeatTheCaseByHand(t *testing.T) {
	const tool = `od -An -tx1 "$HOME/bytes" >&2; cat "$HOME/note"; echo "$1|$2|$USER"; read -r answer; echo "$answer" >> "$HOME/note"; $PAGER`

	first := vectorcase.Case{
		Name:   "first",
		Files:  []vectorcase.File{{Path: "homeDir/note", Text: "-it's 100% \\ {noteDir}\t€\x00\n"}, {Path: "homeDir/bytes", Text: "\xff\x00"}, {Path: "pager", Text: "#!/bin/sh\necho page\n"}},
		Run:    []string{"{noteDir}/it's {homeDir}", ""},
		Stderr: " ff 00\n",
		Stdin:  "y\n",
		Stdout: "-it's 100% \\ {noteDir}\t€\x00\n{noteDir}/it's {homeDir}||the tool never declares this variable\npage\n",
		Changed: []vectorcase.Change{
			{Path: "homeDir/note", Text: text("-it's 100% \\ {noteDir}\t€\x00\ny\n")},
		},
	}
	second := first
	second.Name, second.After, second.Files, second.Stdin = "second", "first", nil, ""
	second.Stdout = strings.Replace(first.Stdout, "\n{", "\ny\n{", 1)
	second.Changed = []vectorcase.Change{{Path: "homeDir/note", Text: text("-it's 100% \\ {noteDir}\t€\x00\ny\n\n")}}

	s := stageWith(t, tool, first, second)
	if got := reasonsOf(t, s); got != "" {
		t.Fatalf("the second case fails, so this test proves nothing\n%s", got)
	}

	explained, isThere, err := s.Explain("second")
	if err != nil || !isThere {
		t.Fatalf("explaining: %v", err)
	}

	script := scriptIn(explained)
	command := exec.Command("sh", "-c", "set -e\n"+script+"\necho\necho \"$PWD\"")
	command.Env = append(command.Environ(), "TMPDIR="+t.TempDir())

	var stderr strings.Builder

	command.Stderr = &stderr

	output, err := command.Output()
	if err != nil || stderr.String() != first.Stderr+second.Stderr {
		t.Fatalf("running by hand: %v\n%s\n%s%s", err, script, output, stderr.String())
	}

	got, directory, _ := strings.Cut(strings.TrimSuffix(string(output), "\n"), "\n\n")

	want := first.Stdout + second.Stdout
	for _, place := range s.Places {
		want = strings.ReplaceAll(want, "{"+place.Name+"}", directory+"/"+place.Name)
	}

	if got+"\n" != want {
		t.Errorf("by hand the case prints\n%q\nwant\n%q\n%s", got, want, script)
	}
}

func TestAnExplanationNamesEveryPartOfTheCase(t *testing.T) {
	s := stageWith(t, "true",
		vectorcase.Case{
			Name: "plain", Run: []string{"show", "--dir={noteDir}"}, Stdin: "y\n", Stdout: "a\n", Stderr: "b\n", Exit: 3,
			Files:   []vectorcase.File{{Path: "homeDir/a", Text: "old"}},
			Changed: []vectorcase.Change{{Path: "homeDir/a"}, {Path: "homeDir/b", Text: text("new")}},
			Modes:   map[string]string{"homeDir/b": "600"},
		},
		vectorcase.Case{Name: "editor", Run: []string{"lsp"}, Editor: []vectorcase.Step{
			{Action: vectorcase.ActionOpen, File: "homeDir/a", Findings: []string{}},
			{Action: vectorcase.ActionChange, File: "homeDir/a", Text: "tea", OtherFindings: map[string][]string{"homeDir/b": {"1:1-1 tea"}}},
			{Action: vectorcase.ActionJump, File: "homeDir/a", Line: 1, Column: 2, Targets: []string{"homeDir/b:1:1-1"}},
		}},
	)

	for name, wants := range map[string][]string{
		"plain": {
			"plain\n\n1. the run of the case plain\n   writes homeDir/a with \"old\" and the mode 644\n   starts " + s.Tool + " in a sandbox without a network and with an empty home directory\n     word 1  show\n     word 2  --dir={noteDir}\n     variable PATH=/usr/bin:/bin\n",
			"     variable HOME={homeDir}\n", "   types \"y\\n\"\n   stops after 20s\n   expects the exit code 3\n   expects stdout \"a\\n\"\n   expects stderr \"b\\n\"\n",
			"   expects that homeDir/a is gone\n   expects homeDir/b with \"new\"\n   expects the mode 600 of homeDir/b\n   expects the mode 644 of every other new file and no other change\n",
		},
		"editor": {
			"     step 1  open in homeDir/a\n       expects the findings []\n     step 2  change in homeDir/a\n       new text of the file \"tea\"\n       expects the findings of homeDir/b [\"1:1-1 tea\"]\n     step 3  jump 1:2 in homeDir/a\n       expects [\"homeDir/b:1:1-1\"]\n   stops each step after 20s\n",
		},
	} {
		explained, _, err := s.Explain(name)
		if err != nil {
			t.Fatalf("explaining %s: %v", name, err)
		}

		for _, want := range wants {
			if !strings.Contains(explained, want) {
				t.Errorf("the explanation of %s\n%s\nholds no\n%s", name, explained, want)
			}
		}
	}

	if _, isThere, _ := s.Explain("nobody"); isThere {
		t.Error("a case that nobody declared has an explanation")
	}
}
