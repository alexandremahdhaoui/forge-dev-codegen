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

package program

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

type Command struct {
	Name        string
	About       string
	Declared    cellmanifest.Command
	Shown       cellmanifest.Command
	Language    *cellmanifest.Driver
	Screen      *Screen
	IsServe     bool
	Lints       bool
	Changes     bool
	Ports       []Port
	Controllers []Controller
	Arguments   []Flag
	Flags       []Flag
	Loader      configgen.Loader
	Input       []wire.Parameter
}

func (c Command) IsPreview() bool { return c.Declared.Preview != "" }

func (c Command) ReadsForce() bool { return c.Shown.Force != "" }

func (c Command) HelpOfForce() string {
	parts := []string{}

	if c.Asks() {
		parts = append(parts, "Perform the changes without the question")
	}

	if c.ReadsForce() {
		parts = append(parts, c.Shown.Force)
	}

	return withoutControls(strings.Join(parts, ". "))
}

func (c Command) TakesForce() bool { return c.HelpOfForce() != "" }

func (c Command) ReadsAFile() bool {
	return slices.ContainsFunc(c.Input, func(p wire.Parameter) bool { return p.File })
}

func (c Command) Asks() bool { return c.Changes && !c.IsPreview() }

func LanguageServers(merged cellmanifest.Merged) []cellmanifest.Driver {
	servers := []cellmanifest.Driver{}

	for _, name := range sortedKeys(merged.Drivers) {
		if driver := merged.Drivers[name].Driver; driver.Command == cellmanifest.CommandLsp {
			servers = append(servers, driver)
		}
	}

	return servers
}

func shownBy(tool cellmanifest.Tool, declared cellmanifest.Command) cellmanifest.Command {
	if declared.Preview == "" {
		return declared
	}

	shown, _ := tool.Command(declared.Preview)

	return shown
}

func (p *planner) addCommands() error {
	if p.Merged.Tool == nil {
		return nil
	}

	tool := p.Merged.Tool.Tool
	if tool.Name != p.Wiring.Binary {
		return refusal.At(fmt.Errorf(
			"wiring the commands: the cell %q names the program %q and the wiring names the binary %q, give both one name",
			p.Merged.Tool.Cell, tool.Name, p.Wiring.Binary), "binary")
	}

	p.About = tool.Description

	for i := range p.Document.Keys {
		p.Document.Keys[i].Commands = []string{ServeCommand}
	}

	mistakes := []error{}

	for _, declared := range tool.Commands {
		if err := p.addCommand(declared); err != nil {
			mistakes = append(mistakes, fmt.Errorf("wiring the command %q: %w", declared.Name, err))
		}
	}

	mistakes = append(mistakes, p.addScreens(), p.addLanguageServers())

	if len(p.Drivers) > 0 {
		p.Commands = append(p.Commands, Command{Name: ServeCommand, About: "Start the servers", IsServe: true})
	}

	return errors.Join(mistakes...)
}

func (p *planner) addCommand(declared cellmanifest.Command) error {
	c := Command{Name: declared.Name, About: declared.Description, Declared: declared, Shown: shownBy(p.Merged.Tool.Tool, declared)}

	controller, method, err := p.Spec.Call(c.Shown.Calls)
	if err != nil {
		return err
	}

	c.Changes = method.Changes

	return p.addWithItsPorts(c, map[string]bool{Controller{Controller: controller}.Trait(): method.Changes})
}

func (p *planner) addWithItsPorts(c Command, changesOf map[string]bool) error {
	c.Controllers = p.controllersFor(changesOf)

	ports, keys, err := p.portsOf(c.Controllers)
	if err != nil {
		return err
	}

	c.Ports = ports

	for _, key := range keys {
		p.addKeyOfACommand(key, c.Name)
	}

	p.Commands = append(p.Commands, c)

	return nil
}

func (p *planner) addKeyOfACommand(key Key, command string) {
	at := slices.IndexFunc(p.Document.Keys, func(k Key) bool { return k.Key == key.Key && k.Owner == key.Owner })
	if at < 0 {
		key.Commands = []string{command}
		p.addKeys(key)

		return
	}

	if !slices.Contains(p.Document.Keys[at].Commands, command) {
		p.Document.Keys[at].Commands = append(p.Document.Keys[at].Commands, command)
	}
}

func (p *planner) addLanguageServers() error {
	for _, server := range LanguageServers(p.Merged) {
		if err := p.addLanguageServer(server); err != nil {
			return fmt.Errorf("wiring driver %q: %w", server.Name, err)
		}
	}

	return nil
}

func (p *planner) addLanguageServer(server cellmanifest.Driver) error {
	general := p.Merged.Tool.Tool.General

	for _, name := range server.Parameters {
		if !slices.Contains(general, name) {
			return fmt.Errorf("its methods read the field %s, and cli.yaml has no general parameter with this name, declare the parameter and list it in no command. The general parameters are %s",
				name, cmp.Or(list(general), "none"))
		}
	}

	traits, err := p.Spec.Traits(server.Calls)
	if err != nil {
		return err
	}

	if err := p.Spec.RefuseAFailureAfterTheAnswer(server.Calls); err != nil {
		return err
	}

	needed := map[string]bool{}
	for _, trait := range traits {
		needed[trait] = false
	}

	for _, c := range []Command{
		{Name: server.Command, About: "Start the language server", Language: &server},
		{Name: cellmanifest.CommandLint, About: "Check files for errors", Language: &server, Lints: true},
	} {
		if slices.ContainsFunc(p.Merged.Tool.Tool.Commands, func(other cellmanifest.Command) bool { return other.Name == c.Name }) ||
			slices.ContainsFunc(p.Commands, func(other Command) bool { return other.Name == c.Name }) {
			return fmt.Errorf("the command %s exists already, rename the command in cli.yaml or keep only one driver with this command", c.Name)
		}

		for _, other := range p.Commands {
			if second, isBehind := strings.CutPrefix(other.Name, c.Name+" "); isBehind {
				return fmt.Errorf("the command %s begins with %s, and the driver adds the command %s, so %s could also be an argument of %s, rename the command in cli.yaml",
					other.Name, c.Name, c.Name, second, c.Name)
			}
		}

		if err := p.addWithItsPorts(c, needed); err != nil {
			return err
		}
	}

	owner := fmt.Sprintf("driver %q", server.Name)
	p.addKeys(Key{
		Key:      "handles",
		Owner:    owner,
		Commands: []string{server.Command},
		Property: map[string]any{
			"type":        "string",
			"minLength":   1,
			"description": "Print the type of this file instead of starting the server. Exits with 1 if the server does not support the file",
		},
	}, Key{
		Key:        cellmanifest.ProjectDir,
		Owner:      owner,
		Required:   true,
		Commands:   []string{cellmanifest.CommandLint},
		ArgumentOf: []string{cellmanifest.CommandLint},
		Property: map[string]any{
			"type":        "string",
			"format":      cellmanifest.FormatDirectory,
			"description": "Directory to check",
		},
	}, Key{
		Key:      "only",
		Owner:    owner,
		Commands: []string{cellmanifest.CommandLint},
		Property: map[string]any{
			"type":        "array",
			"items":       map[string]any{"type": "string"},
			"default":     []string{},
			"description": "Check only this file below the directory",
		},
	})

	return nil
}

func (p *planner) addParameters() error {
	if p.Merged.Tool == nil {
		return nil
	}

	keys, err := p.keysOfTheSettings()
	if err != nil {
		return err
	}

	tool := p.Merged.Tool.Tool

	for _, name := range sortedKeys(tool.Parameters) {
		reading, arguments := p.commandsOfServersReading(name, keys), []string{}

		for _, c := range tool.Commands {
			if slices.Contains(c.Parameters, name) {
				reading = append(reading, c.Name)
			}

			if slices.Contains(c.Arguments, name) {
				arguments = append(arguments, c.Name)
			}
		}

		p.addKeys(Key{
			Key:        name,
			Owner:      fmt.Sprintf("parameter %q", name),
			Required:   tool.Parameters[name]["default"] == nil,
			General:    slices.Contains(tool.General, name),
			Commands:   reading,
			ArgumentOf: arguments,
			Property:   tool.Parameters[name],
		})
	}

	return nil
}

func (p *planner) commandsOfServersReading(parameter string, keys []configgen.Key) []string {
	for _, server := range LanguageServers(p.Merged) {
		if slices.Contains(configgen.ClosureOfACommand(keys, server.Parameters), parameter) {
			return []string{server.Command, cellmanifest.CommandLint}
		}
	}

	return nil
}

func (p *planner) keysOfTheSettings() ([]configgen.Key, error) {
	all := controllers.Parameters{Properties: map[string]map[string]any{}, Required: slices.Clone(p.Spec.Settings.Required)}

	for name, property := range p.Spec.Settings.Properties {
		all.Properties[name] = property
	}

	if p.Merged.Tool != nil {
		for name, property := range p.Merged.Tool.Tool.Parameters {
			all.Properties[name] = property

			if property["default"] == nil {
				all.Required = append(all.Required, name)
			}
		}
	}

	for name, property := range all.Properties {
		all.Properties[name] = WithItsVariable(p.Document.EnvPrefix, name, property)
	}

	keys, err := all.Keys(p.Document.Binary, "settings")

	return keys, refusal.InAnotherFile(err)
}

func (p *planner) addSettings() error {
	keys, err := p.keysOfTheSettings()
	if err != nil {
		return err
	}

	if err := p.checkDirectoriesOfAdapters(); err != nil {
		return err
	}

	readers, used := p.commandsReadingSettings(keys), []string{}

	for _, c := range p.Spec.Controllers {
		used = append(used, p.Spec.SettingsReadBy(c, p.Functions, keys)...)
	}

	for _, c := range p.Commands {
		used = append(used, c.directoriesOfTheScreen()...)
	}

	if p.Spec.Changes() {
		used = append(used, controllers.StateDir)
	}

	if p.Merged.Tool != nil {
		used = append(used, sortedKeys(p.Merged.Tool.Tool.Parameters)...)
	}

	for _, key := range p.Document.Keys {
		used = append(used, defaultOf(key).References()...)
	}

	used = configgen.Closure(keys, used)
	locating := configgen.Closure(keys, []string{cellmanifest.ConfigFile})
	mayMissTheFile := !slices.ContainsFunc(locating, func(name string) bool { return slices.Contains(used, name) })
	mistakes := []error{}

	for _, name := range sortedKeys(p.Spec.Settings.Properties) {
		locates := slices.Contains(locating, name)
		if !locates && !slices.Contains(used, name) {
			unused := fmt.Errorf("setting %q: no port and no default of another setting uses it", name)
			mistakes = append(mistakes, refusal.In(refusal.Controllers, unused, "settings", name))

			continue
		}

		property := p.Spec.Settings.Properties[name]
		p.addKeys(Key{
			Key:      name,
			Owner:    fmt.Sprintf("setting %q", name),
			Required: property["default"] == nil,
			General:  p.Merged.Tool != nil || locates && mayMissTheFile,
			Commands: readers[name],
			Property: property,
		})
	}

	return errors.Join(mistakes...)
}

func (p *planner) checkDirectoriesOfAdapters() error {
	declared := map[string]map[string]any{}
	maps.Copy(declared, p.Spec.Settings.Properties)

	if p.Merged.Tool != nil {
		maps.Copy(declared, p.Merged.Tool.Tool.Parameters)
	}

	maps.DeleteFunc(declared, func(name string, property map[string]any) bool {
		return name == controllers.StateDir || property["format"] != cellmanifest.FormatDirectory
	})

	mistakes := []error{}

	for _, port := range p.Spec.ConcretePorts {
		named := port.Directories()

		for _, adapter := range sortedKeys(named) {
			if declared[named[adapter]] == nil {
				mistakes = append(mistakes, refusal.In(refusal.Controllers, fmt.Errorf(
					"%s port %q: adapter %q: its directory is %q, and no parameter with format: directory has this name, the names are %s",
					controllers.ConcreteKind, port.Name, adapter, named[adapter], list(sortedKeys(declared)),
				)))
			}
		}
	}

	for _, c := range p.Commands {
		for _, directory := range c.directoriesOfTheScreen() {
			if declared[directory] == nil {
				mistakes = append(mistakes, refusal.In(refusal.Controllers, fmt.Errorf(
					"the screen of the command %s edits a file below %q, and no parameter with format: directory has this name, the names are %s",
					c.Name, directory, list(sortedKeys(declared)),
				)))
			}
		}
	}

	return errors.Join(mistakes...)
}

func defaultOf(key Key) configgen.Key {
	text, _ := key.Default.(string)

	return configgen.Key{Name: key.Key, Type: configgen.TypeString, Default: text}
}

func (p *planner) commandsReadingSettings(keys []configgen.Key) map[string][]string {
	readers := map[string][]string{}
	read := func(known []configgen.Key, wanted []string, commands ...string) {
		for _, name := range configgen.ClosureOfACommand(known, wanted) {
			for _, command := range commands {
				if !slices.Contains(readers[name], command) {
					readers[name] = append(readers[name], command)
				}
			}
		}
	}

	for _, c := range p.Commands {
		wanted := slices.Concat(c.Declared.Parameters, c.directoriesOfTheScreen())
		consumers := slices.Concat(c.Controllers, c.ControllersOfTheScreen())

		if c.IsServe {
			consumers = p.Controllers
		}

		for _, controller := range consumers {
			wanted = append(wanted, p.Spec.SettingsReadBy(controller.Controller, p.Functions, keys)...)
		}

		if p.Spec.Changes() && !c.IsServe && c.Language == nil {
			wanted = append(wanted, controllers.StateDir)
		}

		read(keys, wanted, c.Name)
	}

	for _, key := range p.Document.Keys {
		read(slices.Concat(keys, []configgen.Key{defaultOf(key)}), []string{key.Key}, key.Commands...)
	}

	return readers
}

func (p *planner) addFlags() error {
	if p.Merged.Tool == nil {
		return nil
	}

	formats := map[string]map[string]any{}
	for _, key := range p.Document.Keys {
		formats[key.Key] = key.Property

		if key.Format != "" {
			formats[key.Key] = map[string]any{"format": key.Format}
		}
	}

	for _, key := range p.Config.Config {
		if key.General && !key.HoldsRecords() {
			p.Flags = append(p.Flags, FlagOf(key, formats[key.Name]))
		}
	}

	for i, loader := range p.Config.Loaders() {
		c := &p.Commands[i]
		c.Loader = loader

		for _, name := range c.Declared.Arguments {
			at := slices.IndexFunc(loader.Config, func(k configgen.Key) bool { return k.Name == name })
			c.Arguments = append(c.Arguments, ArgumentOf(loader.Config[at]))
		}

		for _, key := range loader.Config {
			switch {
			case key.Argument && c.Language != nil:
				c.Arguments = append(c.Arguments, ArgumentOf(key))
			case !key.Argument && !key.General && !key.HoldsRecords():
				c.Flags = append(c.Flags, FlagOf(key, formats[key.Name]))
			}
		}

		if err := p.addInput(c); err != nil {
			return fmt.Errorf("wiring the command %q: %w", c.Name, err)
		}
	}

	return nil
}

func (p *planner) addInput(c *Command) error {
	if c.Shown.Calls == "" {
		return p.addInputOfTheScreen(c)
	}

	for _, key := range c.Loader.Config {
		if slices.Contains(c.Shown.Input, key.Name) {
			c.Input = append(c.Input, wire.ParameterOf(key, p.Merged.Tool.Tool.Parameters[key.Name]))
		}
	}

	if c.ReadsForce() {
		c.Input = append(c.Input, wire.Force())
	}

	_, method, err := p.Spec.Call(c.Shown.Calls)
	if err != nil {
		return err
	}

	if _, err := wire.Parameters(p.Spec, "", method.Input, c.Input); err != nil {
		return err
	}

	return p.addInputOfTheScreen(c)
}
