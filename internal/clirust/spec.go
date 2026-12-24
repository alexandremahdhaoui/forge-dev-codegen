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

package clirust

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const (
	stateDir        = controllers.StateDir
	force           = controllers.Force
	largestExitCode = 125
)

var (
	commandName = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

	reservedCommands = map[string]string{
		"serve": "hexagonal-rust adds it to every tool with a server",
		"help":  "every tool has the flag --help",
	}
)

type document struct {
	Parameters map[string]json.RawMessage `json:"parameters"`
	Commands   map[string]json.RawMessage `json:"commands"`
}

type declaredCommand struct {
	Description string   `json:"description"`
	Parameters  []string `json:"parameters"`
	Arguments   []string `json:"arguments"`
	Calls       string   `json:"calls"`
	Print       string   `json:"print"`
	ExitCode    *int     `json:"exitCodeWhenPrinted"`
	Preview     string   `json:"preview"`
}

type command struct {
	Name        string
	Description string
	Listed      []string
	Arguments   []string
	Calls       string
	Controller  controllers.Controller
	Method      controllers.Method
	Print       string
	ExitCode    int
	Preview     string
}

type spec struct {
	controllers.Parameters

	Tool     string
	Commands []command
}

func parse(doc []byte, tool string, program controllers.Spec) (spec, error) {
	raw, err := yaml.YAMLToJSONStrict(doc)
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

	if len(d.Commands) == 0 {
		return spec{}, fmt.Errorf("commands is empty, a tool has at least one command")
	}

	s := spec{Tool: tool}

	for _, name := range slices.Sorted(maps.Keys(d.Parameters)) {
		if _, taken := program.Settings.Properties[name]; taken {
			return spec{}, fmt.Errorf("parameter %q: %s declares a setting with the same name, rename one of them", name, controllers.File)
		}

		if err := s.Add(name, d.Parameters[name]); err != nil {
			return spec{}, fmt.Errorf("parameter %q: %w", name, err)
		}

		if s.Properties[name]["format"] == cellmanifest.FormatConfigFile {
			return spec{}, fmt.Errorf("parameter %q: format %s belongs to a setting of %s, because every command and every server reads the file", name, cellmanifest.FormatConfigFile, controllers.File)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(d.Commands)) {
		c, err := s.commandOf(name, d.Commands[name], program)
		if err != nil {
			return spec{}, fmt.Errorf("command %q: %w", name, err)
		}

		s.Commands = append(s.Commands, c)
	}

	return s, nil
}

func (s *spec) commandOf(name string, raw json.RawMessage, program controllers.Spec) (command, error) {
	if !commandName.MatchString(name) {
		return command{}, fmt.Errorf("the name is not kebab case")
	}

	if reason, reserved := reservedCommands[name]; reserved {
		return command{}, fmt.Errorf("the name is reserved, %s", reason)
	}

	var d declaredCommand
	if err := configgen.Decode(raw, &d); err != nil {
		return command{}, err
	}

	if d.Description == "" {
		return command{}, fmt.Errorf("it has no description, --help prints the description")
	}

	c := command{
		Name:        name,
		Description: configgen.OneLine(d.Description),
		Listed:      slices.Concat(d.Parameters, d.Arguments),
		Arguments:   d.Arguments,
		Calls:       d.Calls,
		Print:       d.Print,
		Preview:     d.Preview,
	}

	if d.Preview != "" {
		if len(c.Listed) > 0 || d.Calls != "" || d.Print != "" || d.ExitCode != nil {
			return command{}, fmt.Errorf("it carries preview, so everything else than the description comes from the command %q", d.Preview)
		}

		return c, nil
	}

	for i, listed := range d.Parameters {
		if _, declared := s.Properties[listed]; !declared {
			return command{}, fmt.Errorf("it lists the parameter %q, the parameters are %s", listed, s.Names())
		}

		if slices.Contains(d.Parameters[:i], listed) {
			return command{}, fmt.Errorf("it lists the parameter %q twice", listed)
		}
	}

	for i := range d.Arguments {
		if err := s.checkArgument(i, d); err != nil {
			return command{}, err
		}
	}

	if d.ExitCode != nil {
		if c.ExitCode = *d.ExitCode; c.ExitCode < 1 || c.ExitCode > largestExitCode {
			return command{}, fmt.Errorf("exitCodeWhenPrinted is %d, the codes are 1 to %d, because 0 means the same as no key and a shell uses the others itself", c.ExitCode, largestExitCode)
		}
	}

	return c, c.bind(program)
}

func (c *command) bind(program controllers.Spec) error {
	if c.Calls == "" {
		return fmt.Errorf("calls is missing, name the method that the command runs, such as calls: Controller.method")
	}

	controller, method, err := program.Call(c.Calls)
	if err != nil {
		return fmt.Errorf("calls: %w", err)
	}

	c.Controller, c.Method = controller, method

	switch {
	case method.Subject:
		return fmt.Errorf("%s needs a subject, and a command has no ticket", c.Calls)
	case method.Stream != "":
		return fmt.Errorf("%s answers a stream, and a command prints one finished answer", c.Calls)
	case method.Answer == nil && c.Print != "":
		return fmt.Errorf("it carries print, and %s answers nothing", c.Calls)
	case method.Answer != nil && c.Print == "":
		return fmt.Errorf("print is missing, %s answers %s, and print gives the line of the terminal, such as print: %q", c.Calls, method.Answer, exampleLine(program, *method.Answer))
	case c.ExitCode > 0 && (method.Answer == nil || method.Answer.Kind != controllers.List):
		return fmt.Errorf("it carries exitCodeWhenPrinted, and only a method that answers a list can print nothing")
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
		return fmt.Errorf("arguments lists %q, the parameters are %s", name, s.Names())
	case slices.Contains(d.Arguments[:at], name):
		return fmt.Errorf("arguments lists %q twice", name)
	case slices.Contains(d.Parameters, name):
		return fmt.Errorf("parameters and arguments both list %q, one value has one spelling, so keep one of them", name)
	case property["type"] == "boolean":
		return fmt.Errorf("the argument %q is a boolean, a word without a flag does not say which value it turns on, so list it in parameters", name)
	case repeats && at < len(d.Arguments)-1:
		return fmt.Errorf("the argument %q takes every word that follows, so it stands in the last place", name)
	case at > 0 && slices.Contains(s.Required, name) && !slices.Contains(s.Required, d.Arguments[at-1]):
		return fmt.Errorf("the argument %q has a default and %q has none, so put %q first", d.Arguments[at-1], name, name)
	default:
		return nil
	}
}

func (s *spec) keysBeside(program controllers.Spec) ([]configgen.Key, error) {
	all := controllers.Parameters{
		Properties: maps.Clone(program.Settings.Properties),
		Required:   slices.Concat(program.Settings.Required, s.Required),
	}

	if all.Properties == nil {
		all.Properties = map[string]map[string]any{}
	}

	if program.Changes() {
		if err := all.AddStateDir(s.Tool); err != nil {
			return nil, err
		}
	}

	maps.Copy(all.Properties, s.Properties)

	keys, err := all.Keys(s.Tool)
	s.Parameters = all

	return keys, err
}
