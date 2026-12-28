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
	var script strings.Builder

	for _, part := range strings.Split(explanation, "   by hand, without the sandbox:\n")[1:] {
		commands, _, _ := strings.Cut(part, "\n\n")
		script.WriteString(commands + "\n")
	}

	return script.String()
}

func TestThePrintedCommandsRepeatTheCaseByHand(t *testing.T) {
	const (
		endOfTheRun = "the end of the run\n"
		directory   = `
find . -mindepth 1 -printf '%p %y %m\n' | sort
find . -type f | sort | while read -r file; do echo "$file"; cat -A "$file"; done
`
		tool = `echo "$1|$2|$USER"; $PAGER` + directory + `rm -f left; cat > typed; cksum typed; echo old > left; chmod 400 left` + directory + `echo 'the end of the run'`
	)

	first := vectorcase.Case{
		Name:  "first",
		Files: []vectorcase.File{{Path: "homeDir/a/note", Text: "-it's 100% \\ {noteDir}\t€\x00\n"}, {Path: "homeDir/bytes", Text: "\xff\x007"}, {Path: "pager", Text: "#!/bin/sh\necho page\n"}},
		Run:   []string{"{noteDir}/it's {homeDir}", ""},
		Stdin: "{noteDir} 5% \\n\n",
	}
	second := vectorcase.Case{
		Name:  "second",
		After: "first",
		Files: []vectorcase.File{{Path: "left", Text: "new\n"}, {Path: "nothing", Text: ""}},
		Run:   []string{"$HOME `id` *", "two\nlines"},
	}
	first.Changed = []vectorcase.Change{{Path: "left", Text: text("old\n")}, {Path: "typed", Text: text(first.Stdin)}}
	second.Changed = []vectorcase.Change{{Path: "left", Text: text("old\n")}, {Path: "typed", Text: text("")}}
	first.Modes = map[string]string{"left": "400"}
	second.Modes = first.Modes

	s := stageWith(t, tool, first, second)

	explained, isThere, err := s.Explain("second")
	if err != nil || !isThere {
		t.Fatalf("explaining: %v", err)
	}

	script := scriptIn(explained)

	for _, ownUmask := range []string{"002", "022", "077"} {
		t.Run("the shell has the umask "+ownUmask, func(t *testing.T) {
			command := exec.Command("sh", "-c", "umask "+ownUmask+"\nset -e\n"+script+"\npwd")
			command.Env = append(command.Environ(), "TMPDIR="+t.TempDir())

			var stderr strings.Builder

			command.Stderr = &stderr

			output, err := command.Output()
			runs := strings.Split(string(output), endOfTheRun)

			if err != nil || stderr.String() != "" || len(runs) != 3 {
				t.Fatalf("running by hand: %v\n%s\n%s%s", err, script, output, stderr.String())
			}

			for i := range s.Cases {
				s.Cases[i].Stdout = strings.ReplaceAll(runs[i], strings.TrimSpace(runs[2])+"/noteDir", "{noteDir}") + endOfTheRun
				s.Cases[i].Stdout = strings.ReplaceAll(s.Cases[i].Stdout, strings.TrimSpace(runs[2])+"/homeDir", "{homeDir}")
			}

			if got := reasonsOf(t, s); got != "" {
				t.Errorf("the runner and the printed commands differ\n%s\n%s", got, script)
			}
		})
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
			"plain\n\n1. the run of the case plain\n   writes homeDir/a with \"old\" and the mode 644\n   starts " + s.Tool + " in a sandbox without a network and with an empty home directory\n     word 1  \"show\"\n     word 2  \"--dir={noteDir}\"\n     variable PATH=/usr/bin:/bin\n",
			"     variable HOME={homeDir}\n", "   types \"y\\n\"\n   stops after 1m0s\n   expects the exit code 3\n   expects stdout \"a\\n\"\n   expects stderr \"b\\n\"\n",
			"   expects that homeDir/a is gone\n   expects homeDir/b with \"new\"\n   expects the mode 600 of homeDir/b\n   expects the mode 644 of every other new file and no other change\n",
		},
		"editor": {
			"     step 1  open in homeDir/a\n       expects the findings []\n     step 2  change in homeDir/a\n       new text of the file \"tea\"\n       expects the findings of homeDir/b [\"1:1-1 tea\"]\n     step 3  jump 1:2 in homeDir/a\n       expects [\"homeDir/b:1:1-1\"]\n   stops each step after 1m0s\n",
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
