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
	"embed"
	"fmt"
	"slices"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const formattingController = "FormattingController"

//go:embed formatting/*.rs
var formatters embed.FS

var cratesOfFormats = map[string][]string{
	cellmanifest.FormatJSON: {"serde_json"},
	cellmanifest.FormatYAML: {"serde-saphyr"},
}

type formatView struct {
	Name    string
	Variant string
}

func (f formatView) HasColumns() bool { return f.Name == cellmanifest.FormatTable }

func (f formatView) HasAPlace() bool { return f.Name == cellmanifest.FormatName }

func formatsOf(merged cellmanifest.Merged) []formatView {
	if merged.Tool == nil {
		return nil
	}

	formats := []formatView{}

	for _, name := range cellmanifest.Formats() {
		if slices.ContainsFunc(merged.Tool.Tool.Commands, func(c cellmanifest.Command) bool {
			return c.Formatting != nil && slices.Contains(c.Formatting.Formats, name)
		}) {
			formats = append(formats, formatView{Name: name, Variant: rustname.Pascal(name)})
		}
	}

	return formats
}

func (w *writer) addFormatting() error {
	formats := formatsOf(w.merged)
	if len(formats) == 0 {
		return nil
	}

	if err := w.addFormats(formats); err != nil {
		return fmt.Errorf("writing the files for formatting in cli.yaml: %w", err)
	}

	return nil
}

func (w *writer) addFormats(formats []formatView) error {
	for _, format := range formats {
		if err := portkinds.CheckCratesOf(w.srcDir, fmt.Sprintf("the format %s of a command", format.Name), cratesOfFormats[format.Name]); err != nil {
			return err
		}

		content, err := formatters.ReadFile("formatting/" + format.Name + ".rs")
		if err != nil {
			return fmt.Errorf("reading the adapter of the format %s: %w", format.Name, err)
		}

		if err := w.add("adapter", format.Name+"_formatter", header+"\n\n"+string(content)); err != nil {
			return err
		}
	}

	data := map[string]any{"Header": header, "Formats": formats}

	if err := w.render(formattingTemplates, "types", "formatting", "formatting_types", data); err != nil {
		return err
	}

	if err := w.render(formattingTemplates, "port", "formatter", "formatter_port", data); err != nil {
		return err
	}

	if err := w.addFormattingController("formatting_controller", data, false, formattingController); err != nil {
		return err
	}

	return w.addFormattingController("formatting_controller_impl", data, true, formattingController+"Impl", formattingController+"Ports")
}

func (w *writer) addFormattingController(name string, data any, implementation bool, exports ...string) error {
	content, err := execute(formattingTemplates, name, data)
	if err != nil {
		return err
	}

	return w.write(controllerLayer, modEntry{Module: generatedPrefix + "_" + name, Exports: exports, Implementation: implementation}, content)
}

var formattingTemplates = template.Must(template.New("formatting").Funcs(template.FuncMap{"quote": configgen.Quote}).Parse(`
{{- define "formatting_types" -}}
{{ .Header }}

use std::collections::BTreeMap;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Format {
{{- range .Formats }}
    {{ .Variant }},
{{- end }}
}

#[derive(Debug, Clone, PartialEq, serde::Serialize)]
#[serde(untagged)]
pub enum Data {
    Nothing,
    Text(String),
    Integer(i64),
    Number(f64),
    Boolean(bool),
    List(Vec<Data>),
    Record(BTreeMap<String, Data>),
}

impl std::str::FromStr for Format {
    type Err = String;

    fn from_str(text: &str) -> Result<Self, String> {
        match text {
{{- range .Formats }}
            {{ quote .Name }} => Ok(Self::{{ .Variant }}),
{{- end }}
            _ => Err(format!("the format {text:?} is unknown")),
        }
    }
}

impl Data {
    pub fn record<const COUNT: usize>(fields: [(&str, Self); COUNT]) -> Self {
        let present = fields.into_iter().filter(|(_, value)| *value != Self::Nothing);

        Self::Record(present.map(|(name, value)| (name.to_string(), value)).collect())
    }

    pub fn with_texts(self, changed: &dyn Fn(&str) -> String) -> Self {
        if let Some(written) = self.written() {
            let text = changed(&written);

            return if text == written { self } else { Self::Text(text) };
        }

        match self {
            Self::List(items) => Self::List(items.into_iter().map(|item| item.with_texts(changed)).collect()),
            Self::Record(fields) => {
                let fields = fields.into_iter();

                Self::Record(fields.map(|(name, value)| (changed(&name), value.with_texts(changed))).collect())
            }
            single => single,
        }
    }

    pub fn items(&self) -> &[Self] {
        match self {
            Self::List(items) => items,
            item => std::slice::from_ref(item),
        }
    }

    pub fn at(&self, place: &[&str]) -> Option<&Self> {
        place.iter().try_fold(self, |holder, name| match holder {
            Self::Record(fields) => fields.get(*name),
            _ => None,
        })
    }

    pub fn in_one_line(&self) -> Option<String> {
        self.written().map(|text| visible(&text))
    }

    fn written(&self) -> Option<String> {
        match self {
            Self::Text(text) => Some(text.clone()),
            Self::Integer(number) => Some(number.to_string()),
            Self::Number(number) => Some(number.to_string()),
            Self::Boolean(value) => Some(value.to_string()),
            Self::Nothing | Self::List(_) | Self::Record(_) => None,
        }
    }
}

fn visible(text: &str) -> String {
    let changes_the_line = |letter| matches!(letter, '\u{200e}' | '\u{200f}' | '\u{2028}'..='\u{202e}' | '\u{2066}'..='\u{2069}');

    let shown = |letter: char| {
        if letter.is_control() || changes_the_line(letter) {
            letter.escape_default().to_string()
        } else {
            letter.to_string()
        }
    };

    text.chars().map(shown).collect()
}

impl From<String> for Data {
    fn from(value: String) -> Self {
        Self::Text(value)
    }
}

impl From<i64> for Data {
    fn from(value: i64) -> Self {
        Self::Integer(value)
    }
}

impl From<f64> for Data {
    fn from(value: f64) -> Self {
        Self::Number(value)
    }
}

impl From<bool> for Data {
    fn from(value: bool) -> Self {
        Self::Boolean(value)
    }
}

impl<T: Into<Data>> From<Option<T>> for Data {
    fn from(value: Option<T>) -> Self {
        value.map_or(Self::Nothing, Into::into)
    }
}

impl<T: Into<Data>> From<Vec<T>> for Data {
    fn from(value: Vec<T>) -> Self {
        Self::List(value.into_iter().map(Into::into).collect())
    }
}

impl<T: Into<Data>> From<BTreeMap<String, T>> for Data {
    fn from(value: BTreeMap<String, T>) -> Self {
        Self::Record(value.into_iter().map(|(name, value)| (name, value.into())).collect())
    }
}
{{ end -}}

{{- define "formatter_port" -}}
{{ .Header }}

use crate::types::formatting::Data;

#[derive(Debug, thiserror::Error)]
#[error("{0}")]
pub struct FormatterError(pub String);

#[cfg_attr(test, mockall::automock)]
pub trait Formatter: Send + Sync {
    fn text(&self, data: &Data) -> Result<String, FormatterError>;
}
{{ end -}}

{{- define "formatting_controller" -}}
{{ .Header }}

use crate::controller::ControllerError;
use crate::types::formatting::{Data, Format};

#[cfg_attr(test, mockall::automock)]
pub trait FormattingController: Send + Sync {
    fn formatted(&self, data: Data, format: Format) -> Result<String, ControllerError>;
}
{{ end -}}

{{- define "formatting_controller_impl" -}}
{{ .Header }}

use std::sync::Arc;

use crate::controller::{ControllerError, FormattingController};
use crate::port::formatter::Formatter;
use crate::types::formatting::{Data, Format};

pub struct FormattingControllerPorts {
{{- range .Formats }}
    pub {{ .Name }}: Arc<dyn Formatter>,
{{- end }}
}

pub struct FormattingControllerImpl {
    ports: FormattingControllerPorts,
}

impl FormattingControllerImpl {
    pub fn new(ports: FormattingControllerPorts) -> Self {
        Self { ports }
    }
}

impl FormattingController for FormattingControllerImpl {
    fn formatted(&self, data: Data, format: Format) -> Result<String, ControllerError> {
        let formatter = match format {
{{- range .Formats }}
            Format::{{ .Variant }} => &self.ports.{{ .Name }},
{{- end }}
        };

        Ok(formatter.text(&data)?)
    }
}
{{ end -}}
`))
