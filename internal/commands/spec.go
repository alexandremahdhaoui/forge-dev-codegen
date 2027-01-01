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

package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const (
	stateDir        = controllers.StateDir
	force           = controllers.Force
	largestExitCode = 125
)

var reservedCommands = map[string]string{
	"serve": "hexagonal-rust adds it to every tool with a server",
	"help":  "every tool has the flag --help",
}

type document struct {
	Parameters map[string]configgen.Entry `json:"parameters"`
	Commands   map[string]configgen.Entry `json:"commands"`
}

type declaredCommand struct {
	Description string   `json:"description"`
	Parameters  []string `json:"parameters"`
	Arguments   []string `json:"arguments"`
	Calls       string   `json:"calls"`
	Print       string   `json:"print"`
	ExitCode    *int     `json:"exitCodeWhenPrinted"`
	ExitCodeOf  string   `json:"exitCode"`
	Preview     string   `json:"preview"`

	Formatting json.RawMessage `json:"formatting"`
	MCP        json.RawMessage `json:"mcp"`

	DisableFlagParsing bool `json:"disableFlagParsing"`
}

type Command struct {
	Name        string
	Description string
	Listed      []string
	Arguments   []string
	Force       string
	Calls       string
	Controller  controllers.Controller
	Method      controllers.Method
	Print       string
	Line        *Line
	ExitCode    int
	ExitCodeOf  *controllers.Field
	Preview     string
	MCP         *MCP
	Formatting  *cellmanifest.Formatting
	Formatted   []controllers.Type

	DisableFlagParsing bool

	isWrong bool
}

type spec struct {
	controllers.Parameters

	Tool     string
	Commands []Command

	listsAreRight bool
}

func parse(doc []byte, tool string, program controllers.Spec) (spec, error) {
	if len(doc) == 0 {
		return spec{Tool: tool, listsAreRight: true}, nil
	}

	raw, err := yaml12.ToJSON(doc)
	if err != nil {
		return spec{}, fmt.Errorf("parsing the document: %w", err)
	}

	if err := configgen.RefuseASecondDocument(doc); err != nil {
		return spec{}, err
	}

	var d document
	if err := configgen.Decode(raw, &d); err != nil {
		return spec{}, err
	}

	s := spec{Tool: tool, listsAreRight: true, Parameters: controllers.Parameters{OfCommands: true}}
	mistakes := []error{}

	if len(d.Commands) == 0 {
		s.listsAreRight = false
		mistakes = append(mistakes, refusal.At(fmt.Errorf("commands is empty, a tool has at least one command"), "commands"))
	}

	formats := d.formats()
	if formats {
		mistakes = append(mistakes, refuseTheNameOfTheFlag(program))
	}

	for _, name := range slices.Sorted(maps.Keys(d.Parameters)) {
		err := s.addParameter(name, d.Parameters[name], program)
		if formats && name == cellmanifest.OutputFlag {
			err = fmt.Errorf("the name is reserved, the generator adds the flag --%s to every command with formatting", name)
		}

		if err != nil {
			s.keepTheNameOf(name)
			mistakes = append(mistakes, refusal.At(fmt.Errorf("parameter %q: %w", name, err), "parameters", name))
		}
	}

	for _, name := range slices.Sorted(maps.Keys(d.Commands)) {
		c, err := s.commandOf(name, d.Commands[name], program)
		c.isWrong = err != nil
		s.Commands = append(s.Commands, c)
		mistakes = append(mistakes, inCommand(name, err))
	}

	mistakes = append(mistakes, s.giveForceToItsCommands())

	if slices.ContainsFunc(s.Commands, Command.IsTool) {
		mistakes = append(mistakes, refuseTheNameOfTheTools(d, program))
	}

	for _, c := range s.Commands {
		called := c
		if c.Preview != "" {
			called, _ = s.commandNamed(c.Preview)
		}

		c.MCP.addHints(called, c.Preview != "", program)
		mistakes = append(mistakes, inCommand(c.Name, c.MCP.refuseAnEditor(called), mcpKey, enabledKey))
	}

	return s, errors.Join(append(mistakes, s.checkPreviews(), s.refuseUnclearNames())...)
}

func (s *spec) refuseUnclearNames() error {
	mistakes := []error{}

	for i, c := range s.Commands {
		if first, second, hasTwoWords := strings.Cut(c.Name, " "); hasTwoWords {
			if _, declared := s.commandNamed(first); declared {
				mistakes = append(mistakes, inCommand(c.Name, fmt.Errorf("the command %s exists too, so %s could also be an argument of %s, rename one of them", first, second, first)))
			}
		}

		for _, other := range s.Commands[:i] {
			if cellmanifest.ToolNameOf(other.Name) == cellmanifest.ToolNameOf(c.Name) {
				mistakes = append(mistakes, inCommand(c.Name, fmt.Errorf("the command %s gives the same name to its tool, rename one of them", other.Name)))
			}
		}
	}

	return errors.Join(mistakes...)
}

func (s *spec) keepTheNameOf(parameter string) {
	s.listsAreRight = false

	if s.Properties == nil {
		s.Properties = map[string]map[string]any{}
	}

	s.Properties[parameter] = nil
}

func (s *spec) commandNamed(name string) (Command, bool) {
	at := slices.IndexFunc(s.Commands, func(c Command) bool { return c.Name == name })
	if at == -1 {
		return Command{}, false
	}

	return s.Commands[at], true
}

func (s *spec) checkPreviews() error {
	mistakes := []error{}

	for _, c := range s.Commands {
		shown, declared := s.commandNamed(c.Preview)
		if c.Preview != "" && !c.isWrong && !shown.isWrong && (!declared || !shown.Method.Changes) {
			mistakes = append(mistakes, inCommand(c.Name, fmt.Errorf("preview names %q, which is no command that changes something", c.Preview), "preview"))
		}
	}

	return errors.Join(mistakes...)
}

func (s *spec) addParameter(name string, declared configgen.Entry, program controllers.Spec) error {
	switch name {
	case cellmanifest.ConfigFile:
		return fmt.Errorf("the line belongs below settings in %s, because every command and every server reads the file", controllers.File)
	case force:
		return s.addForce(declared)
	}

	if _, taken := program.Settings.Properties[name]; taken {
		return fmt.Errorf("%s declares a setting with the same name, rename one of them", controllers.File)
	}

	return s.Add(name, declared)
}

func (s *spec) addForce(raw configgen.Entry) error {
	var declared struct {
		Type        string `json:"type"`
		Default     any    `json:"default"`
		Description string `json:"description"`
	}
	if err := raw.Decode(&declared); err != nil {
		return err
	}

	switch {
	case declared.Description == "":
		return fmt.Errorf("it has no description, --help prints the description")
	case declared.Type != "boolean" || declared.Default != false:
		return fmt.Errorf("it needs type: boolean and default: false, because only the flag --%s turns it on", force)
	}

	if s.Properties == nil {
		s.Properties = map[string]map[string]any{}
	}

	s.Properties[force] = map[string]any{"type": declared.Type, "default": declared.Default, "description": declared.Description}

	return nil
}

func (s *spec) giveForceToItsCommands() error {
	declared := s.Properties[force]
	delete(s.Properties, force)

	if declared == nil || !s.listsAreRight {
		return nil
	}

	isListed := false

	for i, c := range s.Commands {
		if !slices.Contains(c.Listed, force) {
			continue
		}

		isListed = true
		s.Commands[i].Force = configgen.OneLine(fmt.Sprint(declared["description"]))
		s.Commands[i].Listed = slices.DeleteFunc(slices.Clone(c.Listed), func(name string) bool { return name == force })
	}

	if !isListed {
		return refusal.At(fmt.Errorf("parameter %q: no command lists it, list it below parameters of each command whose method reads it", force), "parameters", force)
	}

	return nil
}

func inCommand(name string, err error, path ...any) error {
	if err == nil {
		return nil
	}

	if len(path) > 0 {
		err = refusal.At(err, path...)
	}

	return refusal.At(fmt.Errorf("command %q: %w", name, err), "commands", name)
}

func CheckName(name string) error {
	if !cellmanifest.IsCommandName(name) {
		return fmt.Errorf("the name is not %s", cellmanifest.FormOfACommandName)
	}

	first, _, _ := strings.Cut(name, " ")
	if reason, reserved := reservedCommands[first]; reserved {
		return fmt.Errorf("the name is reserved, %s", reason)
	}

	return nil
}

func (s *spec) commandOf(name string, declared configgen.Entry, program controllers.Spec) (Command, error) {
	var d declaredCommand
	if err := declared.Decode(&d); err != nil {
		s.listsAreRight = false

		return Command{Name: name}, err
	}

	c := Command{
		Name:        name,
		Description: configgen.OneLine(d.Description),
		Listed:      slices.Concat(d.Parameters, d.Arguments),
		Arguments:   d.Arguments,
		Calls:       d.Calls,
		Print:       d.Print,
		Preview:     d.Preview,
	}

	if err := CheckName(name); err != nil {
		return c, err
	}

	if d.Description == "" {
		return c, fmt.Errorf("it has no description, --help prints the description")
	}

	mistakes := []error{}

	if d.MCP != nil {
		read, err := readMCP(d.MCP)
		mistakes = append(mistakes, refusal.At(err, mcpKey))
		c.MCP = read
	}

	if d.Preview != "" {
		if len(c.Listed) > 0 || d.Calls != "" || d.Print != "" || d.ExitCode != nil || d.ExitCodeOf != "" || d.Formatting != nil || d.DisableFlagParsing {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("it carries preview, so everything else than the description and mcp comes from the command %q", d.Preview), "preview"))
		}

		return c, errors.Join(mistakes...)
	}

	for i, listed := range d.Parameters {
		mistakes = append(mistakes, refusal.At(s.checkParameter(i, listed, d), "parameters", i))
	}

	for i := range d.Arguments {
		mistakes = append(mistakes, refusal.At(s.checkArgument(i, d), "arguments", i))
	}

	if d.ExitCode != nil {
		if c.ExitCode = *d.ExitCode; c.ExitCode < 1 || c.ExitCode > largestExitCode {
			outside := fmt.Errorf("exitCodeWhenPrinted is %d, the codes are 1 to %d, because 0 means the same as no key and a shell uses the others itself", c.ExitCode, largestExitCode)
			mistakes = append(mistakes, refusal.At(outside, "exitCodeWhenPrinted"))
		}
	}

	if c.DisableFlagParsing = d.DisableFlagParsing; c.DisableFlagParsing {
		mistakes = append(mistakes, refusal.At(s.checkEveryWord(d), "disableFlagParsing"))
	}

	mistakes = append(mistakes, c.bind(program, d.Formatting, d.ExitCodeOf), c.refuseAWrongPromise())

	if c.DisableFlagParsing && c.Method.Changes {
		mistakes = append(mistakes, refusal.At(fmt.Errorf("it carries disableFlagParsing, and %s changes something, so the user could not type --force behind the command", c.Calls), "disableFlagParsing"))
	}

	mistakes = append(mistakes, s.checkDefaultOfTheSelection(c), s.checkShownColumns(c))

	return c, errors.Join(mistakes...)
}

func (s *spec) checkEveryWord(d declaredCommand) error {
	switch {
	case d.Formatting != nil:
		return fmt.Errorf("it carries disableFlagParsing, and formatting adds the flag --%s, keep one of them", cellmanifest.OutputFlag)
	case len(d.Parameters) > 0 || len(d.Arguments) != 1 || s.Properties[d.Arguments[0]]["type"] != "array":
		return fmt.Errorf("it carries disableFlagParsing, so arguments holds one list of texts and parameters is empty, because no flag reaches the command")
	default:
		return nil
	}
}

func (s *spec) checkParameter(at int, listed string, d declaredCommand) error {
	if _, declared := s.Properties[listed]; !declared {
		s.listsAreRight = false

		return fmt.Errorf("it lists the parameter %q, the parameters are %s", listed, s.Names())
	}

	if slices.Contains(d.Parameters[:at], listed) {
		return fmt.Errorf("it lists the parameter %q twice", listed)
	}

	return nil
}

func (c *Command) bindExitCode(text string, program controllers.Spec) error {
	answer := c.Method.Answer

	switch {
	case text == "":
		return nil
	case c.ExitCode > 0:
		return fmt.Errorf("it carries exitCode and exitCodeWhenPrinted, and a command ends with one of them, keep one")
	case answer == nil:
		return fmt.Errorf("it carries exitCode, and %s answers nothing", c.Calls)
	case answer.Kind != controllers.Named:
		return fmt.Errorf("it carries exitCode, and %s answers %s, only one answer holds one exit code", c.Calls, answer)
	}

	format, names, err := controllers.ReadPattern("exitCode", text)
	if err != nil {
		return err
	}

	if format != "{}" {
		return fmt.Errorf("exitCode is %q, write one field of the answer in braces, such as exitCode: %q", text, "{code}")
	}

	t := itemOf(program, *answer)

	field, known := t.Field(names[0])

	switch {
	case !known:
		return fmt.Errorf("exitCode names %s, the fields of %s are %s", text, t.Name, t.FieldNames())
	case field.Shape.Kind != controllers.Integer:
		return fmt.Errorf("exitCode names %s, and %s.%s is %s, an exit code is an integer", text, t.Name, field.Name, field.Shape)
	case field.Secret:
		return fmt.Errorf("exitCode names %s, and %s.%s is a secret", text, t.Name, field.Name)
	}

	c.ExitCodeOf = &field

	return nil
}

func (c *Command) bind(program controllers.Spec, formatting json.RawMessage, exitCode string) error {
	if c.Calls == "" {
		return fmt.Errorf("calls is missing, name the method that the command runs, such as calls: Controller.method")
	}

	controller, method, err := program.Call(c.Calls)
	if err != nil {
		return refusal.At(fmt.Errorf("calls: %w", err), "calls")
	}

	c.Controller, c.Method = controller, method

	if err := c.bindExitCode(exitCode, program); err != nil {
		return refusal.At(err, "exitCode")
	}

	switch {
	case method.Subject:
		return refusal.At(fmt.Errorf("%s needs a subject, and a command has no ticket", c.Calls), "calls")
	case method.Stream != "":
		return refusal.At(fmt.Errorf("%s answers a stream, and a command prints one finished answer", c.Calls), "calls")
	case method.Answer != nil && method.Answer.Kind == controllers.Boolean:
		return refusal.At(fmt.Errorf("%s answers boolean, and print shows the fields of an answer, answer a name below types", c.Calls), "calls")
	case formatting != nil:
		return refusal.At(c.bindFormatting(formatting, program), formattingKey)
	case method.Answer == nil && c.Print != "":
		return refusal.At(fmt.Errorf("it carries print, and %s answers nothing", c.Calls), "print")
	case method.Answer != nil && len(itemOf(program, *method.Answer).Choices) > 0:
		return fmt.Errorf("formatting is missing, %s answers %s, which has several forms, and only a format such as yaml shows each form", c.Calls, method.Answer)
	case c.ExitCodeOf != nil && c.Print == "":
		return nil
	case method.Answer != nil && c.Print == "":
		return fmt.Errorf("print is missing, %s answers %s, and print gives the line of the terminal, such as print: %q", c.Calls, method.Answer, exampleLine(program, *method.Answer))
	case c.ExitCode > 0 && (method.Answer == nil || method.Answer.Kind != controllers.List):
		return refusal.At(fmt.Errorf("it carries exitCodeWhenPrinted, and only a method that answers a list can print nothing"), "exitCodeWhenPrinted")
	case method.Answer != nil:
		c.Line, err = lineOf(c.Print, *method.Answer, program)

		return refusal.At(err, "print")
	default:
		return nil
	}
}

func exampleLine(program controllers.Spec, answer controllers.Shape) string {
	for _, f := range itemOf(program, answer).Fields {
		line := "{" + f.Name + "}"
		if _, err := lineOf(line, answer, program); err == nil {
			return line
		}
	}

	return "done"
}

func sortedNames(properties map[string]map[string]any) []string {
	return slices.Sorted(maps.Keys(properties))
}

func (s *spec) checkArgument(at int, d declaredCommand) error {
	name := d.Arguments[at]
	property, declared := s.Properties[name]
	repeats := property["type"] == "array" || property["type"] == "object"

	switch {
	case !declared:
		s.listsAreRight = false

		return fmt.Errorf("arguments lists %q, the parameters are %s", name, s.Names())
	case slices.Contains(d.Arguments[:at], name):
		return fmt.Errorf("arguments lists %q twice", name)
	case slices.Contains(d.Parameters, name):
		return fmt.Errorf("parameters and arguments both list %q, one value has one spelling, so keep one of them", name)
	case cellmanifest.IsListOfObjects(property):
		return fmt.Errorf("the argument %q is a list of objects, and only the config file can set such a list, so list it in parameters", name)
	case property["type"] == "boolean":
		return fmt.Errorf("the argument %q is a boolean, a word without a flag does not say which value it turns on, so list it in parameters", name)
	case repeats && at < len(d.Arguments)-1:
		return fmt.Errorf("the argument %q takes every word that follows, so it stands in the last place", name)
	case at > 0 && s.Properties[d.Arguments[at-1]] != nil && slices.Contains(s.Required, name) && !slices.Contains(s.Required, d.Arguments[at-1]):
		return fmt.Errorf("the argument %q has a default and %q has none, so put %q first", d.Arguments[at-1], name, name)
	default:
		return nil
	}
}

func (s *spec) checkShortFlags(general, own []string) error {
	mistakes := []error{}
	isAFlag := map[string]bool{}

	for _, c := range s.Commands {
		names := map[string]string{}

		for _, name := range own {
			letter, _ := s.Properties[name][cellmanifest.ShortFlag].(string)
			isListed := slices.Contains(c.Listed, name) && !slices.Contains(c.Arguments, name)

			if letter == "" || cellmanifest.IsListOfObjects(s.Properties[name]) || !isListed && !slices.Contains(general, name) {
				continue
			}

			isAFlag[name] = true

			if other := names[letter]; other != "" {
				twice := fmt.Errorf("the parameters %q and %q have the same short flag -%s, give one of them another letter", other, name, letter)
				mistakes = append(mistakes, inCommand(c.Name, twice, "parameters"))
			}

			names[letter] = name
		}
	}

	for _, name := range own {
		if s.Properties[name][cellmanifest.ShortFlag] != nil && !isAFlag[name] {
			unused := fmt.Errorf("parameter %q: it carries shortFlag, and no command takes the parameter as a flag", name)
			mistakes = append(mistakes, refusal.At(unused, "parameters", name, cellmanifest.ShortFlag))
		}
	}

	return errors.Join(mistakes...)
}

func (s *spec) keysBeside(program controllers.Spec) ([]configgen.Key, error) {
	all := program.SettingsOf(s.Tool, s.Properties)
	all.Required = append(all.Required, s.Required...)
	maps.Copy(all.Properties, s.Properties)

	keys, err := all.Keys(s.Tool, "parameters")
	s.Parameters = all

	return keys, err
}
