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
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	document "gopkg.in/yaml.v3"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/commands"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const (
	Path = "e2e/cases.yaml"

	DirectoryOfGit = ".git"
)

type Case struct {
	Name    string
	Line    int
	After   string
	Files   []File
	Command string
	Run     []string
	Given   map[string][]string
	Help    bool
	Stdin   string
	Stdout  string
	Stderr  string
	Exit    int
	Changed []Change
	Modes   map[string]string
	Editor  []Step
	Steps   []StoryStep
	Cleanup []StoryStep

	exitCodeWhenPrinted int
	answersItsExitCode  bool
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
	worked := c.Exit == 0 || c.Exit == c.exitCodeWhenPrinted && c.Stdout != "" || c.answersItsExitCode && c.Stderr == ""

	return worked && !c.Help
}

type declaredCase struct {
	After   string            `json:"after"`
	Cleanup []json.RawMessage `json:"cleanup"`
	Editor  []json.RawMessage `json:"editor"`
	Expect  json.RawMessage   `json:"expect"`
	Files   map[string]any    `json:"files"`
	Run     []string          `json:"run"`
	Stdin   string            `json:"stdin"`
	Steps   []json.RawMessage `json:"steps"`
}

type expectation struct {
	Exit   *int           `json:"exit"`
	Files  map[string]any `json:"files"`
	Modes  map[string]any `json:"modes"`
	Stderr *string        `json:"stderr"`
	Stdout *string        `json:"stdout"`
}

type Defaults struct {
	Exit   int
	Stdout string
	Stderr string
	Mode   string
}

const ModeOfANewFile = "644"

var (
	caseName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	fileMode = regexp.MustCompile(`^[0-7]{3}$`)

	defaultsOfTheGeneratedCases = Defaults{Mode: ModeOfANewFile}
)

func (d Defaults) Check() error {
	if d.Exit < 0 || d.Exit > 255 {
		return fmt.Errorf("exit is %d, an exit code is a number from 0 to 255", d.Exit)
	}

	if !fileMode.MatchString(d.Mode) {
		return fmt.Errorf("mode is %q, a mode is three digits from 0 to 7, such as \"644\"", d.Mode)
	}

	return nil
}

func Read(doc []byte, tool commands.Declaration) ([]Case, error) {
	return defaultsOfTheGeneratedCases.Read(doc, tool)
}

func (d Defaults) Read(doc []byte, tool commands.Declaration) ([]Case, error) {
	raw, err := yaml12.ToJSON(doc)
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

	root, err := yaml12.Read(doc)
	if err != nil {
		return nil, fmt.Errorf("parsing the document: %w", err)
	}

	cases := make([]Case, 0, len(held))
	names := root.Content[0].Content
	mistakes := []error{}

	for i := 0; i < len(names); i += 2 {
		c, err := d.caseOf(names[i].Value, held[names[i].Value], names[i+1], tool)
		if unfinished := checkTexts(names[i+1], tool); unfinished != nil {
			err = unfinished
		}

		if err != nil {
			mistakes = append(mistakes, atItsPlace(names[i], names[i+1], err))
		}

		c.Line = names[i].Line
		cases = append(cases, c)
	}

	if err := errors.Join(mistakes...); err != nil {
		return nil, err
	}

	for i, c := range cases {
		if err := checkOrder(c, cases); err != nil {
			mistakes = append(mistakes, atItsPlace(names[2*i], names[2*i+1], err))
		}
	}

	if err := errors.Join(mistakes...); err != nil {
		return nil, err
	}

	return cases, nil
}

func atItsPlace(name, held *document.Node, err error) error {
	found := placeOf(name, held, err.Error())

	keys := []any{name.Value}
	if !refusal.IsPlaced(err) {
		keys = append(keys, found.keys...)
	}

	return fmt.Errorf("line %d: %w", found.line, refusal.At(fmt.Errorf("case %q: %w", name.Value, err), keys...))
}

func below(wrapped, err error, keys ...any) error {
	if !refusal.IsPlaced(err) {
		return wrapped
	}

	return refusal.At(wrapped, keys...)
}

func (defaults Defaults) caseOf(name string, raw json.RawMessage, node *document.Node, tool commands.Declaration) (Case, error) {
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

	if d.Steps != nil || d.Cleanup != nil {
		return defaults.storyOf(name, d, node, tool)
	}

	if len(d.Run) == 0 {
		return Case{}, fmt.Errorf("it has no run and no steps, run holds the command and its words")
	}

	return defaults.runOf(name, d, node, tool)
}

func (defaults Defaults) expecting(name string, words []string, stdin string) Case {
	return Case{
		Name: name, Run: words, Stdin: stdin, Given: map[string][]string{},
		Exit: defaults.Exit, Stdout: defaults.Stdout, Stderr: defaults.Stderr,
	}
}

func (defaults Defaults) runOf(name string, d declaredCase, node *document.Node, tool commands.Declaration) (Case, error) {
	if len(tool.Tool.Commands) == 0 {
		return Case{}, fmt.Errorf("run starts a command, and the project of this file has no commands in %s or in %s", goldenpath.CommandsOfRust, goldenpath.CommandsOfGo)
	}

	c := defaults.expecting(name, d.Run, d.Stdin)
	c.After = d.After

	if d.Editor != nil {
		c.Exit, c.Stdout = 0, ""
	}

	words, err := c.readBeforeTheCommand(tool)
	if err != nil {
		return Case{}, err
	}

	command, others, declared := tool.Tool.CommandOf(words)
	if !declared {
		return Case{}, fmt.Errorf("run starts with %q, the commands are %s", words[0], commandsOf(tool))
	}

	c.Command, c.exitCodeWhenPrinted, c.answersItsExitCode = command.Name, tool.ExitCodeWhenPrinted(command.Name), tool.AnswersItsExitCode(command.Name)

	if err := c.readWords(others, command, tool); err != nil {
		return Case{}, err
	}

	if d.Expect == nil && d.Editor == nil {
		return Case{}, fmt.Errorf("it has no expect, expect holds what the command prints and changes")
	}

	b, err := bytesOf(node)
	if err != nil {
		return Case{}, err
	}

	replaceTexts(d.Files, b.Files)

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

	if d.Editor != nil {
		if err := c.readEditor(d, command, tool); err != nil {
			return Case{}, err
		}
	}

	if d.Expect == nil {
		return c, nil
	}

	return c, c.expect(d.Expect, b.Expect.Files, tool, defaults)
}

func (c *Case) readBeforeTheCommand(tool commands.Declaration) ([]string, error) {
	general := slices.DeleteFunc(slices.Clone(tool.Keys), func(key configgen.Key) bool { return !tool.IsGeneral(key.Name) })
	words := c.Run

	for len(words) > 0 && strings.HasPrefix(words[0], "-") {
		_, rest, known := c.readFlag(tool.WithTheLongName(words, general), general)
		if !known {
			return nil, fmt.Errorf("run holds %q before the command, the flags of the whole tool are %s", words[0], flagsOf(general))
		}

		words = rest
	}

	if len(words) == 0 {
		return nil, fmt.Errorf("run names no command, the commands are %s", commandsOf(tool))
	}

	return words, nil
}

func (c *Case) readFlag(words []string, keys []configgen.Key) (string, []string, bool) {
	flag, value, holdsValue := strings.Cut(words[0], "=")
	words = words[1:]

	at := slices.IndexFunc(keys, func(key configgen.Key) bool { return key.Flag != "" && "--"+key.Flag == flag })
	if at == -1 {
		return "", nil, false
	}

	switch {
	case holdsValue:
	case keys[at].Type == configgen.TypeBool:
		value = "true"
	case len(words) > 0:
		value, words = words[0], words[1:]
	}

	name := keys[at].Flag
	c.Given[name] = append(c.Given[name], value)

	return name, words, true
}

func (c *Case) readWords(words []string, command cellmanifest.Command, tool commands.Declaration) error {
	keys, names, before := tool.KeysOf(command), command.Arguments, maps.Clone(c.Given)

	arguments := make([]configgen.Key, 0, len(names))
	for _, name := range names {
		arguments = append(arguments, keys[slices.IndexFunc(keys, func(key configgen.Key) bool { return key.Name == name })])
	}

	if command.DisableFlagParsing {
		c.Given[arguments[0].Flag] = words

		return nil
	}

	keys = slices.DeleteFunc(keys, func(key configgen.Key) bool { return slices.Contains(names, key.Name) })
	onlyArguments := false

	for len(words) > 0 {
		word := words[0]

		if onlyArguments || word == "-" || !strings.HasPrefix(word, "-") {
			if len(arguments) == 0 {
				return fmt.Errorf("run holds %q, %s", word, c.wordsWithoutAFlag(names))
			}

			next := arguments[0]
			c.Given[next.Flag] = append(c.Given[next.Flag], word)

			if next.Type != configgen.TypeList && next.Type != configgen.TypeMap {
				arguments = arguments[1:]
			}

			words = words[1:]

			continue
		}

		if word == "--" {
			onlyArguments = true
			words = words[1:]

			continue
		}

		if strings.HasPrefix(word, "-h") || word == "--help" || strings.HasPrefix(word, "--help=") {
			c.Help = true
			words = words[1:]

			continue
		}

		flag, rest, known := c.readFlag(tool.WithTheLongName(words, keys), keys)
		if !known {
			flags := flagsOf(keys)
			if len(names) > 0 {
				flags += ", its arguments are " + strings.Join(names, ", ")
			}

			return fmt.Errorf("run holds %q, the flags of the command %s are %s", word, c.Command, flags)
		}

		if len(before[flag]) > 0 {
			return fmt.Errorf("run holds --%s before and after the command, and the program refuses a flag in both places", flag)
		}

		words = rest
	}

	return nil
}

func (c *Case) wordsWithoutAFlag(arguments []string) string {
	if len(arguments) == 0 {
		return "the command " + c.Command + " takes no word without a flag"
	}

	return "the command " + c.Command + " takes only the arguments " + strings.Join(arguments, ", ")
}

func flagsOf(keys []configgen.Key) string {
	flags := make([]string, 0, len(keys))
	for _, key := range keys {
		if key.Flag != "" {
			flags = append(flags, "--"+key.Flag)
		}
	}

	slices.Sort(flags)

	return strings.Join(flags, ", ")
}

func (c *Case) expect(raw json.RawMessage, held map[string]any, tool commands.Declaration, defaults Defaults) error {
	var e expectation
	if err := configgen.Decode(raw, &e); err != nil {
		return below(fmt.Errorf("expect: %w", err), err, "expect")
	}

	replaceTexts(e.Files, held)

	if string(raw) == "{}" {
		return fmt.Errorf("expect is empty")
	}

	if c.Editor != nil && e.Stdout != nil && *e.Stdout != "" {
		return fmt.Errorf("expect.stdout stands beside editor, and the steps hold every answer of the server")
	}

	if c.Editor != nil && e.Exit != nil {
		return fmt.Errorf("expect.exit stands beside editor, and the editor ends the server with the exit code 0")
	}

	if e.Stdout != nil {
		c.Stdout = *e.Stdout
	}

	if e.Stderr != nil {
		c.Stderr = *e.Stderr
	}

	if e.Exit != nil {
		c.Exit = *e.Exit

		if c.Exit == defaults.Exit {
			return fmt.Errorf("expect.exit is %d, a missing key means the same, so remove it", c.Exit)
		}

		if c.Exit < 0 || c.Exit > 255 {
			return fmt.Errorf("expect.exit is %d, an exit code is a number from 0 to 255", c.Exit)
		}
	}

	for _, path := range slices.Sorted(maps.Keys(e.Files)) {
		if err := checkExpectedPath(path, tool); err != nil {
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
		if err := c.expectMode(path, e.Modes[path], tool, defaults.Mode); err != nil {
			return fmt.Errorf("expect.modes holds %q%w", path, err)
		}
	}

	return nil
}

func (c *Case) expectMode(path string, held any, tool commands.Declaration, modeOfANewFile string) error {
	if err := checkExpectedPath(path, tool); err != nil {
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

func checkExpectedPath(path string, tool commands.Declaration) error {
	if strings.Contains(path, "/"+DirectoryOfGit+"/") {
		return fmt.Errorf("the runner never compares the content of a directory %s, check it with a step that starts git", DirectoryOfGit)
	}

	return checkPath(path, tool)
}

func checkPath(path string, tool commands.Declaration) error {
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

func placesOf(tool commands.Declaration) (directories, programs []string) {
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

func commandsOf(tool commands.Declaration) string {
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

		if cases[at].IsAStory() {
			return fmt.Errorf("after names %q, which is a story, so write the step into the story", next)
		}

		seen = append(seen, next)

		if slices.Contains(seen[:len(seen)-1], next) {
			return fmt.Errorf("after leads back to the case itself: %s", strings.Join(seen, ", "))
		}

		next = cases[at].After
	}

	return nil
}
