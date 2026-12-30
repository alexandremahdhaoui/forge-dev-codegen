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
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/livecall"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

const greet = `echo "hello $1"`

func stageWith(t *testing.T, script string, cases ...vectorcase.Case) Stage {
	t.Helper()

	tool := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(tool, []byte("#!/bin/bash\n"+script+"\n"), 0o755); err != nil {
		t.Fatalf("writing the tool: %v", err)
	}

	return Stage{
		Tool: tool,
		Places: []vectorcase.Place{
			{Name: "homeDir", Variable: "HOME"},
			{Name: "noteDir", Variable: "NOTES"},
			{Name: "noteDirOld", Variable: "OLD_NOTES"},
			{Name: "pager", Variable: "PAGER"},
			{Name: "stateDir", Variable: "STATE"},
		},
		StateDir: "stateDir", KeepsRecord: true, Undeclared: []string{"USER"}, StepLimit: time.Minute, ModeOfANewFile: "644", Cases: cases,
	}
}

func reasonsOf(t *testing.T, s Stage) string {
	t.Helper()

	results, err := s.Play(context.Background(), nil)
	if err != nil {
		t.Fatalf("playing the cases: %v", err)
	}

	return strings.Join(results[len(results)-1].Reasons, "\n")
}

func text(s string) *string { return &s }

func TestARunThatKeepsItsPromisesPasses(t *testing.T) {
	for name, test := range map[string]struct {
		script string
		played vectorcase.Case
	}{
		"words and output":                       {greet, vectorcase.Case{Run: []string{"you"}, Stdout: "hello you\n"}},
		"an exit code and the error stream":      {"echo no >&2; exit 3", vectorcase.Case{Stderr: "no\n", Exit: 3}},
		"the input of the person":                {"read answer; echo $answer", vectorcase.Case{Stdin: "y\n", Stdout: "y\n"}},
		"an input that nobody reads":             {"true", vectorcase.Case{Stdin: strings.Repeat("y\n", 1<<17)}},
		"the place in a word and in the output":  {`echo "$1"`, vectorcase.Case{Run: []string{"{noteDir}/a"}, Stdout: "{noteDir}/a\n"}},
		"two places with the same first letters": {`echo "$NOTES $OLD_NOTES"`, vectorcase.Case{Stdout: "{noteDir} {noteDirOld}\n"}},
		"a program that answers":                 {`$PAGER`, vectorcase.Case{Files: []vectorcase.File{{Path: "pager", Text: "#!/bin/sh\necho page\n"}}, Stdout: "page\n"}},
		"the home directory and nothing else":    {"ls /tmp/cases; ls", vectorcase.Case{Stdout: "a\nhomeDir\n"}},
		"a variable that nobody declared":        {"echo $USER; echo $LOGNAME", vectorcase.Case{Stdout: "the tool never declares this variable\n\n"}},
		"the mode of a new file": {`mkdir $NOTES; echo a > $NOTES/a`, vectorcase.Case{
			Changed: []vectorcase.Change{{Path: "noteDir/a", Text: text("a\n")}},
		}},
		"bytes that are no text": {`mkdir $NOTES; cat $HOME/a > $NOTES/a`, vectorcase.Case{
			Files:   []vectorcase.File{{Path: "homeDir/a", Text: "\xff\x00"}},
			Changed: []vectorcase.Change{{Path: "noteDir/a", Text: text("\xff\x00")}},
		}},
		"a removed file and another mode": {`rm $HOME/a; chmod 600 $HOME/b`, vectorcase.Case{
			Files:   []vectorcase.File{{Path: "homeDir/a", Text: "a"}, {Path: "homeDir/b", Text: "b"}},
			Changed: []vectorcase.Change{{Path: "homeDir/a"}},
			Modes:   map[string]string{"homeDir/b": "600"},
		}},
		"a private state directory": {`umask 077; mkdir $STATE; touch $STATE/lock; echo '{"version":1,"files":[]}' > $STATE/written.json`, vectorcase.Case{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			test.played.Name = "a"

			if got := reasonsOf(t, stageWith(t, test.script, test.played)); got != "" {
				t.Fatalf("the case fails\n%s", got)
			}
		})
	}
}

func TestARunThatBreaksAPromiseFailsWithTheReason(t *testing.T) {
	inHome := func(name string) []vectorcase.File {
		return []vectorcase.File{{Path: "homeDir/" + name, Text: "a"}}
	}

	for name, test := range map[string]struct {
		script string
		played vectorcase.Case
		want   string
	}{
		"another output":                       {greet, vectorcase.Case{Run: []string{"me"}, Stdout: "hello you\n"}, "  stdout is \"hello me\\n\"\n  the case expects \"hello you\\n\""},
		"another exit code":                    {"exit 3", vectorcase.Case{}, "  the exit code is 3, the case expects 0"},
		"a signal":                             {"kill -9 $$", vectorcase.Case{}, "  the exit code is signal: killed, the case expects 0"},
		"a file that nobody expects":           {"echo a > left-over", vectorcase.Case{}, "  left-over appeared, and expect.files does not list it"},
		"a file with another text":             {"echo b > $HOME/a", vectorcase.Case{Changed: []vectorcase.Change{{Path: "homeDir/a", Text: text("a\n")}}}, "  homeDir/a is \"b\\n\"\n  the case expects \"a\\n\""},
		"a file that is missing":               {"true", vectorcase.Case{Changed: []vectorcase.Change{{Path: "homeDir/a", Text: text("a\n")}}}, "  homeDir/a is missing, the case expects the file"},
		"a file that stays the same":           {"true", vectorcase.Case{Files: inHome("a"), Changed: []vectorcase.Change{{Path: "homeDir/a", Text: text("b")}}}, "  homeDir/a did not change, leave it out of expect.files"},
		"a file that stays":                    {"true", vectorcase.Case{Files: inHome("a"), Changed: []vectorcase.Change{{Path: "homeDir/a"}}}, "  homeDir/a is still there, the case expects that it is gone"},
		"a removed file that never existed":    {"true", vectorcase.Case{Changed: []vectorcase.Change{{Path: "homeDir/a"}}}, "  homeDir/a never existed, leave it out of expect.files"},
		"a removed file that nobody expects":   {"rm $HOME/a", vectorcase.Case{Files: inHome("a")}, "  homeDir/a is gone, and expect.files does not list it"},
		"a changed file that nobody expects":   {"echo b > $HOME/a", vectorcase.Case{Files: inHome("a")}, "  the content or the mode of homeDir/a changed, and the case does not list it"},
		"a link in the place of a file":        {"ln -s b $HOME/a", vectorcase.Case{Changed: []vectorcase.Change{{Path: "homeDir/a", Text: text("b")}}}, "  homeDir/a is no file, the case expects a file"},
		"an open mode of a new file":           {"umask 0; echo a > $HOME/a", vectorcase.Case{Changed: []vectorcase.Change{{Path: "homeDir/a", Text: text("a\n")}}}, "  the mode of homeDir/a is 666, the case expects 644"},
		"an open mode of a new directory":      {"umask 0; mkdir $NOTES; umask 022; echo a > $NOTES/a", vectorcase.Case{Changed: []vectorcase.Change{{Path: "noteDir/a", Text: text("a\n")}}}, "  the mode of noteDir is 777, the case expects 755"},
		"an open mode of an old directory":     {"chmod 777 $HOME", vectorcase.Case{}, "  the mode of homeDir changed from 755 to 777"},
		"only another mode":                    {"chmod 600 $HOME/a", vectorcase.Case{Files: inHome("a"), Changed: []vectorcase.Change{{Path: "homeDir/a", Text: text("a")}}}, "  only the mode of homeDir/a changed, name it in expect.modes and not in expect.files"},
		"a mode that stays":                    {"true", vectorcase.Case{Files: inHome("a"), Modes: map[string]string{"homeDir/a": "644"}}, "  the mode of homeDir/a did not change, leave it out of expect.modes"},
		"a mode of a file that is new":         {"echo a > $HOME/a", vectorcase.Case{Modes: map[string]string{"homeDir/a": "600"}}, "  homeDir/a is no file before and after the run, name it in expect.files too"},
		"a changed text behind a mode":         {"echo b > $HOME/a; chmod 600 $HOME/a", vectorcase.Case{Files: inHome("a"), Modes: map[string]string{"homeDir/a": "600"}}, "  the content of homeDir/a changed, and expect.files does not list it"},
		"a file in the temporary directory":    {"echo a > /tmp/leak", vectorcase.Case{}, "  /tmp/leak appeared outside of the directory of the case"},
		"a file beside the case":               {"echo a > ../leak", vectorcase.Case{}, "  /tmp/cases/leak appeared outside of the directory of the case"},
		"a file in the state directory":        {"umask 077; mkdir $STATE; echo a > $STATE/copy", vectorcase.Case{}, "  stateDir/copy appeared, and the generated code never writes this file"},
		"an open state directory":              {"mkdir $STATE", vectorcase.Case{}, "  the mode of stateDir is 755, the case expects 700"},
		"a record that names a file of nobody": {`umask 077; mkdir $STATE; echo '{"version":1,"files":[{"place":{"root":"'$NOTES'","name":"a"},"checksum":"0600 0","owner":""}]}' > $STATE/written.json`, vectorcase.Case{}, "  stateDir/written.json does not agree with {noteDir}/a on the disk"},
		"a record that is damaged":             {`umask 077; mkdir $STATE; echo '{' > $STATE/written.json`, vectorcase.Case{}, "  reading stateDir/written.json: the record is damaged"},
		"a record of another version":          {`umask 077; mkdir $STATE; echo '{"version":2,"files":[]}' > $STATE/written.json`, vectorcase.Case{}, "  reading stateDir/written.json: the record has the version 2, and the runner reads the version 1"},
		"a process that stays":                 {"sleep 30 > /dev/null 2>&1 &", vectorcase.Case{}, "  the run left a process behind: sleep 30"},
		"a process that keeps the output open": {"sleep 30 &", vectorcase.Case{}, "  the run left a process behind: sleep 30"},
		"a lock with a text":                   {"umask 077; mkdir $STATE; echo a > $STATE/lock", vectorcase.Case{}, "  stateDir/lock appeared, and the generated code never writes this file"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			test.played.Name = "a"
			if got := reasonsOf(t, stageWith(t, test.script, test.played)); !strings.HasPrefix(got, test.want) {
				t.Fatalf("got\n%s\nwant\n%s", got, test.want)
			}
		})
	}
}

func TestAStepOfAnotherProgramComparesOnlyTheListedFilesAndNoRunComparesTheDirectoryOfGit(t *testing.T) {
	const (
		tool    = "    - run:\n        - write\n        - --api-token=blue-key\n        - --text=a\n        - --force\n"
		another = "    - program:\n        - sh\n        - -e\n"

		creates = "mkdir -p $MEMO_MEMO_DIR/set; cd $MEMO_MEMO_DIR/set; git init --quiet"
		commits = "cd $MEMO_MEMO_DIR/set; git add --all; git -c user.name=ada -c user.email=ada@example.org commit --quiet --allow-empty --message one"
		writesA = "echo a > $MEMO_MEMO_DIR/set/note"

		installs = `echo a > $HOME/a; umask 077; mkdir $MEMO_STATE_DIR
echo '{"version":1,"files":[{"place":{"root":"'$HOME'","name":"a"},"checksum":"0644 '$(sha256sum < $HOME/a | cut -d' ' -f1)'","owner":""}]}' > $MEMO_STATE_DIR/written.json`

		listsA    = `          memoDir/set/note: "a\n"` + "\n"
		listsHome = `          homeDir/a: "a\n"` + "\n"
	)

	step := func(program, script, listed string) string {
		text := program + fmt.Sprintf("      stdin: %q\n      expect:\n        stdout: \"ok\\n\"\n", script+"\necho ok\n")
		if listed != "" {
			text += "        files:\n" + listed
		}

		return text
	}

	for name, test := range map[string]struct {
		steps []string
		want  string
	}{
		"another program changes files that the case does not list": {
			[]string{
				step(another, creates+"; echo b > note; echo a > $HOME/a; umask 077; mkdir $MEMO_STATE_DIR; echo a > $MEMO_STATE_DIR/copy", ""),
				step(another, "rm -r $MEMO_STATE_DIR", ""),
				step(tool, writesA, listsA),
				step(another, "rm $HOME/a; chmod 700 $MEMO_MEMO_DIR", ""),
			}, "",
		},
		"another program edits a file that the tool installed": {
			[]string{step(tool, installs, listsHome), step(another, "echo b > $HOME/a", ""), step(tool, "cat $HOME/a > /dev/null", "")}, "",
		},
		"the tool edits a file that the tool installed": {
			[]string{step(tool, installs, listsHome), step(tool, "echo b > $HOME/a", `          homeDir/a: "b\n"`+"\n")},
			"stateDir/written.json does not agree with {homeDir}/a on the disk",
		},
		"another program and a listed file": {
			[]string{step(another, creates+"; echo b > note; echo b > other", listsA), step(tool, "true", "")},
			`memoDir/set/note is "b\n"`,
		},
		"a listed file that another program leaves alone": {
			[]string{step(another, creates, listsA), step(tool, "true", "")},
			"memoDir/set/note is missing, the case expects the file",
		},
		"the tool creates changes and removes a repository": {
			[]string{
				step(tool, creates, ""),
				step(tool, commits, ""),
				step(tool, writesA, listsA),
				step(tool, commits+"; rm note", "          memoDir/set/note:\n"),
				step(tool, "rm -r $MEMO_MEMO_DIR", "          memoDir/set/.git:\n"),
			}, "",
		},
		"the tool removes a repository that the case does not list": {
			[]string{step(tool, creates, ""), step(tool, "rm -r $MEMO_MEMO_DIR", "")},
			"memoDir/set/.git is gone, and expect.files does not list it",
		},
		"a listed repository that the tool leaves alone": {
			[]string{step(tool, creates, ""), step(tool, "true", "          memoDir/set/.git:\n")},
			"memoDir/set/.git is still there, the case expects that it is gone",
		},
		"the tool writes beside the directory of git": {
			[]string{step(tool, creates+"; echo a > note", "")},
			"memoDir/set/note appeared, and expect.files does not list it",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, err := Read(Options{
				RootDir: "../../demo/memo", Cases: "e2e/cases.yaml", Unsaved: []byte("a:\n  steps:\n" + strings.Join(test.steps, "")),
				Binary: "target/debug/memo", StepLimit: "60s", Defaults: vectorcase.Defaults{Mode: "644"},
			})
			if err != nil {
				t.Fatal(err)
			}

			s.Tool, s.KeepsRecord = stageWith(t, "exec sh -e").Tool, true

			got := reasonsOf(t, s)
			if test.want == "" && got != "" || !strings.Contains(got, test.want) {
				t.Fatalf("got\n%s\nwant\n%s", got, test.want)
			}
		})
	}
}

func TestARunThatNeverEndsFailsAtTheLimitOfTheStage(t *testing.T) {
	s := stageWith(t, "exec sleep 30", vectorcase.Case{Name: "a"})
	s.StepLimit = time.Second

	if got, want := reasonsOf(t, s), "  the run did not end within 1s"; got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestACaseFindsTheFilesOfTheCaseBeforeIt(t *testing.T) {
	first := vectorcase.Case{Name: "first", Changed: []vectorcase.Change{{Path: "homeDir/a", Text: text("a\n")}}}
	second := vectorcase.Case{Name: "second", After: "first", Changed: []vectorcase.Change{{Path: "homeDir/a", Text: text("a\na\n")}}}
	s := stageWith(t, "echo a >> $HOME/a", first, second)

	if got := reasonsOf(t, s); got != "" {
		t.Fatalf("the second case fails\n%s", got)
	}

	s.Cases[0].Changed[0].Text = text("b\n")

	if got, want := reasonsOf(t, s), "  the case first runs first and fails\n  homeDir/a is"; !strings.HasPrefix(got, want) {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestARunReachesNoHomeNoNetworkAndNoWindowsProgram(t *testing.T) {
	server, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("starting a server: %v", err)
	}

	t.Cleanup(func() { _ = server.Close() })

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("finding the home directory: %v", err)
	}

	_, port, _ := net.SplitHostPort(server.Addr().String())
	s := stageWith(t, `[ -d "$1" ] && echo the home directory is there
ls -A /mnt /root 2>/dev/null | grep -v ":$" | grep .
(exec 3<>"/dev/tcp/127.0.0.1/$2") 2>/dev/null && echo the server answers
true`, vectorcase.Case{Name: "a", Run: []string{home, port}})

	outside, err := exec.Command(s.Tool, home, port).Output()
	if err != nil || !strings.HasPrefix(string(outside), "the home directory is there\n") || !strings.HasSuffix(string(outside), "the server answers\n") {
		t.Fatalf("outside of the sandbox the run reaches %q, so this test proves nothing: %v", outside, err)
	}

	if got := reasonsOf(t, s); got != "" {
		t.Fatalf("the run reaches something\n%s", got)
	}
}

func TestNoCaseRunsInASandboxWithAnOpenDoor(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("finding the home directory: %v", err)
	}

	for want, open := range map[string][]string{
		"the directory /home is in reach of the sandbox":                    {"--ro-bind", home, "/home/somebody"},
		"the network device ":                                               {"--share-net"},
		"/mnt is in reach of the sandbox and leads to Windows programs":     {"--dir", "/mnt/c"},
		"/run/WSL is in reach of the sandbox and leads to Windows programs": {"--dir", "/run/WSL/1_interop"},
		"a run can write to /var/tmp, and no case would see the change":     {"--tmpfs", "/var/tmp"},
	} {
		t.Run(want, func(t *testing.T) {
			t.Parallel()

			s := stageWith(t, "true", vectorcase.Case{Name: "a"})

			opened, err := s.openSandbox(context.Background(), "a", open...)
			if err != nil {
				t.Fatalf("opening the sandbox: %v", err)
			}

			tried, err := opened.play(run{Case: "a"})
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("got %v and the reasons %q, want %s", err, tried.reasons, want)
			}
		})
	}
}

func TestAStageWithoutItsProgramRunsNoCase(t *testing.T) {
	s := stageWith(t, "true", vectorcase.Case{Name: "a"})
	s.Tool += "-gone"

	if _, err := s.Play(context.Background(), nil); err == nil || !strings.HasSuffix(err.Error(), "tool-gone is missing, build the tool first") {
		t.Fatalf("got %v", err)
	}
}

func TestAWrongSpecOfTheStageIsRefusedByName(t *testing.T) {
	right := Options{RootDir: "../../demo/memo", Cases: "e2e/cases.yaml", Binary: "target/debug/memo", StepLimit: "60s", Defaults: vectorcase.Defaults{Mode: "644"}}

	s, err := Read(right)
	if err != nil {
		t.Fatalf("reading the stage: %v", err)
	}

	if len(s.Cases) == 0 || s.StateDir != "stateDir" || !s.KeepsRecord || !slices.Contains(s.Undeclared, "USER") || !filepath.IsAbs(s.Tool) {
		t.Errorf("the stage of memo is %+v", s)
	}

	for want, change := range map[string]func(*Options){
		"reading stepLimit.default: ":                   func(o *Options) { o.StepLimit = "" },
		"stepLimit.default is 0s, ":                     func(o *Options) { o.StepLimit = "0s" },
		"reading expect.default: mode is ":              func(o *Options) { o.Defaults.Mode = "" },
		"reading the cases: open ../../demo/memo/e2e/a": func(o *Options) { o.Cases = "e2e/a" },
		"binary is missing, and the run at line ":       func(o *Options) { o.Binary = "" },
		"repeatPause.default is 1s, and no step ":       func(o *Options) { o.RepeatPause = "1s" },
		"targets.A.tls is ":                             func(o *Options) { o.Targets = map[string]livecall.Declared{"A": {}} },
	} {
		wrong := right
		change(&wrong)

		if _, err := Read(wrong); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}
