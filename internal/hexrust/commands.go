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
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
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
	Flags    []program.Flag
	Commands []commandPlan
}

type commandPlan struct {
	program.Command
	Crate      string
	Binary     string
	Fn         string
	Pascal     string
	ConfigType string
	Secrets    []string

	HidesWrongWords bool
	InjectVariable  string

	Ports       []portPlan
	Controllers []controllerPlan
	Input       string
	Warns       bool
	Changes     string
	Server      string
	Formatting  *cellmanifest.Formatting
	Formatters  []formatView
}

func (c commandPlan) Controller() controllerPlan { return c.Controllers[0] }

func (c commandPlan) ReadsConfig() bool {
	return c.IsServe || c.Server != "" || c.Warns || len(c.Ports)+len(c.Secrets) > 0 || strings.Contains(c.Input, "config.") || c.Controller().Settings != nil
}

func (c commandPlan) Injects() bool { return holdsInjected(c.Ports) }

func (t toolPlan) Asks() bool {
	return slices.ContainsFunc(t.Commands, func(c commandPlan) bool { return c.Asks() })
}

func (t toolPlan) Formats() bool {
	return slices.ContainsFunc(t.Commands, func(c commandPlan) bool { return c.Formatting != nil })
}

func (p plan) HidesWrongWords() bool {
	return slices.ContainsFunc(p.Document.Keys, func(k program.Key) bool { return k.Secret || k.Property["x-secret"] == true })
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

func (v view) tool(p plan) (*toolPlan, error) {
	tool := &toolPlan{Cell: v.merged.Tool.Cell, About: p.About, Flags: p.Flags}

	for _, planned := range p.Commands {
		c, err := v.command(p, planned)
		if err != nil {
			return nil, err
		}

		tool.Commands = append(tool.Commands, c)
	}

	return tool, nil
}

func (v view) command(p plan, planned program.Command) (commandPlan, error) {
	c := commandPlan{
		Command:         planned,
		Crate:           v.crate,
		Binary:          p.Binary,
		Fn:              "run_" + rustname.Snake(planned.Name),
		Pascal:          rustname.Pascal(planned.Name),
		ConfigType:      strings.TrimSuffix(p.ConfigType, "Config") + rustname.Pascal(planned.Name) + "Config",
		Secrets:         secretsOf(planned.Loader.Config),
		HidesWrongWords: p.HidesWrongWords(),
		InjectVariable:  p.InjectVariable(),
		Controllers:     v.controllers(planned.Controllers),
		Ports:           v.ports(planned.Ports),
	}

	var err error

	switch {
	case planned.IsServe:
	case planned.Language != nil:
		c.Server = planned.Language.Module + "::" + planned.Language.Type

		for _, controller := range c.Controllers {
			if settings := controller.Settings; settings != nil {
				settings.AnswersOnce = planned.Lints && v.functions.Command(settings.Name).TakesRequests
			}
		}

		c.Input, err = v.parametersOfServer(c, planned.Loader.Config)
	default:
		c.Warns, c.Formatting, c.Formatters = v.spec.Changes(), planned.Declared.Formatting, formatsOf(v.merged)

		if controller, method, _ := v.spec.Call(planned.Shown.Calls); method.Changes {
			c.Changes = changesImplementation(controller.Name, method.Name)
		}

		for i := range c.Controllers {
			c.Controllers[i].IsPreview = planned.IsPreview() && slices.ContainsFunc(c.Controllers[i].Ports, v.isStore)
		}

		if c.Input, err = inputOf(v.crate, planned.Shown, planned.Loader.Config, v.writer); err != nil {
			err = fmt.Errorf("wiring the command %q: %w", planned.Name, err)
		}
	}

	return c, err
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
        {{ text .Name }} => {{ .Fn }}(arguments{{ if .Asks }}, force{{ end }}{{ if .Formatting }}, format{{ end }}{{ if .Secrets }}, secrets{{ end }}){{ if .IsServe }}.await{{ end }},
{{- end }}
        other => bail!("running {other:?}: {{ .Binary }} has no such command"),
    }
}
{{ $plan := . }}
{{- range .Tool.Commands }}
{{ if .IsServe }}async {{ end }}fn {{ .Fn }}(arguments: &[String]{{ if .Asks }}, force: bool{{ end }}{{ if .Formatting }}, format: &str{{ end }}{{ if .Secrets }}, secrets: &mut {{ $plan.Crate }}::controller::HiddenSecrets{{ end }}) -> anyhow::Result<i32> {
    {{ if .ReadsConfig }}let config = {{ end }}{{ $plan.Crate }}::config::{{ .ConfigType }}::load(arguments).context("loading the configuration")?;
{{- if .Secrets }}
    *secrets = {{ $plan.Crate }}::controller::HiddenSecrets::new(vec![{{ template "secrets" .Secrets }}]);
{{- end }}
{{ if .IsServe }}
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
        .{{ if .IsPreview }}preview{{ else }}perform{{ end }}(&{{ if .Input }}input{{ else }}(){{ end }}{{ if not .IsPreview }}, force{{ end }})?;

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
