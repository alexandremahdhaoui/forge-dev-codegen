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
	"slices"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const hiddenSecrets = "HiddenSecrets"

func secretsOf(keys []configgen.Key) []string {
	secrets := []string{}

	for _, key := range keys {
		if key.Secret && !key.Spare {
			secrets = append(secrets, "config."+rustname.RustIdent(rustname.Snake(key.Name))+".clone()")
		}
	}

	return secrets
}

func (p plan) HidesSecrets() bool {
	return len(p.Secrets) > 0 ||
		p.Tool != nil && slices.ContainsFunc(p.Tool.Commands, func(c commandPlan) bool { return len(c.Secrets) > 0 })
}

func (w *writer) addHiddenSecrets() error {
	views := []controllerView{}
	imports := map[string]bool{}

	for _, c := range w.spec.Controllers {
		views = append(views, w.viewOfController(c))
	}

	if w.spec.Login != nil {
		views = append(views, controllerView{
			Name:    strings.TrimSuffix(authenticationController, "Controller"),
			Imports: []string{"crate::types::subject::" + controllers.SubjectType},
			Methods: []methodView{{
				Ident:     "authenticate",
				Signature: "fn authenticate(&self, ticket: &str) -> Result<" + controllers.SubjectType + ", ControllerError>",
				Passes:    "ticket",
			}},
		})
	}

	if w.traces() {
		views = append(views, hiddenSecretsOfObservability())
	}

	exports := []string{hiddenSecrets}

	for _, view := range views {
		imports["crate::controller::"+view.Name+"Controller"] = true
		exports = append(exports, view.Name+"ControllerWith"+hiddenSecrets)

		for _, name := range view.Imports {
			imports[name] = true
		}
	}

	content, err := execute(hiddenSecretsTemplate, "hidden_secrets", map[string]any{"Header": header, "Imports": sortedKeys(imports), "Controllers": views})
	if err != nil {
		return err
	}

	return w.write(controllerLayer, modEntry{Module: generatedPrefix + "_hidden_secrets", Exports: exports}, content)
}

var hiddenSecretsTemplate = template.Must(template.New("hidden secrets").Parse(`
{{- define "hidden_secrets" -}}
{{ .Header }}

use std::sync::Arc;

{{ range .Imports -}}
use {{ . }};
{{ end }}
use super::zz_generated_controller_error::escaped;

const SHORTEST_LINE: usize = 8;

#[derive(Clone, Default)]
pub struct HiddenSecrets(Arc<Vec<String>>);

impl HiddenSecrets {
    pub fn new(secrets: Vec<String>) -> Self {
        let mut texts = Vec::new();

        for secret in &secrets {
            let lines = secret.lines().map(str::trim).filter(|line| line.len() >= SHORTEST_LINE);

            for part in [secret.as_str(), secret.trim()].into_iter().chain(lines) {
                let quoted = format!("{part:?}");

                texts.push(quoted[1..quoted.len() - 1].to_string());
                texts.push(escaped(part));
                texts.push(printable(part));
                texts.push(part.to_string());
            }
        }

        texts.retain(|text| !text.is_empty());

        Self::longest_first(texts)
    }

    pub fn with(&self, others: &Self) -> Self {
        Self::longest_first([self.texts(), others.texts()].concat())
    }

    fn longest_first(mut texts: Vec<String>) -> Self {
        texts.sort_by(|a, b| b.len().cmp(&a.len()).then_with(|| a.cmp(b)));
        texts.dedup();

        Self(Arc::new(texts))
    }

    pub fn texts(&self) -> Vec<String> {
        self.0.to_vec()
    }

    pub fn in_error(&self, error: &dyn std::error::Error) -> String {
        let mut parts = vec![error.to_string()];
        let mut source = error.source();

        while let Some(current) = source {
            parts.push(current.to_string());
            source = current.source();
        }

        self.in_text(&parts.join(": "))
    }

    pub fn in_text(&self, text: &str) -> String {
        self.0
            .iter()
            .fold(text.to_string(), |text, secret| text.replace(secret.as_str(), "hidden"))
    }
}

fn printable(text: &str) -> String {
    let mut shown = String::new();

    for letter in text.chars() {
        if letter.is_control() && letter != '\n' {
            shown.extend(letter.escape_default());
        } else {
            shown.push(letter);
        }
    }

    shown
}
{{- range .Controllers }}

pub struct {{ .Name }}ControllerWithHiddenSecrets {
    controller: Arc<dyn {{ .Name }}Controller>,
    secrets: HiddenSecrets,
}

impl {{ .Name }}ControllerWithHiddenSecrets {
    pub fn new(controller: Arc<dyn {{ .Name }}Controller>, secrets: HiddenSecrets) -> Self {
        Self { controller, secrets }
    }
}

impl {{ .Name }}Controller for {{ .Name }}ControllerWithHiddenSecrets {
{{- range $i, $method := .Methods }}
{{- if $i }}
{{ end }}
    {{ .Signature }} {
        self.controller
            .{{ .Ident }}({{ .Passes }})
            .map_err(|error| error.with_hidden(&self.secrets))
    }
{{- end }}
}
{{- end }}
{{ end -}}
`))
