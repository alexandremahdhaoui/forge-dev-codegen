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
	_ "embed"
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
	Snake      string
	Pascal     string
	ConfigType string
	Secrets    []string

	HidesSecrets    bool
	HidesWrongWords bool
	InjectVariable  string

	Ports       []portPlan
	Controllers []controllerPlan
	Input       string
	InputType   string
	Warns       bool
	Changes     string
	Server      string
	Formatting  *cellmanifest.Formatting
	Formatters  []formatView
	Opens       *screenPlan
}

func (c commandPlan) Controller() controllerPlan { return c.Controllers[0] }

func (c commandPlan) ReadsConfig() bool {
	return c.IsServe || c.Server != "" || c.Warns || len(c.Ports)+len(c.Secrets) > 0 || strings.Contains(c.Input, "config.") || c.Controller().Settings != nil
}

func (c commandPlan) Injects() bool { return holdsInjected(c.Ports) }

func (c commandPlan) IsTool() bool { return c.Declared.MCP }

func (c commandPlan) Driver() string {
	if c.Changes != "" {
		return "tool::changes::ChangesDriver<" + c.InputType + ">"
	}

	return "tool::" + c.Pascal + "Driver"
}

func (t toolPlan) HasTools() bool { return slices.ContainsFunc(t.Commands, commandPlan.IsTool) }

func (t toolPlan) TakesForce() bool {
	return slices.ContainsFunc(t.Commands, func(c commandPlan) bool { return c.TakesForce() })
}

func (t toolPlan) Formats() bool {
	return slices.ContainsFunc(t.Commands, func(c commandPlan) bool { return c.Formatting != nil })
}

func (p plan) HasAConfigFile() bool {
	return slices.ContainsFunc(p.Document.Keys, func(k program.Key) bool { return k.Key == cellmanifest.ConfigFile })
}

func (p plan) HidesWrongWords() bool {
	return slices.ContainsFunc(p.Document.Keys, func(k program.Key) bool { return k.Secret || k.Property["x-secret"] == true })
}

func (t toolPlan) TakesArguments() bool {
	return slices.ContainsFunc(t.Commands, func(c commandPlan) bool { return len(c.Arguments) > 0 })
}

func (p plan) Async() bool {
	return p.Waits() || p.Tool != nil && slices.ContainsFunc(p.Tool.Commands, func(c commandPlan) bool { return len(c.Ports) > 0 })
}

func (p plan) cratesOfMain() []string {
	if p.Async() {
		return []string{"anyhow", "tokio"}
	}

	return []string{"anyhow"}
}

func (t toolPlan) ReadsDirectoryText() bool {
	return slices.ContainsFunc(t.withScreens(), func(c commandPlan) bool { return strings.Contains(c.Input, directoryTextCall) })
}

func (t toolPlan) ReadsDirectory() bool {
	return t.ReadsDirectoryText() || slices.ContainsFunc(t.withScreens(), func(c commandPlan) bool {
		return c.Warns || c.Opens != nil && len(c.Opens.Edited) > 0 || slices.ContainsFunc(everyController(c.Ports, c.Controllers), controllerPlan.ReadsDirectory)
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

	hidesSecrets := slices.ContainsFunc(tool.Commands, func(c commandPlan) bool { return len(c.Secrets) > 0 })
	for i := range tool.Commands {
		tool.Commands[i].HidesSecrets = hidesSecrets
	}

	return tool, nil
}

func (v view) command(p plan, planned program.Command) (commandPlan, error) {
	c := commandPlan{
		Command:         planned,
		Crate:           v.crate,
		Binary:          p.Binary,
		Fn:              "run_" + rustname.Snake(planned.Name),
		Snake:           rustname.Snake(planned.Name),
		InputType:       "()",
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
	case planned.IsServe, planned.IsOnlyAScreen():
	case planned.Language != nil:
		c.Server = planned.Language.Module + "::" + planned.Language.Type

		for _, controller := range everyController(c.Ports, c.Controllers) {
			if settings := controller.Settings; settings != nil {
				settings.AnswersOnce = planned.Lints && v.functions.Command(settings.Name).TakesRequests
			}
		}

		c.Input, err = v.parametersOfServer(c, planned.Loader.Config)
	default:
		c.Warns, c.Formatting, c.Formatters = v.spec.Changes(), planned.Declared.Formatting, formatsOf(v.merged)

		controller, method, _ := v.spec.Call(planned.Shown.Calls)
		if method.Changes {
			c.Changes = changesImplementation(controller.Name, method.Name)
		}

		if t, takes := v.spec.Type(method.Input); takes {
			c.InputType = v.crate + "::types::" + t.Snake + "::" + t.Name
		}

		for i := range c.Controllers {
			c.Controllers[i].IsPreview = planned.IsPreview() && slices.ContainsFunc(c.Controllers[i].Ports, v.isStore)
		}

		c.Input, err = v.inputOf(planned.Shown.Calls, planned.Input)
	}

	if err == nil && planned.Screen != nil {
		c.Opens, err = v.screen(c)
	}

	if err != nil {
		return c, fmt.Errorf("wiring the command %q: %w", planned.Name, err)
	}

	return c, nil
}

func (v view) inputOf(call string, given []wire.Parameter) (string, error) {
	_, method, err := v.spec.Call(call)
	if err != nil || method.Input == "" {
		return "", err
	}

	fields, err := wire.Parameters(v.spec, v.crate, method.Input, given)
	if err != nil {
		return "", err
	}

	t, _ := v.spec.Type(method.Input)

	return wire.Literal(v.crate+"::types::"+t.Snake+"::"+t.Name, fields), nil
}

func (w *writer) parameterOf(key configgen.Key) wire.Parameter {
	return wire.ParameterOf(key, w.merged.Tool.Tool.Parameters[key.Name])
}

//go:embed files/file_of_the_user.rs
var fileOfTheUser string

func (w *writer) addFileOfTheUser() error {
	if w.merged.Tool == nil || !w.merged.Tool.Tool.ReadsAFile() {
		return nil
	}

	return w.add("adapter", "file_of_the_user", header+"\n\n"+fileOfTheUser)
}

func listOfColumns(crate string, columns []cellmanifest.Column) string {
	hidesAColumn := slices.ContainsFunc(columns, func(c cellmanifest.Column) bool { return c.ShownWith != "" })
	lines := []string{}

	for _, column := range columns {
		place := []string{}
		for _, name := range column.Place() {
			place = append(place, configgen.Quote(name))
		}

		line := fmt.Sprintf("%s::adapter::table_formatter::Column {\n                title: %s,\n                place: &[%s],\n            }", crate, configgen.Quote(column.Name), strings.Join(place, ", "))

		switch {
		case column.ShownWith != "":
			line = "config." + rustname.RustIdent(rustname.Snake(column.ShownWith)) + ".then_some(" + line + ")"
		case hidesAColumn:
			line = "Some(" + line + ")"
		}

		lines = append(lines, "            "+line+",\n")
	}

	list := "[\n" + strings.Join(lines, "") + "        ]"
	if hidesAColumn {
		return list + "\n        .into_iter()\n        .flatten()\n        .collect()"
	}

	return "vec!" + list
}

var _ = template.Must(templates.Funcs(template.FuncMap{"text": configgen.Quote, "listOfColumns": listOfColumns}).Parse(`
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
            takes_every_word: {{ .Declared.DisableFlagParsing }},
            force: {{ if .TakesForce }}Some({{ text .HelpOfForce }}){{ else }}None{{ end }},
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
{{ end }}    let ended = run(&called.command, &called.arguments{{ if .Tool.TakesForce }}, called.force{{ end }}{{ if .Tool.Formats }}, &called.format{{ end }}{{ if .HidesSecrets }}, &mut secrets{{ end }}){{ if .Waits }}.await{{ end }};
    let code = ended.unwrap_or_else(|error| {
        eprintln!("{}", {{ .Crate }}::types::logs::error_of_the_program("{{ .Binary }}", &{{ if .HidesSecrets }}secrets.in_error{{ else }}error_chain{{ end }}(&*error)));
        1
    });

    std::process::exit(code);
}
{{ if not .HidesSecrets }}{{ template "error_chain" }}{{ end }}{{ if .Waits }}{{ template "stop" . }}{{ end }}{{ template "log_panics" . }}{{ if .Tool.ReadsDirectory }}{{ template "directory" }}{{ end }}{{ if .HasTargets }}{{ template "runs_only_on" }}{{ end }}
{{- if .Tool.ReadsDirectoryText }}
fn directory_text(parameter: &str, path: &str) -> anyhow::Result<String> {
    directory(parameter, path)?
        .into_os_string()
        .into_string()
        .map_err(|_| anyhow::anyhow!("reading the parameter {parameter}: the path of the directory is not valid UTF-8"))
}
{{ end }}
{{ if .Waits }}async {{ end }}fn run(command: &str, arguments: &[String]{{ if .Tool.TakesForce }}, force: bool{{ end }}{{ if .Tool.Formats }}, format: &str{{ end }}{{ if .HidesSecrets }}, secrets: &mut {{ .Crate }}::controller::HiddenSecrets{{ end }}) -> anyhow::Result<i32> {
    match command {
{{- if .Tool.HasTools }}
        tool::command_line::SERVE_TOOLS => serve_tools(arguments),
{{- end }}
{{- range .Tool.Commands }}
        {{ text .Name }} => {{ if .Waits }}end_after_a_crash({{ end }}{{ .Fn }}(arguments{{ if .TakesForce }}, force{{ end }}{{ if .Formatting }}, format{{ end }}{{ if .Secrets }}, secrets{{ end }}){{ if .Waits }}).await{{ end }},
{{- end }}
        other => bail!("running {other:?}: {{ .Binary }} has no such command"),
    }
}
{{ $plan := . }}
{{- if .Tool.HasTools }}{{ template "serve_tools" . }}{{ end }}
{{- range .Tool.Commands }}
{{- with .Opens }}{{ template "show_the_screen" . }}{{ end }}
{{- if .IsOnlyAScreen }}{{ template "only_a_screen" . }}{{ else }}
{{- if .IsTool }}{{ template "tool" . }}
fn build_{{ .Snake }}(arguments: &[String]{{ if .ReadsForce }}, force: bool{{ end }}, is_for_an_agent: bool{{ if .ReadsAFile }}, refusal: Option<&'static str>{{ end }}{{ template "secrets_parameter" . }}) -> anyhow::Result<({{ .Driver }}, {{ .InputType }})> {
{{- else }}
{{ if .Waits }}async {{ end }}fn {{ .Fn }}(arguments: &[String]{{ if .TakesForce }}, force: bool{{ end }}{{ if .Formatting }}, format: &str{{ end }}{{ template "secrets_parameter" . }}) -> anyhow::Result<i32> {
{{- template "open_the_screen" . }}
{{- end }}
{{- if and .IsServe $plan.Traces }}
    {{ $plan.Crate }}::types::logs::write_as(json_line);
    log_panics();
{{ end }}
    {{ if .ReadsConfig }}let config = {{ end }}{{ $plan.Crate }}::config::{{ .ConfigType }}::load(arguments)?;
{{- if .Secrets }}
    *secrets = {{ $plan.Crate }}::controller::HiddenSecrets::new(vec![{{ template "secrets" .Secrets }}]);
    {{ $plan.Crate }}::types::logs::hide_secrets(secrets.texts());
{{- if not (and .IsServe $plan.Traces) }}
    log_panics();
{{- end }}
{{- end }}
{{ if .IsServe }}
{{- template "health" $plan }}
{{- template "ports" $plan }}
{{- template "controllers" $plan }}
{{- template "serve" $plan }}
    Ok(0)
{{- else }}
{{- if not .Server }}{{ template "state_and_screen" . }}{{ end }}
{{- if and .Changes (not .IsPreview) $plan.HasAConfigFile }}
    let config = match tool::changes::repair_a_stopped_run(state.as_ref(), &screen)? {
        true => {{ $plan.Crate }}::config::{{ .ConfigType }}::load(arguments)?,
        false => config,
    };
{{- if .Secrets }}
    *secrets = secrets.with(vec![{{ template "secrets" .Secrets }}]);
    {{ $plan.Crate }}::types::logs::hide_secrets(secrets.texts());
    let screen = screen.that_hides(secrets.texts());
{{- end }}
{{ end }}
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
{{ end }}{{ end }}
{{- end -}}

{{- define "flag" }}
        Flag {
            name: {{ text .Name }},
            short: {{ if .Short }}Some('{{ .Short }}'){{ else }}None{{ end }},
            value: {{ text .Value }},
            switch: {{ .Switch }},
            secret: {{ .Secret }},
            help: {{ text .Help }},
        },
{{- end -}}

{{- define "screen" }}tool::screen::Screen::new({{ if .Secrets }}Some(secrets.texts()){{ else }}None{{ end }}){{ end -}}

{{- define "state_and_screen" }}
{{- if .Warns }}
{{- if .IsTool }}
    let run = {{ .Crate }}::adapter::run_system::RunSystem::new(directory("stateDir", &config.state_dir)?);
    let run = Arc::new(if is_for_an_agent { run.whose_programs_print_to_stderr() } else { run });
{{- else }}
    let run = Arc::new({{ .Crate }}::adapter::run_system::RunSystem::new(directory("stateDir", &config.state_dir)?));
{{- end }}
    let state = Arc::new({{ .Crate }}::controller::changes_run::StateControllerImpl::new(run{{ if .Changes }}.clone(){{ end }}));
{{ end }}
    let screen = {{ template "screen" . }};
{{- if .IsTool }}
    let screen = if is_for_an_agent { screen.for_an_agent() } else { screen };
{{- end }}
{{- end -}}

{{- define "command" }}
{{- if and .ReadsAFile (not .IsTool) }}
    let refusal = {{ template "refusal_of_the_standard_input" . }};
{{- end }}
{{- if .Input }}
    let input = {{ .Input }};
{{- end }}
{{ if .Changes }}
    let changes = Arc::new({{ .Crate }}::controller::{{ .Changes }}::new({{ .Controller.Var }}, run, {{ .Controller.Settings.Var }}));
    let driver = tool::changes::ChangesDriver::new(changes, state, screen);
{{- else }}
{{- if .Formatting }}
    let formatting = Arc::new({{ .Crate }}::controller::FormattingControllerImpl::new({{ .Crate }}::controller::FormattingControllerPorts {
{{- $crate := .Crate }}
{{- $columns := .Formatting.Columns }}
{{- $name := .Formatting.ColumnOfTheName }}
{{- range .Formatters }}
{{- if and $columns .HasColumns }}
        {{ .Name }}: Arc::new({{ $crate }}::adapter::{{ .Name }}_formatter::{{ .Variant }}Formatter::new({{ listOfColumns $crate $columns }})),
{{- else if .HasAPlace }}
        {{ .Name }}: Arc::new({{ $crate }}::adapter::{{ .Name }}_formatter::{{ .Variant }}Formatter::new(&[{{ range $i, $part := $name.Place }}{{ if $i }}, {{ end }}{{ text $part }}{{ end }}])),
{{- else }}
        {{ .Name }}: Arc::new({{ $crate }}::adapter::{{ .Name }}_formatter::{{ .Variant }}Formatter{{ if .HasColumns }}::default(){{ end }}),
{{- end }}
{{- end }}
    }));
{{- end }}
    let driver = tool::{{ .Pascal }}Driver::new({{ .Controller.Var }}, {{ if .Warns }}state, {{ end }}{{ if .Formatting }}formatting, {{ end }}screen);
{{- end }}
{{ if .IsTool }}
    Ok((driver, {{ template "value_of_the_input" . }}))
{{- else }}{{ template "run_the_driver" . }}{{ end }}
{{- end -}}

{{- define "refusal_of_the_standard_input" }}{{ .Crate }}::adapter::file_of_the_user::refusal_of_the_standard_input(false, {{ if .Asks }}!force{{ else }}false{{ end }}){{ end -}}

{{- define "value_of_the_input" }}{{ if .Input }}input{{ else }}(){{ end }}{{ end -}}

{{- define "run_the_driver" }}
{{- if .Changes }}
    driver.{{ if .IsPreview }}preview{{ else }}perform{{ end }}(&{{ template "value_of_the_input" . }}{{ if not .IsPreview }}, force{{ end }})?;

    Ok(0)
{{- else }}
{{- if .Formatting }}
    let format = format.parse().map_err(anyhow::Error::msg).context("reading the flag --output")?;
{{ end }}
    Ok(driver.run({{ if .Input }}input{{ if .Formatting }}, {{ end }}{{ end }}{{ if .Formatting }}format{{ end }})?)
{{- end }}
{{- end -}}

{{- define "secrets_parameter" }}{{ if .Secrets }}, secrets: &mut {{ .Crate }}::controller::HiddenSecrets{{ end }}{{ end -}}

{{- define "tool" }}
{{ if .Waits }}async {{ end }}fn {{ .Fn }}(arguments: &[String]{{ if .TakesForce }}, force: bool{{ end }}{{ if .Formatting }}, format: &str{{ end }}{{ template "secrets_parameter" . }}) -> anyhow::Result<i32> {
{{- template "open_the_screen" . }}
    let (driver, {{ template "value_of_the_input" . }}) = build_{{ .Snake }}(arguments{{ if .ReadsForce }}, force{{ end }}, false{{ if .ReadsAFile }}, {{ template "refusal_of_the_standard_input" . }}{{ end }}{{ if .Secrets }}, secrets{{ end }})?;
{{ template "run_the_driver" . }}
}

fn answer_{{ .Snake }}(arguments: &[String]) -> tool::tools::Ended {
{{- if .HidesSecrets }}
    let {{ if .Secrets }}mut {{ end }}secrets = {{ .Crate }}::controller::HiddenSecrets::default();
{{- end }}
{{- if .ReadsForce }}
    let (arguments, force) = tool::tools::without_force(arguments);
{{- end }}
    let built = build_{{ .Snake }}({{ if .ReadsForce }}&arguments, force{{ else }}arguments{{ end }}, true{{ if .ReadsAFile }}, {{ .Crate }}::adapter::file_of_the_user::refusal_of_the_standard_input(true, false){{ end }}{{ if .Secrets }}, &mut secrets{{ end }});
    let (driver, {{ template "value_of_the_input" . }}) = built.map_err(|error| {{ if .HidesSecrets }}secrets.in_error{{ else }}error_chain{{ end }}(&*error))?;

    driver.answer{{ if .IsPreview }}_preview{{ end }}({{ if .Changes }}&{{ template "value_of_the_input" . }}{{ else if .Input }}input{{ end }})
}
{{ end -}}

{{- define "serve_tools" }}
fn serve_tools(general: &[String]) -> anyhow::Result<i32> {
    let tools = [
{{- range .Tool.Commands }}{{ if .IsTool }}
        tool::tools::tool_of_{{ .Snake }}(answer_{{ .Snake }}),
{{- end }}{{ end }}
    ];
{{- if .Async }}
    let runtime = tokio::runtime::Handle::current();
{{- end }}

    tool::tools::serve(&PROGRAM, &tools, general, |call, arguments| {
{{- if .Async }}
        let _entered = runtime.enter();
{{ end }}
        call(arguments)
    })
    .context("serving the tools")?;

    Ok(0)
}
{{ end -}}
`))
