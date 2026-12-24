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

package vectorcase

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	document "gopkg.in/yaml.v3"
	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clirust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const Path = "cases/cases.yaml"

type Case struct {
	Name    string
	Line    int
	After   string
	Files   []File
	Run     []string
	Stdin   string
	Stdout  string
	Stderr  string
	Exit    int
	Changed []Change
	Modes   map[string]string
}

type File struct {
	Path string
	Text string
}

type Change struct {
	Path string
	Text *string
}

func (c Case) Succeeds() bool {
	return c.Exit == 0
}

type declaredCase struct {
	After  string          `json:"after"`
	Expect json.RawMessage `json:"expect"`
	Files  map[string]any  `json:"files"`
	Run    []string        `json:"run"`
	Stdin  string          `json:"stdin"`
}

type expectation struct {
	Exit   *int           `json:"exit"`
	Files  map[string]any `json:"files"`
	Modes  map[string]any `json:"modes"`
	Stderr string         `json:"stderr"`
	Stdout string         `json:"stdout"`
}

const modeOfANewFile = "644"

var (
	caseName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	fileMode = regexp.MustCompile(`^[0-7]{3}$`)
)

func Read(doc []byte, tool clirust.Declaration) ([]Case, error) {
	raw, err := yaml.YAMLToJSONStrict(doc)
	if err != nil {
		return nil, fmt.Errorf("parsing the document: %w", err)
	}

	var held map[string]json.RawMessage
	if err := json.Unmarshal(raw, &held); err != nil {
		return nil, fmt.Errorf("the document holds a list, it takes a map from the name of a case to the case")
	}

	if len(held) == 0 {
		return nil, fmt.Errorf("the document holds no case")
	}

	if err := configgen.RefuseASecondDocument(doc); err != nil {
		return nil, err
	}

	var root document.Node
	if err := document.Unmarshal(doc, &root); err != nil {
		return nil, fmt.Errorf("parsing the document: %w", err)
	}

	cases := make([]Case, 0, len(held))
	names := root.Content[0].Content

	for i := 0; i < len(names); i += 2 {
		c, err := caseOf(names[i].Value, held[names[i].Value], tool)
		if err == nil {
			err = checkTexts(names[i+1], tool)
		}

		if err != nil {
			return nil, atItsLine(names[i], names[i+1], err)
		}

		c.Line = names[i].Line
		cases = append(cases, c)
	}

	for i, c := range cases {
		if err := checkOrder(c, cases); err != nil {
			return nil, atItsLine(names[2*i], names[2*i+1], err)
		}
	}

	return cases, nil
}

func atItsLine(name, held *document.Node, err error) error {
	return fmt.Errorf("line %d: case %q: %w", lineOf(name, held, err.Error()), name.Value, err)
}

func caseOf(name string, raw json.RawMessage, tool clirust.Declaration) (Case, error) {
	if !caseName.MatchString(name) {
		return Case{}, fmt.Errorf("a name is lowercase letters, digits and underscores")
	}

	if string(raw) == "null" {
		return Case{}, fmt.Errorf("it holds nothing")
	}

	var d declaredCase
	if err := configgen.Decode(raw, &d); err != nil {
		return Case{}, err
	}

	if len(d.Run) == 0 {
		return Case{}, fmt.Errorf("it has no run, run holds the command and its words")
	}

	command, declared := tool.Tool.Command(d.Run[0])
	if !declared {
		return Case{}, fmt.Errorf("run starts with %q, the commands are %s", d.Run[0], commandsOf(tool))
	}

	if err := checkFlags(d.Run[1:], command, tool); err != nil {
		return Case{}, err
	}

	if d.Expect == nil {
		return Case{}, fmt.Errorf("it has no expect, expect holds what the command prints and changes")
	}

	c := Case{Name: name, After: d.After, Run: d.Run, Stdin: d.Stdin}

	for _, path := range slices.Sorted(maps.Keys(d.Files)) {
		if err := checkPath(path, tool); err != nil {
			return Case{}, fmt.Errorf("files holds %q, %w", path, err)
		}

		text, err := textOf(d.Files[path])
		if err != nil {
			return Case{}, fmt.Errorf("files holds %q %w", path, err)
		}

		if text == nil {
			return Case{}, fmt.Errorf("files holds %q without a text", path)
		}

		c.Files = append(c.Files, File{Path: path, Text: *text})
	}

	return c, c.expect(d.Expect, tool)
}

func checkFlags(words []string, command cellmanifest.Command, tool clirust.Declaration) error {
	flags := []string{}

	for _, key := range tool.Keys {
		if slices.Contains(command.Parameters, key.Name) {
			flags = append(flags, "--"+key.Flag)
		}
	}

	for _, word := range words {
		flag, _, _ := strings.Cut(word, "=")
		if strings.HasPrefix(flag, "--") && flag != "--help" && !slices.Contains(flags, flag) {
			return fmt.Errorf("run holds %q, the flags of the command %s are %s", word, command.Name, strings.Join(slices.Sorted(slices.Values(flags)), ", "))
		}
	}

	return nil
}

func (c *Case) expect(raw json.RawMessage, tool clirust.Declaration) error {
	var e expectation
	if err := configgen.Decode(raw, &e); err != nil {
		return fmt.Errorf("expect: %w", err)
	}

	if string(raw) == "{}" {
		return fmt.Errorf("expect is empty")
	}

	c.Stdout, c.Stderr = e.Stdout, e.Stderr

	if e.Exit != nil {
		c.Exit = *e.Exit

		if c.Exit == 0 {
			return fmt.Errorf("expect.exit is 0, a missing key means the same, so remove it")
		}

		if c.Exit < 0 || c.Exit > 255 {
			return fmt.Errorf("expect.exit is %d, an exit code is a number from 1 to 255", c.Exit)
		}
	}

	for _, path := range slices.Sorted(maps.Keys(e.Files)) {
		if err := checkPath(path, tool); err != nil {
			return fmt.Errorf("expect.files holds %q, %w", path, err)
		}

		text, err := textOf(e.Files[path])
		if err != nil {
			return fmt.Errorf("expect.files holds %q %w", path, err)
		}

		if text != nil && slices.Contains(c.Files, File{Path: path, Text: *text}) {
			return fmt.Errorf("expect.files holds %q with the text that files gives it, expect.files lists only what the command changes", path)
		}

		c.Changed = append(c.Changed, Change{Path: path, Text: text})
	}

	for _, path := range slices.Sorted(maps.Keys(e.Modes)) {
		if err := c.expectMode(path, e.Modes[path], tool); err != nil {
			return fmt.Errorf("expect.modes holds %q%w", path, err)
		}
	}

	return nil
}

func (c *Case) expectMode(path string, held any, tool clirust.Declaration) error {
	if err := checkPath(path, tool); err != nil {
		return fmt.Errorf(", %w", err)
	}

	mode, err := textOf(held)
	if err != nil {
		return fmt.Errorf(" %w", err)
	}

	if mode == nil {
		return fmt.Errorf(" without a mode")
	}

	if !fileMode.MatchString(*mode) {
		return fmt.Errorf(" with %q, a mode is three digits from 0 to 7, such as \"600\"", *mode)
	}

	if at := slices.IndexFunc(c.Changed, func(change Change) bool { return change.Path == path }); at != -1 {
		if c.Changed[at].Text == nil {
			return fmt.Errorf(", and expect.files expects that the file is gone")
		}

		if *mode == modeOfANewFile {
			return fmt.Errorf(" with %q, a missing entry means the same, so remove it", *mode)
		}
	}

	if c.Modes == nil {
		c.Modes = map[string]string{}
	}

	c.Modes[path] = *mode

	return nil
}

func textOf(held any) (*string, error) {
	switch typed := held.(type) {
	case nil:
		return nil, nil
	case string:
		return &typed, nil
	default:
		return nil, fmt.Errorf("with a value that is no text, so put it in quotes")
	}
}

func checkPath(path string, tool clirust.Declaration) error {
	parameter, rest, nested := strings.Cut(path, "/")

	if tool.IsPlace(parameter) && tool.IsAddedByTheGenerator(parameter) {
		return fmt.Errorf("the generated code owns %s and no case compares it", parameter)
	}

	if !tool.IsPlace(parameter) {
		directories, programs := placesOf(tool)
		if len(programs) == 0 {
			return fmt.Errorf("a path starts with one of %s", strings.Join(directories, ", "))
		}

		return fmt.Errorf("a path starts with one of %s or is one of %s", strings.Join(directories, ", "), strings.Join(programs, ", "))
	}

	if !tool.IsDirectory(parameter) {
		if nested {
			return fmt.Errorf("and %s is a program, so the path ends after the name", parameter)
		}

		return nil
	}

	if !nested {
		return fmt.Errorf("and %s is a directory, so the name of a file follows", parameter)
	}

	for _, part := range strings.Split(rest, "/") {
		if part == "" || part == "." || part == ".." {
			return fmt.Errorf("a path holds no empty part and no . or .. as a part")
		}
	}

	return nil
}

func placesOf(tool clirust.Declaration) (directories, programs []string) {
	for _, key := range tool.Keys {
		switch {
		case !tool.IsPlace(key.Name) || tool.IsAddedByTheGenerator(key.Name):
		case tool.IsDirectory(key.Name):
			directories = append(directories, key.Name)
		default:
			programs = append(programs, key.Name)
		}
	}

	return directories, programs
}

func commandsOf(tool clirust.Declaration) string {
	names := make([]string, 0, len(tool.Tool.Commands))
	for _, c := range tool.Tool.Commands {
		names = append(names, c.Name)
	}

	return strings.Join(names, ", ")
}

func checkOrder(c Case, cases []Case) error {
	seen := []string{c.Name}

	for next := c.After; next != ""; {
		at := slices.IndexFunc(cases, func(o Case) bool { return o.Name == next })
		if at == -1 {
			return fmt.Errorf("after names %q, which is no case", next)
		}

		seen = append(seen, next)

		if slices.Contains(seen[:len(seen)-1], next) {
			return fmt.Errorf("after leads back to the case itself: %s", strings.Join(seen, ", "))
		}

		next = cases[at].After
	}

	return nil
}
