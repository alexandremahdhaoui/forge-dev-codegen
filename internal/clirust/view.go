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
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type lineView struct {
	Format string
	Values []string
}

type commandView struct {
	Name       string
	Pascal     string
	Controller string
	Method     string
	Input      string
	Print      *lineView
	List       bool
	ExitCode   int
}

type cellView struct {
	Header   string
	Changes  bool
	Commands []commandView
}

func itemOf(program controllers.Spec, answer controllers.Shape) controllers.Type {
	if answer.Kind == controllers.List {
		answer = *answer.Item
	}

	t, _ := program.Type(answer.Type)

	return t
}

func lineOf(text string, answer controllers.Shape, program controllers.Spec) (*lineView, error) {
	format, names, err := controllers.ReadPattern("print", text)
	if err != nil {
		return nil, err
	}

	t := itemOf(program, answer)
	line := &lineView{Format: format}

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
			line.Values = append(line.Values, f.Ident+".as_str()")
		case slices.Contains([]controllers.Kind{controllers.String, controllers.Integer, controllers.Number, controllers.Boolean}, f.Shape.Kind):
			line.Values = append(line.Values, f.Ident)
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

	if err := errors.Join(mistakes...); err != nil {
		return nil, err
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

		if !slices.Contains(own, key.Name) || slices.Contains(named, key.Name) {
			continue
		}

		for i := range s.Commands {
			if s.Commands[i].Preview == "" {
				s.Commands[i].Listed = append(s.Commands[i].Listed, key.Name)
			}
		}
	}

	return general, nil
}

func toolOf(s *spec, description string, keys []configgen.Key, own []string, ports portkinds.CommandPorts, program controllers.Spec) (cellmanifest.Tool, error) {
	general, err := s.addGeneral(keys, own)
	if err != nil {
		return cellmanifest.Tool{}, err
	}

	tool := cellmanifest.Tool{Name: s.Tool, Description: configgen.OneLine(description), Parameters: s.Properties, General: general}
	mistakes := []error{}

	for _, c := range s.Commands {
		shown := c
		if c.Preview != "" {
			at := slices.IndexFunc(s.Commands, func(o command) bool { return o.Name == c.Preview })
			if at == -1 || !s.Commands[at].Method.Changes {
				mistakes = append(mistakes, inCommand(c.Name, fmt.Errorf("preview names %q, which is no command that changes something", c.Preview), "preview"))

				continue
			}

			shown = s.Commands[at]
		}

		wanted := slices.Concat(shown.Listed, program.SettingsReadBy(shown.Controller, ports, keys))
		if program.Changes() {
			wanted = append(wanted, stateDir)
		}

		entry := cellmanifest.Command{
			Name: c.Name, Description: c.Description, Parameters: configgen.ClosureOfACommand(keys, wanted), Arguments: shown.Arguments, Preview: c.Preview,
		}

		if c.Preview == "" {
			entry.Calls = c.Calls
			entry.Input = c.Listed
			entry.Changes = c.Method.Changes
		}

		tool.Commands = append(tool.Commands, entry)
	}

	return tool, errors.Join(mistakes...)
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

func (s *spec) checkInput(c command, keys []configgen.Key, program controllers.Spec) error {
	given := make([]wire.Parameter, 0, len(c.Listed))

	for _, key := range keys {
		if slices.Contains(c.Listed, key.Name) {
			given = append(given, wire.Parameter{Key: key, Directory: s.Properties[key.Name]["format"] == cellmanifest.FormatDirectory})
		}
	}

	_, err := wire.Parameters(program, "crate", c.Method.Input, given)

	return err
}

func viewOf(s spec, program controllers.Spec) cellView {
	v := cellView{Header: header, Changes: program.Changes()}

	for _, c := range s.Commands {
		if c.Preview != "" || c.Method.Changes {
			continue
		}

		view := commandView{
			Name:       c.Name,
			Pascal:     rustname.Pascal(c.Name),
			Controller: "crate::controller::" + c.Controller.Name + "Controller",
			Method:     c.Method.Ident,
			Print:      c.Line,
			List:       c.Method.Answer != nil && c.Method.Answer.Kind == controllers.List,
			ExitCode:   c.ExitCode,
		}

		if t, takes := program.Type(c.Method.Input); takes {
			view.Input = strings.Join([]string{"crate", "types", t.Snake, t.Name}, "::")
		}

		v.Commands = append(v.Commands, view)
	}

	return v
}
