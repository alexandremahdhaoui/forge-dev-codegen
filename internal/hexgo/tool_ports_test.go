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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
)

const tools = "testdata/tools"

func TestAToolCallKeepsItsContract(t *testing.T) {
	t.Parallel()

	root, bin := buildProgram(t, tools)

	const tests = 24

	out := goprogramtest.Go(t, root, "test", "-race", "-count=1", "-v", "./internal/adapter/helperprogramadapter")
	if passed := strings.Count(out, "\n--- PASS: "); passed != tests {
		t.Errorf("the contract runs %d tests and not %d\n%s", passed, tests, out)
	}

	home := t.TempDir()
	answers := func(name, call, tools string) string {
		script := `#!/bin/sh
while read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  case "$line" in
    *'"initialize"'*) result='{"serverInfo":{"name":"helper","version":"1"}}' ;;
    *'"tools/call"'*) result='` + call + `' ;;
    *'"tools/list"'*) result='` + tools + `' ;;
    *) continue ;;
  esac
  printf '{"jsonrpc":"2.0","id":%s,"result":%s}\n' "$id" "$result"
done
`
		if err := os.WriteFile(home+"/"+name, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}

		return home + "/" + name
	}
	found := answers("found", `{"structuredContent":{"findings":[{"line":3,"level":"high","message":"wrong"}]}}`, `{"tools":[]}`)
	old := answers("old", `{"isError":true}`, `{"tools":[]}`)
	busy := answers("busy", `{"isError":true,"content":[{"type":"text","text":"busy"}]}`, `{"tools":[{"name":"lint"}]}`)

	if _, stderr, _ := play(t, bin, home, "", "findings"); !strings.Contains(stderr, "set it with the argument path, KIT_PATH or the config file") {
		t.Errorf("a missing argument gives %q", stderr)
	}

	for program, want := range map[string]struct{ stdout, stderr string }{
		found: {stdout: "3: wrong\n"},
		old:   {stdout: "0: helper 1 has no tool lint, update " + old + "\n"},
		busy:  {stderr: "tools: asking for the mistakes: calling the tool lint of " + busy + ": busy\n"},
	} {
		stdout, stderr, _ := play(t, bin, home, "", "findings", "a.yaml", "--helper-program-system-helper="+program)
		if stdout != want.stdout || stderr != want.stderr {
			t.Errorf("%s\nstdout %q\nstderr %q\nwant   %+v", program, stdout, stderr, want)
		}
	}

	slow := home + "/slow"
	if err := os.WriteFile(slow, []byte("#!/bin/sh\nexec sleep 100\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	line := "calling the tool lint of " + slow + ": no answer came within the timeLimit of 500ms\n"

	stdout, stderr, _ := play(t, bin, home, "", "findings", "a.yaml", "--helper-program-system-helper="+slow, "--helper-program-system-default-operation-time-limit=500ms")
	if stdout != "" || stderr != line+"tools: asking for the mistakes: "+line {
		t.Errorf("a program that never answers\nstdout %q\nstderr %q\nwant   %q twice", stdout, stderr, line)
	}

	const zero = "tools: reading the parameter helper_program_system_default_operation_time_limit: the time is not above 0\n"
	if _, stderr, _ := play(t, bin, home, "", "findings", "a.yaml", "--helper-program-system-default-operation-time-limit=0s"); stderr != zero {
		t.Errorf("a time limit of zero gives %q, want %q", stderr, zero)
	}
}

func TestAStartedProgramHearsTheVersionOfTheBuild(t *testing.T) {
	t.Parallel()

	root, home := goprogramtest.Copy(t, tools), t.TempDir()
	goprogramtest.Build(t, root)

	bin, echo := filepath.Join(home, "tools"), filepath.Join(home, "echo")
	goprogramtest.Go(t, root, "build", "-ldflags", "-X main.version=v7.8.9", "-o", bin, "./cmd/tools")

	script := `#!/bin/sh
while read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  case "$line" in
    *'"initialize"'*)
      heard=$(printf '%s' "$line" | sed -n 's/.*"clientInfo":{\([^}]*\)}.*/\1/p' | tr -d '"')
      result='{"serverInfo":{"name":"echo","version":"1"}}' ;;
    *'"tools/call"'*) result='{"structuredContent":{"findings":[{"line":1,"level":"high","message":"'$heard'"}]}}' ;;
    *) continue ;;
  esac
  printf '{"jsonrpc":"2.0","id":%s,"result":%s}\n' "$id" "$result"
done
`
	if err := os.WriteFile(echo, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	const want = "1: name:tools,version:v7.8.9\n"
	if stdout, stderr, _ := play(t, bin, home, "", "findings", "a.yaml", "--helper-program-system-helper="+echo); stdout != want {
		t.Errorf("the started program hears %q and not %q\n%s", stdout, want, stderr)
	}
}

func TestNoNameOfATypeMeetsAFunctionOfAToolPort(t *testing.T) {
	t.Parallel()

	root := goprogramtest.Copy(t, tools)
	types, fields := "", ""

	for _, name := range []string{"Field", "List", "Map", "Object", "OneOf", "Optional", "Present", "TypeFile", "Value"} {
		types += "  " + name + ":\n    text: string\n"
		fields += "    of" + name + ":\n      optional: " + name + "\n"
	}

	goprogramtest.Change(t, root, "controllers.yaml", "  File:\n", types+"  File:\n")
	goprogramtest.Change(t, root, "controllers.yaml", "  LintAnswer:\n", "  LintAnswer:\n"+fields)
	goprogramtest.Change(t, root, "controllers.yaml", "  Place:\n", "  Place:\n"+fields)
	goprogramtest.Build(t, root)
	goprogramtest.Go(t, root, "vet", "./...")
}

func TestEveryVariableOfAProgramStartsWithTheDeclaredPrefix(t *testing.T) {
	settings, err := configgen.FromOpenAPI([]byte(goprogramtest.Build(t, goprogramtest.Copy(t, tools))[configgen.SpecFile]), "tools")
	if err != nil {
		t.Fatal(err)
	}

	for _, key := range settings.Config {
		if !strings.HasPrefix(key.Env, "KIT_") && key.Env != "HOME" {
			t.Errorf("the setting %s has the variable %s", key.Name, key.Env)
		}
	}
}

func TestAWrongPolicyOfAToolPortIsRefusedByName(t *testing.T) {
	const policy = "ports.HelperProgram.adapters.helper_program_system.adapterPolicy.defaultOperation"

	for ports, want := range map[string]string{
		"": `adapter "helper_program_system" of port "HelperProgram" waits for an answer and has no timeLimit. Add a line such as timeLimit: 5s below ` + policy,
		"ports:\n  HelperProgram:\n    timeLimit: 25s\n": `unknown key "timeLimit" below ports.HelperProgram, write timeLimit below ` + policy,
		"ports:\n  HelperProgram:\n    adapters:\n      helper_program_system:\n        adapterPolicy:\n          maxConcurrentCalls: 5\n          defaultOperation:\n            timeLimit: 25s\n": `adapter "helper_program_system" of port "HelperProgram" takes no maxConcurrentCalls, remove maxConcurrentCalls`,
	} {
		root := goprogramtest.Copy(t, tools)
		goprogramtest.Build(t, root)
		goprogramtest.Write(t, root, "wiring.yaml", "binary: tools\nenvPrefix: KIT\n"+ports)

		if _, err := goprogramtest.GenerateRoot(t, root); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the wiring\n%s\ngives %v\nwant  %s", ports, err, want)
		}
	}
}

func TestAToolPortWithoutItsLibraryIsRefusedByName(t *testing.T) {
	root := goprogramtest.Copy(t, tools)
	goprogramtest.Build(t, root)
	goprogramtest.Change(t, root, "go.mod", "\tgolang.org/x/sys v0.51.0\n", "")

	const want = "the port kind callTool"
	if _, err := goprogramtest.GenerateRoot(t, root); err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "golang.org/x/sys") {
		t.Errorf("got %v", err)
	}
}
