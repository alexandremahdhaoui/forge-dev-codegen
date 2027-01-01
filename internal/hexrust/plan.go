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

package hexrust

import (
	"maps"
	"math"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/observability"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type plan struct {
	program.Plan
	Header       string
	Crate        string
	Binary       string
	BinaryIdent  string
	ConfigType   string
	Ports        []portPlan
	Controllers  []controllerPlan
	Drivers      []driverPlan
	Imports      []string
	Secrets      []string
	BuildScripts []buildScriptPlan
	Tool         *toolPlan
}

func (p plan) HasTargets() bool {
	hasTarget := func(port portPlan) bool {
		return slices.ContainsFunc(port.Candidates, func(c candidatePlan) bool { return c.Target != "" })
	}

	return slices.ContainsFunc(p.Ports, hasTarget) ||
		p.Tool != nil && slices.ContainsFunc(p.Tool.withScreens(), func(c commandPlan) bool { return slices.ContainsFunc(c.Ports, hasTarget) })
}

type buildScriptPlan struct {
	Cell string
	Path string
	Fn   string
}

type portPlan struct {
	Trait      string
	Var        string
	ConfigVar  string
	Candidates []candidatePlan
	Names      string
	Unknown    string

	ReadsSetting bool
	Injected     bool
	IsStore      bool

	BuiltBefore []controllerPlan
}

type candidatePlan struct {
	Name       string
	Word       string
	Database   string
	New        string
	ConfigType string
	Target     string
	Fallible   bool
	Fields     []fieldPlan
	Ports      []string
	PortVars   []string
	Calls      *callPlan
}

type callPlan struct {
	Controller string
	Method     string
}

type controllersPlan struct {
	Crate       string
	Secrets     []string
	Controllers []controllerPlan
}

func controllersBefore(port portPlan, crate string, secrets []string) controllersPlan {
	return controllersPlan{Crate: crate, Secrets: secrets, Controllers: port.BuiltBefore}
}

func everyController(ports []portPlan, own []controllerPlan) []controllerPlan {
	every := slices.Clone(own)
	for _, port := range ports {
		every = append(every, port.BuiltBefore...)
	}

	return every
}

type fieldPlan struct {
	Name string
	Expr string
}

type controllerPlan struct {
	Trait     string
	Impl      string
	PortsType string
	Var       string
	Ports     []string
	PortVars  []string
	Settings  *settingsPlan
	IsPreview bool

	IsBuiltByAPort bool
}

type settingsPlan struct {
	Name        string
	Var         string
	Fields      []fieldPlan
	Reads       bool
	AnswersOnce bool
	Kept        bool
}

type driverPlan struct {
	program.Driver
	Var         string
	Type        string
	ConfigType  string
	Fields      []fieldPlan
	Controllers []string
}

func (p plan) AnswersRequests() bool {
	return slices.ContainsFunc(p.Drivers, func(d driverPlan) bool { return d.AnswersRequests() })
}

func holdsInjected(ports []portPlan) bool {
	return slices.ContainsFunc(ports, func(port portPlan) bool { return port.Injected })
}

func (p plan) Injects() bool { return holdsInjected(p.Ports) }

func (p plan) InjectVariable() string {
	return program.EnvName(p.Document.EnvPrefix, program.InjectErrorsKey)
}

func rustType(fieldType string) string {
	switch fieldType {
	case cellmanifest.FieldTypeInteger, cellmanifest.FieldTypeDuration:
		return "i64"
	case cellmanifest.FieldTypeBoolean:
		return "bool"
	default:
		return "String"
	}
}

func readExpr(key string, declared cellmanifest.ConfigField) string {
	switch {
	case declared.Wiring == cellmanifest.OpenRequestsKey || declared.Wiring == cellmanifest.MaxConcurrentCallsKey:
		return "u32::try_from(config." + key + ").ok().filter(|limit| *limit > 0).context(" +
			configgen.Quote("reading the parameter "+key+": the number is not from 1 to "+strconv.Itoa(math.MaxUint32)) + ")?"
	case declared.Wiring == cellmanifest.TimeLimitKey || declared.Wiring == cellmanifest.RequestTimeLimitKey:
		return "u64::try_from(config." + key + ").ok().filter(|limit| *limit > 0).map(std::time::Duration::from_millis).context(" +
			configgen.Quote("reading the parameter "+key+": the time is not above 0") + ")?"
	case declared.Format == cellmanifest.FormatDirectory:
		return "std::path::absolute(&config." + key + ").context(" + configgen.Quote("reading the parameter "+key) + ")?"
	case declared.Format != "":
		return "config." + key + ".clone().into()"
	case rustType(declared.Type) == "String":
		return "config." + key + ".clone()"
	default:
		return "config." + key
	}
}

func buildPlan(w *writer, wiring program.Wiring, opts Options, cells cells) (plan, error) {
	injected := []string{}
	for _, port := range w.injected {
		injected = append(injected, port.Trait)
	}

	planned, err := program.New(program.Input{
		Generator: Generator, Version: opts.Version, Description: opts.Description,
		Spec: w.spec, Functions: w.functions, Wiring: wiring, Merged: w.merged, Injected: injected,
		HasHandwrittenCells: len(cells.handwritten) > 0,
	})
	if err != nil {
		return plan{}, err
	}

	v := view{writer: w, crate: rustname.Snake(opts.Service), imports: map[string]bool{}}
	p := plan{
		Plan:         planned,
		Header:       header,
		Crate:        v.crate,
		Binary:       wiring.Binary,
		BinaryIdent:  rustname.Snake(wiring.Binary),
		ConfigType:   rustname.Pascal(opts.Service) + "Config",
		BuildScripts: buildScriptsOf(w.merged, cells),
		Controllers:  v.controllers(planned.Controllers),
		Ports:        v.ports(planned.Ports),
	}

	for _, driver := range planned.Drivers {
		p.Drivers = append(p.Drivers, v.driver(driver))
	}

	switch {
	case w.merged.Tool != nil:
		if p.Tool, err = v.tool(p); err != nil {
			return plan{}, err
		}

		if len(p.Drivers) > 0 {
			p.Secrets = secretsOf(planned.Server().Loader.Config)
		}
	case len(p.Drivers) > 0:
		p.Secrets = secretsOf(planned.Config.Config)
	}

	p.Imports = sortedKeys(v.imports)

	return p, nil
}

func buildScriptsOf(merged cellmanifest.Merged, cells cells) []buildScriptPlan {
	scripts := slices.Clone(merged.BuildScripts)
	sort.Slice(scripts, func(i, j int) bool { return scripts[i].Cell < scripts[j].Cell })

	planned := []buildScriptPlan{}

	for _, script := range scripts {
		planned = append(planned, buildScriptPlan{
			Cell: script.Cell,
			Path: path.Join("src", cells.placeOf[script.Cell], script.Path),
			Fn:   "build_" + rustname.Snake(script.Cell),
		})
	}

	return planned
}

type view struct {
	*writer
	crate   string
	imports map[string]bool
}

func (v view) driver(planned program.Driver) driverPlan {
	typePath := v.crate + "::" + planned.Module + "::" + planned.Type
	d := driverPlan{Driver: planned, Var: rustname.Snake(planned.Name) + "_driver", Type: typePath, ConfigType: typePath + "Config"}

	for _, field := range sortedKeys(planned.Config) {
		d.Fields = append(d.Fields, fieldPlan{Name: field, Expr: readExpr(program.ConfigKey(planned.Name, field), planned.Config[field])})
	}

	for _, trait := range planned.Controllers {
		d.Controllers = append(d.Controllers, rustname.Snake(trait))
	}

	return d
}

func (v view) controllers(planned []program.Controller) []controllerPlan {
	views := []controllerPlan{}
	for _, c := range planned {
		views = append(views, v.controller(c))
	}

	return views
}

func (v view) controller(planned program.Controller) controllerPlan {
	trait := planned.Trait()
	c := controllerPlan{Trait: trait, Impl: trait + "WithPorts", PortsType: trait + "Ports", Var: rustname.Snake(trait), Ports: planned.Ports, IsBuiltByAPort: planned.IsBuiltByAPort}

	for _, port := range planned.Ports {
		c.PortVars = append(c.PortVars, rustname.Snake(port))
	}

	if trait == authenticationController || trait == observability.Controller {
		c.Impl = trait + "Impl"
	} else if use := v.functions.Command(planned.Name); use.Reads || planned.Changes {
		c.Settings = v.settings(planned, use.Reads, use.Settings)
	}

	v.imports[v.crate+"::controller::{"+trait+", "+c.Impl+", "+c.PortsType+"}"] = true

	return c
}

func (v view) settings(planned program.Controller, reads bool, fields []string) *settingsPlan {
	settings := &settingsPlan{Name: planned.Name, Var: planned.Snake + "_settings", Reads: reads, Kept: planned.Changes}

	for _, field := range fields {
		name := settingNamed(field, v.spec.Settings)
		settings.Fields = append(settings.Fields, fieldPlan{Name: field, Expr: settingExpr(name, v.spec.Settings.Properties[name])})
	}

	if reads {
		v.imports[v.crate+"::adapter::"+planned.Snake+"_reads_system::"+planned.Name+"ReadsSystem"] = true
	}

	v.imports[v.crate+"::types::"+planned.Snake+"_ports::"+planned.Name+"Settings"] = true

	return settings
}

func settingNamed(field string, settings controllers.Parameters) string {
	names := sortedKeys(settings.Properties)

	return names[slices.IndexFunc(names, func(name string) bool { return rustname.Snake(name) == field })]
}

func settingExpr(name string, property map[string]any) string {
	field := "config." + rustname.RustIdent(name)

	if property["format"] == cellmanifest.FormatDirectory {
		return directoryCall + configgen.Quote(name) + ", &" + field + ")?"
	}

	return field + ".clone().into()"
}

func (c controllerPlan) ReadsDirectory() bool {
	return c.Settings != nil && slices.ContainsFunc(c.Settings.Fields, func(f fieldPlan) bool { return strings.HasPrefix(f.Expr, directoryCall) })
}

func (p plan) ReadsDirectory() bool {
	return slices.ContainsFunc(everyController(p.Ports, p.Controllers), controllerPlan.ReadsDirectory)
}

func (v view) ports(planned []program.Port) []portPlan {
	views := []portPlan{}
	for _, port := range planned {
		views = append(views, v.port(port))
	}

	return views
}

func (v view) port(planned program.Port) portPlan {
	port := portPlan{
		Trait: planned.Trait, Var: rustname.Snake(planned.Trait), ConfigVar: planned.Key, Names: planned.Names, Unknown: planned.Unknown,
		ReadsSetting: planned.ReadsSetting, Injected: planned.IsInjected, IsStore: v.isStore(planned.Trait),
		BuiltBefore: v.controllers(planned.BuiltBefore),
	}

	v.imports[v.crate+"::"+planned.Module+"::"+planned.Trait] = true

	for _, adapter := range planned.Adapters {
		candidate := v.candidate(adapter)
		if candidate.Database != "" {
			v.imports[v.crate+"::port::"+transactionModule+"::Transactional"] = true
		}

		port.Candidates = append(port.Candidates, candidate)
	}

	return port
}

func (v view) candidate(adapter program.Adapter) candidatePlan {
	c := candidatePlan{
		Name:       adapter.Name,
		Word:       adapter.Word,
		Database:   adapter.Database,
		New:        adapter.Type + "::new",
		ConfigType: adapter.Type + "Config",
		Fallible:   adapter.Fallible,
		Ports:      adapter.Ports,
	}

	for _, port := range adapter.Ports {
		c.PortVars = append(c.PortVars, rustname.Snake(port))
	}

	if adapter.Calls != "" {
		controller, method, _ := v.spec.Call(adapter.Calls)
		c.Calls = &callPlan{Controller: controller.Snake + "_controller", Method: method.Ident}
	}

	module := v.crate + "::" + adapter.Module

	if directory, isConcrete := v.concrete[adapter.Name]; isConcrete {
		c.New, c.ConfigType, c.Target = module+"::new", module+"::"+c.ConfigType, directory.Target
	} else {
		v.imports[module+"::{"+adapter.Type+", "+c.ConfigType+"}"] = true
	}

	for _, field := range sortedKeys(adapter.Config) {
		expr := readExpr(adapter.KeyOf(field), adapter.Config[field])
		if field == cellmanifest.MaxConcurrentCallsField && adapter.HasAnOptionalLimit() {
			expr = optionalExpr(expr, adapter.Policy.MaxConcurrentCalls != nil)
		}

		c.Fields = append(c.Fields, fieldPlan{Name: field, Expr: expr})
	}

	for _, field := range sortedKeys(adapter.Settings) {
		c.Fields = append(c.Fields, fieldPlan{Name: field, Expr: adapter.Settings[field]})
	}

	return c
}

func optionalExpr(expr string, isDeclared bool) string {
	if !isDeclared {
		return "None"
	}

	return "Some(" + expr + ")"
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
