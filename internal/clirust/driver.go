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

package clirust

import (
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

var templates = template.Must(template.New("clirust").Funcs(template.FuncMap{
	"quote": configgen.Quote, "snake": rustname.Snake,
	"internalServerError": func() string { return controllers.InternalServerError.Name },
	"serviceUnavailable":  func() string { return controllers.ServiceUnavailable.Name },
}).Parse(`
{{- define "driver" -}}
{{ .Header }}

{{ if .Changes }}pub mod zz_generated_changes;
{{ end }}pub mod zz_generated_command_line;
{{ if .Formatted }}pub mod zz_generated_data;
{{ end }}pub mod zz_generated_program;
pub mod zz_generated_screen;
{{ if .Tools }}pub mod zz_generated_tools;
{{ end }}{{ if .Commands }}
use std::sync::Arc;
{{ end }}
{{ if .Changes }}pub use zz_generated_changes as changes;
{{ end }}pub use zz_generated_command_line as command_line;
pub use zz_generated_program as program;
pub use zz_generated_screen as screen;
{{ if .Tools }}pub use zz_generated_tools as tools;
{{ end }}{{ if .Commands }}
use zz_generated_screen::{DriverError, Screen};
{{ end }}
{{- $changes := .Changes }}
{{- range .Commands }}
pub struct {{ .Pascal }}Driver {
    controller: Arc<dyn {{ .Controller }}>,
{{- if $changes }}
    state: Arc<dyn crate::controller::changes::StateController>,
{{- end }}
{{- if .Formats }}
    formatting: Arc<dyn crate::controller::FormattingController>,
{{- end }}
    screen: Screen,
}

impl {{ .Pascal }}Driver {
    pub fn new(
        controller: Arc<dyn {{ .Controller }}>,
{{- if $changes }}
        state: Arc<dyn crate::controller::changes::StateController>,
{{- end }}
{{- if .Formats }}
        formatting: Arc<dyn crate::controller::FormattingController>,
{{- end }}
        screen: Screen,
    ) -> Self {
        Self {
            controller,
{{- if $changes }}
            state,
{{- end }}
{{- if .Formats }}
            formatting,
{{- end }}
            screen,
        }
    }

    pub fn run(&self{{ if .Input }}, input: {{ .Input }}{{ end }}{{ if .Formats }}, format: crate::types::formatting::Format{{ end }}) -> Result<i32, DriverError> {
{{- if $changes }}
        self.screen.warn(self.state.warning());
{{ end }}
{{- if .SelectedBy }}
        let is_one_item = input.{{ .SelectedBy.Ident }}.len() == 1;
{{ end }}
{{- if .FailsAfter }}
        let mut failures = crate::types::failures::Failures::default();
{{ end }}
        {{ if or .Print .Formats .ExitCodeOf }}let answer = {{ end }}self
            .controller
            .{{ .Method }}({{ template "arguments" . }})
            .map_err(|error| self.screen.error(None, &error))?;
{{- if .ExitCodeOf }}
        let code = answer.{{ .ExitCodeOf.Ident }};
{{ end }}
{{ if .Formats }}
{{- if .SelectedBy }}
        let data = if is_one_item {
            let [only] = <[_; 1]>::try_from(answer).map_err(|others| {
{{- if .FailsAfter }}
                if others.is_empty() && !failures.texts().is_empty() {
                    return self.screen.failure(failures.texts());
                }
{{ end }}
                let mistake = std::io::Error::other(format!("one value in {{ .SelectedBy.Name }} selects one item, and the answer holds {}", others.len()));

                self.screen.error(None, &mistake)
            })?;

            only.into()
        } else {
            answer.into()
        };
{{ end }}
        let text = self
            .formatting
            .formatted(self.screen.without_secrets({{ if .SelectedBy }}data{{ else }}answer.into(){{ end }}), format)
            .map_err(|error| self.screen.error(None, &error))?;

        self.screen.print_formatted(&text)?;
{{ else if .List }}
        let mut lines = String::new();

        for item in &answer {
            lines += &format!({{ quote (printf "%s\n" .Print.Format) }}{{ range .Print.Values }}, item.{{ . }}{{ end }});
        }

        self.screen.print(lines)?;
{{ else if .Print }}
        self.screen.print(format_args!({{ quote .Print.Format }}{{ range .Print.Values }}, answer.{{ . }}{{ end }}))?;
{{ end }}
{{- if .FailsAfter }}
        if !failures.texts().is_empty() {
            return Err(self.screen.failure(failures.texts()));
        }
{{ end }}
{{- if .ExitCodeOf }}
        u8::try_from(code).map(i32::from).map_err(|_| {
            let outside = std::io::Error::other(format!("the exit code {code} is not from 0 to 255"));

            self.screen.error(None, &outside)
        })
{{- else }}
        Ok({{ if .ExitCode }}if answer.is_empty() { 0 } else { {{ .ExitCode }} }{{ else }}0{{ end }})
{{- end }}
    }
{{- $command := . }}
{{- with .Tool }}

    pub fn answer(&self{{ if $command.Input }}, input: {{ $command.Input }}{{ end }}) -> tools::Ended {
{{- if $command.FailsAfter }}
        let mut failures = crate::types::failures::Failures::default();
{{ end }}
        {{ if .Answer }}let answer = {{ end }}self
            .controller
            .{{ $command.Method }}({{ template "arguments" $command }})
            .map_err(|error| self.screen.error(None, &error).to_string())?;

        self.screen.answer({{ if .Answer }}tools::answer_of_the_tool_{{ .Snake }}(answer){{ else }}tools::record([]){{ end }}, {{ if $command.FailsAfter }}failures.texts(){{ else }}&[]{{ end }})
    }
{{- end }}
}
{{ end }}
{{- end -}}

{{- define "arguments" }}{{ if .Input }}input{{ end }}{{ if and .Input .FailsAfter }}, {{ end }}{{ if .FailsAfter }}&mut failures{{ end }}{{ end -}}

{{- define "data" -}}
{{ .Header }}

use crate::types::formatting::Data;
{{ range .Formatted }}
{{- $type := printf "crate::types::%s::%s" .Snake .Name }}
impl From<{{ $type }}> for Data {
    fn from(value: {{ $type }}) -> Self {
{{- if .IsEnum }}
        Self::Text(value.as_str().to_string())
{{- else if .Choices }}
        match value {
{{- range .Choices }}
            {{ $type }}::{{ .Variant }}(chosen) => chosen.into(),
{{- end }}
        }
{{- else }}
        Self::record([
{{- range .Fields }}
            ({{ quote .Name }}, value.{{ .Ident }}.into()),
{{- end }}
        ])
{{- end }}
    }
}
{{ end }}
{{- end -}}
`))
