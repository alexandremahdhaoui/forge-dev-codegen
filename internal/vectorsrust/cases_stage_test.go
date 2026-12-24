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

package vectorsrust_test

import (
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

const (
	repository = "../.."
	builtTool  = "demo/memo/target/debug"
)

func stageOfTheCases(t *testing.T, target string) []string {
	t.Helper()

	content, err := os.ReadFile(filepath.Join(repository, "forge.yaml"))
	if err != nil {
		t.Fatalf("reading forge.yaml: %v", err)
	}

	var forge struct {
		Test []struct {
			Name string `json:"name"`
			Spec struct {
				Command string   `json:"command"`
				Args    []string `json:"args"`
			} `json:"spec"`
		} `json:"test"`
	}
	if err := yaml.Unmarshal(content, &forge); err != nil {
		t.Fatalf("reading forge.yaml: %v", err)
	}

	for _, stage := range forge.Test {
		if stage.Name != "demo-memo-cases" {
			continue
		}

		at := slices.Index(stage.Spec.Args, builtTool)
		if stage.Spec.Command != "bwrap" || at == -1 {
			t.Fatalf("the stage starts %s %v, it starts bwrap and binds %s", stage.Spec.Command, stage.Spec.Args, builtTool)
		}

		stage.Spec.Args[at] = target

		return append([]string{stage.Spec.Command}, stage.Spec.Args...)
	}

	t.Fatal("forge.yaml has no stage demo-memo-cases")

	return nil
}

func start(t *testing.T, words []string) (string, int) {
	t.Helper()

	cmd := exec.Command(words[0], words[1:]...)

	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil {
		t.Fatalf("starting %s: %v", words[0], err)
	}

	t.Logf("%s\n[exit code %d]", out, cmd.ProcessState.ExitCode())

	return string(out), cmd.ProcessState.ExitCode()
}

func insteadOfTheCases(stage []string, words ...string) []string {
	return append(slices.Clone(stage[:len(stage)-1]), words...)
}

func TestTheStageKeepsTheHomeTheNetworkAndWindowsOutOfReach(t *testing.T) {
	t.Run("the real home directory", func(t *testing.T) {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatalf("finding the home directory: %v", err)
		}

		words := []string{"/bin/sh", "-c", `ls -A "$1" 2>/dev/null | grep -c .`, "sh", home}

		if out, code := start(t, words); code != 0 {
			t.Fatalf("outside of the sandbox the home directory holds %s entries, so this test proves nothing", out)
		}

		if out, code := start(t, insteadOfTheCases(stageOfTheCases(t, t.TempDir()), words...)); code != 1 || out != "0\n" {
			t.Fatalf("inside of the sandbox the home directory holds %s entries", out)
		}
	})

	t.Run("the network", func(t *testing.T) {
		server, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("starting a server: %v", err)
		}

		t.Cleanup(func() { _ = server.Close() })

		_, port, _ := net.SplitHostPort(server.Addr().String())
		words := []string{"/bin/bash", "-c", "exec 3<>/dev/tcp/127.0.0.1/" + port}

		if out, code := start(t, words); code != 0 {
			t.Fatalf("outside of the sandbox the server is out of reach, so this test proves nothing\n%s", out)
		}

		if out, code := start(t, insteadOfTheCases(stageOfTheCases(t, t.TempDir()), words...)); code == 0 {
			t.Fatalf("inside of the sandbox the server answers\n%s", out)
		}
	})

	t.Run("a Windows program", func(t *testing.T) {
		content, err := os.ReadFile("/mnt/c/Windows/System32/cmd.exe")
		if err != nil {
			t.Skip("this machine has no Windows program")
		}

		target := t.TempDir()
		if err := os.WriteFile(filepath.Join(target, "cmd.exe"), content, 0o755); err != nil {
			t.Fatalf("copying a Windows program: %v", err)
		}

		if out, code := start(t, []string{filepath.Join(target, "cmd.exe"), "/c", "exit 7"}); code != 7 {
			t.Fatalf("outside of the sandbox the Windows program does not run, so this test proves nothing\n%s", out)
		}

		stage := stageOfTheCases(t, target)
		if out, code := start(t, insteadOfTheCases(stage, "/bin/sh", "-c", "/tmp/target/cmd.exe /c 'exit 7'")); code == 0 || code == 7 {
			t.Fatalf("inside of the sandbox the Windows program runs\n%s", out)
		}

		if out, code := start(t, insteadOfTheCases(stage, "/bin/sh", "-c", "ls /mnt/c")); code == 0 {
			t.Fatalf("inside of the sandbox the Windows drive is in reach\n%s", out)
		}
	})
}

type demo struct {
	crate  string
	target string
}

func copyOfTheDemo(t *testing.T) demo {
	t.Helper()

	from := filepath.Join(repository, "demo", "memo")
	root := t.TempDir()
	d := demo{crate: filepath.Join(root, "memo"), target: filepath.Join(root, "target")}

	err := filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		relative, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}

		if entry.IsDir() {
			if relative == "target" {
				return filepath.SkipDir
			}

			return os.MkdirAll(filepath.Join(d.crate, relative), 0o755)
		}

		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		return os.WriteFile(filepath.Join(d.crate, relative), content, 0o644)
	})
	if err != nil {
		t.Fatalf("copying the demo tool: %v", err)
	}

	return d
}

func (d demo) build(t *testing.T) {
	t.Helper()

	program, err := exec.LookPath("cargo")
	if err != nil {
		t.Skip("cargo is not on PATH")
	}

	cmd := exec.Command(program, "build", "--target-dir", d.target, "--bins", "--example", "cases")
	cmd.Dir = d.crate

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building the demo tool: %v\n%s", err, out)
	}
}

func (d demo) replace(t *testing.T, file, before, after string) {
	t.Helper()

	path := filepath.Join(d.crate, file)

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", file, err)
	}

	if !strings.Contains(string(content), before) {
		t.Fatalf("%s holds no %q, so this test plants nothing", file, before)
	}

	if err := os.WriteFile(path, []byte(strings.Replace(string(content), before, after, 1)), 0o644); err != nil {
		t.Fatalf("writing %s: %v", file, err)
	}
}

func TestTheCasesOfMemoPassOnlyInsideTheSandboxAndOnlyWithoutAFault(t *testing.T) {
	d := copyOfTheDemo(t)
	d.build(t)

	stage := stageOfTheCases(t, filepath.Join(d.target, "debug"))
	cases := stage[len(stage)-1]

	t.Run("every case passes inside of the sandbox", func(t *testing.T) {
		if out, code := start(t, stage); code != 0 || !strings.HasSuffix(out, " cases, 0 failed\n") {
			t.Fatalf("the stage gives the exit code %d\n%s", code, out)
		}
	})

	t.Run("no case runs without bubblewrap", func(t *testing.T) {
		out, code := start(t, []string{filepath.Join(d.target, "debug", "examples", "cases")})
		if code != 2 || !strings.HasPrefix(out, "no case ran: ") || !strings.HasSuffix(out, "start the cases inside bubblewrap\n") {
			t.Fatalf("the program gives the exit code %d\n%s", code, out)
		}
	})

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("finding the home directory: %v", err)
	}

	for name, test := range map[string]struct {
		open []string
		want string
	}{
		"the home directory": {[]string{"--ro-bind", home, home}, "is in reach"},
		"the network":        {[]string{"--share-net"}, "the network device"},
		"the Windows drive":  {[]string{"--dir", "/mnt/c"}, "/mnt is in reach and leads to Windows programs"},
		"the Windows socket": {[]string{"--dir", "/run/WSL/1_interop"}, "/run/WSL is in reach and leads to Windows programs"},
	} {
		t.Run("no case runs with an open door to "+name, func(t *testing.T) {
			out, code := start(t, insteadOfTheCases(stage, append(test.open, cases)...))
			if code != 2 || !strings.HasPrefix(out, "no case ran: ") || !strings.Contains(out, test.want) {
				t.Fatalf("the stage gives the exit code %d, want 2 and %q\n%s", code, test.want, out)
			}
		})
	}

	const (
		write = "src/cli/controller/write_controller.rs"
		show  = "src/cli/controller/show_controller.rs"
	)

	for _, test := range []struct{ name, file, before, after, want string }{
		{"a wrong text", write, "input.text.to_uppercase()", "input.text.to_lowercase()", "FAILED  preview_shows_a_loud_memo_and_changes_nothing\n  stdout is "},
		{"a wrong file", write, "list.push_str(title);", "list.push_str(title);\n        list.push(' ');", "  memoDir/list.txt is \"today \\n\"\n  the case expects \"today\\n\""},
		{"a file that nobody expects", show, "let path = ", "std::fs::write(\"left-over\", \"\").ok();\n        let path = ", "  left-over appeared, and expect.files does not list it"},
		{"a missing refusal", write, "input.text.is_empty()", "input.text == \"-\"", "FAILED  write_refuses_a_memo_without_a_text\n  stdout is "},
	} {
		t.Run("a case fails after "+test.name, func(t *testing.T) {
			d.replace(t, test.file, test.before, test.after)
			t.Cleanup(func() { d.replace(t, test.file, test.after, test.before) })
			d.build(t)

			if out, code := start(t, stage); code != 1 || !strings.Contains(out, test.want) {
				t.Fatal(fmt.Sprintf("the stage gives the exit code %d, want 1 and %q\n", code, test.want), out)
			}
		})
	}
}
