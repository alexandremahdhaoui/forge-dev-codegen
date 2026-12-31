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

const (
	settingsOfTheGreeting = `settings:
  hostLimit:
    type: integer
    default: 80
    description: Number of characters of a host
  hostPause:
    type: string
    format: duration
    default: 2s
    description: Pause before the host appears
  hostStyle:
    type: string
    enum:
      - plain
      - very-loud
    default: plain
    description: Form of the host
  hostTitle:
    type: string
    default: machine
    description: Word before the host
  isShort:
    type: boolean
    default: false
    description: Shorten the host
types:
`
	greetingWithSettings = `package greetingcontroller

import (
	"context"
	"fmt"

	"example.org/hello/internal/types/hellotypes"
)

func (c *controller) Greet(ctx context.Context, ports Ports, input hellotypes.Guest) (hellotypes.Greeting, error) {
	var limit, pause int64 = ports.HostLimit.Get(ctx), ports.HostPause.Get(ctx)
	var style, title string = ports.HostStyle.Get(ctx), ports.HostTitle.Get(ctx)
	var isShort bool = ports.IsShort.Get(ctx)
	var first, second uint64 = ports.Visits.Next(ctx), ports.Visits.Next(ctx)

	return hellotypes.Greeting{Host: fmt.Sprint(limit, " ", pause, " ", style, " ", title, " ", isShort, " ", first, " ", second), Name: input.Name}, nil
}
`
)

func TestAControllerReadsSettingsOfEveryTypeAndCountsThroughGeneratedPorts(t *testing.T) {
	t.Parallel()

	ports := "    ports:\n      - kind: countUp\n        name: Visits\n        adapters:\n          - memory\n"
	for port, setting := range map[string]string{"HostLimit": "hostLimit", "HostPause": "hostPause", "HostStyle": "hostStyle", "HostTitle": "hostTitle", "IsShort": "isShort"} {
		ports += "      - kind: readConfig\n        name: " + port + "\n        adapters:\n          - setting\n        spec:\n          setting: " + setting + "\n"
	}

	root := goprogramtest.Copy(t, hello)
	goprogramtest.Change(t, root, "controllers.yaml", "types:\n", settingsOfTheGreeting)
	goprogramtest.Change(t, root, "controllers.yaml", "    ports:\n", ports)
	goprogramtest.Write(t, root, "internal/controller/greetingcontroller/greeting.go", greetingWithSettings)
	goprogramtest.Build(t, root)
	goprogramtest.Go(t, root, "vet", "./...")

	bin := filepath.Join(t.TempDir(), "hello")
	goprogramtest.Go(t, root, "build", "-o", bin, "./cmd/hello")

	for words, want := range map[string]string{
		"greet Ada": "hello Ada, this is 80 2000 plain machine false 1 2\n",
		"greet Ada --host-limit=7 --host-pause=1m --host-style=very-loud --host-title=box --is-short=true": "hello Ada, this is 7 60000 very-loud box true 1 2\n",
		"greet Ada --host-limit-port=other": `hello: unknown argument "--host-limit-port=other", see --help` + "\n",
	} {
		if stdout, stderr, _ := play(t, bin, t.TempDir(), "", strings.Fields(words)...); stdout+stderr != want {
			t.Errorf("hello %s prints\n%s%s\nwant\n%s", words, stdout, stderr, want)
		}
	}
}

func TestAProgramShowsTheVersionOfItsBuild(t *testing.T) {
	t.Parallel()

	const machine = "internal/adapter/machineadapter/"

	root := goprogramtest.Copy(t, hello)
	goprogramtest.Change(t, root, machine+"system.go", "struct{}", "struct{ version string }")
	goprogramtest.Change(t, root, machine+"system_open.go", "context.Context, SystemConfig", "_ context.Context, config SystemConfig")
	goprogramtest.Change(t, root, machine+"system_open.go", "&system{}", "&system{version: config.ProgramVersion}")
	goprogramtest.Write(t, root, machine+"system_host_name.go",
		"package machineadapter\n\nimport \"context\"\n\nfunc systemHostName(_ context.Context, adapter *system) (string, error) { return adapter.version, nil }\n")
	goprogramtest.Build(t, root)

	bin := filepath.Join(t.TempDir(), "hello")
	goprogramtest.Go(t, root, "build", "-ldflags", "-X main.version=v7.8.9", "-o", bin, "./cmd/hello")

	home := t.TempDir()
	if stdout, stderr, _ := play(t, bin, home, "", "greet", "Ada"); stdout+stderr != "hello Ada, this is v7.8.9\n" {
		t.Errorf("the adapter gets another version: %q", stdout+stderr)
	}

	if stdout, stderr, _ := play(t, bin, home, "", "--version"); stdout+stderr != "hello v7.8.9\n" {
		t.Errorf("hello --version prints %q", stdout+stderr)
	}

	if server := connect(t, bin, home, nil).InitializeResult().ServerInfo; server.Version != "v7.8.9" {
		t.Errorf("an agent sees the version %q", server.Version)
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
		"greet Ada Bob":        {stderr: `hello: unknown argument "Bob", see --help` + "\n", code: 2},
		"greet Ada --name=Bob": {stderr: `hello: unknown argument "--name=Bob", see --help` + "\n", code: 2},
		"wave":                 {stderr: `hello: unknown command "wave", see --help` + "\n", code: 2},
		"--version":            {stdout: "hello 0.1.0\n"},
		"greet Ada --machine=machine_robot": {
			stderr: "hello: building Machine: unknown adapter, expected machine_system. The value is not shown because it may contain a secret\n", code: 1,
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
