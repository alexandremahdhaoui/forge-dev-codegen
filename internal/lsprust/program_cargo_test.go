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

package lsprust_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

type message struct {
	ID     int    `json:"id"`
	Method string `json:"method"`
	Result any    `json:"result"`
	Params struct {
		URI         string `json:"uri"`
		Diagnostics []struct {
			Message  string `json:"message"`
			Severity int    `json:"severity"`
		} `json:"diagnostics"`
	} `json:"params"`
}

type editor struct {
	t        *testing.T
	root     string
	server   *exec.Cmd
	input    io.WriteCloser
	messages chan message
	errors   strings.Builder
}

func openEditor(t *testing.T, program, root string, arguments ...string) *editor {
	t.Helper()

	e := &editor{t: t, root: "file://" + root, server: exec.Command(program, append([]string{"lsp"}, arguments...)...), messages: make(chan message)}
	e.server.Env = []string{"HOME=" + root}
	e.server.Stderr = &e.errors

	output, err := e.server.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if e.input, err = e.server.StdinPipe(); err != nil {
		t.Fatal(err)
	}

	if err := e.server.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = e.server.Process.Kill() })

	go e.read(bufio.NewReader(output))

	e.send(map[string]any{"id": 1, "method": "initialize", "params": map[string]any{
		"capabilities": map[string]any{}, "workspaceFolders": []any{map[string]any{"uri": e.root, "name": "menu"}},
	}})
	e.wait("the answer of initialize", func(m message) bool { return m.ID == 1 })
	e.send(map[string]any{"method": "initialized", "params": map[string]any{}})

	return e
}

func (e *editor) read(output *bufio.Reader) {
	defer close(e.messages)

	for {
		header, err := textproto.NewReader(output).ReadMIMEHeader()
		if err != nil {
			return
		}

		length, _ := strconv.Atoi(header.Get("Content-Length"))
		body := make([]byte, length)

		var m message
		if _, err := io.ReadFull(output, body); err != nil || json.Unmarshal(body, &m) != nil {
			return
		}

		e.messages <- m
	}
}

func (e *editor) send(m map[string]any) {
	e.t.Helper()

	m["jsonrpc"] = "2.0"

	body, err := json.Marshal(m)
	if err == nil {
		_, err = fmt.Fprintf(e.input, "Content-Length: %d\r\n\r\n%s", len(body), body)
	}

	if err != nil {
		e.t.Fatal(err)
	}
}

func (e *editor) wait(what string, isWanted func(message) bool) {
	e.t.Helper()

	var seen []message

	for patience := time.After(time.Minute); ; {
		select {
		case m, open := <-e.messages:
			if !open {
				e.t.Fatalf("the server ended before %s, it sent %+v", what, seen)
			}

			if isWanted(m) {
				return
			}

			seen = append(seen, m)
		case <-patience:
			e.t.Fatalf("the server never sent %s, it sent %+v", what, seen)
		}
	}
}

func (e *editor) opens(file, text string, want ...string) {
	e.t.Helper()

	uri := e.root + "/" + file
	e.send(map[string]any{"method": "textDocument/didOpen", "params": map[string]any{
		"textDocument": map[string]any{"uri": uri, "languageId": "yaml", "version": 1, "text": text},
	}})
	e.wait(fmt.Sprintf("the findings %q for %s", want, file), func(m message) bool {
		found := []string{}
		for _, d := range m.Params.Diagnostics {
			found = append(found, []string{"", "", "warning: ", "info: "}[d.Severity]+d.Message)
		}

		return m.Method == "textDocument/publishDiagnostics" && m.Params.URI == uri && slices.Equal(found, want)
	})
}

func (e *editor) answers(id int, method, file string, params map[string]any, want string) {
	e.t.Helper()

	params["textDocument"] = map[string]any{"uri": e.root + "/" + file}
	e.send(map[string]any{"id": id, "method": method, "params": params})
	e.wait(want+" as the answer of "+method+" for "+file, func(m message) bool {
		answer, err := json.Marshal(m.Result)

		return err == nil && m.ID == id && string(answer) == want
	})
}

func (e *editor) end() {
	e.t.Helper()

	e.send(map[string]any{"id": 2, "method": "shutdown"})
	e.wait("the answer of shutdown", func(m message) bool { return m.ID == 2 })
	e.send(map[string]any{"method": "exit"})

	for range e.messages {
	}

	if err := e.server.Wait(); err != nil || e.errors.String() != "" {
		e.t.Fatalf("the server ended with %v\n%s", err, e.errors.String())
	}
}

func projectWithAnUnreadFileAndDirectory(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	programtest.Write(t, root, "seasons/winter/week.yaml", "monday: pizza\n")

	for _, name := range []string{"menu.yaml", "weeks"} {
		linkToItself := filepath.Join(root, name)
		if err := os.Symlink(linkToItself, linkToItself); err != nil {
			t.Fatal(err)
		}
	}

	return root
}

func TestEachEventOfTheEditorReachesItsController(t *testing.T) {
	root := copyOfTheDemo(t)
	programtest.Change(t, root, callsFile, "    format: directory\n", "    format: directory\n    default: \"{homeDir}/menus\"\n")
	programtest.Change(t, root, document, "      - seasons/**/week.yaml\n", "      - seasons/**/week.yaml\n      - \"**/parties/today.yaml\"\n")
	programtest.Build(t, root)
	programtest.Write(t, root, "guests.txt", "Ada\n")

	target := t.TempDir()
	programtest.MustCargo(t, root, target, "build", "--bins")

	program := filepath.Join(target, "debug", "menu")

	for file, kind := range map[string]string{"menu.yaml": "menu\n", "weeks/new.yaml": "week\n", "menu.yaml.copy": "copy\n", "guests.txt": ""} {
		command := exec.Command(program, "lsp", "--menu-dir", root, "--handles", filepath.Join(root, file))
		command.Env = []string{"HOME=" + root}

		out, err := command.CombinedOutput()
		if string(out) != kind || (err == nil) != (kind != "") {
			t.Errorf("wanted the kind %q for %s, got %q and %v", kind, file, out, err)
		}
	}

	if err := os.MkdirAll(filepath.Join(root, "weeks"), 0o750); err != nil {
		t.Fatal(err)
	}

	for _, relative := range []struct{ directory, path, kind string }{
		{".", "menu.yaml", "menu\n"},
		{".", "./menu.yaml", "menu\n"},
		{".", "menu.yaml.copy", "copy\n"},
		{".", "weeks/new.yaml", "week\n"},
		{"weeks", "new.yaml", "week\n"},
		{"weeks", "../menu.yaml", "menu\n"},
		{".", "guests.txt", ""},
	} {
		command := exec.Command(program, "lsp", "--menu-dir", root, "--handles", relative.path)
		command.Env = []string{"HOME=" + root}
		command.Dir = filepath.Join(root, relative.directory)

		out, err := command.CombinedOutput()
		if string(out) != relative.kind || (err == nil) != (relative.kind != "") {
			t.Errorf("wanted the kind %q for %s in the directory %s, got %q and %v", relative.kind, relative.path, relative.directory, out, err)
		}
	}

	run := func(arguments ...string) (string, int) {
		command := exec.Command(program, arguments...)
		command.Env = []string{"HOME=" + root, "MENU_MENU_DIR=" + root}
		out, _ := command.CombinedOutput()

		return string(out), command.ProcessState.ExitCode()
	}

	if out, code := run("lsp", "--handles", ""); code != 1 || !strings.Contains(out, "the value is empty") {
		t.Errorf("wanted a refusal of the empty path, got %q and the exit code %d", out, code)
	}

	programtest.Write(t, root, "menu.yaml", "dishes:\n  soup: {}\n")

	if out, code := run("lint", root); code != 0 || out != "" {
		t.Errorf("a correct project prints nothing, got %q and the exit code %d", out, code)
	}

	programtest.Write(t, root, "menu.yaml", "dishes:\n  lobster: {}\n")

	if out, code := run("lint", root); code != 0 || out != root+"/menu.yaml:2:3: info: the price of lobster changes every day\n" {
		t.Errorf("an info keeps the exit code 0, got %q and the exit code %d", out, code)
	}

	programtest.Write(t, root, "menu.yaml", "dishes:\n  soup: {}\n")

	for want, arguments := range map[string][]string{
		"":       {"lint", "--menu-dir", root, root},
		"menu\n": {"lsp", "--menu-dir", root, "--handles", root + "/menu.yaml"},
	} {
		command := exec.Command(program, arguments...)
		command.Env = []string{"PATH=/usr/bin"}

		if out, err := command.CombinedOutput(); err != nil || string(out) != want {
			t.Errorf("%s needs no home directory when a flag names the directory, got %q and %v", arguments[0], out, err)
		}
	}

	programtest.Write(t, root, "menu.yaml", "dishes:\n  soup:\n    minuts: 20\n  caviar: {}\n")

	wanted := root + "/menu.yaml:3:5: unknown key \"minuts\", did you mean \"minutes\"?\n" +
		root + "/menu.yaml:4:3: caviar has no price\n"
	if out, code := run("lint", root); code != 1 || out != wanted {
		t.Errorf("wanted both findings, got %q and the exit code %d", out, code)
	}

	unread := projectWithAnUnreadFileAndDirectory(t)
	reason := "Too many levels of symbolic links (os error 40)\n"

	wanted = unread + "/menu.yaml:1:1: cannot read this file: " + reason +
		unread + "/seasons/winter/week.yaml:1:9: warning: unknown dish \"pizza\", no dish is defined, " +
		"or it may be defined in a file that cannot be read: " + unread + "/menu.yaml\n" +
		unread + "/weeks:1:1: warning: cannot read this directory: " + reason
	if out, code := run("lint", unread); code != 1 || out != wanted {
		t.Errorf("an unread file is an error and the rest is linted, got %q and the exit code %d", out, code)
	}

	parties := filepath.Join(t.TempDir(), "parties")
	programtest.Write(t, parties, "today.yaml", "monday: pizza\n")

	unknownDish := `unknown dish "pizza", no dish is defined`

	for _, written := range []string{parties, parties + "/", parties + "/../parties"} {
		if out, code := run("lint", written); code != 1 || out != parties+"/today.yaml:1:9: "+unknownDish+"\n" {
			t.Errorf("two stars also stand for the directories above the root %s, got %q and the exit code %d", written, out, code)
		}
	}

	inParties := openEditor(t, program, parties, "--menu-dir", parties)
	inParties.opens("today.yaml", "monday: pizza\n", unknownDish)
	inParties.end()

	empty := t.TempDir()
	noFile := empty + ":1:1: warning: no file to lint, no file matches menu.yaml, weeks/*.yaml, seasons/**/week.yaml or **/parties/today.yaml\n"

	if out, code := run("lint", empty); code != 0 || out != noFile {
		t.Errorf("a directory without a file to lint gives a warning, got %q and the exit code %d", out, code)
	}

	inEmpty := openEditor(t, program, empty, "--menu-dir", empty)
	inEmpty.opens("weeks/one.yaml", "monday: pizza\n", unknownDish)
	inEmpty.end()

	e := openEditor(t, program, root, "--menu-dir", root)
	e.opens("menu.yaml", "dishes:\n  soup:\n    minutes: many\n  caviar: {}\n  lobster: {}\n",
		"expected an integer but found many", "caviar has no price", "info: the price of lobster changes every day")
	e.opens("weeks/one.yaml", "monday: soup\ncook: Bob\n", `unknown guest "Bob", expected Ada`)
	e.opens("weeks/two.yaml", "monday: soup\ncook: Ada\n")
	e.answers(4, "textDocument/definition", "weeks/two.yaml", map[string]any{"position": map[string]any{"line": 1, "character": 6}},
		`[{"range":{"end":{"character":3,"line":0},"start":{"character":0,"line":0}},"uri":"`+e.root+`/guests.txt"}]`)
	e.opens("menu.yaml.copy", "dishes: {}\n", "warning: this file is a copy, change menu.yaml")
	e.answers(5, "textDocument/codeAction", "menu.yaml.copy", map[string]any{},
		`[{"command":{"arguments":["`+e.root+`/menu.yaml.copy"],"command":"openSource","title":"Open the source file"},"title":"Open the source file"}]`)
	e.answers(6, "textDocument/codeAction", "menu.yaml", map[string]any{}, "[]")
	e.send(map[string]any{"id": 3, "method": "workspace/executeCommand", "params": map[string]any{
		"command": "openSource", "arguments": []any{e.root + "/menu.yaml.copy"},
	}})
	e.wait("the source of the copy", func(m message) bool {
		return m.Method == "window/showDocument" && m.Params.URI == e.root+"/menu.yaml"
	})
	e.end()
}
