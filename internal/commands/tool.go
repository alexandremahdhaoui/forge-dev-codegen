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
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

type Line struct {
	Format string
	Values []Value
}

type Value struct {
	Field  controllers.Field
	IsEnum bool
}

func itemOf(program controllers.Spec, answer controllers.Shape) controllers.Type {
	if answer.Kind == controllers.List {
		answer = *answer.Item
	}

	t, _ := program.Type(answer.Type)

	return t
}

func lineOf(text string, answer controllers.Shape, program controllers.Spec) (*Line, error) {
	format, names, err := controllers.ReadPattern("print", text)
	if err != nil {
		return nil, err
	}

	t := itemOf(program, answer)
	line := &Line{Format: format}

	for _, name := range names {
		f, known := t.Field(name)
		if !known {
			return nil, fmt.Errorf("print names {%s}, the fields of %s are %s", name, t.Name, t.FieldNames())
		}

		if f.Secret {
			return nil, fmt.Errorf("print names {%s}, and %s.%s is a secret", name, t.Name, name)
		}

		named, _ := program.Type(f.Shape.Type)

		switch {
		case named.IsEnum():
			line.Values = append(line.Values, Value{Field: f, IsEnum: true})
		case slices.Contains([]controllers.Kind{controllers.String, controllers.Integer, controllers.Number, controllers.Boolean}, f.Shape.Kind):
			line.Values = append(line.Values, Value{Field: f})
		default:
			return nil, fmt.Errorf("print names {%s}, and %s.%s is %s, a line shows a text, a number, a boolean or an enum", name, t.Name, name, f.Shape)
		}
	}

	return line, nil
}

func (s *spec) addGeneral(keys []configgen.Key, own []string) ([]string, error) {
	locating := configgen.Closure(keys, []string{cellmanifest.ConfigFile})
	listed, named := []string{}, []string{}

	mistakes := []error{}

	for _, c := range s.Commands {
		for i, name := range c.Arguments {
			if slices.Contains(locating, name) {
				at := slices.IndexFunc(keys, func(k configgen.Key) bool { return k.Name == name })
				locates := fmt.Errorf("arguments lists %q, and the path of the config file needs --%s as a flag of the whole tool", name, keys[at].Flag)
				mistakes = append(mistakes, inCommand(c.Name, locates, "arguments", i))
			}
		}

		listed = append(listed, c.Listed...)
	}

	for _, key := range keys {
		named = append(named, key.References()...)
	}

	general := []string{}

	for _, key := range keys {
		if slices.Contains(listed, key.Name) && !slices.Contains(locating, key.Name) {
			continue
		}

		general = append(general, key.Name)

		if s.Properties[key.Name]["format"] == cellmanifest.FormatFile {
			unlisted := fmt.Errorf("parameter %q: it is a file, and no command lists it, list it below parameters or arguments of the command that reads the file", key.Name)
			mistakes = append(mistakes, refusal.At(unlisted, "parameters", key.Name))
		}

		if !slices.Contains(own, key.Name) || slices.Contains(named, key.Name) {
			continue
		}

		for i, c := range s.Commands {
			if c.Preview == "" {
				s.Commands[i].Listed = append(c.Listed, key.Name)
			}
		}
	}

	return general, errors.Join(mistakes...)
}

func toolOf(s spec, description string, keys []configgen.Key, general []string, ports portkinds.CommandPorts, program controllers.Spec) cellmanifest.Tool {
	tool := cellmanifest.Tool{Name: s.Tool, Description: configgen.OneLine(description), Parameters: s.Properties, General: general, Commands: []cellmanifest.Command{}}

	for _, c := range s.Commands {
		shown := c
		if c.Preview != "" {
			shown, _ = s.commandNamed(c.Preview)
		}

		wanted := slices.Concat(shown.Listed, program.SettingsReadBy(shown.Controller, ports, keys))
		if program.Changes() {
			wanted = append(wanted, stateDir)
		}

		entry := cellmanifest.Command{
			Name: c.Name, Description: c.Description, Parameters: configgen.ClosureOfACommand(keys, wanted), Arguments: shown.Arguments, Preview: c.Preview,
			Force: shown.Force, MCP: c.MCP != nil && c.MCP.Enabled,
		}

		if c.Preview == "" {
			entry.Calls = c.Calls
			entry.Input = c.Listed
			entry.Changes = c.Method.Changes
			entry.ReadOnly = c.MCP != nil && c.MCP.ReadOnly
			entry.Formatting = c.Formatting
			entry.DisableFlagParsing = c.DisableFlagParsing
		}

		tool.Commands = append(tool.Commands, entry)
	}

	return tool
}

func withoutSettings(tool cellmanifest.Tool, own []string) cellmanifest.Tool {
	keep := func(names []string) []string {
		return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return !slices.Contains(own, name) })
	}

	parameters := map[string]map[string]any{}
	for _, name := range own {
		parameters[name] = tool.Parameters[name]
	}

	tool.Parameters, tool.General, tool.Commands = parameters, keep(tool.General), slices.Clone(tool.Commands)

	for i := range tool.Commands {
		tool.Commands[i].Parameters = keep(tool.Commands[i].Parameters)
	}

	return tool
}

func (s *spec) checkInput(c Command, keys []configgen.Key, program controllers.Spec) error {
	given := make([]wire.Parameter, 0, len(c.Listed))

	for _, key := range keys {
		if slices.Contains(c.Listed, key.Name) {
			given = append(given, wire.ParameterOf(key, s.Properties[key.Name]))
		}
	}

	files := []string{}

	for _, p := range given {
		if p.File {
			files = append(files, p.Name)
		}
	}

	if len(files) > 1 {
		return fmt.Errorf("the parameters %s are files, and a command reads one file, because only one can come from the standard input", strings.Join(files, ", "))
	}

	if c.Force != "" {
		given = append(given, wire.Force())
	}

	_, err := wire.Parameters(program, "crate", c.Method.Input, given)

	return err
}
