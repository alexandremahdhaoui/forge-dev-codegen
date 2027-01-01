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

package lsprust

const driverTemplate = `
{{- define "wire" -}}
{{ .Header }}

use rust_lsp_common::types::document;

{{- if .Answers "Findings" }}

pub struct Findings {
    pub entries: Vec<Finding>,
}

pub struct Finding {
    pub path: String,
    pub line: usize,
    pub column: usize,
    pub end_column: usize,
    pub rule: String,
    pub message: String,
    pub severity: String,
}

impl From<Finding> for document::Finding {
    fn from(v: Finding) -> Self {
        let severity = match v.severity.as_str() {
            "warning" => document::Severity::Warning,
            "info" => document::Severity::Information,
            _ => document::Severity::Error,
        };

        Self {
            path: v.path,
            place: document::Place {
                line: v.line,
                column: v.column,
                end_column: v.end_column,
            },
            rule: v.rule,
            message: v.message,
            severity,
        }
    }
}
{{- end }}
{{- if .Answers "Names" }}

pub struct Names {
    pub entries: Vec<Name>,
}

pub struct Name {
    pub set: String,
    pub name: String,
    pub path: String,
    pub line: usize,
    pub column: usize,
    pub end_column: usize,
}

impl From<Name> for document::Name {
    fn from(v: Name) -> Self {
        Self {
            set: v.set,
            name: v.name,
            target: document::Target {
                path: v.path,
                place: document::Place {
                    line: v.line,
                    column: v.column,
                    end_column: v.end_column,
                },
            },
        }
    }
}
{{- end }}
{{- if .Actions }}

pub struct Target {
    pub path: String,
    pub line: usize,
    pub column: usize,
    pub end_column: usize,
}

impl From<Target> for document::Target {
    fn from(v: Target) -> Self {
        Self {
            path: v.path,
            place: document::Place {
                line: v.line,
                column: v.column,
                end_column: v.end_column,
            },
        }
    }
}
{{- end }}
{{- range .Conversions }}

{{ .Rust }}
{{- end }}
{{ end -}}

{{- define "driver" -}}
{{ .Header }}

use std::sync::Arc;

use rust_lsp_common::controller::{LanguageController, LanguageError};
use rust_lsp_common::driver::{ {{- if .Actions }}Action, {{ end }}CallError, ControllerCalls, ServeError};
use rust_lsp_common::types::document::{ {{- if .Described }}DescribedBy, {{ end }}Document, FileKind{{ if .Answers "Findings" }}, Finding{{ end }}{{ if .Answers "Names" }}, Name{{ end }}, Severity{{ if .Actions }}, Target{{ end }}};

use crate::controller::{ {{- range $i, $c := .Controllers }}{{ if $i }}, {{ end }}{{ $c.Trait }}{{ end }}};

mod zz_generated_wire;

pub const DOCUMENTS: &[(&str, &str)] = &[
{{- if .Described }}(
    "openapi",
    {{ raw .OpenAPI }},
){{ end }}];

pub fn file_kinds() -> Vec<FileKind> {
    vec![
{{- range .Kinds }}
        FileKind {
            name: {{ quote .Name }}.to_string(),
            files: vec![{{ range $i, $f := .Files }}{{ if $i }}, {{ end }}{{ quote $f }}.to_string(){{ end }}],
            described_by: {{ if .Schema }}Some(DescribedBy {
                document: "openapi".to_string(),
                schema: {{ quote .Schema }}.to_string(),
            }){{ else }}None{{ end }},
        },
{{- end }}
    ]
}

{{- if .Parameters }}

pub struct Parameters {
{{- range .Parameters }}
    pub {{ .Ident }}: {{ .Type }},
{{- end }}
}
{{- end }}

pub struct LspDriver {
    language_controller: Arc<dyn LanguageController>,
    calls: Arc<Calls>,
}

pub struct LspDriverParts {
    pub language_controller: Arc<dyn LanguageController>,
{{- range .Controllers }}
    pub {{ .Ident }}: Arc<dyn {{ .Trait }}>,
{{- end }}
{{- if .Parameters }}
    pub parameters: Parameters,
{{- end }}
}

impl LspDriver {
    pub fn new(parts: LspDriverParts) -> Self {
        Self {
            language_controller: parts.language_controller,
            calls: Arc::new(Calls {
{{- range .Controllers }}
                {{ .Ident }}: parts.{{ .Ident }},
{{- end }}
{{- if .Parameters }}
                parameters: parts.parameters,
{{- end }}
            }),
        }
    }

    pub fn kind_of(&self, path: &str) -> Result<Option<String>, CallError> {
{{- if .Matches }}
        if let Some(kind) = self.language_controller.kind(path) {
            return Ok(Some(kind));
        }

        let text = self.language_controller.text(path)?.unwrap_or_default();

        self.calls.kind(&Document {
            path: path.to_string(),
            text,
        })
{{- else }}
        Ok(self.language_controller.kind(path))
{{- end }}
    }

    pub fn lint(self, project: &str, only: &[String]) -> Result<(String, i32), LanguageError> {
        let findings = self.server().check(project, only)?;
        let fails = findings
            .iter()
            .any(|finding| finding.severity == Severity::Error);
        let lines = findings.iter().map(|finding| format!("{finding}\n"));

        Ok((lines.collect(), i32::from(fails)))
    }

    pub fn serve(self) -> Result<(), ServeError> {
        self.server().serve_stdio()
    }

    fn server(self) -> rust_lsp_common::driver::LspDriver {
        rust_lsp_common::driver::LspDriver::new({{ quote .Program }}, self.language_controller, self.calls)
    }
}

struct Calls {
{{- range .Controllers }}
    {{ .Ident }}: Arc<dyn {{ .Trait }}>,
{{- end }}
{{- if .Parameters }}
    parameters: Parameters,
{{- end }}
}

impl ControllerCalls for Calls {
{{- range $i, $event := .Events }}
{{- if $i }}
{{ end }}
{{- if not .Answer }}
    fn {{ .Function }}(&self, document: &Document) -> Result<Option<String>, CallError> {
{{- range .Calls }}
        if {{ .Call }}? {
            return Ok(Some({{ quote .Kind }}.to_string()));
        }
{{ end }}
        Ok(None)
    }
{{- continue }}
{{- end }}
    fn {{ .Function }}(&self, kind: &str, document: &Document) -> Result<Vec<{{ .Answer }}>, CallError> {
        let answer = match kind {
{{- range .Calls }}
            {{ quote .Kind }} => {
                let answer = {{ .Call }}?;

                {{ .Answer }}
            }
{{- end }}
            _ => return Ok(Vec::new()),
        };

        Ok(answer.entries.into_iter().map({{ .Answer }}::from).collect())
    }
{{- end }}
{{- if .Actions }}
{{ if .Events }}
{{ end }}    fn actions(&self) -> Vec<Action> {
        vec![
{{- range .Actions }}
            Action {
                name: {{ quote .Name }}.to_string(),
                title: {{ quote .Description }}.to_string(),
                kind: {{ quote .Kind }}.to_string(),
            },
{{- end }}
        ]
    }

    fn act(&self, action: &str, document: &Document) -> Result<Target, CallError> {
        let answer = match action {
{{- range .Actions }}
            {{ quote .Name }} => {
                let answer = {{ .Call }}?;

                {{ .Answer }}
            }
{{- end }}
            _ => return Err(format!("the action {action:?} is unknown").into()),
        };

        Ok(answer.into())
    }
{{- end }}
}
{{ end -}}
`
