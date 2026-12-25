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

package main_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const envPrefix = "DEMO_CLI_CONFIGGEN_"

func buildDemo(t *testing.T) string {
	t.Helper()

	bin := filepath.Join(t.TempDir(), "demo-cli-configgen")

	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("building demo-cli-configgen: %v\n%s", err, out)
	}

	return bin
}

func runDemo(t *testing.T, bin string, env map[string]string, args ...string) (string, string, int) {
	t.Helper()

	cmd := exec.Command(bin, args...)

	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, envPrefix) {
			cmd.Env = append(cmd.Env, e)
		}
	}

	for k, v := range env {
		cmd.Env = append(cmd.Env, envPrefix+k+"="+v)
	}

	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("running demo-cli-configgen: %v", err)
		}
	}

	return stdout.String(), stderr.String(), cmd.ProcessState.ExitCode()
}

func TestTheGeneratedGoLoaderHonorsTheContract(t *testing.T) {
	bin := buildDemo(t)

	for _, tc := range []struct {
		name   string
		env    map[string]string
		args   []string
		stdout string
		stderr string
		code   int
	}{
		{
			name:   "defaults come from the Spec schema with durations as integer ms and sorted keys",
			env:    map[string]string{"TOKEN": "secret"},
			args:   []string{"config"},
			stdout: `{"count":2,"greeting":"hello","shutdownTimeout":1500,"token":"secret","verbose":false}` + "\n",
		},
		{
			name:   "env beats default",
			env:    map[string]string{"TOKEN": "secret", "GREETING": "hi"},
			args:   []string{"config"},
			stdout: `"greeting":"hi"`,
		},
		{
			name:   "flag beats env",
			env:    map[string]string{"TOKEN": "secret", "GREETING": "hi"},
			args:   []string{"config", "--greeting=yo"},
			stdout: `"greeting":"yo"`,
		},
		{
			name:   "a missing required key is refused by name",
			args:   []string{"config"},
			stderr: "resolving token: set it with --token or " + envPrefix + "TOKEN: required config key has no value",
			code:   1,
		},
		{
			name:   "an unknown flag is refused by name",
			env:    map[string]string{"TOKEN": "secret"},
			args:   []string{"config", "--nope=1"},
			stderr: `checking flag "nope": unknown flag`,
			code:   1,
		},
		{
			name:   "an unknown command is refused by name",
			args:   []string{"nope"},
			stderr: "unknown command",
			code:   2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, code := runDemo(t, bin, tc.env, tc.args...)

			if code != tc.code || !strings.Contains(stdout, tc.stdout) || !strings.Contains(stderr, tc.stderr) {
				t.Fatalf("got exit %d\nstdout %q\nstderr %q\nwant exit %d\nstdout %q\nstderr %q",
					code, stdout, stderr, tc.code, tc.stdout, tc.stderr)
			}
		})
	}
}
