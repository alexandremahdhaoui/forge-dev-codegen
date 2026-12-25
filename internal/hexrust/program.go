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

package hexrust

import (
	"fmt"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

type ProgramInput struct {
	Service     string
	Version     string
	Description string
	Spec        controllers.Spec
	Functions   portkinds.CommandPorts
	Wiring      Wiring
	Tool        cellmanifest.Tool
	Ports       []cellmanifest.Port
	Adapters    []cellmanifest.Adapter
}

type Program struct {
	About      string
	ConfigSpec string
	Flags      []ProgramFlag
	Commands   []ProgramCommand
}

type ProgramFlag struct {
	Name     string
	Value    string
	Switch   bool
	Required bool
	Repeats  bool
	Secret   bool
	Help     string
}

type ProgramCommand struct {
	Declared  cellmanifest.Command
	Shown     cellmanifest.Command
	Arguments []ProgramFlag
	Flags     []ProgramFlag
	Asks      bool
	Ports     []string
	Keys      []configgen.Key
}

func PlanProgram(input ProgramInput) (Program, error) {
	merged := cellmanifest.Merged{Ports: map[string]cellmanifest.PortEntry{}, Tool: &cellmanifest.ToolEntry{Tool: input.Tool}}
	for _, port := range input.Ports {
		merged.Ports[port.Trait] = cellmanifest.PortEntry{Cell: controllers.File, Port: port}
	}

	input.Spec.Settings = input.Spec.SettingsOf(input.Wiring.Binary, input.Tool.Parameters)

	w := &writer{spec: input.Spec, functions: input.Functions, merged: merged}
	w.adapt(input.Adapters...)

	p, err := buildPlan(w, input.Wiring, input.Service, cells{})
	if err != nil {
		return Program{}, err
	}

	p.Version, p.Description = input.Version, input.Description

	document, err := ConfigSpec(p)
	if err != nil {
		return Program{}, err
	}

	binary, err := configOf(p)
	if err != nil {
		return Program{}, fmt.Errorf("reading the config document: %w", err)
	}

	program := Program{About: p.Tool.About, ConfigSpec: document, Flags: programFlags(p.Tool.Flags)}

	for i, loader := range binary.Loaders() {
		planned := p.Tool.Commands[i]
		declared, _ := input.Tool.Command(planned.Name)
		command := ProgramCommand{
			Declared:  declared,
			Shown:     shownBy(input.Tool, declared),
			Arguments: programFlags(planned.Arguments),
			Flags:     programFlags(planned.Flags),
			Asks:      planned.Asks(),
			Keys:      loader.Fields(),
		}

		for _, port := range planned.Ports {
			command.Ports = append(command.Ports, port.Trait)
		}

		program.Commands = append(program.Commands, command)
	}

	return program, nil
}

func programFlags(planned []flagPlan) []ProgramFlag {
	flags := make([]ProgramFlag, 0, len(planned))
	for _, flag := range planned {
		flags = append(flags, ProgramFlag(flag))
	}

	return flags
}
