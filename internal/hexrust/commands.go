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
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"text/template"
	"unicode"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	directoryCall     = "directory("
	directoryTextCall = "directory_text("
)

type toolPlan struct {
	Cell     string
	About    string
	Flags    []flagPlan
	Commands []commandPlan
}

type commandPlan struct {
	Crate      string
	Binary     string
	Name       string
	About      string
	Fn         string
	Pascal     string
	ConfigType string
	Arguments  []flagPlan
	Flags      []flagPlan
	Secrets    []string

	HidesWrongWords bool
	InjectVariable  string

	Ports       []portPlan
	Controllers []controllerPlan
	Input       string
	Warns       bool
	Changes     string
	Preview     bool
	Serve       bool
	Server      string
	Lints       bool
	Formatting  *cellmanifest.Formatting
	Formatters  []formatView
}

type flagPlan struct {
	Key      string
	Name     string
	Value    string
	Switch   bool
	Required bool
	Repeats  bool
	Secret   bool
	Help     string
}

func (c commandPlan) Controller() controllerPlan { return c.Controllers[0] }

func (c commandPlan) ReadsConfig() bool {
	return c.Serve || c.Server != "" || c.Warns || len(c.Ports)+len(c.Secrets) > 0 || strings.Contains(c.Input, "config.") || c.Controller().Settings != nil
}

func (c commandPlan) Injects() bool { return holdsInjected(c.Ports) }

func (c commandPlan) Asks() bool { return c.Changes != "" && !c.Preview }

func (t toolPlan) Asks() bool { return slices.ContainsFunc(t.Commands, commandPlan.Asks) }

func (t toolPlan) Formats() bool {
	return slices.ContainsFunc(t.Commands, func(c commandPlan) bool { return c.Formatting != nil })
}

func (p plan) HidesWrongWords() bool {
	return slices.ContainsFunc(p.Keys, func(k specKey) bool { return k.Secret || k.Property["x-secret"] == true })
}

func (t toolPlan) TakesArguments() bool {
	return slices.ContainsFunc(t.Commands, func(c commandPlan) bool { return len(c.Arguments) > 0 })
}

func (p plan) Async() bool {
	return len(p.Drivers) > 0 || p.Tool != nil && slices.ContainsFunc(p.Tool.Commands, func(c commandPlan) bool { return len(c.Ports) > 0 })
}

func (p plan) cratesOfMain() []string {
	if p.Async() {
		return []string{"anyhow", "tokio"}
	}

	return []string{"anyhow"}
}

func (t toolPlan) ReadsDirectoryText() bool {
	return slices.ContainsFunc(t.Commands, func(c commandPlan) bool { return strings.Contains(c.Input, directoryTextCall) })
}

func (t toolPlan) ReadsDirectory() bool {
	return t.ReadsDirectoryText() || slices.ContainsFunc(t.Commands, func(c commandPlan) bool {
		return c.Warns || slices.ContainsFunc(c.Controllers, controllerPlan.ReadsDirectory)
	})
}

func (p plan) mainTemplate() string {
	if p.Tool == nil {
		return "main"
	}

	return "tool_main"
}

func (p plan) commandNames() []string {
	if p.Tool == nil {
		return nil
	}

	names := make([]string, 0, len(p.Tool.Commands))
	for _, c := range p.Tool.Commands {
		names = append(names, c.Name)
	}

	return names
}

func (p plan) parameterProperty(key specKey) map[string]any {
	property := p.withItsVariable(key.Key, key.Property)

	if len(key.Commands) > 0 {
		property["x-commands"] = key.Commands
	}

	if key.General {
		property["x-general"] = true
	}

	if len(key.ArgumentOf) > 0 {
		property["x-argument-of"] = key.ArgumentOf
	}

	return property
}

func shownBy(tool cellmanifest.Tool, declared cellmanifest.Command) cellmanifest.Command {
	if declared.Preview == "" {
		return declared
	}

	shown, _ := tool.Command(declared.Preview)

	return shown
}

func planTool(p *plan, w *writer, wiring program.Wiring) error {
	tool := w.merged.Tool.Tool

	if tool.Name != p.Binary {
		return refusal.At(fmt.Errorf(
			"wiring the commands: the cell %q names the program %q and the wiring names the binary %q, give both one name",
			w.merged.Tool.Cell, tool.Name, p.Binary), "binary")
	}

	p.Tool = &toolPlan{Cell: w.merged.Tool.Cell, About: tool.Description}

	for i := range p.Keys {
		p.Keys[i].Commands = []string{program.ServeCommand}
	}

	imports := map[string]bool{}

	for _, name := range p.Imports {
		imports[name] = true
	}

	mistakes := []error{}

	for _, declared := range tool.Commands {
		c, err := planCommand(p, w, declared, wiring, imports)
		if err != nil {
			mistakes = append(mistakes, fmt.Errorf("wiring the command %q: %w", declared.Name, err))
		}

		p.Tool.Commands = append(p.Tool.Commands, c)
	}

	mistakes = append(mistakes, planLanguageServers(p, w, wiring, imports))

	if err := errors.Join(mistakes...); err != nil {
		return err
	}

	if len(p.Drivers) > 0 {
		p.Tool.Commands = append(p.Tool.Commands, commandPlan{
			Name: program.ServeCommand, Fn: "run_serve", Serve: true, About: "Start the servers",
		})
	}

	p.Imports = sortedKeys(imports)

	return nil
}

func planParameters(p *plan, w *writer) error {
	tool := w.merged.Tool.Tool

	keys, err := w.keys(*p)
	if err != nil {
		return err
	}

	for _, name := range sortedKeys(tool.Parameters) {
		reading, arguments := w.commandsOfServersReading(name, keys), []string{}

		for _, c := range tool.Commands {
			if slices.Contains(c.Parameters, name) {
				reading = append(reading, c.Name)
			}

			if slices.Contains(c.Arguments, name) {
				arguments = append(arguments, c.Name)
			}
		}

		p.Keys = append(p.Keys, specKey{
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

func configOf(p plan) (configgen.Binary, error) {
	spec, err := ConfigSpec(p)
	if err != nil {
		return configgen.Binary{}, err
	}

	binary, err := configgen.FromOpenAPI([]byte(spec), p.Binary)
	if err != nil {
		return configgen.Binary{}, refusal.InAnotherFile(fmt.Errorf("wiring the config: %w", err))
	}

	return binary, nil
}

func planCommand(p *plan, w *writer, declared cellmanifest.Command, wiring program.Wiring, imports map[string]bool) (commandPlan, error) {
	controller, method, err := w.spec.Call(shownBy(w.merged.Tool.Tool, declared).Calls)
	if err != nil {
		return commandPlan{}, err
	}

	c := commandPlan{
		Crate:   p.Crate,
		Binary:  p.Binary,
		Name:    declared.Name,
		About:   declared.Description,
		Fn:      "run_" + rustname.Snake(declared.Name),
		Pascal:  rustname.Pascal(declared.Name),
		Preview: declared.Preview != "",

		InjectVariable: p.InjectVariable(),

		Warns: w.spec.Changes(),

		Formatting: declared.Formatting,
		Formatters: formatsOf(w.merged),
	}

	if method.Changes {
		c.Changes = changesImplementation(controller.Name, method.Name)
	}

	err = planControllersOf(&c, p, w, map[string]bool{controller.Snake + "_controller": method.Changes}, wiring, imports)

	return c, err
}

func planControllersOf(c *commandPlan, p *plan, w *writer, changesOf map[string]bool, wiring program.Wiring, imports map[string]bool) error {
	own := plan{Crate: p.Crate, concrete: w.concrete, databases: w.databases}
	planControllers(&own, w, changesOf, imports)

	if err := planPorts(&own, w, wiring, imports); err != nil {
		return err
	}

	c.Controllers, c.Ports = own.Controllers, own.Ports

	for i := range c.Controllers {
		c.Controllers[i].IsPreview = c.Preview && slices.ContainsFunc(c.Controllers[i].Ports, w.isStore)
	}

	for _, key := range own.Keys {
		addCommandKey(p, key, c.Name)
	}

	return nil
}

func addCommandKey(p *plan, key specKey, command string) {
	for i := range p.Keys {
		if p.Keys[i].Key == key.Key && p.Keys[i].Owner == key.Owner {
			p.Keys[i].Commands = append(p.Keys[i].Commands, command)

			return
		}
	}

	key.Commands = []string{command}
	p.Keys = append(p.Keys, key)
}

func fillFromConfig(p *plan, w *writer) error {
	tool := w.merged.Tool.Tool

	binary, err := configOf(*p)
	if err != nil {
		return err
	}

	formats := map[string]map[string]any{}
	for _, key := range p.Keys {
		formats[key.Key] = key.Property

		if key.Format != "" {
			formats[key.Key] = map[string]any{"format": key.Format}
		}
	}

	for _, key := range binary.Config {
		if key.General && !key.HoldsRecords() {
			p.Tool.Flags = append(p.Tool.Flags, flagOf(key, formats[key.Name]))
		}
	}

	for i, loader := range binary.Loaders() {
		c := &p.Tool.Commands[i]
		c.ConfigType = strings.TrimSuffix(p.ConfigType, "Config") + rustname.Pascal(c.Name) + "Config"
		c.HidesWrongWords = p.HidesWrongWords()

		declared, _ := tool.Command(c.Name)

		for _, name := range declared.Arguments {
			at := slices.IndexFunc(loader.Config, func(k configgen.Key) bool { return k.Name == name })
			c.Arguments = append(c.Arguments, argumentOf(loader.Config[at]))
		}

		c.Secrets = secretsOf(loader.Config)

		for _, key := range loader.Config {
			if key.Argument && c.Server != "" {
				c.Arguments = append(c.Arguments, argumentOf(key))
			}

			if !key.Argument && !key.General && !key.HoldsRecords() {
				c.Flags = append(c.Flags, flagOf(key, formats[key.Name]))
			}
		}

		if c.Serve {
			p.Secrets = c.Secrets
		}

		if c.Serve {
			continue
		}

		if c.Server != "" {
			if c.Input, err = w.parametersOfServer(*c, loader.Config); err != nil {
				return err
			}

			continue
		}

		if c.Input, err = inputOf(p.Crate, shownBy(tool, declared), loader.Config, w); err != nil {
			return fmt.Errorf("wiring the command %q: %w", c.Name, err)
		}
	}

	return nil
}

func inputOf(crate string, command cellmanifest.Command, keys []configgen.Key, w *writer) (string, error) {
	_, method, err := w.spec.Call(command.Calls)
	if err != nil {
		return "", err
	}

	given := []wire.Parameter{}

	for _, key := range keys {
		if slices.Contains(command.Input, key.Name) {
			given = append(given, w.parameterOf(key))
		}
	}

	fields, err := wire.Parameters(w.spec, crate, method.Input, given)
	if err != nil || method.Input == "" {
		return "", err
	}

	t, _ := w.spec.Type(method.Input)

	return wire.Literal(crate+"::types::"+t.Snake+"::"+t.Name, fields), nil
}

func (w *writer) parameterOf(key configgen.Key) wire.Parameter {
	return wire.Parameter{Key: key, Directory: w.merged.Tool.Tool.Parameters[key.Name]["format"] == cellmanifest.FormatDirectory}
}

func (w *writer) keys(p plan) ([]configgen.Key, error) {
	all := controllers.Parameters{Properties: map[string]map[string]any{}, Required: slices.Clone(w.spec.Settings.Required)}

	for name, property := range w.spec.Settings.Properties {
		all.Properties[name] = property
	}

	if w.merged.Tool != nil {
		for name, property := range w.merged.Tool.Tool.Parameters {
			all.Properties[name] = property

			if property["default"] == nil {
				all.Required = append(all.Required, name)
			}
		}
	}

	for name, property := range all.Properties {
		all.Properties[name] = p.withItsVariable(name, property)
	}

	keys, err := all.Keys(p.Binary, "settings")

	return keys, refusal.InAnotherFile(err)
}

func planSettings(p *plan, w *writer) error {
	keys, err := w.keys(*p)
	if err != nil {
		return err
	}

	settingsOf := func(c controllers.Controller) []string { return w.spec.SettingsReadBy(c, w.functions, keys) }
	readers := map[string][]string{}
	used := []string{}

	for _, c := range w.spec.Controllers {
		used = append(used, settingsOf(c)...)
	}

	if w.spec.Changes() {
		used = append(used, controllers.StateDir)
	}

	if w.merged.Tool != nil {
		tool := w.merged.Tool.Tool
		used = append(used, sortedKeys(tool.Parameters)...)

		for _, c := range tool.Commands {
			controller, _, err := w.spec.Call(shownBy(tool, c).Calls)
			if err != nil {
				return fmt.Errorf("wiring the command %q: %w", c.Name, err)
			}

			wanted := slices.Concat(c.Parameters, settingsOf(controller))
			if w.spec.Changes() {
				wanted = append(wanted, controllers.StateDir)
			}

			for _, name := range configgen.ClosureOfACommand(keys, wanted) {
				readers[name] = append(readers[name], c.Name)
			}
		}

		for _, server := range languageServersOf(w.merged) {
			wanted := []string{}

			for _, call := range server.Calls {
				if controller, _, err := w.spec.Call(call); err == nil {
					wanted = append(wanted, settingsOf(controller)...)
				}
			}

			for _, name := range configgen.ClosureOfACommand(keys, wanted) {
				readers[name] = append(readers[name], server.Command, cellmanifest.CommandLint)
			}
		}

		served := []string{}

		for _, c := range w.spec.Controllers {
			if slices.ContainsFunc(p.Controllers, func(cp controllerPlan) bool { return cp.Trait == c.Name+"Controller" }) {
				served = append(served, settingsOf(c)...)
			}
		}

		for _, name := range configgen.ClosureOfACommand(keys, served) {
			readers[name] = append(readers[name], program.ServeCommand)
		}
	}

	for _, key := range p.Keys {
		text, _ := key.Default.(string)
		ofAnAdapter := configgen.Key{Name: key.Key, Type: configgen.TypeString, Default: text}
		used = append(used, ofAnAdapter.References()...)

		for _, name := range configgen.ClosureOfACommand(slices.Concat(keys, []configgen.Key{ofAnAdapter}), []string{key.Key}) {
			for _, command := range key.Commands {
				if !slices.Contains(readers[name], command) {
					readers[name] = append(readers[name], command)
				}
			}
		}
	}

	used = configgen.Closure(keys, used)
	locating := configgen.Closure(keys, []string{cellmanifest.ConfigFile})
	mayMissTheFile := !slices.ContainsFunc(locating, func(name string) bool { return slices.Contains(used, name) })
	mistakes := []error{}

	for _, name := range sortedKeys(w.spec.Settings.Properties) {
		locates := slices.Contains(locating, name)
		if !locates && !slices.Contains(used, name) {
			unused := fmt.Errorf("setting %q: no port and no default of another setting uses it", name)
			mistakes = append(mistakes, refusal.In(refusal.Controllers, unused, "settings", name))

			continue
		}

		property := w.spec.Settings.Properties[name]
		p.Keys = append(p.Keys, specKey{
			Key:      name,
			Owner:    fmt.Sprintf("setting %q", name),
			Required: property["default"] == nil,
			General:  w.merged.Tool != nil || locates && mayMissTheFile,
			Commands: readers[name],
			Property: property,
		})
	}

	return errors.Join(mistakes...)
}

func sortKeys(p *plan) error {
	sort.SliceStable(p.Keys, func(i, j int) bool { return p.Keys[i].Key < p.Keys[j].Key })

	return checkKeysSpelledOnce(p.Keys)
}

func flagOf(key configgen.Key, property map[string]any) flagPlan {
	value := map[configgen.Type]string{
		configgen.TypeInt:      "INTEGER",
		configgen.TypeBool:     "true|false",
		configgen.TypeDuration: "DURATION",
		configgen.TypeEnum:     strings.Join(key.Values, "|"),
		configgen.TypeMap:      "NAME=TEXT",
	}[key.Type]

	switch {
	case key.ConfigFile:
		value = "FILE"
	case cellmanifest.IsPath(property):
		value = strings.ToUpper(fmt.Sprint(property["format"]))
	case value == "":
		value = "TEXT"
	}

	return flagPlan{
		Name:   key.Flag,
		Value:  value,
		Switch: key.Type == configgen.TypeBool,
		Secret: key.Secret,
		Help:   helpOf(key, "[can be repeated]"),
	}
}

func argumentOf(key configgen.Key) flagPlan {
	values := ""

	switch key.Type {
	case configgen.TypeEnum:
		values = "[one of " + strings.Join(key.Values, ", ") + "]"
	case configgen.TypeMap:
		values = "[NAME=TEXT]"
	}

	return flagPlan{
		Key:      key.Name,
		Name:     key.Flag,
		Value:    strings.ToUpper(strings.ReplaceAll(key.Flag, "-", "_")),
		Required: key.Required,
		Repeats:  repeats(key),
		Secret:   key.Secret,
		Help:     helpOf(key, values),
	}
}

func repeats(key configgen.Key) bool {
	return key.Type == configgen.TypeList || key.Type == configgen.TypeMap
}

func helpOf(key configgen.Key, howToRepeat string, more ...string) string {
	help := []string{key.Doc}

	if repeats(key) {
		help = append(help, howToRepeat)
	}

	help = append(help, more...)
	help = append(help, "[env: "+key.Env+"]", originOf(key))

	return withoutControls(strings.Join(slices.DeleteFunc(help, func(part string) bool { return part == "" }), " "))
}

func originOf(key configgen.Key) string {
	text := key.Default

	switch {
	case key.Required && key.General:
		return "[required by some commands]"
	case key.Required:
		return "[required]"
	case key.RequiredWhen != nil:
		return "[required when " + key.RequiredWhen.Key + " is " + key.RequiredWhen.Equals + "]"
	case key.Type == configgen.TypeList:
		text = strings.Join(key.DefaultList, ",")
	case key.Type == configgen.TypeMap:
		entries := []string{}
		for _, name := range sortedKeys(key.DefaultMap) {
			entries = append(entries, name+"="+key.DefaultMap[name])
		}

		text = strings.Join(entries, ",")
	}

	if text == "" {
		return ""
	}

	return "[default: " + text + "]"
}

func withoutControls(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}

		return r
	}, text)
}

var _ = template.Must(templates.Funcs(template.FuncMap{"text": configgen.Quote}).Parse(`
{{- define "tool_main" -}}
{{ .Header }}
{{ lints "main" }}

use std::sync::Arc;

use anyhow::{bail, Context};

use {{ .Crate }}::driver::{{ .Tool.Cell }} as tool;
use {{ .Crate }}::driver::{{ .Tool.Cell }}::program::{ {{- if .Tool.TakesArguments }}Argument, {{ end }}Command, Flag, Program};
{{- range .Imports }}
use {{ . }};
{{- end }}

static PROGRAM: Program = Program {
    name: {{ text .Binary }},
    version: env!("CARGO_PKG_VERSION"),
    about: {{ text .Tool.About }},
    flags: &[
{{- range .Tool.Flags }}
{{- template "flag" . }}
{{- end }}
    ],
    commands: &[
{{- range .Tool.Commands }}
        Command {
            name: {{ text .Name }},
            about: {{ text .About }},
            arguments: &[
{{- range .Arguments }}
                Argument {
                    name: {{ text .Name }},
                    value: {{ text .Value }},
                    required: {{ .Required }},
                    repeats: {{ .Repeats }},
                    secret: {{ .Secret }},
                    help: {{ text .Help }},
                },
{{- end }}
            ],
            flags: &[
{{- range .Flags }}
{{- template "flag" . }}
{{- end }}
            ],
            asks: {{ .Asks }},
{{- if $.Tool.Formats }}
{{- if .Formatting }}
            formats: &[{{ range $i, $format := .Formatting.Formats }}{{ if $i }}, {{ end }}{{ text $format }}{{ end }}],
            format: {{ text .Formatting.Default }},
{{- else }}
            formats: &[],
            format: "",
{{- end }}
{{- end }}
        },
{{- end }}
    ],
};

{{ if .Async }}{{ template "runtime" . }}{{ else }}fn main(){{ end }} {
    let called = match tool::command_line::read(&PROGRAM, std::env::args_os().skip(1).collect()) {
        Ok(called) => called,
        Err(code) => std::process::exit(code),
    };

{{ if .HidesSecrets }}    let mut secrets = {{ .Crate }}::controller::HiddenSecrets::default();
{{ end }}    let ended = run(&called.command, &called.arguments{{ if .Tool.Asks }}, called.force{{ end }}{{ if .Tool.Formats }}, &called.format{{ end }}{{ if .HidesSecrets }}, &mut secrets{{ end }}){{ if .Drivers }}.await{{ end }};
    let code = ended.unwrap_or_else(|error| {
        eprintln!("{{ .Binary }}: {}", {{ if .HidesSecrets }}secrets.in_error{{ else }}error_chain{{ end }}(&*error));
        1
    });

    std::process::exit(code);
}
{{ if not .HidesSecrets }}{{ template "error_chain" }}{{ end }}{{ if .Drivers }}{{ template "stop" . }}{{ end }}{{ if .Tool.ReadsDirectory }}{{ template "directory" }}{{ end }}{{ if .HasTargets }}{{ template "runs_only_on" }}{{ end }}
{{- if .Tool.ReadsDirectoryText }}
fn directory_text(parameter: &str, path: &str) -> anyhow::Result<String> {
    directory(parameter, path)?
        .into_os_string()
        .into_string()
        .map_err(|_| anyhow::anyhow!("reading the parameter {parameter}: the path of the directory is not valid UTF-8"))
}
{{ end }}
{{ if .Drivers }}async {{ end }}fn run(command: &str, arguments: &[String]{{ if .Tool.Asks }}, force: bool{{ end }}{{ if .Tool.Formats }}, format: &str{{ end }}{{ if .HidesSecrets }}, secrets: &mut {{ .Crate }}::controller::HiddenSecrets{{ end }}) -> anyhow::Result<i32> {
    match command {
{{- range .Tool.Commands }}
        {{ text .Name }} => {{ .Fn }}(arguments{{ if .Asks }}, force{{ end }}{{ if .Formatting }}, format{{ end }}{{ if .Secrets }}, secrets{{ end }}){{ if .Serve }}.await{{ end }},
{{- end }}
        other => bail!("running {other:?}: {{ .Binary }} has no such command"),
    }
}
{{ $plan := . }}
{{- range .Tool.Commands }}
{{ if .Serve }}async {{ end }}fn {{ .Fn }}(arguments: &[String]{{ if .Asks }}, force: bool{{ end }}{{ if .Formatting }}, format: &str{{ end }}{{ if .Secrets }}, secrets: &mut {{ $plan.Crate }}::controller::HiddenSecrets{{ end }}) -> anyhow::Result<i32> {
    {{ if .ReadsConfig }}let config = {{ end }}{{ $plan.Crate }}::config::{{ .ConfigType }}::load(arguments).context("loading the configuration")?;
{{- if .Secrets }}
    *secrets = {{ $plan.Crate }}::controller::HiddenSecrets::new(vec![{{ template "secrets" .Secrets }}]);
{{- end }}
{{ if .Serve }}
{{- template "health" $plan }}
{{- template "ports" $plan }}
{{- template "controllers" $plan }}
{{- template "serve" $plan }}
    Ok(0)
{{- else }}
{{- template "ports" . }}
{{- if .Injects }}
    if injection.is_some() {
        if let Some(wish) = std::env::var_os({{ .Crate }}::types::injection::VARIABLE) {
            let wish = {{ .Crate }}::types::injection::wish_of(&wish.to_string_lossy())
                .context("reading the variable FORGE_INJECTION")?;
            {{ .Crate }}::types::injection::keep(Some(wish));
        }
    }
{{ end }}
{{- template "controllers" . }}
{{- if .Server }}{{ template "language_server" . }}{{ else }}{{ template "command" . }}{{ end }}
{{- end }}
}
{{ end }}
{{- end -}}

{{- define "flag" }}
        Flag {
            name: {{ text .Name }},
            value: {{ text .Value }},
            switch: {{ .Switch }},
            secret: {{ .Secret }},
            help: {{ text .Help }},
        },
{{- end -}}

{{- define "screen" }}tool::screen::Screen::new({{ if .Secrets }}Some(secrets.texts()){{ else }}None{{ end }}){{ end -}}

{{- define "command" }}
{{- if .Warns }}
    let run = Arc::new({{ .Crate }}::adapter::run_system::RunSystem::new(directory("stateDir", &config.state_dir)?));
    let state = Arc::new({{ .Crate }}::controller::changes_run::StateControllerImpl::new(run{{ if .Changes }}.clone(){{ end }}));
{{ end }}
    let screen = {{ template "screen" . }};
{{- if .Input }}
    let input = {{ .Input }};
{{- end }}
{{ if .Changes }}
    let changes = Arc::new({{ .Crate }}::controller::{{ .Changes }}::new({{ .Controller.Var }}, run, {{ .Controller.Settings.Var }}));

    tool::changes::ChangesDriver::new(changes, state, screen)
        .{{ if .Preview }}preview{{ else }}perform{{ end }}(&{{ if .Input }}input{{ else }}(){{ end }}{{ if not .Preview }}, force{{ end }})?;

    Ok(0)
{{- else if .Formatting }}
    let formatting = Arc::new({{ .Crate }}::controller::FormattingControllerImpl::new({{ .Crate }}::controller::FormattingControllerPorts {
{{- $crate := .Crate }}
{{- $columns := .Formatting.Columns }}
{{- $name := .Formatting.ColumnOfTheName }}
{{- range .Formatters }}
{{- if and $columns .HasColumns }}
        {{ .Name }}: Arc::new({{ $crate }}::adapter::{{ .Name }}_formatter::{{ .Variant }}Formatter::new(vec![
{{- range $columns }}
            {{ $crate }}::adapter::table_formatter::Column {
                title: {{ text .Name }},
                place: &[{{ range $i, $name := .Place }}{{ if $i }}, {{ end }}{{ text $name }}{{ end }}],
            },
{{- end }}
        ])),
{{- else if .HasAPlace }}
        {{ .Name }}: Arc::new({{ $crate }}::adapter::{{ .Name }}_formatter::{{ .Variant }}Formatter::new(&[{{ range $i, $part := $name.Place }}{{ if $i }}, {{ end }}{{ text $part }}{{ end }}])),
{{- else }}
        {{ .Name }}: Arc::new({{ $crate }}::adapter::{{ .Name }}_formatter::{{ .Variant }}Formatter{{ if .HasColumns }}::default(){{ end }}),
{{- end }}
{{- end }}
    }));
    let format = format.parse().map_err(anyhow::Error::msg).context("reading the flag --output")?;

    Ok(tool::{{ .Pascal }}Driver::new({{ .Controller.Var }}, {{ if .Warns }}state, {{ end }}formatting, screen).run({{ if .Input }}input, {{ end }}format)?)
{{- else }}
    Ok(tool::{{ .Pascal }}Driver::new({{ .Controller.Var }}, {{ if .Warns }}state, {{ end }}screen).run({{ if .Input }}input{{ end }})?)
{{- end }}
{{- end -}}
`))
