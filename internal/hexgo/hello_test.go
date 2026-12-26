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
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
)

const hello = "testdata/hello"

func buildProgram(t *testing.T, fixture string) (string, string) {
	t.Helper()

	root := goprogramtest.Copy(t, fixture)
	goprogramtest.Build(t, root)
	goprogramtest.Go(t, root, "vet", "./...")

	name := filepath.Base(fixture)
	bin := filepath.Join(t.TempDir(), name)
	goprogramtest.Go(t, root, "build", "-o", bin, "./cmd/"+name)

	return root, bin
}

func play(t *testing.T, bin, home, input string, words ...string) (string, string, int) {
	t.Helper()

	var stdout, stderr strings.Builder

	command := exec.Command(bin, words...)
	command.Dir = home
	command.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
	command.Stdin, command.Stdout, command.Stderr = strings.NewReader(input), &stdout, &stderr
	_ = command.Run()

	return stdout.String(), stderr.String(), command.ProcessState.ExitCode()
}

func connect(t *testing.T, bin, home string, environment []string, words ...string) *mcp.ClientSession {
	t.Helper()

	command := exec.Command(bin, append(words, "--mcp")...)
	command.Dir = home
	command.Env = append(environment, "HOME="+home, "PATH="+os.Getenv("PATH"))
	command.Stderr = os.Stderr

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)

	session, err := client.Connect(context.Background(), &mcp.CommandTransport{Command: command}, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = session.Close() })

	return session
}

func textOf(result *mcp.CallToolResult) string {
	text, _ := result.Content[0].(*mcp.TextContent)

	return text.Text
}

const (
	clockAndIds = `    ports:
      - kind: createUuid
        name: Ids
        adapters:
          - memory
          - system
      - kind: readClock
        name: Clock
        adapters:
          - memory
          - system
        spec:
          instant: Instant
          span: Span
`
	greetingWithAClock = `package greetingcontroller

import (
	"context"
	"fmt"

	"example.org/hello/internal/types/hellotypes"
)

func (c *controller) Greet(ctx context.Context, ports ReadOnlyPorts, input hellotypes.Guest) (hellotypes.Greeting, error) {
	start, err := ports.Clock.Now(ctx)
	if err != nil {
		return hellotypes.Greeting{}, err
	}

	span, err := ports.Clock.Elapsed(ctx, start)
	if err != nil {
		return hellotypes.Greeting{}, err
	}

	return hellotypes.Greeting{Host: fmt.Sprintf("%s at %d after %d", ports.Ids.Create(ctx), start.ReadAt, span.Length), Name: input.Name}, nil
}
`
)

func TestAControllerReadsTheClockAndCreatesIdsThroughGeneratedPorts(t *testing.T) {
	t.Parallel()

	root := goprogramtest.Copy(t, hello)
	goprogramtest.Change(t, root, "controllers.yaml", "controllers:\n", "  Instant:\n    readAt: integer\n  Span:\n    length: integer\ncontrollers:\n")
	goprogramtest.Change(t, root, "controllers.yaml", "    ports:\n", clockAndIds)
	goprogramtest.Change(t, root, "wiring.yaml", "binary: hello\n", "binary: hello\nports:\n  Clock:\n    default: clock_memory\n  Ids:\n    default: ids_memory\n")
	goprogramtest.Change(t, root, "internal/driver/clidriver/cli.yaml", "readOnly: false", "readOnly: true")
	goprogramtest.Write(t, root, "internal/controller/greetingcontroller/greeting.go", greetingWithAClock)
	goprogramtest.Build(t, root)
	goprogramtest.Go(t, root, "vet", "./...")

	bin := filepath.Join(t.TempDir(), "hello")
	goprogramtest.Go(t, root, "build", "-o", bin, "./cmd/hello")

	stdout, stderr, _ := play(t, bin, t.TempDir(), "", "greet", "Ada", "--clock-memory-read-at=41")
	if want := "hello Ada, this is 00000000-0000-4000-8000-000000000001 at 41 after 1\n"; stdout != want {
		t.Errorf("got  %s%s\nwant %s", stdout, stderr, want)
	}

	before := time.Now().UnixMilli()
	stdout, stderr, _ = play(t, bin, t.TempDir(), "", "greet", "Ada", "--clock=clock_system", "--ids=ids_system")

	var id string
	var at, after int64

	if _, err := fmt.Sscanf(stdout, "hello Ada, this is %s at %d after %d\n", &id, &at, &after); err != nil || at < before || at > time.Now().UnixMilli() || after < 0 || len(id) != 36 {
		t.Errorf("the ports of the system give %s%s and the error %v", stdout, stderr, err)
	}
}

func TestAPersonAndAnAgentCallTheSameCommand(t *testing.T) {
	t.Parallel()

	_, bin := buildProgram(t, hello)
	home := t.TempDir()

	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}

	for words, want := range map[string]struct {
		stdout, stderr string
		code           int
	}{
		"greet Ada":            {stdout: "hello Ada, this is " + host + "\n"},
		"greet":                {stderr: "hello: loading the configuration: resolving name: set it with the argument name, HELLO_NAME or the config file: required config key has no value\n", code: 1},
		"greet Ada Bob":        {stderr: `hello: unknown argument "Bob", --help lists the arguments` + "\n", code: 2},
		"greet Ada --name=Bob": {stderr: `hello: unknown argument "--name=Bob", --help lists the arguments` + "\n", code: 2},
		"wave":                 {stderr: `hello: unknown command "wave", --help lists the commands` + "\n", code: 2},
		"--version":            {stdout: "hello 0.1.0\n"},
		"greet Ada --machine=machine_robot": {
			stderr: "hello: building Machine: the value names no adapter and is hidden, the adapters are machine_system\n", code: 1,
		},
	} {
		stdout, stderr, code := play(t, bin, home, "", strings.Fields(words)...)
		if stdout != want.stdout || stderr != want.stderr || code != want.code {
			t.Errorf("hello %s gives the exit code %d\nstdout %q\nstderr %q\nwant   %+v", words, code, stdout, stderr, want)
		}
	}

	session := connect(t, bin, home, nil)

	offered, err := session.ListTools(context.Background(), nil)
	if err != nil || len(offered.Tools) != 1 || offered.Tools[0].Name != "greet" || offered.Tools[0].Description != "Greet a guest" {
		t.Fatalf("the agent sees %+v with the error %v", offered, err)
	}

	for name, test := range map[string]struct {
		input   map[string]any
		want    string
		isError bool
	}{
		"a guest":            {input: map[string]any{"name": "Ada"}, want: `{"host":"` + host + `","name":"Ada"}`},
		"no guest":           {input: map[string]any{}, want: "resolving name: set it with", isError: true},
		"an unknown key":     {input: map[string]any{"nam": "Ada"}, want: `unknown parameter "nam", the parameters are [name]`, isError: true},
		"a value of no text": {input: map[string]any{"name": 3}, want: "the parameter name takes a value of the type string", isError: true},
	} {
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "greet", Arguments: test.input})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		if text := textOf(result); result.IsError != test.isError || !strings.Contains(text, test.want) {
			t.Errorf("%s answers %q with the mark %v\nwant %s", name, text, result.IsError, test.want)
		}
	}
}
