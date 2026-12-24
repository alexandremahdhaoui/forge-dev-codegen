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
	"fmt"
	"slices"
	"sort"
	"strings"
	"text/template"
	"unicode"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	serveCommand  = "serve"
	directoryCall = "directory("
)

type toolPlan struct {
	Cell       string
	About      string
	Properties map[string]map[string]any
	Commands   []commandPlan
	Changes    bool
}

type commandPlan struct {
	Crate       string
	Binary      string
	Name        string
	About       string
	Fn          string
	Snake       string
	Pascal      string
	ConfigType  string
	Arguments   []flagPlan
	Flags       []flagPlan
	Secrets     []string
	ReadsSecret bool
	Ports       []portPlan
	Foreign     []string
	Input       []fieldPlan
	Settings    []fieldPlan
	Reads       bool
	Changes     bool
	Preview     bool
	Warns       bool
	Serve       bool
}

type flagPlan struct {
	Name     string
	Value    string
	Switch   bool
	Required bool
	Repeats  bool
	Secret   bool
	Help     string
}

func (c commandPlan) ReadsConfig() bool {
	return c.Serve || c.Warns || len(c.Ports)+len(c.Input)+len(c.Settings)+len(c.Secrets) > 0
}

func (c commandPlan) Asks() bool { return c.Changes && !c.Preview }

func (t toolPlan) Asks() bool { return slices.ContainsFunc(t.Commands, commandPlan.Asks) }

func (c commandPlan) HidesWrongWords() bool { return c.ReadsSecret }

func (p plan) HidesWrongWords() bool {
	return p.Tool != nil && slices.ContainsFunc(p.Tool.Commands, func(c commandPlan) bool { return c.Serve && c.ReadsSecret })
}

func (t toolPlan) TakesArguments() bool {
	return slices.ContainsFunc(t.Commands, func(c commandPlan) bool { return len(c.Arguments) > 0 })
}

func (p plan) Async() bool {
	return len(p.Drivers) > 0 || slices.ContainsFunc(p.Tool.Commands, func(c commandPlan) bool { return len(c.Ports) > 0 })
}

func (t toolPlan) ReadsDirectory() bool {
	return t.Changes || slices.ContainsFunc(t.Commands, func(c commandPlan) bool {
		return slices.ContainsFunc(slices.Concat(c.Input, c.Settings), func(f fieldPlan) bool {
			return strings.HasPrefix(f.Expr, directoryCall)
		})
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

func parameterProperty(key specKey, binary string) map[string]any {
	property := cellmanifest.ConfigProperty(key.Property)

	if _, named := property["x-env"]; !named {
		property["x-env"] = EnvName(binary, key.Key)
	}

	if len(key.Commands) > 0 {
		property["x-commands"] = key.Commands
	}

	if len(key.ArgumentOf) > 0 {
		property["x-argument-of"] = key.ArgumentOf
	}

	return property
}

func planTool(p *plan, merged cellmanifest.Merged, wiring Wiring) error {
	tool := merged.Tool.Tool

	if tool.Name != p.Binary {
		return fmt.Errorf(
			"wiring the commands: the cell %q names the program %q and the wiring names the binary %q, give both one name",
			merged.Tool.Cell, tool.Name, p.Binary)
	}

	p.Tool = &toolPlan{Cell: merged.Tool.Cell, About: tool.Description, Properties: tool.Parameters, Changes: tool.Changes()}

	for i := range p.Keys {
		p.Keys[i].Commands = []string{serveCommand}
	}

	parameters := map[string][]string{}
	imports := map[string]bool{}

	for _, name := range p.Imports {
		imports[name] = true
	}

	for _, declared := range tool.Commands {
		c, err := planCommand(p, declared, tool, merged, wiring, imports)
		if err != nil {
			return err
		}

		for _, name := range declared.Parameters {
			parameters[name] = append(parameters[name], declared.Name)
		}

		p.Tool.Commands = append(p.Tool.Commands, c)
	}

	if len(p.Drivers) > 0 {
		keys, err := parameterKeys(*p)
		if err != nil {
			return err
		}

		for _, name := range configgen.Closure(keys, nil) {
			parameters[name] = append(parameters[name], serveCommand)
		}

		p.Tool.Commands = append(p.Tool.Commands, commandPlan{
			Name: serveCommand, Fn: "run_serve", Serve: true, About: "Start the servers",
		})
	}

	for _, name := range sortedKeys(parameters) {
		p.Keys = append(p.Keys, specKey{
			Key:      name,
			Owner:    fmt.Sprintf("parameter %q", name),
			Required: tool.Parameters[name]["default"] == nil,
			Commands: parameters[name],
			ArgumentOf: slices.DeleteFunc(slices.Clone(parameters[name]), func(command string) bool {
				declared, _ := tool.Command(command)

				return !slices.Contains(declared.Arguments, name)
			}),
			Property: tool.Parameters[name],
		})
	}

	sort.SliceStable(p.Keys, func(i, j int) bool { return p.Keys[i].Key < p.Keys[j].Key })

	if err := checkKeysSpelledOnce(p.Keys); err != nil {
		return err
	}

	p.Imports = sortedKeys(imports)

	return fillFromConfig(p, tool)
}

func parameterKeys(p plan) ([]configgen.Key, error) {
	parameters := plan{Binary: p.Binary}

	for _, name := range sortedKeys(p.Tool.Properties) {
		property := p.Tool.Properties[name]
		parameters.Keys = append(parameters.Keys, specKey{Key: name, Property: property, Required: property["default"] == nil})
	}

	binary, err := configOf(parameters)

	return binary.Config, err
}

func configOf(p plan) (configgen.Binary, error) {
	spec, err := ConfigSpec(p)
	if err != nil {
		return configgen.Binary{}, err
	}

	binary, err := configgen.FromOpenAPI([]byte(spec), p.Binary)
	if err != nil {
		return configgen.Binary{}, fmt.Errorf("wiring the config: %w", err)
	}

	return binary, nil
}

func planCommand(
	p *plan,
	declared cellmanifest.Command,
	tool cellmanifest.Tool,
	merged cellmanifest.Merged,
	wiring Wiring,
	imports map[string]bool,
) (commandPlan, error) {
	run := declared
	if declared.Preview != "" {
		run, _ = tool.Command(declared.Preview)
	}

	c := commandPlan{
		Crate:   p.Crate,
		Binary:  p.Binary,
		Name:    declared.Name,
		About:   declared.Description,
		Fn:      "run_" + rustname.Snake(declared.Name),
		Snake:   rustname.Snake(run.Name),
		Pascal:  rustname.Pascal(run.Name),
		Reads:   run.Reads,
		Changes: run.Changes,
		Preview: declared.Preview != "",
		Warns:   tool.Changes(),
	}

	if len(run.Ports) == 0 {
		return c, nil
	}

	ports := plan{Crate: p.Crate, Controllers: []controllerPlan{{Trait: c.Pascal + "Controller", Ports: run.Ports}}}
	if err := planPorts(&ports, merged, wiring, imports); err != nil {
		return commandPlan{}, fmt.Errorf("wiring the command %q: %w", declared.Name, err)
	}

	c.Ports = ports.Ports

	for _, trait := range run.Ports {
		if merged.Ports[trait].Port.Infallible {
			return commandPlan{}, fmt.Errorf(
				"wiring the command %q: the port %q never fails and has no error type, only a controller of a server can use such a port, remove %s from the ports of %q",
				run.Name, trait, trait, run.Name,
			)
		}

		c.Foreign = append(c.Foreign, rustname.Snake(trait))
	}

	for _, key := range ports.Keys {
		addCommandKey(p, key, declared.Name)
	}

	return c, nil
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

func fillFromConfig(p *plan, tool cellmanifest.Tool) error {
	binary, err := configOf(*p)
	if err != nil {
		return err
	}

	for i, loader := range binary.Loaders() {
		c := &p.Tool.Commands[i]
		c.ConfigType = strings.TrimSuffix(p.ConfigType, "Config") + rustname.Pascal(c.Name) + "Config"

		declared, _ := tool.Command(c.Name)

		for _, name := range declared.Arguments {
			at := slices.IndexFunc(loader.Config, func(k configgen.Key) bool { return k.Name == name })
			c.Arguments = append(c.Arguments, argumentOf(loader.Config[at]))
		}

		for _, key := range loader.Config {
			if !key.Argument {
				c.Flags = append(c.Flags, flagOf(key, tool.Parameters[key.Name]))
			}

			c.ReadsSecret = c.ReadsSecret || key.Secret

			if expr := secretExpr(key); expr != "" {
				c.Secrets = append(c.Secrets, expr)
			}
		}

		if c.Serve {
			continue
		}

		if declared.Preview != "" {
			declared, _ = tool.Command(declared.Preview)
		}

		c.Input = valuesOf(p.Crate, declared.Input, loader.Config, tool)
		c.Settings = valuesOf(p.Crate, declared.Settings, loader.Config, tool)
	}

	return nil
}

func valuesOf(crate string, names []string, keys []configgen.Key, tool cellmanifest.Tool) []fieldPlan {
	fields := make([]fieldPlan, 0, len(names))

	for _, name := range names {
		key := keys[slices.IndexFunc(keys, func(k configgen.Key) bool { return k.Name == name })]
		fields = append(fields, fieldPlan{
			Name: rustname.RustIdent(rustname.Snake(name)),
			Expr: valueExpr(crate, key, tool.Parameters[name]["format"]),
		})
	}

	return fields
}

func valueExpr(crate string, key configgen.Key, format any) string {
	field := "config." + rustname.RustIdent(rustname.Snake(key.Name))

	switch {
	case format == cellmanifest.FormatDirectory:
		return directoryCall + configgen.Quote(key.Name) + ", &" + field + ")?"
	case format == cellmanifest.FormatProgram:
		return field + ".clone().into()"
	case key.Type == configgen.TypeInt || key.Type == configgen.TypeDuration || key.Type == configgen.TypeBool:
		return field
	case key.Type != configgen.TypeEnum:
		return field + ".clone()"
	}

	name := rustname.Pascal(key.Name)
	arms := make([]string, 0, len(key.Values))

	for _, value := range key.Values {
		variant := rustname.Pascal(value)
		arms = append(arms, crate+"::config::"+name+"Choice::"+variant+" => tool::types::input::"+name+"::"+variant)
	}

	return "match " + field + " { " + strings.Join(arms, ", ") + " }"
}

func secretExpr(key configgen.Key) string {
	field := "config." + rustname.RustIdent(rustname.Snake(key.Name))

	switch {
	case !key.Secret:
		return ""
	case key.Type == configgen.TypeString:
		return "vec![" + field + ".clone()]"
	case key.Type == configgen.TypeInt:
		return "vec![" + field + ".to_string()]"
	case key.Type == configgen.TypeList:
		return field + ".clone()"
	case key.Type == configgen.TypeMap:
		return field + ".values().cloned().collect::<Vec<String>>()"
	default:
		return ""
	}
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
		Help:   helpOf(key, "[repeat the flag for more entries]"),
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
		Name:     key.Flag,
		Value:    strings.ToUpper(strings.ReplaceAll(key.Flag, "-", "_")),
		Required: key.Required,
		Repeats:  repeats(key),
		Secret:   key.Secret,
		Help:     helpOf(key, "[each word is one more entry]", values),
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
		return "[default: empty]"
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

use {{ .Crate }}::{{ .Tool.Cell }} as tool;
use {{ .Crate }}::{{ .Tool.Cell }}::types::program::{ {{- if .Tool.TakesArguments }}Argument, {{ end }}Command, Flag, Program};
{{- range .Imports }}
use {{ . }};
{{- end }}

static PROGRAM: Program = Program {
    name: {{ text .Binary }},
    version: env!("CARGO_PKG_VERSION"),
    about: {{ text .Tool.About }},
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
                Flag {
                    name: {{ text .Name }},
                    value: {{ text .Value }},
                    switch: {{ .Switch }},
                    secret: {{ .Secret }},
                    help: {{ text .Help }},
                },
{{- end }}
            ],
            asks: {{ .Asks }},
        },
{{- end }}
    ],
};

{{ if .Async }}#[tokio::main]
async {{ end }}fn main() {
    let called = match tool::driver::command_line::read(&PROGRAM, std::env::args_os().skip(1).collect()) {
        Ok(called) => called,
        Err(code) => std::process::exit(code),
    };

    if let Err(error) = run(&called.command, &called.arguments{{ if .Tool.Asks }}, called.force{{ end }}){{ if .Drivers }}.await{{ end }} {
        eprintln!("{{ .Binary }}: {}", error_chain(&*error));
        std::process::exit(1);
    }
}
{{ template "error_chain" }}
{{- if .Tool.ReadsDirectory }}
fn directory(parameter: &str, path: &str) -> anyhow::Result<std::path::PathBuf> {
    std::path::absolute(path).with_context(|| format!("reading the parameter {parameter}"))
}
{{ end }}
{{ if .Drivers }}async {{ end }}fn run(command: &str, arguments: &[String]{{ if .Tool.Asks }}, force: bool{{ end }}) -> anyhow::Result<()> {
    match command {
{{- range .Tool.Commands }}
        {{ text .Name }} => {{ .Fn }}(arguments{{ if .Asks }}, force{{ end }}){{ if .Serve }}.await{{ end }},
{{- end }}
        other => bail!("running {other:?}: {{ .Binary }} has no such command"),
    }
}
{{ $plan := . }}
{{- range .Tool.Commands }}
{{ if .Serve }}async {{ end }}fn {{ .Fn }}(arguments: &[String]{{ if .Asks }}, force: bool{{ end }}) -> anyhow::Result<()> {
    {{ if .ReadsConfig }}let config = {{ end }}{{ $plan.Crate }}::config::{{ .ConfigType }}::load(arguments).context("loading the configuration")?;
{{ if .Serve }}
{{- template "ports" $plan }}
{{- template "controllers" $plan }}
{{- template "serve" $plan }}
    Ok(())
{{- else }}
{{- template "ports" . }}
{{- template "command" . }}
{{- end }}
}
{{ end }}
{{- end -}}

{{- define "command" }}
{{- if or .Reads .Changes }}
    let settings = tool::types::{{ .Snake }}_ports::{{ .Pascal }}Settings {
{{- range .Settings }}
        {{ .Name }}: {{ .Expr }},
{{- end }}
    };
{{ end }}
    let controller = Arc::new(tool::controller::{{ .Snake }}_impl::{{ .Pascal }}ControllerImpl::new(
        tool::controller::{{ .Snake }}_impl::{{ .Pascal }}ControllerPorts {
{{- if .Reads }}
            reads: Arc::new(tool::adapter::{{ .Snake }}_reads_system::{{ .Pascal }}ReadsSystem::new(settings{{ if .Changes }}.clone(){{ end }})),
{{- end }}
{{- range .Foreign }}
            {{ . }}: {{ . }}.clone(),
{{- end }}
        },
    ));

{{- if .Warns }}

    let run = Arc::new(tool::adapter::run_system::RunSystem::new(directory("stateDir", &config.state_dir)?));
    let state = Arc::new(tool::controller::changes_run::StateControllerImpl::new(run{{ if .Changes }}.clone(){{ end }}));
{{- end }}
{{- if .Changes }}
    let controller = Arc::new(tool::controller::{{ .Snake }}_impl::{{ .Pascal }}ChangesControllerImpl::new(controller, run, settings));
{{- end }}

    let screen = tool::driver::screen::Screen::new({{ if .Secrets }}Some(
        [{{ range $i, $s := .Secrets }}{{ if $i }}, {{ end }}{{ $s }}{{ end }}].concat(),
    ){{ else if .ReadsSecret }}Some(Vec::new()){{ else }}None{{ end }});

    let input = tool::types::input::{{ .Pascal }}Input {
{{- range .Input }}
        {{ .Name }}: {{ .Expr }},
{{- end }}
    };

    tool::driver::{{ if .Changes }}changes::Changes{{ else }}{{ .Snake }}_driver::{{ .Pascal }}{{ end }}Driver::new(controller, {{ if .Warns }}state, {{ end }}screen)
        .{{ if .Preview }}preview(&input){{ else if .Changes }}perform(&input, force){{ else }}print(&input){{ end }}?;

    Ok(())
{{- end -}}
`))
