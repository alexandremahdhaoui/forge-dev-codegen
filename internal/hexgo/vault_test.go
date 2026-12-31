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

package hexgo_test

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const vault = "testdata/vault"

func TestNoSecretLeavesTheProgramAndNoInputOfAnAgentChanges(t *testing.T) {
	t.Parallel()

	_, bin := buildProgram(t, vault)
	home := t.TempDir()

	const right, wrong = "4711471147114711", "wrong-password-wrong"

	for _, test := range []struct{ words, password, stdout, stderr string }{
		{"find a", right, "a is hidden with hidden\n", ""},
		{"find closed", right, "", "vault: the vault \"closed\" says hidden, look into it with\n  vault find closed\n"},
		{"find a", wrong, "", "vault: building Safe: opening the adapter plain of Safe: the password hidden opens nothing in " + home + "\n"},
		{"find a --vault-dir=" + home + "/deep", wrong, "", "vault: building Safe: opening the adapter plain of Safe: the password hidden opens nothing in " + home + "/deep\n"},
		{"find a --safe-plain-directory=" + home, right, "", "vault: unknown argument, see --help. The argument is not shown because it may contain a secret\n"},
		{"changes a.txt --force", right, "create " + home + "/a.txt\n  + open\nDone\n", ""},
	} {
		words := append(strings.Fields(test.words), "--safe-plain-password="+test.password)
		if stdout, stderr, _ := play(t, bin, home, "", words...); stdout != test.stdout || stderr != test.stderr {
			t.Errorf("vault %v\nstdout %q\nstderr %q\nwant   %q and %q", words, stdout, stderr, test.stdout, test.stderr)
		}
	}

	const hidden = `"byPlace":{"hidden":"here"},`

	for name, test := range map[string]struct {
		password string
		input    map[string]any
		want     string
		isError  bool
	}{
		"the defaults": {right, map[string]any{"title": "a"}, `{` + hidden + `"greetings":["hello"],"labels":{"kind":"usual"},"number":"hidden","text":"a is hidden"}`, false},
		"an empty list and an empty map": {
			right,
			map[string]any{"title": "a", "greetings": []string{}, "labels": map[string]string{}},
			`{` + hidden + `"greetings":[],"labels":{},"number":"hidden","text":"a is hidden"}`, false,
		},
		"a refusal of the controller": {right, map[string]any{"title": "closed"}, "vaultIsClosed: the vault \"closed\" says hidden, look into it with\n  vault find closed", true},
		"a refusal with a line break and an escape in a value": {
			right,
			map[string]any{"title": "closed\n\x1b[2J"},
			`vaultIsClosed: the vault "closed\n\u{1b}[2J" says hidden, look into it with` + "\n" + `  vault find closed\n\u{1b}[2J`, true,
		},
		"a refusal of an adapter": {wrong, map[string]any{"title": "a"}, "building Safe: opening the adapter plain of Safe: the password hidden opens nothing in " + home, true},
		"a name with an equal sign": {
			right,
			map[string]any{"title": "a", "labels": map[string]string{"a=b": "c"}},
			"reading the input of find: the parameter labels holds a name with the character =, and this character ends a name", true,
		},
		"an empty text in a list": {right, map[string]any{"title": "a", "greetings": []string{""}}, "reading the input of find: the parameter greetings holds an empty text", true},
	} {
		session := connect(t, bin, home, []string{"VAULT_SAFE_PLAIN_PASSWORD=" + test.password})

		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "find", Arguments: test.input})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		if text := textOf(result); text != test.want || result.IsError != test.isError {
			t.Errorf("%s answers %s with the mark %v\nwant %s", name, text, result.IsError, test.want)
		}
	}
}

func TestAStoppedProgramWaitsUntilTheProgramThatItStartedHasSaved(t *testing.T) {
	t.Parallel()

	_, bin := buildProgram(t, desk)

	for name, stop := range map[string]string{
		"control and C reach both programs":       "kill -INT -- -$program",
		"a request to end reaches only the first": "kill -TERM $program",
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			editor := home + "/editor"
			script := "#!/bin/sh\ntrap 'sleep 0.3; echo saved > \"" + home + "/saved\"; exit 0' INT TERM\necho ready > \"" + home + "/ready\"\nwhile :; do sleep 0.05; done\n"

			if err := os.WriteFile(editor, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}

			play(t, bin, home, "", "write", "a", "--force", "--text=b", "--pin="+secretPin)

			line := `set -m; cd "$HOME"; "$0" open a --force --editor-program="$1" & program=$!; until [ -e ready ]; do sleep 0.05; done; ` + stop + `; wait $program`
			command := exec.Command("bash", "-c", line, bin, editor)
			command.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}

			out, err := command.CombinedOutput()
			if saved, missing := os.ReadFile(home + "/saved"); missing != nil || strings.TrimSpace(string(saved)) != "saved" {
				t.Errorf("the editor saved nothing: %v, the program ended with %v\n%s", missing, err, out)
			}
		})
	}
}

func TestTheCrashOfACommandNamesItsPlaceAndHidesTheSecret(t *testing.T) {
	t.Parallel()

	_, bin := buildProgram(t, vault)
	home := t.TempDir()

	const password = "4711471147114711"

	check := func(name string, code int, stderr string) {
		if code != 2 || strings.Contains(stderr, password) || !strings.HasPrefix(stderr, "panic: the vault crashed with the password hidden\n\ngoroutine ") ||
			!strings.Contains(stderr, "internal/controller/vaultcontroller/vault.go:") {
			t.Errorf("%s ends with %d and prints\n%s\nwant 2, the place of the crash and the word hidden", name, code, stderr)
		}
	}

	_, stderr, code := play(t, bin, home, "", "find", "crash", "--safe-plain-password="+password)
	check("a command", code, stderr)

	var complaints strings.Builder

	command := exec.Command(bin, "--mcp")
	command.Dir, command.Env, command.Stderr = home, []string{"HOME=" + home, "VAULT_SAFE_PLAIN_PASSWORD=" + password}, &complaints

	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(context.Background(), &mcp.CommandTransport{Command: command}, nil)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "find", Arguments: map[string]any{"title": "crash"}}); err == nil {
		t.Error("a tool that crashes gives an answer")
	}

	_ = session.Close()

	check("a tool", command.ProcessState.ExitCode(), complaints.String())
}

func TestACrashedToolHidesItsSecretAfterAnotherToolLoadedItsOwn(t *testing.T) {
	t.Parallel()

	_, bin := buildProgram(t, vault)
	home := t.TempDir()

	const password, drawer = "4711471147114711", "0815081508150815"

	command := exec.Command(bin, "--mcp")
	command.Dir, command.Env = home, []string{"HOME=" + home, "VAULT_SAFE_PLAIN_PASSWORD=" + password, "VAULT_DRAWER_WOODEN_CODE=" + drawer}

	log := programtest.LogOfAToolThatCrashesAfterAnotherToolRan(t, command, home,
		&mcp.CallToolParams{Name: "find", Arguments: map[string]any{"title": "crash after " + home}},
		&mcp.CallToolParams{Name: "open", Arguments: map[string]any{"title": "a"}})

	if strings.Contains(log, password) || strings.Contains(log, drawer) || !strings.HasPrefix(log, "panic: the vault crashed with the password hidden\n") {
		t.Errorf("the program prints\n%s\nwant the word hidden in place of the password", log)
	}
}
