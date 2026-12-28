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
	"slices"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type fieldView struct {
	Name    string
	Ident   string
	Type    string
	Renamed bool
	Secret  bool
	Hidden  bool
	Serde   string
}

type variantView struct {
	Variant string
	Text    string
}

type typeView struct {
	Name        string
	Snake       string
	Fields      []fieldView
	Values      []variantView
	Stored      bool
	HasSecret   bool
	UsesPresent bool
	Refusal     string
}

func (v typeView) HidesAField() bool {
	return slices.ContainsFunc(v.Fields, func(f fieldView) bool { return f.Hidden })
}

func (v typeView) WithoutSecrets() typeView {
	return typeView{
		Name:   controllers.StoredPrefix + v.Name,
		Fields: slices.DeleteFunc(slices.Clone(v.Fields), func(f fieldView) bool { return f.Secret }),
		Stored: true,
	}
}

func viewOfType(t controllers.Type, stored bool) typeView {
	v := typeView{Name: t.Name, Snake: t.Snake, Stored: stored, HasSecret: t.HoldsSecret()}
	v.Refusal = "the value is not one of " + strings.Join(t.Values, ", ")

	for _, value := range t.Values {
		v.Values = append(v.Values, variantView{Variant: rustname.Pascal(value), Text: value})
	}

	for _, f := range t.Fields {
		field := fieldView{
			Name:    f.Name,
			Ident:   f.Ident,
			Type:    f.Shape.Rust(func(name string) string { return "super::" + rustname.Snake(name) + "::" + name }),
			Renamed: rustname.Snake(f.Name) != f.Name,
			Secret:  f.Secret,
			Hidden:  f.IsHidden(),
		}

		if f.Shape.Kind == controllers.Optional {
			field.Serde = `default, skip_serializing_if = "Option::is_none"`

			if f.Shape.Item.Kind == controllers.Optional {
				field.Serde += `, deserialize_with = "present"`
				v.UsesPresent = v.UsesPresent || stored
			}
		}

		v.Fields = append(v.Fields, field)
	}

	return v
}

func (w *writer) addTypes() error {
	stored, sent := w.spec.TypesOfRows(), w.spec.TypesOfTools()

	for _, t := range w.spec.Types {
		v := viewOfType(t, stored[t.Name] || sent[t.Name])

		if err := w.render(typeTemplates, "types", v.Snake, "type", map[string]any{"Header": header, "Type": v}); err != nil {
			return err
		}
	}

	return nil
}

var typeTemplates = template.Must(template.Must(storeTemplates.Clone()).Funcs(template.FuncMap{"quote": configgen.Quote}).Parse(`
{{- define "type" -}}
{{ .Header }}
{{ if .Type.Values }}{{ template "enum" .Type }}{{ else }}{{ template "struct" .Type }}{{ end }}
{{- end -}}

{{- define "enum" }}
#[derive(Debug, Clone, Copy, PartialEq, Eq{{ template "serde" . }})]
pub enum {{ .Name }} {
{{- $stored := .Stored }}
{{- range .Values }}
{{- if $stored }}
    #[serde(rename = {{ quote .Text }})]
{{- end }}
    {{ .Variant }},
{{- end }}
}

impl {{ .Name }} {
    pub fn as_str(&self) -> &'static str {
        match self {
{{- range .Values }}
            Self::{{ .Variant }} => {{ quote .Text }},
{{- end }}
        }
    }
}

impl std::str::FromStr for {{ .Name }} {
    type Err = String;

    fn from_str(text: &str) -> Result<Self, String> {
        match text {
{{- range .Values }}
            {{ quote .Text }} => Ok(Self::{{ .Variant }}),
{{- end }}
            _ => Err({{ quote .Refusal }}.to_string()),
        }
    }
}
{{ end -}}

{{- define "serde" }}{{ if .Stored }}, serde::Serialize, serde::Deserialize{{ end }}{{ end -}}

{{- define "serde_field" }}
{{- if .Renamed }}
    #[serde(rename = "{{ .Name }}")]
{{- end }}
{{- if .Serde }}
    #[serde({{ .Serde }})]
{{- end }}
{{- end -}}

{{- define "fields" }}
{{- $stored := .Stored }}
#[derive({{ if not .HidesAField }}Debug, {{ end }}Clone, PartialEq{{ template "serde" . }})]
pub struct {{ .Name }} {
{{- range .Fields }}
{{- if $stored }}{{ template "serde_field" . }}{{ end }}
    pub {{ .Ident }}: {{ .Type }},
{{- end }}
}
{{- if .HidesAField }}

impl std::fmt::Debug for {{ .Name }} {
{{- template "hiding_debug" . }}
}
{{- end }}
{{- end -}}

{{- define "struct" }}
{{- template "fields" . }}
{{- if and .HasSecret .Stored }}
{{ template "fields" .WithoutSecrets }}

impl From<{{ .Name }}> for Stored{{ .Name }} {
    fn from(v: {{ .Name }}) -> Self {
        Self {
{{- range .Fields }}
{{- if not .Secret }}
            {{ .Ident }}: v.{{ .Ident }},
{{- end }}
{{- end }}
        }
    }
}
{{- end }}
{{- if .UsesPresent }}
{{ template "present" }}
{{- end }}
{{ end -}}
`))
