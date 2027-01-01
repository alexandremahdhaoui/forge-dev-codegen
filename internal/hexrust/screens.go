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
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type screenPlan struct {
	commandPlan
	Module  string
	Type    string
	Shown   []string
	Edited  []string
	Applies controllerPlan
}

func (s screenPlan) ReadsConfig() bool {
	return s.commandPlan.ReadsConfig() || len(s.Edited) > 0 || slices.ContainsFunc(s.Controllers, func(c controllerPlan) bool { return c.Settings != nil })
}

func (c commandPlan) Waits() bool { return c.IsServe || c.Opens != nil }

func (p plan) Waits() bool {
	return len(p.Drivers) > 0 || p.Tool != nil && slices.ContainsFunc(p.Tool.Commands, commandPlan.Waits)
}

func (t toolPlan) withScreens() []commandPlan {
	plans := slices.Clone(t.Commands)

	for _, c := range t.Commands {
		if c.Opens != nil {
			plans = append(plans, c.Opens.commandPlan)
		}
	}

	return plans
}

//go:embed files/editor_of_the_screen.rs
var editorOfTheScreen string

func (w *writer) addEditorOfTheScreen() error {
	edits := false
	for _, entry := range w.merged.Drivers {
		edits = edits || entry.Driver.Screen != nil && len(entry.Driver.Screen.Directories) > 0
	}

	if !edits {
		return nil
	}

	return errors.Join(
		w.addRuntime("", rustlayers.Port, failurePort),
		w.addRuntime("", rustlayers.Adapter, "run_names"),
		w.add(rustlayers.Adapter, "editor_of_the_screen", header+"\n\n"+editorOfTheScreen),
	)
}

func (v view) screen(c commandPlan) (*screenPlan, error) {
	planned := c.Screen
	s := &screenPlan{commandPlan: c, Module: v.crate + "::" + planned.Module, Type: planned.Type}
	s.Controllers, s.Ports = v.controllers(planned.Controllers), v.ports(planned.Ports)
	s.Changes, s.Warns = "", false

	for _, trait := range planned.Traits {
		s.Shown = append(s.Shown, rustname.Snake(trait))
	}

	for _, name := range planned.Driver.Screen.Directories {
		s.Edited = append(s.Edited, "("+configgen.Quote(name)+", "+settingExpr(name, map[string]any{"format": cellmanifest.FormatDirectory})+")")
	}

	if apply := planned.Driver.Screen.Apply; apply != "" {
		controller, method, err := v.spec.Call(apply)
		if err != nil {
			return nil, err
		}

		at := slices.IndexFunc(s.Controllers, func(c controllerPlan) bool { return c.Trait == controller.Name+"Controller" })
		s.Applies, s.Changes, s.Warns = s.Controllers[at], changesImplementation(controller.Name, method.Name), true
	}

	var err error
	if s.Input, err = v.inputOf(planned.Driver.Screen.Start, planned.Input); err != nil {
		return nil, fmt.Errorf("the screen starts with %s: %w", planned.Driver.Screen.Start, err)
	}

	return s, nil
}

var _ = template.Must(templates.Parse(`
{{- define "open_the_screen" }}{{ if .Opens }}
    if !force && {{ .Opens.Module }}::has_a_terminal() {
        return show_{{ .Snake }}(arguments{{ if .Secrets }}, secrets{{ end }}).await;
    }
{{ end }}{{ end -}}

{{- define "only_a_screen" }}
async fn {{ .Fn }}(arguments: &[String]{{ template "secrets_parameter" . }}) -> anyhow::Result<i32> {
    if !{{ .Opens.Module }}::has_a_terminal() {
        bail!("opening the screen of the command {{ .Name }}: the input and the output must be a terminal");
    }

    show_{{ .Snake }}(arguments{{ if .Secrets }}, secrets{{ end }}).await
}
{{ end -}}

{{- define "show_the_screen" }}
async fn show_{{ .Snake }}(arguments: &[String]{{ template "secrets_parameter" . }}) -> anyhow::Result<i32> {
    {{ if .ReadsConfig }}let config = {{ end }}{{ .Crate }}::config::{{ .ConfigType }}::load(arguments).context("loading the configuration")?;
{{- if .Secrets }}
    *secrets = {{ .Crate }}::controller::HiddenSecrets::new(vec![{{ template "secrets" .Secrets }}]);
    {{ .Crate }}::types::logs::hide_secrets(secrets.texts());
    log_panics();
{{- end }}
{{ template "ports" . }}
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
{{- if .Changes }}
    let run = Arc::new({{ .Crate }}::adapter::run_system::RunSystem::new(directory("stateDir", &config.state_dir)?));
    let state = Arc::new({{ .Crate }}::controller::changes_run::StateControllerImpl::new(run.clone()));
    let changes = Arc::new({{ .Crate }}::controller::{{ .Changes }}::new({{ .Applies.Var }}.clone(), run, {{ .Applies.Settings.Var }}));
    let review = tool::changes::ChangesDriver::new(changes.clone(), state.clone(), {{ template "screen" . }});
    let apply = tool::changes::ChangesDriver::new(changes, state, {{ template "screen" . }});
{{ end }}
{{- if .ReadsAFile }}
    let refusal = {{ .Crate }}::adapter::file_of_the_user::refusal_of_the_standard_input(false, true);
{{ end }}
{{- if .Edited }}
    let editor = {{ .Crate }}::adapter::editor_of_the_screen::EditorOfTheScreen::new(vec![
{{- range .Edited }}
        {{ . }},
{{- end }}
    ]);
{{ end }}
    let mut driver = {{ .Module }}::{{ .Type }}::new({{ .Module }}::{{ .Type }}Parts {
        config: {{ .Module }}::{{ .Type }}Config::default(),
{{- if .Edited }}
        open_the_editor: Box::new(move |directory, path| editor.open(directory, path)),
{{- end }}
{{- range .Shown }}
        {{ . }}: {{ . }}.clone(),
{{- end }}
{{- if .Input }}
        start: {{ .Input }},
{{- end }}
{{- if .Changes }}
        review_the_changes: Box::new(move |input| review.review(input).map_err(|error| error.to_string())),
        apply_the_changes: Box::new(move |input, approved| apply.apply(input, approved).map_err(|error| error.to_string())),
{{- end }}
    });

    let stopped = stop_after_a_signal({{ .Module }}::restore_the_terminal).context("preparing the signals that stop {{ .Binary }}")?;

    driver.bind().await.context("opening the screen")?;
    driver.stop_with(stopped);
    driver.serve().await.context("showing the screen")?;

    Ok(0)
}
{{ end -}}
`))
