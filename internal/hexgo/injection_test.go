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
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
)

const keyOfTheInjection = "injectErrors:\n  default: false\n"

func TestAWishReachesACommandThroughItsVariable(t *testing.T) {
	t.Parallel()

	const (
		start   = "hello: a test can make the ports of this program fail, because HELLO_INJECT_ERRORS is true\n"
		on      = "HELLO_INJECT_ERRORS=true"
		failure = `FORGE_INJECTION={"id": "bread", "rules": [{"port": "Machine.hostName", "error": "failure", "when": "beforeCall", "calls": "every"}]}`
		unknown = `FORGE_INJECTION={"id": "bread", "rules": [{"port": "Clock.now", "delay": "1s", "calls": "every"}]}`
		refused = `hello: reading the variable FORGE_INJECTION: reading the injection: this program has no call "Clock.now", the calls are Machine.hostName` + "\n"
	)

	root := goprogramtest.Copy(t, hello)
	goprogramtest.Change(t, root, "wiring.yaml", "binary: hello\n", "binary: hello\n"+keyOfTheInjection)
	goprogramtest.Build(t, root)
	goprogramtest.Go(t, root, "vet", "./...")

	if findings, err := goldenpath.Check(goldenpath.Options{Layout: "go", RootDir: root}); err != nil || len(findings) > 0 {
		t.Errorf("the layers of the program: %v and the error %v", findings, err)
	}

	bin := filepath.Join(t.TempDir(), "hello")
	goprogramtest.Go(t, root, "build", "-o", bin, "./cmd/hello")

	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}

	greeting, home := "hello Ada, this is "+host+"\n", t.TempDir()

	for name, test := range map[string]struct {
		environment    []string
		stdout, stderr string
		code           int
	}{
		"a wish without the switch": {environment: []string{failure}, stdout: greeting},
		"the switch without a wish": {environment: []string{on}, stdout: greeting, stderr: start},
		"the switch with a wish":    {environment: []string{on, failure}, stderr: start + `hello: naming the machine: the test "bread" injects this error into Machine.hostName` + "\n", code: 1},
		"a wish for no port":        {environment: []string{on, unknown}, stderr: start + refused, code: 1},
	} {
		var stdout, stderr strings.Builder

		command := exec.Command(bin, "greet", "Ada")
		command.Env, command.Stdout, command.Stderr = append(test.environment, "HOME="+home), &stdout, &stderr
		_ = command.Run()

		if code := command.ProcessState.ExitCode(); stdout.String() != test.stdout || stderr.String() != test.stderr || code != test.code {
			t.Errorf("%s gives the exit code %d\nstdout %q\nstderr %q\nwant   %+v", name, code, stdout.String(), stderr.String(), test)
		}
	}

	result, err := connect(t, bin, home, []string{on, failure}).CallTool(context.Background(), &mcp.CallToolParams{Name: "greet", Arguments: map[string]any{"name": "Ada"}})
	if err != nil || !result.IsError || !strings.Contains(textOf(result), "injects this error into Machine.hostName") {
		t.Errorf("an agent gets %+v and the error %v", result, err)
	}
}

func TestTheInjectionIsRefusedInAProgramWithoutAPortThatCanFail(t *testing.T) {
	root := goprogramtest.Copy(t, website)
	goprogramtest.Change(t, root, "wiring.yaml", "binary: website\n", "binary: website\n"+keyOfTheInjection)

	const want = "the wiring holds injectErrors, and no port of this program can fail on request, remove the key"
	if _, err := goprogramtest.GenerateRoot(t, root); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("got  %v\nwant %s", err, want)
	}
}
