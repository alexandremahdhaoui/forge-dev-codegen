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
	"errors"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clirust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restrust"
)

const (
	memoDescription = "Keep one short text for each day"
	memoToken       = "a-token-of-the-test"
)

func write(t *testing.T, root, path, content string) {
	t.Helper()

	file := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatalf("creating the directory of %s: %v", path, err)
	}

	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}

	return string(content)
}

func memoCrate(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("testdata/memo")); err != nil {
		t.Fatalf("copying the test tool: %v", err)
	}

	commands, err := clirust.Generate([]byte(read(t, "testdata/memo/cli.yaml")), clirust.Options{
		Tool:        "memo",
		Description: memoDescription,
		SrcDir:      filepath.Join(root, "src", "cli"),
	})
	if err != nil {
		t.Fatalf("generating the command cell: %v", err)
	}

	for _, f := range commands {
		write(t, root, filepath.Join("src", "cli", f.Path), f.Content)
	}

	server, err := restrust.Generate([]byte(read(t, "testdata/memo/api.yaml")), restrust.Options{Service: "memo"})
	if err != nil {
		t.Fatalf("generating the server cell: %v", err)
	}

	for _, f := range server {
		write(t, root, filepath.Join("src", "rest", f.Path), f.Content)
	}

	for _, cell := range []string{"cli", "rest"} {
		write(t, root, filepath.Join("src", cell, hexrust.CellConfigFile), "name: memo\n")
	}

	skeleton, err := hexrust.Generate(hexrust.Options{
		Service: "memo",
		SrcDir:  root,
		Cells:   []string{"cli", "rest"},
		Wiring:  []byte(read(t, "testdata/memo/wiring.yaml")),
	})
	if err != nil {
		t.Fatalf("generating main: %v", err)
	}

	for _, f := range skeleton {
		write(t, root, f.Path, f.Content)

		if f.Path != hexrust.ConfigSpecFile {
			continue
		}

		keys, err := configgen.FromOpenAPI([]byte(f.Content), "memo")
		if err != nil {
			t.Fatalf("reading the config spec: %v\n%s", err, f.Content)
		}

		loader, err := configgen.Emit(configgen.LangRust, "config", keys)
		if err != nil {
			t.Fatalf("generating the config loader: %v", err)
		}

		write(t, root, filepath.Join("src", "config", loader.Path), loader.Content)
	}

	return root
}

func cargo(t *testing.T, root string, args ...string) string {
	t.Helper()

	program, err := exec.LookPath("cargo")
	if err != nil {
		t.Skip("cargo is not on PATH")
	}

	cmd := exec.Command(program, args...)
	cmd.Dir = root

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("cargo %s: %v\n%s", strings.Join(args, " "), err, out)
	}

	return string(out)
}

type memo struct {
	binary string
	home   string
	env    []string
}

func buildMemo(t *testing.T) memo {
	t.Helper()

	root := memoCrate(t)

	t.Setenv("CARGO_TARGET_DIR", filepath.Join(root, "target"))
	cargo(t, root, "clippy", "--all-targets", "--", "-D", "warnings")

	if out := cargo(t, root, "build"); strings.Contains(out, "warning") {
		t.Fatalf("the test tool builds with a warning\n%s", out)
	}

	cargo(t, root, "test")

	return memo{binary: filepath.Join(root, "target", "debug", "memo")}
}

func (m memo) inNewHome(t *testing.T) memo {
	t.Helper()

	m.home = t.TempDir()

	for _, directory := range []string{"memos", "near", "other"} {
		if err := os.Mkdir(filepath.Join(m.home, directory), 0o755); err != nil {
			t.Fatalf("creating a directory for the memos: %v", err)
		}
	}

	return m
}

func (m memo) command(args ...string) *exec.Cmd {
	cmd := exec.Command(m.binary, args...)
	cmd.Dir = m.home
	cmd.Env = append([]string{
		"HOME=" + m.home,
		"PATH=" + os.Getenv("PATH"),
		"MEMO_API_TOKEN=" + memoToken,
		"MEMO_SQLITE_PATH=" + filepath.Join(m.home, "memo.db"),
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

func TestADriverSeesOnlyControllersAndAControllerSeesNoDriver(t *testing.T) {
	cell := filepath.Join(memoCrate(t), "src", "cli")

	for files, hidden := range map[string][]string{
		"driver/*.rs":                              {"port", "adapter"},
		"controller/*.rs":                          {"driver", "adapter"},
		"controller/zz_generated_*_port.rs":        {"driver", "adapter", "port"},
		"controller/zz_generated_changes.rs":       {"driver", "adapter", "port"},
		"controller/zz_generated_command_error.rs": {"driver", "adapter", "port"},
		"port/*.rs":                                {"driver", "controller", "adapter"},
		"types/*.rs":                               {"driver", "controller", "adapter", "port"},
	} {
		found, err := filepath.Glob(filepath.Join(cell, files))
		if err != nil || len(found) == 0 {
			t.Fatalf("listing %s: %v, found %v", files, err, found)
		}

		for _, file := range found {
			for _, layer := range hidden {
				if strings.Contains(read(t, file), "::"+layer+"::") {
					t.Errorf("%s names the layer %s", file, layer)
				}
			}
		}
	}

	for _, file := range []string{"zz_generated_changes.rs", "zz_generated_show_driver.rs"} {
		for _, line := range strings.Split(read(t, filepath.Join(cell, "driver", file)), "\n") {
			if strings.Contains(line, "::controller::") && (strings.Contains(line, "_impl") || strings.Contains(line, "_run")) {
				t.Errorf("the driver %s uses more than the trait of a controller: %s", file, line)
			}
		}
	}
}

func TestOneProgramHoldsTheCommandsAndTheServer(t *testing.T) {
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
		m.run(t, "", "write", "--yes", "--mood=loud", "--text", "buy bread", "--tags", "shop").check(t, 0,
			"change HOME/memos/today.txt\n  - buy bread\n  + BUY BREAD\nDone\n", "")
		m.run(t, "", "show").check(t, 0, "BUY BREAD\ntags: shop\ntoken: "+memoToken+"\n", "")
	})

	t.Run("a no and a missing answer change nothing", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.run(t, "n\n", first...).check(t, 1, firstList+question, "memo: Nothing changed: the answer was no\n")
		m.run(t, "", first...).check(t, 1, firstList+question, "memo: Nothing changed: the question got no answer, --yes skips the question\n")
		m.holds(t, ".local/state/memo/lock")
	})

	t.Run("a controller and a port refuse before the question", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.run(t, "", "write", "--text=").check(t, 1, "", "memo: Nothing changed: the memo \"today\" has no text\n")

		escape := m.run(t, "", "write", "--text=a", "--title=../../escape")
		if escape.code != 1 || escape.out != "" || !strings.HasPrefix(escape.err, "memo: Nothing changed: refusing the changes: ") {
			t.Fatalf("a path outside of the directory gives %+v", escape)
		}

		m.holds(t, ".local/state/memo/lock")
	})

	t.Run("a config file, a variable and a flag fill one parameter in this order", func(t *testing.T) {
		m := tool.inNewHome(t)
		write(t, m.home, ".config/memo/config.yaml", "text: from the file\ntags: [a, b]\nmemoDir: "+m.home+"/other\n")
		m.run(t, "", "write", "--yes").check(t, 0,
			"create HOME/other/today.txt\n  + from the file\n  + tags: a b\n  + token: hidden\ncreate HOME/other/list.txt\n  + today\nDone\n", "")

		m.env = []string{"MEMO_TEXT=from the variable", "MEMO_TAGS=c,d"}
		m.run(t, "", "preview").check(t, 0,
			"change HOME/other/today.txt\n  - from the file\n  - tags: a b\n  + from the variable\n  + tags: c d\n", "")
		m.run(t, "", "preview", "--text=from the flag", "--tags=c", "--tags=d").check(t, 0,
			"change HOME/other/today.txt\n  - from the file\n  - tags: a b\n  + from the flag\n  + tags: c d\n", "")
	})

	t.Run("a relative directory is read from the current directory", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.run(t, "", "write", "--yes", "--text=a", "--memo-dir=near", "--state-dir=state").check(t, 0,
			"create HOME/near/today.txt\n  + a\n  + tags: \n  + token: hidden\ncreate HOME/near/list.txt\n  + today\nDone\n", "")

		if got := read(t, filepath.Join(m.home, "near", "list.txt")); got != "today\n" {
			t.Fatalf("the list of the relative directory holds %q", got)
		}

		m.run(t, "", "preview", "--text=a", "--memo-dir=").check(t, 1, "",
			"memo: reading the parameter memoDir: cannot make an empty path absolute\n")
	})

	t.Run("no wrong word prints the secret", func(t *testing.T) {
		m := tool.inNewHome(t)

		for _, words := range [][]string{
			{"write", "--api-token", "typed-secret", "typed-secret"},
			{"write", "--api-tokn=typed-secret"},
			{"write", "--api-tokn", "typed-secret"},
			{"--api-token=typed-secret", "write"},
			{"--api-token", "typed-secret", "write"},
			{"write", "--api-token=typed-secret", "--text=a", "--mood=wrong"},
			{"write", "--api-token=typed-secret", "--text"},
			{"write", "--api-token=typed-secret", "--text=a", "--title=../typed-secret"},
		} {
			if got := m.run(t, "", words...); got.code == 0 || strings.Contains(got.out+got.err, "typed-secret") {
				t.Errorf("memo %v gives %+v", words, got)
			}
		}

		m.holds(t, ".local/state/memo/lock")
	})

	t.Run("a wrong word is refused by name", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.run(t, "", "shwo").check(t, 2, "", "memo: unknown command \"shwo\", --help lists the commands\n")

		if got := m.run(t, "", "show", "extra"); got.code != 2 || !strings.Contains(got.err, "unexpected argument 'extra'") {
			t.Errorf("a stray word gives %+v", got)
		}
	})

	t.Run("the help names every command, parameter, variable and default", func(t *testing.T) {
		m := tool.inNewHome(t)
		m.run(t, "", "--help").check(t, 0, memoDescription+`

Usage: memo <COMMAND>

Commands:
  preview  Print the changes of write and change nothing
  show     Print a memo of the directory or of the server
  write    Write a memo into the directory
  serve    Start the servers

Options:
  -h, --help     Print help
  -V, --version  Print version
`, "")
		m.run(t, "", "--version").check(t, 0, "memo 1.2.3\n", "")
		m.run(t, "", "write", "--help").check(t, 0, `Write a memo into the directory

Usage: memo write [OPTIONS]

Options:
      --api-token <TEXT>       Token that the memo carries [env: MEMO_API_TOKEN] [required]
      --config-file <FILE>     File that holds values for the parameters [env: MEMO_CONFIG_FILE] [default: {homeDir}/.config/memo/config.yaml]
      --home-dir <DIRECTORY>   Home directory of the user [env: HOME] [required]
      --memo-dir <DIRECTORY>   Directory that holds the memos [env: MEMO_MEMO_DIR] [default: {homeDir}/memos]
      --mood <calm|loud>       Way to write the text [env: MEMO_MOOD] [default: calm]
      --state-dir <DIRECTORY>  Directory that holds the lock, the log and the list of written files [env: MEMO_STATE_DIR] [default: {homeDir}/.local/state/memo]
      --tags <TEXT>            Words that help to find the memo [repeat the flag for more entries] [env: MEMO_TAGS] [default: empty]
      --text <TEXT>            Text of the memo [env: MEMO_TEXT] [required]
      --title <TEXT>           Name of the memo [env: MEMO_TITLE] [default: today]
      --yes[=<true|false>]     Perform the changes and skip the question [env: MEMO_YES] [default: false]
  -h, --help                   Print help
`, "")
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
