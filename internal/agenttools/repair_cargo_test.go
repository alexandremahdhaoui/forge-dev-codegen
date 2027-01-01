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

package agenttools_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	oldPin      = "1199-secret-1199"
	repairedPin = "8822-secret-8822"
	bothPins    = oldPin + " " + repairedPin
	hiddenPins  = "hidden hidden"
	repairOfOne = "The last command stopped before its end. Undone changes: 1. Completed changes: 0."
	fixedClock  = "DESK_CLOCK=clock_fixed"
)

func stopAfterReplacingTheConfigFile(t *testing.T, home, language string) {
	t.Helper()

	contentWith := func(directory, pin string) string {
		return fmt.Sprintf("noteDir: %s\npin: %s\n", filepath.Join(home, directory), pin)
	}
	before, after := contentWith("notes", repairedPin), contentWith("wrong", oldPin)

	keeps, states := "", ""
	if language == "Rust" {
		keeps, states = `"keeps":[],`, `,"states":[]`
	}

	log := fmt.Sprintf(`{"version":1,"run":"desk-1","directories":[],%s"files":[{"place":{"root":%q,"name":"config.yaml"},"old":"0600 %x","new":"0600 %x"}]%s}`,
		keeps, filepath.Join(home, ".config", "desk"), sha256.Sum256([]byte(before)), sha256.Sum256([]byte(after)), states)

	for path, content := range map[string]string{
		".config/desk/config.yaml": after, ".config/desk/.config.yaml.desk-1": before, ".local/state/desk/run.swap": log,
	} {
		programtest.Write(t, home, path, content)

		if err := os.Chmod(filepath.Join(home, path), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func checkAConfigFileFromAPipe(t *testing.T, desks []program) {
	t.Helper()

	configOf := func(home string) string {
		return fmt.Sprintf("noteDir: %s\npin: %s\n", filepath.Join(home, "piped"), secretPin)
	}
	checkTheNote := func(t *testing.T, p program, home, name string) {
		t.Helper()

		if note, err := os.ReadFile(filepath.Join(home, "piped", name)); err != nil || !strings.Contains(string(note), "hello") {
			t.Errorf("%s: the program forgets the config file from the pipe, and the note %s is %q with the error %v", p.language, name, note, err)
		}

		if _, err := os.Stat(filepath.Join(home, "notes", name)); !os.IsNotExist(err) {
			t.Errorf("%s: the program writes the note %s into the default directory: %v", p.language, name, err)
		}
	}

	for _, p := range desks {
		for _, isStopped := range []bool{false, true} {
			home, warning := t.TempDir(), ""
			if isStopped {
				stopAfterTheFirstNote(t, home, p.language)

				warning = repairOfOne + "\n"
			}

			got := p.runWith(configOf(home), home, []string{fixedClock}, "write", "a", "--config-file=/dev/stdin", "--text=hello", "--force")
			if got.code != 0 || got.stderr != warning {
				t.Errorf("%s: a command with a config file from a pipe gives %+v, want the warning %q", p.language, got, warning)
			}

			checkTheNote(t, p, home, "a.txt")
		}

		t.Run("two questions of an agent for the program in "+p.language, func(t *testing.T) {
			home := t.TempDir()

			reader, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}

			defer func() { _ = reader.Close() }()

			if _, err := writer.WriteString(configOf(home)); err != nil {
				t.Fatal(err)
			}

			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}

			command := p.command(home, fixedClock, "DESK_CONFIG_FILE=/dev/fd/3")
			command.ExtraFiles = []*os.File{reader}

			session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(context.Background(), &mcp.CommandTransport{Command: command}, nil)
			if err != nil {
				t.Fatal(err)
			}

			defer func() { _ = session.Close() }()

			for _, title := range []string{"a", "b"} {
				result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "write", Arguments: map[string]any{"title": title, "text": "hello"}})
				if err != nil || result.IsError {
					t.Errorf("%s: the question %s gives %+v and the error %v", p.language, title, result, err)
				}

				checkTheNote(t, p, home, title+".txt")
			}
		})
	}
}

func checkTheSecretsOfTheRepairedConfigFile(t *testing.T, desks []program) {
	t.Helper()

	check := func(t *testing.T, p program, name, home, shown string) {
		t.Helper()

		if strings.Contains(shown, oldPin) || strings.Contains(shown, repairedPin) || !strings.Contains(shown, hiddenPins) {
			t.Errorf("%s: %s must hide the secret before and after the repair\n%s", p.language, name, shown)
		}

		if strings.Count(shown, repairOfOne) != 1 {
			t.Errorf("%s: %s must name the repair once\n%s", p.language, name, shown)
		}

		if _, err := os.Stat(filepath.Join(home, "wrong")); !os.IsNotExist(err) {
			t.Errorf("%s: %s uses the directory of the config file before the repair: %v", p.language, name, err)
		}
	}

	for _, step := range []struct {
		name, stdin string
		words       []string
		code        map[string]int
	}{
		{"the list of changes", "", []string{"--text=hello", "--force"}, map[string]int{}},
		{"the list before the question", "y\n", []string{"--text=hello"}, map[string]int{}},
		{"an error of the controller", "", []string{"--text=", "--force"}, map[string]int{"Go": 1, "Rust": 1}},
		{"a failure beside the changes", "", []string{"--text=hello", "--importance=13", "--force"}, map[string]int{"Go": 1, "Rust": 1}},
		{"the log line of a crash", "", []string{"--text=hello", "--importance=14", "--force"}, map[string]int{"Go": 2, "Rust": 101}},
	} {
		shown := map[string]string{}

		for _, p := range desks {
			home := t.TempDir()
			stopAfterReplacingTheConfigFile(t, home, p.language)

			got := p.runWith(step.stdin, home, []string{fixedClock}, append([]string{"write", bothPins}, step.words...)...)
			shown[p.language] = got.stdout + got.stderr
			check(t, p, step.name, home, shown[p.language])

			if got.code != step.code[p.language] {
				t.Errorf("%s: %s ends with %d, want %d\n%s", p.language, step.name, got.code, step.code[p.language], shown[p.language])
			}
		}

		if !strings.Contains(step.name, "crash") && shown["Go"] != shown["Rust"] {
			t.Errorf("%s differs\nGo\n%s\nRust\n%s", step.name, shown["Go"], shown["Rust"])
		}
	}

	for name, arguments := range map[string]map[string]any{
		"the answer for an agent":  {"title": bothPins, "text": "hello"},
		"the failure for an agent": {"title": bothPins, "text": "hello", "importance": 13},
		"the mistake for an agent": {"title": bothPins, "text": ""},
	} {
		for _, p := range desks {
			home := t.TempDir()
			stopAfterReplacingTheConfigFile(t, home, p.language)

			result, err := p.connect(t, home, fixedClock).CallTool(context.Background(), &mcp.CallToolParams{Name: "write", Arguments: arguments})
			if err != nil {
				t.Fatalf("%s: %s: %v", p.language, name, err)
			}

			structured, err := json.Marshal(result.StructuredContent)
			if err != nil {
				t.Fatal(err)
			}

			check(t, p, name, home, result.Content[0].(*mcp.TextContent).Text)

			if strings.Contains(string(structured), oldPin) || strings.Contains(string(structured), repairedPin) {
				t.Errorf("%s: %s shows a secret in its JSON form\n%s", p.language, name, structured)
			}
		}
	}
}
