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

package caserun

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorcase"
)

type report struct {
	version  int
	findings []string
}

type openFile struct {
	text    string
	version int
	report  *report
}

type editor struct {
	player

	input    *os.File
	output   <-chan received
	requests int
	open     map[string]*openFile
	shown    []string
	progress string
	before   snapshot
	deadline time.Time
}

func (p player) edit(r run, before snapshot, earlier []int) (finished, error) {
	var stderr bytes.Buffer

	command := p.command(r)
	command.Stderr = &stderr

	read, input, err := os.Pipe()
	if err != nil {
		return finished{}, fmt.Errorf("  opening the input of the server: %w", err)
	}

	command.Stdin = read

	output, err := command.StdoutPipe()
	if err != nil {
		return finished{}, fmt.Errorf("  opening the output of the server: %w", err)
	}

	err = command.Start()
	_ = read.Close()

	if err != nil {
		_ = input.Close()

		return finished{}, fmt.Errorf("  starting the tool: %w", err)
	}

	e := editor{player: p, input: input, output: messagesOf(output), open: map[string]*openFile{}, before: before}
	played := e.play(r.Editor)
	_ = input.Close()

	if played != nil {
		_ = command.Process.Kill()

		if err := p.wait(command, earlier); err != nil {
			return finished{}, fmt.Errorf("%w\n%w", played, err)
		}

		if stderr.Len() > 0 {
			return finished{}, fmt.Errorf("%w\n  stderr is %q", played, p.named(stderr.Bytes()))
		}

		return finished{}, played
	}

	if err := p.wait(command, earlier); err != nil {
		return finished{}, err
	}

	return finished{state: command.ProcessState, stderr: stderr.Bytes()}, nil
}

func (e *editor) startTheTimeOfAStep() {
	e.deadline = time.Now().Add(e.StepLimit)
}

func (e *editor) play(steps []vectorcase.Step) error {
	e.startTheTimeOfAStep()

	if err := e.greet(steps); err != nil {
		return fmt.Errorf("  starting the editor: %w", err)
	}

	for i, step := range steps {
		e.startTheTimeOfAStep()

		if err := e.step(step); err != nil {
			return fmt.Errorf("  step %d of editor, %s in %s: %w", i+1, step.Title(), step.File, err)
		}
	}

	e.startTheTimeOfAStep()

	err := e.ask("shutdown", nil, nil)
	if err == nil {
		err = e.notify("exit", nil)
	}

	if err != nil {
		return fmt.Errorf("  closing the editor: %w", err)
	}

	return nil
}

func (e *editor) greet(steps []vectorcase.Step) error {
	projects := []string{}

	for _, step := range steps {
		project, _, _ := strings.Cut(step.File, "/")
		projects = append(projects, project)
	}

	slices.Sort(projects)

	folders := []any{}
	for _, project := range slices.Compact(projects) {
		folders = append(folders, object{"uri": e.uri(project), "name": project})
	}

	var answer struct {
		Capabilities struct {
			PositionEncoding string `json:"positionEncoding"`
		} `json:"capabilities"`
	}
	if err := e.ask("initialize", object{
		"processId": nil,
		"rootUri":   nil,
		"capabilities": object{
			"general": object{"positionEncodings": []string{"utf-8"}},
			"window":  object{"showDocument": object{"support": true}, "workDoneProgress": true},
		},
		"workspaceFolders": folders,
	}, &answer); err != nil {
		return err
	}

	if encoding := answer.Capabilities.PositionEncoding; encoding != "utf-8" {
		return fmt.Errorf("the server counts columns in %q, the cases need utf-8", encoding)
	}

	return e.notify("initialized", object{})
}

func (e *editor) step(step vectorcase.Step) error {
	earlier := map[string]*report{}
	for path, held := range e.open {
		earlier[path] = held.report
	}

	answer, err := e.act(step)
	if err != nil {
		return err
	}

	if expected := step.Answer(); !slices.Equal(answer, expected) {
		return fmt.Errorf("the answer is%s\n  the case expects%s", listed(answer), listed(expected))
	}

	return e.settle(step, earlier)
}

func (e *editor) act(step vectorcase.Step) ([]string, error) {
	switch step.Action {
	case vectorcase.ActionOpen:
		return nil, e.openFile(step.File)
	case vectorcase.ActionChange:
		return nil, e.change(step.File, step.Text)
	case vectorcase.ActionSave:
		return nil, e.save(step.File)
	case vectorcase.ActionComplete:
		return e.complete(step)
	case vectorcase.ActionJump:
		return e.jump(step)
	default:
		return e.choose(step)
	}
}

func (e *editor) settle(step vectorcase.Step, earlier map[string]*report) error {
	if err := e.waitUntilTheServerReadEverything(step.File); err != nil {
		return err
	}

	for e.progress != "" || e.waitsForTheReportOf(step) {
		m, err := e.next()

		switch {
		case errors.Is(err, errOverdue) && e.progress != "":
			return fmt.Errorf("the server still checks after %s", e.StepLimit)
		case errors.Is(err, errOverdue):
			return e.compare(step, earlier)
		case err != nil:
			return err
		}

		if err := e.accept(m); err != nil {
			return err
		}
	}

	if err := e.waitUntilTheServerReadEverything(step.File); err != nil {
		return err
	}

	return e.compare(step, earlier)
}

func (e *editor) compare(step vectorcase.Step, earlier map[string]*report) error {
	if differences := e.differences(step, earlier); len(differences) > 0 {
		return errors.New(strings.Join(differences, "\n  "))
	}

	return nil
}

func (e *editor) waitUntilTheServerReadEverything(path string) error {
	_, err := e.actions(path)

	return err
}

func (e *editor) waitsForTheReportOf(step vectorcase.Step) bool {
	held := e.open[step.File]

	return step.Action == vectorcase.ActionChange && held != nil && held.report != nil && held.report.version != held.version
}

func (e *editor) differences(step vectorcase.Step, earlier map[string]*report) []string {
	differences := []string{}

	for _, shown := range e.shown {
		differences = append(differences, fmt.Sprintf("the editor shows %q, and the step does not expect it", shown))
	}

	for _, path := range slices.Sorted(maps.Keys(e.open)) {
		held := e.open[path]

		expected, isExpected := step.OtherFindings[path]
		if path == step.File {
			expected, isExpected = step.Findings, step.Findings != nil
		}

		isCurrent := held.report != nil && held.report.version == held.version

		switch {
		case isExpected && !isCurrent:
			differences = append(differences, fmt.Sprintf("the server sends no findings of %s\n  the case expects%s", path, listed(expected)))
		case isExpected && !slices.Equal(held.report.findings, expected):
			differences = append(differences, fmt.Sprintf("the findings of %s are%s\n  the case expects%s", path, listed(held.report.findings), listed(expected)))
		case !isExpected && !isSame(held.report, earlier[path]):
			differences = append(differences, fmt.Sprintf("the server sends new findings of %s, and the step does not list them%s", path, listed(held.report.findings)))
		}
	}

	return differences
}

func isSame(is, was *report) bool {
	if is == nil || was == nil {
		return is == was
	}

	return is.version == was.version && slices.Equal(is.findings, was.findings)
}

func (e *editor) openFile(path string) error {
	if e.open[path] != nil {
		return nil
	}

	text, err := os.ReadFile(filepath.Join(e.root, path))
	if err != nil {
		return fmt.Errorf("opening %s: %w", path, err)
	}

	e.open[path] = &openFile{text: string(text), version: 1}

	return e.notify("textDocument/didOpen", object{
		"textDocument": object{"uri": e.uri(path), "languageId": "yaml", "version": 1, "text": string(text)},
	})
}

func (e *editor) change(path, text string) error {
	held := e.open[path]
	held.version++
	held.text = string(e.placed([]byte(text)))

	return e.notify("textDocument/didChange", object{
		"textDocument":   object{"uri": e.uri(path), "version": held.version},
		"contentChanges": []any{object{"text": held.text}},
	})
}

func (e *editor) save(path string) error {
	text := e.open[path].text

	if err := os.WriteFile(filepath.Join(e.root, path), []byte(text), modeOfAGivenFile); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}

	if was, isThere := e.before[path]; isThere {
		was.content = text
		e.before[path] = was
	}

	return e.notify("textDocument/didSave", object{"textDocument": object{"uri": e.uri(path)}})
}

func (e *editor) complete(step vectorcase.Step) ([]string, error) {
	place, err := e.place(step)
	if err != nil {
		return nil, err
	}

	var offers []struct {
		Detail   string `json:"detail"`
		TextEdit struct {
			NewText string    `json:"newText"`
			Range   textRange `json:"range"`
		} `json:"textEdit"`
	}
	if err := e.ask("textDocument/completion", place, &offers); err != nil {
		return nil, err
	}

	answer := []string{}

	for _, offer := range offers {
		written := fmt.Sprintf("%s %q %s", placeIn(e.open[step.File].text, offer.TextEdit.Range), offer.TextEdit.NewText, offer.Detail)
		answer = append(answer, strings.TrimRight(written, " "))
	}

	return answer, nil
}

func (e *editor) jump(step vectorcase.Step) ([]string, error) {
	place, err := e.place(step)
	if err != nil {
		return nil, err
	}

	var targets []struct {
		URI   string    `json:"uri"`
		Range textRange `json:"range"`
	}
	if err := e.ask("textDocument/definition", place, &targets); err != nil {
		return nil, err
	}

	answer := []string{}

	for _, target := range targets {
		written, err := e.target(target.URI, target.Range)
		if err != nil {
			return nil, err
		}

		answer = append(answer, written)
	}

	return answer, nil
}

type action struct {
	Command struct {
		Command   string `json:"command"`
		Arguments []any  `json:"arguments"`
	} `json:"command"`
}

func (e *editor) actions(path string) ([]action, error) {
	start := object{"line": 0, "character": 0}

	var offered []action

	return offered, e.ask("textDocument/codeAction", object{
		"textDocument": object{"uri": e.uri(path)},
		"range":        object{"start": start, "end": start},
		"context":      object{"diagnostics": []any{}},
	}, &offered)
}

func (e *editor) choose(step vectorcase.Step) ([]string, error) {
	offered, err := e.actions(step.File)
	if err != nil {
		return nil, err
	}

	at := slices.IndexFunc(offered, func(a action) bool { return a.Command.Command == step.Name })
	if at == -1 {
		names := []string{}
		for _, a := range offered {
			names = append(names, a.Command.Command)
		}

		return nil, fmt.Errorf("the server does not offer this action for the file, it offers%s", listed(names))
	}

	if err := e.ask("workspace/executeCommand", object{"command": step.Name, "arguments": offered[at].Command.Arguments}, nil); err != nil {
		return nil, err
	}

	for len(e.shown) == 0 {
		m, err := e.next()
		if errors.Is(err, errOverdue) {
			return nil, fmt.Errorf("the editor shows nothing within %s", e.StepLimit)
		}

		if err != nil {
			return nil, err
		}

		if err := e.accept(m); err != nil {
			return nil, err
		}
	}

	shown := e.shown
	e.shown = nil

	return shown, nil
}

func (e *editor) place(step vectorcase.Step) (object, error) {
	line, isThere := lineIn(e.open[step.File].text, step.Line-1)
	if !isThere {
		return nil, fmt.Errorf("the file has no line %d", step.Line)
	}

	characters := []rune(line)
	if step.Column > len(characters)+1 {
		return nil, fmt.Errorf("line %d ends before column %d, its last column is %d", step.Line, step.Column, len(characters)+1)
	}

	return object{
		"textDocument": object{"uri": e.uri(step.File)},
		"position":     object{"line": step.Line - 1, "character": len(string(characters[:step.Column-1]))},
	}, nil
}

func (e *editor) target(uri string, at textRange) (string, error) {
	path, err := e.path(uri)
	if err != nil {
		return "", err
	}

	if held := e.open[path]; held != nil {
		return path + ":" + placeIn(held.text, at), nil
	}

	text, err := os.ReadFile(filepath.Join(e.root, path))
	if err != nil {
		return "", fmt.Errorf("reading the target %s: %w", path, err)
	}

	return path + ":" + placeIn(string(text), at), nil
}

func (e *editor) uri(path string) string {
	address := url.URL{Scheme: "file", Path: filepath.Join(e.root, path)}

	return address.String()
}

func (e *editor) path(uri string) (string, error) {
	written, isFile := strings.CutPrefix(uri, "file://")

	path, err := url.PathUnescape(written)
	if err != nil || !isFile || !filepath.IsAbs(path) {
		return "", fmt.Errorf("the server names %q, and this is no address of a file", uri)
	}

	return strings.TrimPrefix(path, e.root+"/"), nil
}

func placeIn(text string, at textRange) string {
	column := func(p position) int {
		line, _ := lineIn(text, int(p.Line))
		characters := 0

		for at := range line {
			if at < int(p.Character) {
				characters++
			}
		}

		return 1 + characters
	}

	return fmt.Sprintf("%d:%d-%d", at.Start.Line+1, column(at.Start), column(at.End))
}

func lineIn(text string, index int) (string, bool) {
	lines := strings.Split(text, "\n")
	if index >= len(lines) {
		return "", false
	}

	return strings.TrimRight(lines[index], "\r"), true
}

func listed(lines []string) string {
	if len(lines) == 0 {
		return ": []"
	}

	return ":\n    " + strings.Join(lines, "\n    ")
}
