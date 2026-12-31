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
	"cmp"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

type mainView struct {
	Header       string
	Binary       string
	Version      string
	About        string
	Types        string
	Imports      []string
	Flags        []program.Flag
	Commands     []mainCommand
	Server       *mainServer
	HasTools     bool
	HasChanges   bool
	ReadsAnyPath bool

	HasAHandwrittenMain bool
}

type mainCommand struct {
	Name        string
	About       string
	Pascal      string
	Loader      string
	Arguments   []program.Flag
	Flags       []program.Flag
	Force       string
	ReadsForce  bool
	IsPreview   bool
	Changes     string
	InputType   string
	Input       []assignment
	File        string
	Asks        bool
	Secrets     []string
	Ports       []mainPort
	Controller  mainController
	Tool        string
	ReadsConfig bool
	Injection   *mainInjection
	Formatting  *cellmanifest.Formatting
	Formatters  []assignment

	TakesEveryWord bool
}

type mainPort struct {
	Name     string
	Var      string
	Type     string
	Key      string
	Unknown  string
	Adapters []mainAdapter
	Names    string
	Injected string

	ReadsSetting bool

	BuiltBefore []mainController
}

type mainAdapter struct {
	Name    string
	Package string
	New     string
	Fields  []assignment
	Needs   []string

	TimeLimit *assignment

	MaxConcurrentCalls *numberLimit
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

func (w *writer) addMain(p program.Plan, version string, tool cellmanifest.Tool) error {
	view := mainView{
		Header: header, Binary: w.binary, Version: version, About: p.About, Types: w.typesPackage(),
		Flags: p.Flags, HasChanges: w.spec.Changes(), HasAHandwrittenMain: w.hasAHandwrittenMain,
	}

	imports := map[string]bool{w.packageOf(logsPlace): true}
	if tool.Name != "" {
		imports[w.packageOf("internal/driver/clidriver")] = true
	}

	for _, planned := range p.Commands {
		if planned.IsServe {
			continue
		}

		command, err := w.commandOf(planned, tool, imports)
		if err != nil {
			return fmt.Errorf("wiring the command %q: %w", planned.Name, err)
		}

		view.HasTools = view.HasTools || command.Tool != ""
		view.Commands = append(view.Commands, command)
	}

	if view.HasTools {
		if err := w.addJSONValues(); err != nil {
			return err
		}
	}

	if view.HasChanges {
		imports[w.packageOf(changesPlace)], imports[w.packageOf(runPlace)] = true, true
	}

	if len(p.Drivers) > 0 {
		server, err := w.serverOf(p, tool, imports)
		if err != nil {
			return err
		}

		view.Server = server
	}

	view.Imports = slices.Sorted(maps.Keys(imports))
	view.ReadsAnyPath = view.HasChanges || slices.ContainsFunc(view.Commands, mainCommand.readsAPath) || view.Server != nil && view.Server.readsAPath()

	name := "main.go.tmpl"
	if tool.Name == "" {
		if view.HasAHandwrittenMain {
			return errNoCommandForAHandwrittenMain("no command")
		}

		name = "server_main.go.tmpl"
	}

	return w.render(path.Join("cmd", w.binary, filePrefix+"main.go"), name, view)
}

func errNoCommandForAHandwrittenMain(held string) error {
	return fmt.Errorf("main: handwritten needs a program with commands, and this program has %s", held)
}

const userAdapter = "internal/adapter/useradapter"

func (w *writer) addFileOfTheUser() error {
	if !w.tool.ReadsAFile() {
		return nil
	}

	view := map[string]string{"Header": header, "Texts": w.packageOf("internal/util/texts")}

	return w.render(path.Join(userAdapter, filePrefix+"file_of_the_user.go"), "file_of_the_user.go.tmpl", view)
}

func (a assignment) isAPath() bool { return strings.HasPrefix(a.Value, "paths.") }

func (p mainPort) readsAPath() bool {
	return slices.ContainsFunc(p.Adapters, func(a mainAdapter) bool { return slices.ContainsFunc(a.Fields, assignment.isAPath) }) ||
		slices.ContainsFunc(p.BuiltBefore, mainController.readsAPath)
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

func (w *writer) commandOf(planned program.Command, tool cellmanifest.Tool, imports map[string]bool) (mainCommand, error) {
	controller, method, err := w.spec.Call(planned.Shown.Calls)
	if err != nil {
		return mainCommand{}, err
	}

	name, keys := planned.Name, planned.Loader.Fields()
	c := mainCommand{
		Name: name, About: planned.About, Pascal: goname.Exported(name),
		Loader:    "Load" + goname.Exported(w.binary) + goname.Exported(name) + "Config",
		Arguments: planned.Arguments, Flags: planned.Flags, Force: planned.HelpOfForce(), ReadsForce: planned.ReadsForce(), IsPreview: planned.IsPreview(),
		InputType:  "struct{}",
		Asks:       planned.Asks(),
		Formatting: planned.Declared.Formatting, Formatters: w.formattersOf(planned.Declared.Formatting, imports),

		TakesEveryWord: planned.Declared.DisableFlagParsing,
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
		c.Input = w.inputOf(planned, method.Input)
	}

	for _, p := range planned.Input {
		if p.File {
			c.File = "config." + goname.Exported(p.Name)
			imports[w.packageOf(userAdapter)] = true
		}
	}

	if err := refuseListsOfObjects(keys); err != nil {
		return mainCommand{}, err
	}

	c.Secrets, c.Injection = secretsOf(keys), w.injectionOf(keys, true, imports)
	if len(c.Secrets) > 0 {
		imports[w.packageOf("internal/util/texts")] = true
	}

	for _, port := range planned.Ports {
		c.Ports = append(c.Ports, w.mainPortOf(port, imports))
	}

	c.Controller = w.mainControllerOf(controller, tool, imports)
	c.Controller.NeedsSettings = c.Controller.Reads || c.Changes != ""
	c.Controller.IsPreview = c.IsPreview && slices.ContainsFunc(controller.Ports, w.isStore)
	w.importRunsOf(c.Controller, imports)

	readsAParameter := slices.ContainsFunc(planned.Input, func(p wire.Parameter) bool { return !p.IsForce() })
	c.ReadsConfig = readsAParameter || len(c.Secrets)+len(c.Ports) > 0 || c.Controller.NeedsSettings || w.spec.Changes()

	return c, nil
}

func valueOfAPath(key, format string) string {
	if format == cellmanifest.FormatDirectory {
		return "paths.directory(" + configgen.Quote(key) + ", config." + goname.Exported(key) + ")"
	}

	return "config." + goname.Exported(key)
}

func (w *writer) inputOf(planned program.Command, input string) []assignment {
	t, _ := w.spec.Type(input)
	assignments := []assignment{}

	for _, key := range planned.Input {
		field, format := t.Fields[slices.IndexFunc(t.Fields, key.Fills)], ""
		if key.Directory {
			format = cellmanifest.FormatDirectory
		}

		value := valueOfAPath(key.Name, format)

		switch {
		case key.IsForce():
			value = "isForced"
		case key.File:
			value = w.typesPackage() + "." + field.Shape.Type + "{Path: path, Content: content}"
		case key.Type == configgen.TypeEnum:
			value = w.typesPackage() + "." + field.Shape.Type + "(" + value + ")"
		case key.Type == configgen.TypeInt:
			value = "int64(" + value + ")"
		case key.Type == configgen.TypeDuration:
			value += ".Milliseconds()"
		}

		assignments = append(assignments, assignment{Name: goname.Exported(field.Name), Value: value})
	}

	return assignments
}

func (w *writer) mainPortOf(planned program.Port, imports map[string]bool) mainPort {
	name := planned.Trait
	port := mainPort{
		Name: name, Var: goname.Unexported(name) + "Port", Type: w.givenType(name), ReadsSetting: planned.ReadsSetting,
		Key: goname.Exported(planned.Key), Unknown: planned.Unknown, Names: planned.Names,
	}
	imports[w.packageOf(w.placeOfPort(name))] = true

	for _, called := range planned.BuiltBefore {
		c := w.mainControllerOf(called.Controller, w.tool, imports)
		w.importRunsOf(c, imports)
		port.BuiltBefore = append(port.BuiltBefore, c)
	}

	if slices.Contains(w.namesOfInjectedPorts(), name) {
		port.Injected = w.packageOfPort(name) + ".New" + name + "Injected"
	}

	for _, declared := range planned.Adapters {
		built := w.built[declared.Name]
		adapter := mainAdapter{Name: declared.Word, Package: built.Package, New: built.New}

		for _, field := range slices.Sorted(maps.Keys(built.Config)) {
			key := declared.KeyOf(field)

			value := valueOfAPath(key, built.Config[field].Format)
			if built.Config[field].Type == cellmanifest.FieldTypeInteger {
				value = "int64(" + value + ")"
			}

			if built.Config[field].Wiring == cellmanifest.TimeLimitKey {
				adapter.TimeLimit = &assignment{Name: key, Value: value}
			}

			if built.Config[field].Wiring == cellmanifest.MaxConcurrentCallsKey {
				if declared.Policy.MaxConcurrentCalls == nil {
					continue
				}

				adapter.MaxConcurrentCalls = limitNamed(key)

				if declared.HasAnOptionalLimit() {
					value = "new(" + value + ")"
				}
			}

			adapter.Fields = append(adapter.Fields, assignment{Name: built.Fields[field], Value: value})
		}

		adapter.Fields = append(adapter.Fields, built.Constants...)

		if declared.Database != "" {
			adapter.Needs = append(adapter.Needs, databases[declared.Database].Var)
		}

		for _, needed := range built.Needs {
			adapter.Needs = append(adapter.Needs, goname.Unexported(needed)+"Port."+cmp.Or(goname.Exported(declared.Rpc), "Publish"))
		}

		if declared.Calls != "" {
			controller, method, _ := w.spec.Call(declared.Calls)
			adapter.Needs = append(adapter.Needs, controllerVar(controller.Name)+"."+goname.Exported(method.Name))
		}

		port.Adapters = append(port.Adapters, adapter)
	}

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
