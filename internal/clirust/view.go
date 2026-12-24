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
	"fmt"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type enumView struct {
	Name   string
	Values []enumValue
}

type enumValue struct {
	Variant string
	Text    string
}

type fieldView struct {
	Name   string
	Shown  string
	Type   string
	Doc    string
	Secret bool
}

type foreignPort struct {
	Trait string
	Snake string
}

type commandView struct {
	Name        string
	Pascal      string
	Snake       string
	Description string
	Fields      []fieldView
	Foreign     []foreignPort
	Reads       bool
	Changes     bool
}

func (c commandView) HasPorts() bool {
	return c.Reads || len(c.Foreign) > 0
}

func (c commandView) Secret() bool {
	return slices.ContainsFunc(c.Fields, func(f fieldView) bool { return f.Secret })
}

type cellView struct {
	Header    string
	CratePath string
	Enums     []enumView
	Commands  []commandView
	Errors    []errorView
	Changes   bool
	Reads     bool
	Paths     bool
	Maps      bool
}

func (v cellView) Escapes() bool {
	return slices.ContainsFunc(v.Errors, func(e errorView) bool { return len(e.Shown) > 0 })
}

func (v cellView) PortErrors() []string {
	errors := []string{}

	if v.Reads {
		errors = append(errors, v.CratePath+"port::failure::ReadError")
	}

	for _, c := range v.Commands {
		for _, port := range c.Foreign {
			errors = append(errors, "crate::port::"+port.Snake+"::"+port.Trait+"Error")
		}
	}

	slices.Sort(errors)

	return slices.Compact(errors)
}

func (s *spec) addGeneral(keys []configgen.Key, ports portkinds.CommandPorts) ([]string, error) {
	locating := configgen.Closure(keys, []string{cellmanifest.ConfigFile})
	listed, plumbing := []string{}, []string{cellmanifest.ConfigFile, stateDir}

	for _, c := range s.Commands {
		for _, name := range locating {
			if slices.Contains(c.Arguments, name) {
				at := slices.IndexFunc(keys, func(k configgen.Key) bool { return k.Name == name })

				return nil, fmt.Errorf("command %q: arguments lists %q, and the path of the config file needs --%s as a flag of the whole tool", c.Name, name, keys[at].Flag)
			}
		}

		listed = append(listed, c.Listed...)
		plumbing = append(plumbing, settingsOf(ports.Command(c.Name).Settings, keys)...)
	}

	general := []string{}

	for _, key := range keys {
		plumbing = append(plumbing, key.References()...)

		if !slices.Contains(listed, key.Name) || slices.Contains(locating, key.Name) {
			general = append(general, key.Name)
		}
	}

	for _, name := range general {
		for i := range s.Commands {
			if s.Commands[i].Preview == "" && !slices.Contains(plumbing, name) {
				s.Commands[i].Listed = append(s.Commands[i].Listed, name)
			}
		}
	}

	return general, nil
}

func manifestTool(s spec, description string, keys []configgen.Key, ports portkinds.CommandPorts) (cellmanifest.Tool, error) {
	general, err := s.addGeneral(keys, ports)
	if err != nil {
		return cellmanifest.Tool{}, err
	}

	tool := cellmanifest.Tool{Name: s.Tool, Description: configgen.OneLine(description), Parameters: s.Properties, General: general}

	for _, c := range s.Commands {
		shown := c
		if c.Preview != "" {
			at := slices.IndexFunc(s.Commands, func(o command) bool { return o.Name == c.Preview })
			if at == -1 || !ports.Command(c.Preview).Changes {
				return cellmanifest.Tool{}, fmt.Errorf("command %q: preview names %q, which is no command that changes something", c.Name, c.Preview)
			}

			shown = s.Commands[at]
		}

		use := ports.Command(shown.Name)
		settings := settingsOf(use.Settings, keys)
		reads := readBy(shown, settings, keys, ports.Changes())
		entry := cellmanifest.Command{Name: c.Name, Description: c.Description, Parameters: reads, Arguments: shown.Arguments, Preview: c.Preview}

		if c.Preview == "" {
			entry.Input = c.Listed
			entry.Settings = settings
			entry.Ports = c.Foreign
			entry.Reads = use.Reads
			entry.Changes = use.Changes
		}

		tool.Commands = append(tool.Commands, entry)
	}

	return tool, nil
}

func settingsOf(fields []string, keys []configgen.Key) []string {
	names := make([]string, 0, len(fields))

	for _, field := range fields {
		at := slices.IndexFunc(keys, func(k configgen.Key) bool { return rustname.Snake(k.Name) == field })
		names = append(names, keys[at].Name)
	}

	return names
}

func readBy(c command, settings []string, keys []configgen.Key, toolChanges bool) []string {
	wanted := slices.Concat(c.Listed, settings)

	if toolChanges {
		wanted = append(wanted, stateDir)
	}

	locating := configgen.Closure(keys, []string{cellmanifest.ConfigFile})

	return slices.DeleteFunc(configgen.Closure(keys, wanted), func(name string) bool {
		return slices.Contains(locating, name) && !slices.Contains(wanted, name)
	})
}

func viewOf(s spec, cell string, keys []configgen.Key, tool cellmanifest.Tool) cellView {
	v := cellView{Header: header, CratePath: "crate::" + cell + "::", Changes: tool.Changes()}

	for _, declared := range s.Errors {
		v.Errors = append(v.Errors, errorViewOf(declared))
	}

	inputs := []string{}

	for _, c := range tool.Commands {
		if c.Preview != "" {
			continue
		}

		command := commandView{
			Name:        c.Name,
			Pascal:      rustname.Pascal(c.Name),
			Snake:       rustname.Snake(c.Name),
			Description: c.Description,
			Reads:       c.Reads,
			Changes:     c.Changes,
		}

		for _, name := range c.Input {
			field := fieldOf(keys[slices.IndexFunc(keys, func(k configgen.Key) bool { return k.Name == name })], cellmanifest.IsPath(s.Properties[name]))
			command.Fields = append(command.Fields, field)
			v.Paths = v.Paths || field.Type == "PathBuf"
			v.Maps = v.Maps || strings.HasPrefix(field.Type, "BTreeMap")
			inputs = append(inputs, name)
		}

		for _, trait := range c.Ports {
			command.Foreign = append(command.Foreign, foreignPort{Trait: trait, Snake: rustname.Snake(trait)})
		}

		v.Reads = v.Reads || c.Reads
		v.Commands = append(v.Commands, command)
	}

	for _, key := range keys {
		if key.Type != configgen.TypeEnum || !slices.Contains(inputs, key.Name) {
			continue
		}

		enum := enumView{Name: rustname.Pascal(key.Name)}
		for _, value := range key.Values {
			enum.Values = append(enum.Values, enumValue{Variant: rustname.Pascal(value), Text: value})
		}

		v.Enums = append(v.Enums, enum)
	}

	return v
}

func fieldOf(key configgen.Key, path bool) fieldView {
	field := fieldView{
		Name:   rustname.RustIdent(rustname.Snake(key.Name)),
		Shown:  rustname.Snake(key.Name),
		Doc:    key.Doc,
		Secret: key.Secret,
	}

	switch {
	case path:
		field.Type = "PathBuf"
	case key.Type == configgen.TypeInt || key.Type == configgen.TypeDuration:
		field.Type = "i64"
	case key.Type == configgen.TypeBool:
		field.Type = "bool"
	case key.Type == configgen.TypeList:
		field.Type = "Vec<String>"
	case key.Type == configgen.TypeMap:
		field.Type = "BTreeMap<String, String>"
	case key.Type == configgen.TypeEnum:
		field.Type = rustname.Pascal(key.Name)
	default:
		field.Type = "String"
	}

	return field
}
