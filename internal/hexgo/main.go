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

package hexgo

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

type mainView struct {
	Header       string
	Binary       string
	Version      string
	About        string
	Types        string
	Imports      []string
	Flags        []hexrust.ProgramFlag
	Commands     []mainCommand
	Server       *mainServer
	HasTools     bool
	HasChanges   bool
	ReadsAnyPath bool
}

type mainCommand struct {
	Name        string
	About       string
	Pascal      string
	Loader      string
	Arguments   []hexrust.ProgramFlag
	Flags       []hexrust.ProgramFlag
	Asks        bool
	IsPreview   bool
	Changes     string
	InputType   string
	Input       []assignment
	Secrets     []string
	Ports       []mainPort
	Controller  mainController
	Tool        string
	ReadsConfig bool
	Injection   *mainInjection
	Formatting  *cellmanifest.Formatting
	Formatters  []assignment
}

type mainPort struct {
	Name     string
	Var      string
	Type     string
	Key      string
	Adapters []mainAdapter
	Names    string
	Injected string
}

type mainAdapter struct {
	Name    string
	Package string
	New     string
	Fields  []assignment
	Needs   []string

	TimeLimit *assignment
}

type mainController struct {
	Name     string
	Var      string
	Package  string
	Ports    []assignment
	Settings []assignment
	Reads    bool

	NeedsSettings bool
	IsPreview     bool
	SettingsVar   string
}

type assignment struct {
	Name  string
	Value string
}

func (w *writer) addMain(program hexrust.Program, version string, tool cellmanifest.Tool) error {
	view := mainView{
		Header: header, Binary: w.binary, Version: version, About: program.About, Types: w.typesPackage(),
		Flags: program.Flags, HasChanges: w.spec.Changes(),
	}

	imports := map[string]bool{}
	if tool.Name != "" {
		imports[w.packageOf("internal/driver/clidriver")] = true
	}

	for _, planned := range program.Commands {
		command, err := w.commandOf(planned, tool, imports)
		if err != nil {
			return fmt.Errorf("wiring the command %q: %w", planned.Declared.Name, err)
		}

		view.HasTools = view.HasTools || command.Tool != ""
		view.Commands = append(view.Commands, command)
	}

	if view.HasChanges {
		imports[w.packageOf(changesPlace)], imports[w.packageOf(runPlace)] = true, true
	}

	if len(w.drivers) > 0 {
		server, err := w.serverOf(*program.Server, tool, imports)
		if err != nil {
			return err
		}

		view.Server = server
	}

	view.Imports = slices.Sorted(maps.Keys(imports))
	view.ReadsAnyPath = view.HasChanges || slices.ContainsFunc(view.Commands, mainCommand.readsAPath) || view.Server != nil && view.Server.readsAPath()

	name := "main.go.tmpl"
	if tool.Name == "" {
		name = "server_main.go.tmpl"
	}

	return w.render(path.Join("cmd", w.binary, filePrefix+"main.go"), name, view)
}

func (a assignment) isAPath() bool { return strings.HasPrefix(a.Value, "paths.") }

func (p mainPort) readsAPath() bool {
	return slices.ContainsFunc(p.Adapters, func(a mainAdapter) bool { return slices.ContainsFunc(a.Fields, assignment.isAPath) })
}

func (c mainController) readsAPath() bool { return slices.ContainsFunc(c.Settings, assignment.isAPath) }

func (c mainCommand) readsAPath() bool {
	return slices.ContainsFunc(c.Input, assignment.isAPath) || c.Controller.readsAPath() || slices.ContainsFunc(c.Ports, mainPort.readsAPath)
}

func refuseListsOfObjects(keys []configgen.Key) error {
	for _, key := range keys {
		if key.HoldsRecords() {
			return fmt.Errorf("the parameter %s is a list of objects, which only a Rust program supports", key.Name)
		}
	}

	return nil
}

func secretsOf(keys []configgen.Key) []string {
	secrets := []string{}

	for _, key := range keys {
		if key.Secret {
			secrets = append(secrets, "config."+goname.Exported(key.Name))
		}
	}

	return secrets
}

func (w *writer) importRunsOf(c mainController, imports map[string]bool) {
	if c.NeedsSettings {
		imports[w.packageOf(runTypes)] = true
	}

	if c.Reads {
		imports[w.packageOf(runPlace)] = true
	}
}

func (w *writer) commandOf(planned hexrust.ProgramCommand, tool cellmanifest.Tool, imports map[string]bool) (mainCommand, error) {
	controller, method, err := w.spec.Call(planned.Shown.Calls)
	if err != nil {
		return mainCommand{}, err
	}

	name := planned.Declared.Name
	c := mainCommand{
		Name: name, About: planned.Declared.Description, Pascal: goname.Exported(name),
		Loader:    "Load" + goname.Exported(w.binary) + goname.Exported(name) + "Config",
		Arguments: planned.Arguments, Flags: planned.Flags, Asks: planned.Asks, IsPreview: planned.Declared.Preview != "",
		InputType:  "struct{}",
		Formatting: planned.Declared.Formatting, Formatters: w.formattersOf(planned.Declared.Formatting, imports),
	}

	if method.Changes {
		c.Changes = goname.Exported(method.Name)
	}

	if planned.Declared.MCP {
		c.Tool = name
	}

	if method.Input != "" {
		c.InputType = w.typesPackage() + "." + method.Input
		imports[w.packageOf(w.typesPlace())] = true
		c.Input = w.inputOf(planned, tool, method.Input)
	}

	if err := refuseListsOfObjects(planned.Keys); err != nil {
		return mainCommand{}, err
	}

	c.Secrets, c.Injection = secretsOf(planned.Keys), w.injectionOf(planned.Keys, true, imports)

	for _, port := range planned.Ports {
		c.Ports = append(c.Ports, w.mainPortOf(port, imports))
	}

	c.Controller = w.mainControllerOf(controller, tool, imports)
	c.Controller.NeedsSettings = c.Controller.Reads || c.Changes != ""
	c.Controller.IsPreview = c.IsPreview && slices.ContainsFunc(controller.Ports, w.isStore)
	w.importRunsOf(c.Controller, imports)

	c.ReadsConfig = len(c.Input)+len(c.Secrets)+len(c.Ports) > 0 || c.Controller.NeedsSettings || w.spec.Changes()

	return c, nil
}

func valueOfAPath(key, format string) string {
	if format == cellmanifest.FormatDirectory {
		return "paths.directory(" + configgen.Quote(key) + ", config." + goname.Exported(key) + ")"
	}

	return "config." + goname.Exported(key)
}

func (w *writer) inputOf(planned hexrust.ProgramCommand, tool cellmanifest.Tool, input string) []assignment {
	t, _ := w.spec.Type(input)
	assignments := []assignment{}

	for _, key := range planned.Keys {
		field, isField := t.Field(key.Name)
		if !isField || !slices.Contains(planned.Shown.Input, key.Name) {
			continue
		}

		value := valueOfAPath(key.Name, fmt.Sprint(tool.Parameters[key.Name]["format"]))

		switch key.Type {
		case configgen.TypeEnum:
			value = w.typesPackage() + "." + field.Shape.Type + "(" + value + ")"
		case configgen.TypeInt:
			value = "int64(" + value + ")"
		case configgen.TypeDuration:
			value += ".Milliseconds()"
		}

		assignments = append(assignments, assignment{Name: goname.Exported(field.Name), Value: value})
	}

	return assignments
}

func (w *writer) mainPortOf(name string, imports map[string]bool) mainPort {
	port := mainPort{Name: name, Var: goname.Unexported(name) + "Port", Type: w.givenType(name), Key: goname.Exported(program.ConfigKey(name))}
	imports[w.packageOf(w.placeOfPort(name))] = true
	names := []string{}

	if slices.Contains(w.namesOfInjectedPorts(), name) {
		port.Injected = w.packageOfPort(name) + ".New" + name + "Injected"
	}

	for _, declared := range w.adapters {
		if declared.Implements != name {
			continue
		}

		built := w.built[declared.Name]
		adapter := mainAdapter{Name: declared.Name, Package: built.Package, New: built.New}

		for _, field := range slices.Sorted(maps.Keys(built.Config)) {
			value := valueOfAPath(program.ConfigKey(declared.Name, field), built.Config[field].Format)
			if built.Config[field].Type == cellmanifest.FieldTypeInteger {
				value = "int64(" + value + ")"
			}

			if built.Config[field].Wiring == cellmanifest.TimeLimitKey {
				adapter.TimeLimit = &assignment{Name: program.ConfigKey(declared.Name, field), Value: value}
			}

			adapter.Fields = append(adapter.Fields, assignment{Name: built.Fields[field], Value: value})
		}

		adapter.Fields = append(adapter.Fields, built.Constants...)

		if built.Database != "" {
			adapter.Needs = append(adapter.Needs, built.Database)
		}

		for _, needed := range built.Needs {
			adapter.Needs = append(adapter.Needs, goname.Unexported(needed)+"Port.Publish")
		}

		port.Adapters = append(port.Adapters, adapter)
		names = append(names, declared.Name)
	}

	port.Names = strings.Join(names, ", ")

	return port
}

func controllerVar(name string) string { return goname.Unexported(name) + "Controller" }

func (w *writer) mainControllerOf(declared controllers.Controller, tool cellmanifest.Tool, imports map[string]bool) mainController {
	use := w.functions.Command(declared.Name)
	c := mainController{
		Name: declared.Name, Var: controllerVar(declared.Name), Package: controllerPackage(declared.Name),
		Reads: use.Reads, NeedsSettings: use.Reads, SettingsVar: goname.Unexported(declared.Name) + "Settings",
	}

	imports[w.packageOf(controllerPlace(declared.Name))] = true

	if use.Reads {
		c.Ports = append(c.Ports, assignment{Name: "Reads", Value: "runadapter.New" + declared.Name + "Reads(" + c.SettingsVar + ")"})
	}

	for _, port := range declared.Ports {
		c.Ports = append(c.Ports, assignment{Name: port, Value: goname.Unexported(port) + "Port"})
	}

	properties := w.spec.SettingsOf(w.binary, tool.Parameters).Properties
	names := slices.Sorted(maps.Keys(properties))
	fields := settingsFields(use, names)

	for _, field := range slices.Sorted(maps.Keys(fields)) {
		key := fields[field]
		c.Settings = append(c.Settings, assignment{Name: field, Value: valueOfAPath(key, fmt.Sprint(properties[key]["format"]))})
	}

	return c
}
