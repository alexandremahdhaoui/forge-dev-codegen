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
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

type ProgramInput struct {
	Service     string
	Version     string
	Description string
	Spec        controllers.Spec
	Functions   portkinds.CommandPorts
	Wiring      program.Wiring
	Tool        cellmanifest.Tool
	Ports       []cellmanifest.Port
	Adapters    []cellmanifest.Adapter
	Drivers     []cellmanifest.Driver
	Injected    []string
}

type Program struct {
	About      string
	ConfigSpec string
	Flags      []ProgramFlag
	Commands   []ProgramCommand
	Server     *ProgramServer
}

type ProgramServer struct {
	About         string
	Flags         []ProgramFlag
	Keys          []configgen.Key
	Ports         []string
	Drivers       []ProgramDriver
	HealthSources string
}

type ProgramDriver struct {
	Name       string
	EnabledKey string
	Settings   []string
}

type ProgramFlag struct {
	Key      string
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
	merged := cellmanifest.Merged{Ports: map[string]cellmanifest.PortEntry{}, Drivers: map[string]cellmanifest.DriverEntry{}}
	if input.Tool.Name != "" {
		merged.Tool = &cellmanifest.ToolEntry{Tool: input.Tool}
	}

	for _, port := range input.Ports {
		merged.Ports[port.Trait] = cellmanifest.PortEntry{Cell: controllers.File, Port: port}
	}

	for _, driver := range input.Drivers {
		merged.Drivers[driver.Name] = cellmanifest.DriverEntry{Cell: driver.Name, Driver: driver}
	}

	input.Spec.Settings = input.Spec.SettingsOf(input.Wiring.Binary, input.Tool.Parameters)

	w := &writer{spec: input.Spec, functions: input.Functions, merged: merged}
	w.adapt(input.Adapters...)

	for _, port := range input.Injected {
		w.injected = append(w.injected, injectedPort{Trait: port})
	}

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

	program := Program{ConfigSpec: document}

	if p.Tool == nil {
		program.Server = p.server(commandPlan{}, binary.Loaders()[0])

		return program, nil
	}

	program.About, program.Flags = p.Tool.About, programFlags(p.Tool.Flags)

	for i, loader := range binary.Loaders() {
		planned := p.Tool.Commands[i]
		if planned.Serve {
			program.Server = p.server(planned, loader)

			continue
		}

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

func (p plan) server(planned commandPlan, loader configgen.Loader) *ProgramServer {
	server := &ProgramServer{About: planned.About, Flags: programFlags(planned.Flags), Keys: loader.Fields(), HealthSources: p.HealthSources()}

	for _, port := range p.Ports {
		server.Ports = append(server.Ports, port.Trait)
	}

	for _, driver := range p.Drivers {
		server.Drivers = append(server.Drivers, ProgramDriver{Name: driver.Name, EnabledKey: driver.EnabledVar, Settings: driver.Settings})
	}

	return server
}

func programFlags(planned []flagPlan) []ProgramFlag {
	flags := make([]ProgramFlag, 0, len(planned))
	for _, flag := range planned {
		flags = append(flags, ProgramFlag(flag))
	}

	return flags
}
