// Copyright 2024 Alexandre Mahdhaoui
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

package clirust_test

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clippylist"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	demo            = "../../demo/memo"
	memoDescription = "Keep one short text for each day"
	memoToken       = "a-token-of-the-test"
)

var filesOfAPerson = []string{
	"Cargo.toml", "controllers.yaml", "wiring.yaml", "forge.yaml", "forge-dev.yaml", "api/memo.v1.yaml",
	"src/driver/cli/forge-dev.yaml", "src/driver/cli/cli.yaml", "src/driver/rest/forge-dev.yaml",
	"src/controller/memo_controller.rs", "src/controller/show_controller.rs", "src/controller/write_controller.rs",
}

func write(t *testing.T, root, path, content string) {
	t.Helper()
	programtest.Write(t, root, path, content)
}

func read(t *testing.T, path string) string {
	t.Helper()

	return programtest.Read(t, filepath.Dir(path), filepath.Base(path))
}

var builtMemo struct {
	once    sync.Once
	root    string
	program string
}

func TestMain(m *testing.M) {
	code := m.Run()

	if builtMemo.root != "" {
		_ = os.RemoveAll(builtMemo.root)
	}

	os.Exit(code)
}

func programsOfMemo(t *testing.T) string {
	t.Helper()

	builtMemo.once.Do(func() {
		root, err := os.MkdirTemp("", "memo")
		if err != nil {
			t.Fatalf("creating the directory of the test tool: %v", err)
		}

		builtMemo.root = root
		builtMemo.program = build(t, memoCrateIn(t, root))
	})

	if builtMemo.program == "" {
		t.Fatal("the test tool does not build, another test holds the reason")
	}

	return builtMemo.program
}

func memoCrate(t *testing.T) string {
	t.Helper()

	return memoCrateIn(t, t.TempDir())
}

func memoCrateIn(t *testing.T, root string) string {
	t.Helper()

	for _, file := range filesOfAPerson {
		write(t, root, file, programtest.Read(t, demo, file))
	}

	write(t, root, "e2e/zz_generated_cases.rs", "fn main() {}\n")

	if err := os.CopyFS(root, os.DirFS("testdata/memo")); err != nil {
		t.Fatalf("copying the examples: %v", err)
	}

	if err := os.Symlink(clippylist.File, filepath.Join(root, clippylist.Link)); err != nil {
		t.Fatalf("linking the list of clippy: %v", err)
	}

	programtest.Change(t, root, "src/driver/cli/forge-dev.yaml", "description: "+memoDescription, `description: "`+strings.Replace(memoDescription, " ", `\n`, 1)+`"`)
	programtest.Build(t, root)

	return root
}

type memo struct {
	binary string
	home   string
	env    []string
	stderr io.Writer
}

func buildMemo(t *testing.T) memo {
	t.Helper()

	return memo{binary: filepath.Join(programsOfMemo(t), "memo")}
}

func build(t *testing.T, root string) string {
	t.Helper()

	target := filepath.Join(root, "target")
	programtest.MustCargo(t, root, target, "clippy", "--all-targets", "--", "-D", "warnings")

	if out := programtest.MustCargo(t, root, target, "build"); strings.Contains(out, "warning") {
		t.Fatalf("the test tool builds with a warning\n%s", out)
	}

	programtest.MustCargo(t, root, target, "test")

	return filepath.Join(target, "debug")
}

func (m memo) inNewHome(t *testing.T) memo {
	t.Helper()

	m.home = t.TempDir()

	for _, directory := range []string{"memos", "other"} {
		if err := os.Mkdir(filepath.Join(m.home, directory), 0o755); err != nil {
			t.Fatalf("creating a directory for the memos: %v", err)
		}
	}

	return m
}

func (m memo) keep(t *testing.T, name, content string) {
	t.Helper()

	write(t, m.home, filepath.Join("memos", name), content)

	if err := os.Chmod(filepath.Join(m.home, "memos", name), 0o600); err != nil {
		t.Fatalf("setting the mode of %s: %v", name, err)
	}
}

func (m memo) command(args ...string) *exec.Cmd {
	cmd := exec.Command(m.binary, args...)
	cmd.Dir = m.home
	cmd.Env = append([]string{
		"HOME=" + m.home,
		"PATH=" + os.Getenv("PATH"),
		"MEMO_API_TOKEN=" + memoToken,
		"MEMO_HEALTH_ADDR=127.0.0.1:0",
		"MEMO_OBSERVABILITY=observability_directory",
		"MEMO_OBSERVABILITY_DIRECTORY_PATH=" + filepath.Join(m.home, "observability"),
		"MEMO_MEMO_SQLITE_PATH=" + filepath.Join(m.home, "memo.db"),
	}, m.env...)

	return cmd
}

type result struct {
	out  string
	err  string
	code int
}

func (m memo) run(t *testing.T, answer string, args ...string) result {
	t.Helper()

	cmd := m.command(args...)
	cmd.Stdin = strings.NewReader(answer)

	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs

	err := cmd.Run()

	var exited *exec.ExitError
	if err != nil && !errors.As(err, &exited) {
		t.Fatalf("starting memo %v: %v", args, err)
	}

	t.Logf("$ memo %s\n%s%s[exit code %d]", strings.Join(args, " "), out.String(), errs.String(), cmd.ProcessState.ExitCode())

	return result{
		out:  strings.ReplaceAll(out.String(), m.home, "HOME"),
		err:  strings.ReplaceAll(errs.String(), m.home, "HOME"),
		code: cmd.ProcessState.ExitCode(),
	}
}

func (r result) check(t *testing.T, code int, out, errs string) {
	t.Helper()

	if r.code != code || r.out != out || r.err != errs {
		t.Fatalf("exit code %d, want %d\nstdout\n%s\nwant\n%s\nstderr\n%s\nwant\n%s", r.code, code, r.out, out, r.err, errs)
	}
}

func (m memo) serve(t *testing.T) string {
	t.Helper()

	cmd := m.command("serve", "--rest-addr", "127.0.0.1:0")
	cmd.Stderr = os.Stderr
	if m.stderr != nil {
		cmd.Stderr = m.stderr
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("reading the output of the server: %v", err)
	}

	if err := cmd.Start(); err != nil {
		t.Fatalf("starting the server: %v", err)
	}

	stop := time.AfterFunc(time.Minute, func() { _ = cmd.Process.Kill() })

	t.Cleanup(func() {
		stop.Stop()

		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("waiting for the address of the server: %v", err)
	}

	return "127.0.0.1:" + strings.TrimSpace(strings.TrimPrefix(line, "LISTENING "))
}

func TestADriverSeesOnlyControllersAndOnlyItsOwnCell(t *testing.T) {
	root := memoCrate(t)

	files, err := filepath.Glob(filepath.Join(root, "src/driver/cli/*.rs"))
	if err != nil || len(files) != 5 {
		t.Fatalf("listing the driver: %v, found %v", err, files)
	}

	for _, file := range files {
		for _, hidden := range []string{"::port::", "::adapter::", "::driver::", "_impl", "_run::"} {
			if strings.Contains(read(t, file), hidden) {
				t.Errorf("%s names %s", file, hidden)
			}
		}
	}

	programtest.CheckLayers(t, root)
}

func TestACommandWithReadOnlyStartsNoProgram(t *testing.T) {
	const (
		callsFile = "controllers.yaml"
		show      = "src/controller/show_controller.rs"
		start     = "        let path = "
	)

	root := memoCrate(t)
	target := t.TempDir()

	programtest.Change(t, root, callsFile, "settings:\n", "settings:\n  gitProgram:\n    type: string\n    format: program\n    default: git\n    description: Program git\n")
	programtest.Change(t, root, callsFile, "  Show:\n    ports:\n", "  Show:\n    ports:\n      - kind: readProgramOutput\n        spec:\n          program: gitProgram\n")
	programtest.Build(t, root)
	programtest.MustCargo(t, root, target, "check")

	programtest.Change(t, root, show, start, "        ports.reads.read_output_of_git_program(todo!())?;\n"+start)

	const want = "nobody can prove that this function of ShowReads only reads"
	if out, err := programtest.Cargo(t, root, target, "check"); err == nil || strings.Count(out, want) != 1 {
		t.Errorf("the build ends with %v and never says once %q\n%s", err, want, out)
	}
}

func TestAPreviewSavesNoRowOfAStore(t *testing.T) {
	t.Parallel()

	root := memoCrate(t)
	programtest.Change(t, root, "controllers.yaml", "  Write:\n    ports:\n", "  Write:\n    ports:\n      - MemoStore\n")

	if err := os.Remove(filepath.Join(root, "examples", "edited_meanwhile.rs")); err != nil {
		t.Fatalf("removing the example that builds the old ports: %v", err)
	}

	const controller = "src/controller/write_controller.rs"
	above, _, _ := strings.Cut(programtest.Read(t, root, controller), "#[cfg(test)]\nmod tests")
	write(t, root, controller, above)
	programtest.Change(t, root, controller, "use crate::types::mood::Mood;\n", "use crate::types::memo::Memo;\nuse crate::types::mood::Mood;\n")
	programtest.Change(t, root, controller, "        let path = format!(", `        ports.memo_store.put(Memo {
            id: "saved".to_string(),
            text: input.text.clone(),
        })?;

        let path = format!(`)
	programtest.Build(t, root)

	m := memo{binary: filepath.Join(build(t, root), "memo")}.inNewHome(t)

	for _, step := range []struct {
		words []string
		code  int
		want  string
	}{
		{[]string{"preview", "--text=hello"}, 0, "today.txt"},
		{[]string{"show", "saved"}, 1, `no memo has the title "saved"`},
		{[]string{"write", "--force", "--text=hello"}, 0, "Done"},
		{[]string{"show", "saved"}, 0, "hello"},
	} {
		if got := m.run(t, "", step.words...); got.code != step.code || !strings.Contains(got.out+got.err, step.want) {
			t.Errorf("memo %v gives %d and misses %q\n%s%s", step.words, got.code, step.want, got.out, got.err)
		}
	}
}

func TestAControllerRefusesOnlyWithADeclaredError(t *testing.T) {
	t.Parallel()

	root := memoCrate(t)
	target := filepath.Join(root, "target")
	programtest.MustCargo(t, root, target, "check", "--lib")

	const (
		controller = "src/controller/show_controller.rs"
		start      = "        let path = "
	)

	own := programtest.Read(t, root, controller)

	for name, plant := range map[string]string{
		"a variant with a free text":  `ControllerError::Refused("the title is too long".to_string())`,
		"a value with a free text":    `ControllerError("the title is too long".to_string())`,
		"a wrapper with a free text":  `ControllerError::failed("the title is too long", std::fmt::Error)`,
		"an error of another library": `ControllerError::from(std::io::Error::other("the title is too long"))`,
	} {
		t.Run(name, func(t *testing.T) {
			write(t, root, controller, strings.Replace(own, start, "        if input.title.len() > 9 {\n            return Err("+plant+");\n        }\n\n"+start, 1))

			out, err := programtest.Cargo(t, root, target, "check", "--lib")
			if err == nil {
				t.Fatalf("a controller refuses with a text that no case has to prove: %s", plant)
			}

			if !strings.Contains(out, controller) {
				t.Fatalf("the refusal comes from another file\n%s", out)
			}
		})
	}
}

func TestOneProgramHoldsTheCommandsAndTheServer(t *testing.T) {
	t.Parallel()

	tool := buildMemo(t)

	t.Run("a command reads what the server stored", func(t *testing.T) {
		m := tool.inNewHome(t)
		address := m.serve(t)

		answer, err := http.Post("http://"+address+"/memos", "application/json", strings.NewReader(`{"id":"today","text":"from the server"}`))
		if err != nil {
			t.Fatalf("calling the server: %v", err)
		}

		_ = answer.Body.Close()

		if answer.StatusCode != http.StatusCreated {
			t.Fatalf("the server answered %s", answer.Status)
		}

		m.run(t, "", "show").check(t, 0, "from the server\n", "")
	})

	const (
		firstList = "create HOME/memos/today.txt\n  + buy bread\n  + tags: shop\n  + token: hidden\n" +
			"create HOME/memos/list.txt\n  + today\n"
		question = "Perform these changes? [y/N] "
	)

	words := []string{"--text", "buy bread", "--tags", "shop"}
	first := append([]string{"write"}, words...)

	t.Run("a preview prints the list and changes nothing", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.run(t, "", append([]string{"preview"}, words...)...).check(t, 0, firstList, "")
		m.holds(t)
	})

	t.Run("a yes performs the list, a second run finds nothing to do and a change shows its lines", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.run(t, "y\n", first...).check(t, 0, firstList+question+"Done\n", "")

		if got := read(t, filepath.Join(m.home, "memos", "today.txt")); got != "buy bread\ntags: shop\ntoken: "+memoToken+"\n" {
			t.Fatalf("the memo holds %q", got)
		}

		m.run(t, "", first...).check(t, 0, "Nothing to do\n", "")
		m.run(t, "", "write", "--force", "--mood=loud", "--text", "buy bread", "--tags", "shop").check(t, 0,
			"change HOME/memos/today.txt\n  - 1 line is not shown because it may contain a secret\n  + 1 line is not shown because it may contain a secret\nDone\n", "")
		m.run(t, "", "show").check(t, 0, "BUY BREAD\ntags: shop\ntoken: "+memoToken+"\n", "")
	})

	t.Run("a no and a missing answer change nothing", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.run(t, "n\n", first...).check(t, 1, firstList+question, "memo: Canceled, none of these changes were made\n")
		m.run(t, "", first...).check(t, 1, firstList+question, "memo: Canceled, the question got no answer. Use --force to apply the changes without a question\n")
		m.holds(t, ".local/state/memo/lock")
	})

	t.Run("an error during the changes undoes all changes and the message says so", func(t *testing.T) {
		m := tool.inNewHome(t)
		directoryThatRefusesNewFiles := filepath.Join(m.home, "memos")

		if err := os.Chmod(directoryThatRefusesNewFiles, 0o555); err != nil {
			t.Fatalf("setting the mode: %v", err)
		}

		stopped := m.run(t, "", append(first, "--force")...)
		if stopped.code != 1 || strings.Contains(stopped.out, "Done") || !strings.HasPrefix(stopped.err, "memo: Stopped: all changes were undone: ") {
			t.Fatalf("the stop gives %+v", stopped)
		}

		m.holds(t, ".local/state/memo/lock")
	})

	t.Run("a no after the undo of a stopped command speaks only about the shown changes", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.keep(t, "first.txt", "first")
		write(t, m.home, ".local/state/memo/run.swap", fmt.Sprintf(
			`{"version":1,"run":"memo-1","directories":[],"keeps":[],"files":[{"place":{"root":%q,"name":"first.txt"},"old":null,"new":"0600 %x"}],"states":[]}`,
			filepath.Join(m.home, "memos"), sha256.Sum256([]byte("first"))))

		m.run(t, "n\n", first...).check(t, 1, firstList+question,
			"The last command stopped before its end. Undone changes: 1. Completed changes: 0.\nmemo: Canceled, none of these changes were made\n")
		m.holds(t, ".local/state/memo/lock")
	})

	t.Run("a name that is too long is refused before the question", func(t *testing.T) {
		m := tool.inNewHome(t)

		for _, length := range []int{250, 300} {
			refused := m.run(t, "", append(first, "--title", strings.Repeat("a", length))...)
			if refused.code != 1 || refused.out != "" || !strings.HasPrefix(refused.err, "memo: Nothing changed: ") || !strings.HasSuffix(refused.err, " is too long, expected at most 229 bytes\n") {
				t.Errorf("the title with %d letters gives %+v", length, refused)
			}
		}

		m.holds(t, ".local/state/memo/lock")
	})

	t.Run("a controller and a port refuse before the question", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.run(t, "", "write", "--text=").check(t, 1, "", "memo: Nothing changed: the memo \"today\" has no text\n")

		escape := m.run(t, "", "write", "--text=a", "--title=../../escape")
		if escape.code != 1 || escape.out != "" || !strings.HasPrefix(escape.err, `memo: Nothing changed: "../../escape.txt" does not name a file below `) {
			t.Fatalf("a path outside of the directory gives %+v", escape)
		}

		m.holds(t, ".local/state/memo/lock")
	})

	t.Run("an error with a value hides a secret with every character that an error shows in another form", func(t *testing.T) {
		for _, secret := range []string{
			"ab\"cd\nef\"gh\nij",
			"a\\bcd\ne\\fgh\nxy",
			"abc\"de\u202efg12",
			"abc\"de\u061cf\u200bg12",
			"\"\\\"\n\\\\\"\t'",
		} {
			m := tool.inNewHome(t)
			m.env = []string{"MEMO_API_TOKEN=" + secret}
			m.run(t, "", "write", "--text=", "--title=a "+secret+" b").check(t, 1, "", "memo: Nothing changed: the memo \"a hidden b\" has no text\n")
		}
	})

	t.Run("a config file and a variable and a flag fill one parameter in this order", func(t *testing.T) {
		m := tool.inNewHome(t)
		write(t, m.home, ".config/memo/config.yaml", "text: from the file\ntags:\n  - a\n  - b\nmemoDir: "+m.home+"/other\n")
		m.run(t, "", "write", "--force").check(t, 0,
			"create HOME/other/today.txt\n  + from the file\n  + tags: a b\n  + token: hidden\ncreate HOME/other/list.txt\n  + today\nDone\n", "")

		m.env = []string{"MEMO_TEXT=from the variable", "MEMO_TAGS=c,d"}
		m.run(t, "", "preview", "--title=new").check(t, 0,
			"create HOME/other/new.txt\n  + from the variable\n  + tags: c d\n  + token: hidden\n"+
				"change HOME/other/list.txt\n  + 1 line is not shown because it may contain a secret\n", "")
		m.run(t, "", "preview", "--title=new", "--text=from the flag", "--tags=c", "--tags=d").check(t, 0,
			"create HOME/other/new.txt\n  + from the flag\n  + tags: c d\n  + token: hidden\n"+
				"change HOME/other/list.txt\n  + 1 line is not shown because it may contain a secret\n", "")
	})

	t.Run("the list never shows the old secret of a file", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.keep(t, "today.txt", "buy bread\ntags: shop\ntoken: old-secret\n")
		m.run(t, "", append([]string{"preview"}, words...)...).check(t, 0,
			"change HOME/memos/today.txt\n  - 1 line is not shown because it may contain a secret\n  + 1 line is not shown because it may contain a secret\n"+
				"create HOME/memos/list.txt\n  + today\n", "")
	})

	t.Run("the list names a change of the mode", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.keep(t, "list.txt", "today\n")
		m.keep(t, "today.txt", "buy bread\ntags: shop\ntoken: "+memoToken+"\n")

		if err := os.Chmod(filepath.Join(m.home, "memos", "today.txt"), 0o644); err != nil {
			t.Fatalf("setting the mode: %v", err)
		}

		const list = "change HOME/memos/today.txt\n  the mode changes from 644 to 600\n"

		m.run(t, "", append([]string{"preview"}, words...)...).check(t, 0, list, "")
		m.run(t, "", first...).check(t, 1, list+"Perform this change? [y/N] ",
			"memo: Canceled, the question got no answer. Use --force to apply the changes without a question\n")
	})

	t.Run("the list names a change of the line endings and of the last line break", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.keep(t, "list.txt", "today\n")

		for content, want := range map[string]string{
			"buy bread\r\ntags: shop\r\ntoken: " + memoToken + "\r\n": "  the line endings change from CRLF to LF\n",
			"buy bread\r\ntags: shop\ntoken: " + memoToken + "\n":     "  the line endings change from a mix of CRLF and LF to LF\n",
			"buy bread\ntags: shop\ntoken: " + memoToken:              "  the last line gets a line break\n",
		} {
			m.keep(t, "today.txt", content)

			if got := m.run(t, "", append([]string{"preview"}, words...)...); got.out != "change HOME/memos/today.txt\n"+want {
				t.Errorf("got\n%s\nwant\n%s", got.out, want)
			}
		}
	})

	t.Run("a stopped run warns before a memo and before a preview", func(t *testing.T) {
		m := tool.inNewHome(t)
		write(t, m.home, "memos/today.txt", "a\n")
		write(t, m.home, ".local/state/memo/run.swap", "{}")

		const warning = "The last command stopped before its end. The next command that changes something completes or undoes its changes\n"

		m.run(t, "", "show").check(t, 0, "a\n", warning)

		if got := m.run(t, "", append([]string{"preview"}, words...)...); got.code != 0 || got.err != warning {
			t.Errorf("the preview gives %+v", got)
		}
	})

	t.Run("a word that is not UTF-8 is refused by name and never printed", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.run(t, "", "write", "--api-token=typed-secret\xff").check(t, 2, "", "memo: the value of --api-token is not valid UTF-8\n")
		m.run(t, "", "write", "--api-token", "typed-secret\xff").check(t, 2, "", "memo: the value of --api-token is not valid UTF-8\n")
		m.run(t, "", "write", "typed-secret\xff").check(t, 2, "", "memo: the argument 2 is not valid UTF-8\n")

		m.env = []string{"MEMO_API_TOKEN=typed-secret\xff"}
		m.run(t, "", first...).check(t, 1, "", "memo: loading the configuration: reading apiToken from MEMO_API_TOKEN: the value is not valid UTF-8\n")
	})

	t.Run("an empty directory and an empty secret are refused by name", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.run(t, "", "write", "--api-token=").check(t, 1, "",
			"memo: loading the configuration: reading apiToken from --api-token: the value is empty\n")

		m.env = []string{"HOME="}
		m.run(t, "", "show").check(t, 1, "",
			"memo: loading the configuration: resolving memoDir: its default needs homeDir, set memoDir with --memo-dir, MEMO_MEMO_DIR or the config file, or set homeDir with --home-dir or HOME\n")
		m.run(t, "", "write", "--memo-dir=near").check(t, 1, "",
			"memo: loading the configuration: resolving stateDir: its default needs homeDir, set stateDir with --state-dir, MEMO_STATE_DIR or the config file, or set homeDir with --home-dir or HOME\n")
		m.run(t, "", "write", "--force", "--text=a", "--memo-dir=near", "--state-dir=state").check(t, 0,
			"create the directory HOME/near\ncreate HOME/near/today.txt\n  + a\n  + tags: \n  + token: hidden\ncreate HOME/near/list.txt\n  + today\nDone\n", "")
	})

	t.Run("a wrong or missing value names its parameter, its flag and its variable", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.env = []string{"MEMO_MOOD="}
		m.run(t, "", first...).check(t, 1, "", "memo: loading the configuration: reading mood from MEMO_MOOD: parsing mood hidden: the values are calm, loud\n")
		m.env = nil
		m.run(t, "", "write").check(t, 1, "",
			"memo: loading the configuration: resolving text: set it with --text, MEMO_TEXT or the config file\n")
	})

	t.Run("only the flag --force skips the question", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.env = []string{"MEMO_FORCE=true", "MEMO_YES=true"}
		m.run(t, "", first...).check(t, 1, firstList+question, "memo: Canceled, the question got no answer. Use --force to apply the changes without a question\n")

		for _, wrong := range []string{"--force=true", "--force=false", "--yes"} {
			if got := m.run(t, "", append(first, wrong)...); got.code != 2 || got.out != "" {
				t.Errorf("the flag %s gives %+v", wrong, got)
			}
		}

		for _, name := range []string{"preview", "show"} {
			if got := m.run(t, "", name, "--force"); got.code != 2 {
				t.Errorf("the command %s asks nothing, and --force gives %+v", name, got)
			}
		}

		write(t, m.home, ".config/memo/config.yaml", "force: true\n")

		if got := m.run(t, "", first...); got.code != 1 || got.out != "" || !strings.Contains(got.err, "reading config file {homeDir}/.config/memo/config.yaml: line 1 column 1: unknown entry, expected apiToken,") {
			t.Errorf("the entry force of the config file gives %+v", got)
		}
	})

	t.Run("every entry of the config file is spelled in camel case", func(t *testing.T) {
		m := tool.inNewHome(t)
		write(t, m.home, ".config/memo/config.yaml", "memoDir: "+m.home+"/other\nmemoStore: disk\n")

		const hidden = "memo: building MemoStore: unknown adapter, expected memo_memory, memo_sqlite. The value is not shown because it may contain a secret\n"

		m.run(t, "", "show").check(t, 1, "", hidden)
		m.run(t, "", "show", "--memo-store=typed-secret").check(t, 1, "", hidden)
		m.run(t, "", "serve", "--memo-store=typed-secret").check(t, 1, "", hidden)

		write(t, m.home, ".config/memo/config.yaml", "memo_store: disk\n")

		if got := m.run(t, "", "show"); got.code != 1 || !strings.Contains(got.err, `unknown entry, expected apiToken, driverRest, healthAddr, injectErrors, memoDir, memoMemoryCapacity, memoSqlitePath, memoStore, mood, observability, observabilityCollectorTimeLimit, observabilityCollectorUrl, observabilityDirectoryPath, restAddr, `) {
			t.Errorf("the other spelling gives %+v", got)
		}
	})

	t.Run("a relative directory is read from the current directory", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.run(t, "", "write", "--force", "--text=a", "--memo-dir=near", "--state-dir=state").check(t, 0,
			"create the directory HOME/near\ncreate HOME/near/today.txt\n  + a\n  + tags: \n  + token: hidden\ncreate HOME/near/list.txt\n  + today\nDone\n", "")

		if got := read(t, filepath.Join(m.home, "near", "list.txt")); got != "today\n" {
			t.Fatalf("the list of the relative directory holds %q", got)
		}

		m.run(t, "", "preview", "--text=a", "--memo-dir=").check(t, 1, "",
			"memo: loading the configuration: reading memoDir from --memo-dir: the value is empty\n")
	})

	t.Run("no wrong word prints the secret", func(t *testing.T) {
		m := tool.inNewHome(t)

		for _, words := range [][]string{
			{"write", "--api-token", "typed-secret", "typed-secret"},
			{"write", "--api-tokn=typed-secret"},
			{"write", "--api-tokn", "typed-secret"},
			{"--api-token=typed-secret", "write"},
			{"--api-token", "typed-secret", "write"},
			{"write", "--api-token=typed-secret", "--mood=typed-secret", "--text=a"},
			{"write", "--api-token=typed-secret", "--force=typed-secret"},
			{"write", "--api-token=typed-secret", "--help=typed-secret"},
			{"write", "--api-token=typed-secret", "--text=a", "--mood=wrong"},
			{"write", "--api-token=typed-secret", "--text"},
			{"write", "--api-token=typed-secret", "--text=a", "--title=../typed-secret"},
			{"write", "--api-token=typed-secret", "--text=a", "--config-file=typed-secret"},
			{"write", "--typed-secret"},
		} {
			if got := m.run(t, "", words...); got.code == 0 || strings.Contains(got.out+got.err, "typed-secret") {
				t.Errorf("memo %v gives %+v", words, got)
			}
		}

		m.holds(t, ".local/state/memo/lock")
	})

	t.Run("a flag without its value is refused by name and changes nothing", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.run(t, "", "write", "--force", "--text").check(t, 2, "", "error: a value is required for '--text <TEXT>' but none was supplied\n\nFor more information, try '--help'.\n")
		m.holds(t)
	})

	t.Run("an output that nobody can write is a failure with its cause", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.keep(t, "today.txt", "call the bank\n")

		full, err := os.OpenFile("/dev/full", os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}

		defer func() { _ = full.Close() }()

		var errs bytes.Buffer

		cmd := m.command("show")
		cmd.Stdout, cmd.Stderr = full, &errs

		if err := cmd.Run(); cmd.ProcessState.ExitCode() != 1 || errs.String() != "memo: writing the output: No space left on device (os error 28)\n" {
			t.Errorf("the program ends with %v and prints %q", err, errs.String())
		}
	})

	t.Run("a command takes a word without a flag, and the flag of this word does not exist", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.keep(t, "friday.txt", "call the bank\n")
		m.run(t, "", "show", "friday").check(t, 0, "call the bank\n", "")

		m.run(t, "", "show", "--title=friday").check(t, 2, "", "memo: unknown argument, see --help. The argument is not shown because it may contain a secret\n")
	})

	t.Run("the flag --force takes no word and stands before or after a list", func(t *testing.T) {
		m := memo{binary: filepath.Join(filepath.Dir(tool.binary), "examples", "parser"), home: t.TempDir()}

		const refused = "keys: --force takes no value, so the word false behind it is unclear, leave --force out to get the question, or put -- before false\n"

		for _, test := range []struct {
			words     []string
			code      int
			out, errs string
		}{
			{[]string{"put", "ada", "a", "b"}, 0, "put [\"--owner=ada\", \"--notes=a\", \"--notes=b\"] false\n", ""},
			{[]string{"put", "--force", "ada", "a", "b"}, 0, "put [\"--owner=ada\", \"--notes=a\", \"--notes=b\"] true\n", ""},
			{[]string{"put", "ada", "a", "b", "--force"}, 0, "put [\"--owner=ada\", \"--notes=a\", \"--notes=b\"] true\n", ""},
			{[]string{"put", "ada", "false", "--force"}, 0, "put [\"--owner=ada\", \"--notes=false\"] true\n", ""},
			{[]string{"put", "ada", "--force", "--", "false"}, 0, "put [\"--owner=ada\", \"--notes=false\"] true\n", ""},
			{[]string{"put", "ada", "a", "--force", "false"}, 2, "", refused},
			{[]string{"put", "--force", "false"}, 2, "", refused},
		} {
			m.run(t, "", test.words...).check(t, test.code, test.out, test.errs)
		}
	})

	t.Run("a program without a secret names the wrong word", func(t *testing.T) {
		m := memo{binary: filepath.Join(filepath.Dir(tool.binary), "examples", "parser"), home: t.TempDir()}
		m.run(t, "", "pu").check(t, 2, "", "keys: unknown command \"pu\", see --help\n")

		if got := m.run(t, "", "put", "ada", "--extra"); got.code != 2 || !strings.Contains(got.err, "unexpected argument '--extra' found") {
			t.Errorf("an unknown flag gives %+v", got)
		}
	})

	t.Run("the flag of a parameter that no command lists stands before or after the command", func(t *testing.T) {
		m := tool.inNewHome(t)
		write(t, m.home, "other/friday.txt", "call the bank\n")
		write(t, m.home, "file.yaml", "memoDir: "+m.home+"/other\n")

		for _, words := range [][]string{
			{"--memo-dir", m.home + "/other", "show", "friday"},
			{"--memo-dir=" + m.home + "/other", "show", "friday"},
			{"show", "friday", "--memo-dir", m.home + "/other"},
			{"--config-file", m.home + "/file.yaml", "show", "friday"},
			{"--home-dir=" + m.home, "show", "friday", "--config-file=" + m.home + "/file.yaml"},
		} {
			m.run(t, "", words...).check(t, 0, "call the bank\n", "")
		}

		m.run(t, "", "--memo-dir=near", "show", "friday", "--memo-dir=near").check(t, 2, "",
			"memo: --memo-dir appears twice, before and after the command show. Use it only once\n")
		m.run(t, "", "--config-file=write", "--memo-dir=near", "show", "--config-file=a").check(t, 2, "",
			"memo: --config-file appears twice, before and after the command show. Use it only once\n")
	})

	t.Run("the flag of one command stands only after the command", func(t *testing.T) {
		m := tool.inNewHome(t)

		const misplaced = "memo: --api-token is a flag of the command write, so put it after write\n"

		m.run(t, "", "--api-token=typed-secret", "write").check(t, 2, "", misplaced)
		m.run(t, "", "--api-token", "typed-secret", "write").check(t, 2, "", misplaced)
		m.run(t, "", "--force", "write").check(t, 2, "", "memo: --force is a flag of the command write, so put it after write\n")
	})

	t.Run("a wrong word is never shown, because it can be a secret", func(t *testing.T) {
		m := tool.inNewHome(t)

		const (
			argument = "memo: unknown argument, see --help. The argument is not shown because it may contain a secret\n"
			command  = "memo: unknown command, see --help. The command is not shown because it may contain a secret\n"
		)

		for _, test := range []struct {
			words []string
			want  string
		}{
			{[]string{"--typed-secret", "write"}, argument},
			{[]string{"--typed-secret"}, argument},
			{[]string{"show", "--api-token=typed-secret"}, argument},
			{[]string{"show", "--api-tokentyped-secret"}, argument},
			{[]string{"show", "today", "typed-secret"}, argument},
			{[]string{"typed-secret"}, command},
			{[]string{"--memo-dir", "near", "typed-secret", "show"}, command},
		} {
			m.run(t, "", test.words...).check(t, 2, "", test.want)
		}
	})

	t.Run("an address that cannot be read is never shown, and the message names its setting and a right address", func(t *testing.T) {
		m := tool.inNewHome(t)

		const hidden = "memo: binding the rest driver, which reads --rest-addr, MEMO_REST_ADDR or the config file: " +
			"binding the http driver to an address that is not shown because it may contain a secret, expected an IP address with a port like 127.0.0.1:8080: "

		for _, words := range [][]string{{"serve", "--rest-addr=typed-secret"}, {"serve"}} {
			if got := m.run(t, "", words...); got.code != 1 || !strings.HasPrefix(got.err, hidden) || strings.Contains(got.err, "typed-secret") {
				t.Errorf("the words %q give %+v", words, got)
			}

			m.env = []string{"MEMO_REST_ADDR=typed-secret"}
		}
	})

	t.Run("the help names every command, parameter, variable and default", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.run(t, "", "--help").check(t, 0, memoDescription+`

Usage: memo [OPTIONS] <COMMAND>

Commands:
  preview  Print the changes of write and change nothing
  show     Print a memo of the directory or of the server
  write    Write a memo into the directory
  serve    Start the servers

Options:
  -h, --help     Print help
  -V, --version  Print version

General options:
      --config-file <FILE>     Path to the config file [env: MEMO_CONFIG_FILE] [default: {homeDir}/.config/memo/config.yaml]
      --home-dir <DIRECTORY>   Home directory of the user [env: HOME] [required by some commands]
      --memo-dir <DIRECTORY>   Directory that holds the memos [env: MEMO_MEMO_DIR] [default: {homeDir}/memos]
      --state-dir <DIRECTORY>  Directory that holds the lock, the log and the list of written files [env: MEMO_STATE_DIR] [default: {homeDir}/.local/state/memo]
`, "")
		m.run(t, "", "--version").check(t, 0, "memo 1.2.3\n", "")
		m.run(t, "", "write", "--help").check(t, 0, `Write a memo into the directory

Usage: memo write [OPTIONS]

Options:
      --api-token <TEXT>  Token that the memo carries [env: MEMO_API_TOKEN] [required]
      --mood <calm|loud>  Way to write the text [env: MEMO_MOOD] [default: calm]
      --tags <TEXT>       Words that help to find the memo [can be repeated] [env: MEMO_TAGS]
      --text <TEXT>       Text of the memo [env: MEMO_TEXT] [required]
      --title <TEXT>      Name of the memo [env: MEMO_TITLE] [default: today]
      --force             Perform the changes without the question
  -h, --help              Print help

General options:
      --config-file <FILE>     Path to the config file [env: MEMO_CONFIG_FILE] [default: {homeDir}/.config/memo/config.yaml]
      --home-dir <DIRECTORY>   Home directory of the user [env: HOME] [required by some commands]
      --memo-dir <DIRECTORY>   Directory that holds the memos [env: MEMO_MEMO_DIR] [default: {homeDir}/memos]
      --state-dir <DIRECTORY>  Directory that holds the lock, the log and the list of written files [env: MEMO_STATE_DIR] [default: {homeDir}/.local/state/memo]
`, "")
	})
}

func TestADriverReportsEverythingThatARunTellsIt(t *testing.T) {
	t.Parallel()

	m := memo{binary: filepath.Join(programsOfMemo(t), "examples", "driver"), home: t.TempDir()}

	write(t, m.home, "old", "same\nold\nsame\n")
	write(t, m.home, "new", "same\nnew\nsame\n")
	write(t, m.home, "control", "same\nred \x1b[31m\ttab\nsame\n")
	write(t, m.home, "binary", "\xff\x00\xfe")
	write(t, m.home, "other-binary", "\xff\x00\xfd")

	write(t, m.home, "around", "a\npassword: old-secret\nb\n")
	write(t, m.home, "changed-around", "A\npassword: old-secret\nB\n")
	write(t, m.home, "json", "{\n  \"token\": \"old-secret\"\n}\n")
	write(t, m.home, "longer-json", "{\n  \"token\": \"old-secret\",\n  \"mood\": \"calm\"\n}\n")
	write(t, m.home, "twice", "1\nx\n2\nx\n3\n")
	write(t, m.home, "once", "4\nx\n5\n")
	write(t, m.home, "mixed", "a\r\nb\nc\n")
	write(t, m.home, "mixed-elsewhere", "a\nb\r\nX\n")

	for name, count := range map[string]int{"few": 1000, "many": 1001} {
		repeated := strings.Repeat("x\n", count)
		write(t, m.home, name, "a\n"+repeated+"b\n")
		write(t, m.home, "changed-"+name, "A\n"+repeated+"B\n")
	}

	const (
		list    = "change a.txt\n  - old\n  + new\n"
		oldLine = "  - 1 line is not shown because it may contain a secret\n"
		newLine = "  + 1 line is not shown because it may contain a secret\n"
		inexact = "  the file has too many repeated lines for an exact comparison\n"
		endings = "  2 equal lines get another line ending\n"
	)

	several := func(count, text string) string {
		return strings.ReplaceAll(text, "1 line is not shown because it", count+" lines are not shown because they")
	}
	twoOldLines, twoNewLines := several("2", oldLine), several("2", newLine)

	for name, test := range map[string]struct {
		words     []string
		code      int
		out, errs string
	}{
		"a warning before a text":            {[]string{"show", "warning"}, 0, "shown\n", "a run stopped\n"},
		"a warning before a preview":         {[]string{"preview", "warning", "old", "new"}, 0, list, "a run stopped\n"},
		"a preview without a warning":        {[]string{"preview", "quiet", "old", "new"}, 0, list, ""},
		"a recovery and a file that it kept": {[]string{"write", "recovered", "old", "new"}, 0, list + "Done\n", "The last command stopped before its end. Undone changes: 1. Completed changes: 2.\nKept: recovered.txt\n"},
		"a recovery that failed":             {[]string{"write", "unrecovered", "old", "new"}, 1, "", "Kept: unrecovered.txt\nThe command stopped before its end: the disk is full\n"},
		"a file that a complete run kept":    {[]string{"write", "kept", "old", "new"}, 0, list + "Done\n", "Kept: done.txt\n"},
		"a file that a failed run kept":      {[]string{"write", "failed", "old", "new"}, 1, list, "Kept: failed.txt\nThe command stopped before its end: the disk is full\n"},
		"a secret in a warning":              {[]string{"show", "typed-secret"}, 0, "shown\n", "a run with hidden stopped\n"},
		"a secret in the name of a file":     {[]string{"write", "typed-secret", "old", "new"}, 0, "change a.txt\n" + oldLine + newLine + "Done\n", "Kept: hidden.txt\n"},
		"a secret list without an entry":     {[]string{"preview", "no secret entry", "old", "new"}, 0, "change a.txt\n" + oldLine + newLine, ""},
		"an old secret between two changes":  {[]string{"preview", "no secret entry", "around", "changed-around"}, 0, "change a.txt\n" + twoOldLines + twoNewLines, ""},
		"an old secret in a changed line":    {[]string{"preview", "no secret entry", "json", "longer-json"}, 0, "change a.txt\n" + oldLine + twoNewLines, ""},
		"a new file of a secret command":     {[]string{"preview", "no secret entry", "missing", "new"}, 0, "change a.txt\n  + same\n  + new\n  + same\n", ""},
		"a renamed file of a secret command": {[]string{"preview", "no secret entry", "missing", "json", "history"}, 0, "change a.txt\n" + several("3", newLine), ""},
		"a renamed file without a secret":    {[]string{"preview", "quiet", "missing", "new", "history"}, 0, "change a.txt\n  + same\n  + new\n  + same\n", ""},
		"a removed file":                     {[]string{"preview", "quiet", "old", "missing"}, 0, "change a.txt\n  - same\n  - old\n  - same\n1 file will be removed\n", ""},
		"an announcement before the list":    {[]string{"write", "announcement", "old", "new"}, 0, "line 14 gets lost: a\tb\\u{1b}[31m\n" + list + "Done\n", ""},
		"an announcement is no change":       {[]string{"write", "only an announcement", "old", "new"}, 0, "line 14 gets lost: a\tb\\u{1b}[31m\nNothing to do\n", ""},
		"a run that saves only its record":   {[]string{"write", "only the record", "old", "new"}, 0, "Nothing to do\n", "Kept: record\n"},
		"a preview saves no record":          {[]string{"preview", "only the record", "old", "new"}, 0, "Nothing to do\n", ""},
		"an equal line between two changes":  {[]string{"preview", "quiet", "around", "changed-around"}, 0, "change a.txt\n  - a\n  + A\n  - b\n  + B\n", ""},
		"an old line twice and a new once":   {[]string{"preview", "quiet", "twice", "once"}, 0, "change a.txt\n  - 1\n  + 4\n  - 2\n  - x\n  - 3\n  + 5\n", ""},
		"as many repeated lines as allowed":  {[]string{"preview", "quiet", "few", "changed-few"}, 0, "change a.txt\n  - a\n  + A\n  - b\n  + B\n", ""},
		"more repeated lines than allowed": {
			[]string{"preview", "quiet", "many", "changed-many"},
			0,
			"change a.txt\n" + inexact + "  - a\n" + strings.Repeat("  - x\n", 1001) + "  - b\n  + A\n" + strings.Repeat("  + x\n", 1001) + "  + B\n", "",
		},
		"more repeated lines than allowed in a secret command": {
			[]string{"preview", "no secret entry", "many", "changed-many"},
			0,
			"change a.txt\n" + inexact + several("1003", oldLine+newLine), "",
		},
		"equal lines with other line endings": {[]string{"preview", "quiet", "mixed", "mixed-elsewhere"}, 0, "change a.txt\n  - c\n  + X\n" + endings, ""},
		"line endings of a secret command":    {[]string{"preview", "no secret entry", "mixed", "mixed-elsewhere"}, 0, "change a.txt\n" + oldLine + newLine + endings, ""},
		"a control character in a file":       {[]string{"preview", "quiet", "old", "control"}, 0, "change a.txt\n  - old\n  + red \\u{1b}[31m\ttab\n", ""},
		"a file that is no text":              {[]string{"preview", "quiet", "binary", "new"}, 0, "change a.txt\n  - 3 bytes that are no text\n  + same\n  + new\n  + same\n", ""},
		"two files of one size without text":  {[]string{"preview", "quiet", "binary", "other-binary"}, 0, "change a.txt\n  the difference has no visible line\n", ""},
		"a last line that loses its line end": {[]string{"preview", "quiet", "old", "short"}, 0, "change a.txt\n  the last line loses its line break\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			write(t, m.home, "short", "same\nold\nsame")
			m.run(t, "", test.words...).check(t, test.code, test.out, test.errs)
		})
	}
}

func TestAnEditBetweenTheReadOfTheControllerAndTheCheckIsNeverLost(t *testing.T) {
	t.Parallel()

	binary := filepath.Join(programsOfMemo(t), "examples", "edited_meanwhile")

	const line = "written by another program\n"

	for _, command := range []string{"write", "preview"} {
		for file, before := range map[string]string{"list.txt": "yesterday\n", "today.txt": "old memo\n", "new list.txt": ""} {
			t.Run(command+" "+file, func(t *testing.T) {
				m := memo{binary: binary, home: t.TempDir()}
				file = strings.TrimPrefix(file, "new ")

				if err := os.MkdirAll(filepath.Join(m.home, "memos"), 0o700); err != nil {
					t.Fatalf("creating the directory: %v", err)
				}

				if before != "" {
					write(t, m.home, "memos/"+file, before)
				}

				got := m.run(t, "", command, file)
				if got.code != 1 || got.out != "" || !strings.HasPrefix(got.err, "Nothing changed: ") ||
					!strings.Contains(got.err, file) || !strings.Contains(got.err, "was edited in the meantime, start the command again") {
					t.Errorf("the command gives %+v", got)
				}

				content, err := os.ReadFile(filepath.Join(m.home, "memos", file))
				if err != nil || string(content) != before+line {
					t.Errorf("the file holds %q, want %q, %v", content, before+line, err)
				}
			})
		}
	}
}

func TestAToolThatOnlyReadsHidesItsSecrets(t *testing.T) {
	root := programtest.Copy(t, "testdata/greeter")
	programtest.Build(t, root)

	m := memo{binary: filepath.Join(build(t, root), "greeter"), home: t.TempDir()}

	greet := []string{"greet", "--codes=12345678", "--codes=<1234567890>", "--codes=open", "--labels=door=1234567890", "--pin=12345678", `--token=1234567890"b\c`}

	t.Run("a tool without a port passes the four layer runs", func(t *testing.T) {
		programtest.CheckLayers(t, root)
	})

	t.Run("a command prints one line for each item, and its exit code says whether a line was printed", func(t *testing.T) {
		m.run(t, "", "seats").check(t, 0, "", "")
		m.run(t, "", "seats", "--free=2", "--light=bright").check(t, 3,
			"HOME/hall has the free seat 1, bright \"true\"\nHOME/hall has the free seat 2, bright \"true\"\n", "")
		m.run(t, "", "seats", "--free=1", "--room=/hall").check(t, 3, "/hall has the free seat 1, very-dark \"true\"\n", "")
	})

	t.Run("a command that calls a method without an answer prints nothing", func(t *testing.T) {
		m.run(t, "", "close").check(t, 0, "", "")
		m.run(t, "", "close", "--loud").check(t, 1, "", "greeter: the room is already closed\n")
	})

	t.Run("a command without a parameter needs no value", func(t *testing.T) {
		m.run(t, "", "ping").check(t, 0, "pong\n", "")
	})

	t.Run("a command takes its arguments without a flag and in their order", func(t *testing.T) {
		for _, test := range []struct {
			words     []string
			code      int
			out, errs string
		}{
			{[]string{"invite", "12345678"}, 0, "hidden seats for world and []\n", ""},
			{[]string{"invite", "12345678", "ada", "bob", "", "c d"}, 1, "", "greeter: loading the configuration: reading guests from the argument guests: parsing guests hidden as list: an entry among the words is empty\n"},
			{[]string{"invite", "12345678", "ada", ""}, 1, "", "greeter: loading the configuration: reading guests from the argument guests: parsing guests hidden as list: an entry among the words is empty\n"},
			{[]string{"invite", "12345678", "ada", "bob", "c d"}, 0, "hidden seats for ada and [\"bob\", \"c d\"]\n", ""},
			{[]string{"invite", "12345678", "--", "--pin", "--"}, 0, "hidden seats for --pin and [\"--\"]\n", ""},
			{[]string{"invite"}, 1, "", "greeter: loading the configuration: resolving pin: set it with the argument pin, GREETER_PIN or the config file\n"},
			{[]string{"invite", "seven"}, 1, "", "greeter: loading the configuration: reading pin from the argument pin: the secret is shorter than 8 characters, a short text is easy to guess and can stand inside an ordinary word\n"},
			{[]string{"invite", "--pin=seven"}, 2, "", "greeter: unknown argument, see --help. The argument is not shown because it may contain a secret\n"},
		} {
			m.run(t, "", test.words...).check(t, test.code, test.out, test.errs)
		}

		m.env = []string{"GREETER_PIN=87654321", "GREETER_GUESTS=a,b"}
		m.run(t, "", "invite").check(t, 0, "hidden seats for world and [\"a\", \"b\"]\n", "")
		m.env = nil

		m.run(t, "", "invite", "--help").check(t, 0, `Print the seat of each guest

Usage: greeter invite [OPTIONS] <PIN> [NAME] [GUESTS]...

Arguments:
  <PIN>        Secret number of the guest [env: GREETER_PIN] [required]
  [NAME]       Name of the guest [env: GREETER_NAME] [default: world]
  [GUESTS]...  Names of the guests [env: GREETER_GUESTS]

Options:
  -h, --help  Print help

General options:
      --config-file <FILE>    Path to the config file [env: GREETER_CONFIG_FILE] [default: {homeDir}/greeter.yaml]
      --home-dir <DIRECTORY>  Home directory of the user [env: HOME] [required by some commands]
      --loud[=<true|false>]   Write each answer in capital letters [env: GREETER_LOUD] [default: false]
`, "")
	})

	t.Run("a parameter that no command and no port names reaches the input of every command", func(t *testing.T) {
		m.run(t, "", "--loud", "ping").check(t, 0, "PONG\n", "")
		m.run(t, "", "invite", "--loud", "12345678").check(t, 0, "hidden SEATS FOR WORLD AND []\n", "")
	})

	t.Run("a list of objects comes from the config file and has no flag", func(t *testing.T) {
		m := m.inNewHome(t)
		m.run(t, "", "neighbors").check(t, 0, "", "")

		write(t, m.home, "greeter.yaml", "neighbors:\n  - name: bob\n    door: \"2\"\n  - door: \"1\"\n    name: ada\n")
		m.run(t, "", "neighbors").check(t, 0, "bob lives at 2\nada lives at 1\n", "")

		if help := m.run(t, "", "neighbors", "--help"); strings.Contains(help.out, "--neighbors") || strings.Contains(help.out, "GREETER_NEIGHBORS") {
			t.Errorf("--help shows a flag that does not exist\n%s", help.out)
		}
	})

	t.Run("a command that needs no home directory works without one", func(t *testing.T) {
		m.env = []string{"HOME="}
		m.run(t, "", "ping").check(t, 0, "pong\n", "")
		m.env = nil
	})

	t.Run("a secret is hidden in the output, also as a part of a longer text", func(t *testing.T) {
		m.run(t, "", greet...).check(t, 0, "hidden \"hidden\"\nhidden <hidden90> open\nhidden\n{\"door\": \"hidden90\"}\n", "")
	})

	t.Run("a secret with a quote and a backslash is hidden in an error", func(t *testing.T) {
		m.run(t, "", append(greet, "--name=")...).check(t, 1, "",
			"greeter: the guest with the token \"hidden\" has no name\n")
	})
}

func (m memo) holds(t *testing.T, want ...string) {
	t.Helper()

	got := []string{}

	err := fs.WalkDir(os.DirFS(m.home), ".", func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			got = append(got, path)
		}

		return err
	})
	if err != nil {
		t.Fatalf("listing the files of the home directory: %v", err)
	}

	if !slices.Equal(got, append([]string{}, want...)) {
		t.Fatalf("the home directory holds %v, want %v", got, want)
	}
}
