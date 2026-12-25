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
}

type mainPort struct {
	Name     string
	Var      string
	Type     string
	Key      string
	Adapters []mainAdapter
	Names    string
}

type mainAdapter struct {
	Name    string
	Package string
	New     string
	Fields  []assignment
}

type mainController struct {
	Name     string
	Var      string
	Package  string
	Ports    []assignment
	Settings []assignment
	Reads    bool
}

type assignment struct {
	Name  string
	Value string
}

func (c mainCommand) NeedsSettings() bool { return c.Controller.Reads || c.Changes != "" }

func (w *writer) addMain(program hexrust.Program, version string, tool cellmanifest.Tool) error {
	view := mainView{
		Header: header, Binary: w.binary, Version: version, About: program.About, Types: w.typesPackage(),
		Flags: program.Flags, HasChanges: w.spec.Changes(),
	}

	imports := map[string]bool{w.packageOf("internal/driver/clidriver"): true}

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

	view.Imports = slices.Sorted(maps.Keys(imports))
	view.ReadsAnyPath = view.HasChanges || slices.ContainsFunc(view.Commands, mainCommand.readsAPath)

	return w.render(path.Join("cmd", w.binary, filePrefix+"main.go"), "main.go.tmpl", view)
}

func (c mainCommand) readsAPath() bool {
	isAPath := func(a assignment) bool { return strings.HasPrefix(a.Value, "paths.") }
	ofAnAdapter := func(a mainAdapter) bool { return slices.ContainsFunc(a.Fields, isAPath) }

	return slices.ContainsFunc(c.Input, isAPath) || slices.ContainsFunc(c.Controller.Settings, isAPath) ||
		slices.ContainsFunc(c.Ports, func(p mainPort) bool { return slices.ContainsFunc(p.Adapters, ofAnAdapter) })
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
		InputType: "struct{}",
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

	for _, key := range planned.Keys {
		if key.HoldsRecords() {
			return mainCommand{}, fmt.Errorf("the parameter %s is a list of objects, which only a Rust program supports", key.Name)
		}

		if key.Secret {
			c.Secrets = append(c.Secrets, "config."+goname.Exported(key.Name))
		}
	}

	for _, port := range planned.Ports {
		c.Ports = append(c.Ports, w.mainPortOf(port, imports))
	}

	c.Controller = w.mainControllerOf(controller, tool, imports)

	if c.NeedsSettings() {
		imports[w.packageOf(runTypes)] = true
	}

	if c.Controller.Reads {
		imports[w.packageOf(runPlace)] = true
	}

	c.ReadsConfig = len(c.Input)+len(c.Secrets)+len(c.Ports) > 0 || c.NeedsSettings() || w.spec.Changes()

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
	port := mainPort{Name: name, Var: goname.Unexported(name) + "Port", Type: adapterPackage(name) + "." + name, Key: goname.Exported(hexrust.ConfigKey(name))}
	imports[w.packageOf(adapterPlace(name))] = true
	names := []string{}

	for _, declared := range w.adapters {
		if declared.Implements != name {
			continue
		}

		built := w.built[declared.Name]
		adapter := mainAdapter{Name: declared.Name, Package: built.Package, New: built.New}

		for _, field := range slices.Sorted(maps.Keys(built.Config)) {
			value := valueOfAPath(hexrust.ConfigKey(declared.Name, field), built.Config[field].Format)
			if built.Config[field].Type == cellmanifest.FieldTypeInteger {
				value = "int64(" + value + ")"
			}

			adapter.Fields = append(adapter.Fields, assignment{Name: built.Fields[field], Value: value})
		}

		port.Adapters = append(port.Adapters, adapter)
		names = append(names, declared.Name)
	}

	port.Names = strings.Join(names, ", ")

	return port
}

func (w *writer) mainControllerOf(declared controllers.Controller, tool cellmanifest.Tool, imports map[string]bool) mainController {
	use := w.functions.Command(declared.Name)
	c := mainController{
		Name: declared.Name, Var: goname.Unexported(declared.Name) + "Controller", Package: controllerPackage(declared.Name), Reads: use.Reads,
	}

	imports[w.packageOf(controllerPlace(declared.Name))] = true

	if use.Reads {
		c.Ports = append(c.Ports, assignment{Name: "Reads", Value: "runadapter.New" + declared.Name + "Reads(settings)"})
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
