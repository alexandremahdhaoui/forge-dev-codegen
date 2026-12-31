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

package portkinds

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/surface"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const Rust = "rust"

var bodyFiles = map[string]string{Go: "body.go.tmpl", Rust: "body.rs"}

const (
	scalarString = "string"
	scalarUint64 = "uint64"
)

type rustScalar struct {
	Takes   string
	Answers string
}

var rustScalars = map[string]rustScalar{
	scalarString: {Takes: "&str", Answers: "String"},
	scalarUint64: {Takes: "u64", Answers: "u64"},
}

var bodyFunctions = template.FuncMap{"camel": surface.Camel, "quote": strconv.Quote, "rustStrings": rustStrings}

func rustStrings(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, `"`+strings.ReplaceAll(strings.ReplaceAll(value, `\`, `\\`), `"`, `\"`)+`"`)
	}

	return strings.Join(quoted, ", ")
}

type File struct {
	Layer   string
	Alias   string
	Origin  string
	Content string
}

type portData struct {
	Name  string
	Snake string
	Error string
}

type RustMethod struct {
	Name    string
	Args    string
	Answers string
}

type adapterData struct {
	Struct string
	Config string
}

type bodyData struct {
	Header    string
	CratePath string
	Port      portData
	Imports   []Schema
	Methods   []RustMethod
	Adapter   adapterData
	Spec      map[string]interface{}
}

func (p Port) RustMethods() ([]RustMethod, []Schema) {
	methods, types := []RustMethod{}, []Schema{}
	imports := map[string]Schema{}

	for _, method := range p.methods {
		args := make([]string, 0, len(method.Takes))

		for _, argument := range method.Takes {
			name := rustScalars[argument.Type].Takes
			if schema, held := p.schemas[argument.Type]; held {
				name = schema.Name
				imports[name] = schema
			}

			args = append(args, argument.Name+": "+name)
		}

		answers := rustScalars[method.Answers].Answers
		if schema, held := p.schemas[method.Answers]; held {
			answers = schema.Name
			imports[answers] = schema
		}

		if setting, held := p.settings[method.Answers]; held {
			answers = setting.Rust
		}

		methods = append(methods, RustMethod{Name: method.Name, Args: strings.Join(args, ", "), Answers: answers})
	}

	for _, name := range sortedKeys(imports) {
		types = append(types, imports[name])
	}

	return methods, types
}

func (p Port) RustFiles(header, cratePath string) ([]File, error) {
	data := bodyData{
		Header:    header,
		CratePath: cratePath,
		Port:      portData{Name: p.Name, Snake: p.Snake, Error: p.Error},
	}

	data.Methods, data.Imports = p.RustMethods()

	content, err := execute(rustPort, "port", data)
	if err != nil {
		return nil, fmt.Errorf("rendering the %s port %q: %w", p.Kind, p.Name, err)
	}

	files := []File{{Layer: "port", Alias: p.Snake, Origin: p.Kind + "_port", Content: content}}

	for _, adapter := range p.adapters {
		data.Adapter = adapterData{Struct: p.structOf(adapter), Config: p.structOf(adapter) + "Config"}
		data.Spec = map[string]interface{}{adapter.kind: adapter.settings}

		for setting, schema := range p.schemas {
			data.Spec[setting] = schema
		}

		for setting, held := range p.settings {
			data.Spec[setting] = held
		}

		content, err := execute(p.body.body, adapter.kind, data)
		if err != nil {
			return nil, fmt.Errorf("rendering the %s adapter of the %s port %q: %w", adapter.kind, p.Kind, p.Name, err)
		}

		files = append(files, File{Layer: "adapter", Alias: p.Snake + "_" + adapter.kind, Origin: p.Kind + "_" + adapter.kind, Content: content})
	}

	return files, nil
}

func (p Port) structOf(adapter portAdapter) string {
	return p.Name + rustname.Pascal(adapter.kind)
}

func (p Port) operations() []cellmanifest.Operation {
	names := make([]string, 0, len(p.methods))
	for _, method := range p.methods {
		names = append(names, method.Name)
	}

	return cellmanifest.OperationsThatRunOnce(names...)
}

func (p Port) Provides(modulePrefix string) (cellmanifest.Port, []cellmanifest.Adapter) {
	adapters := make([]cellmanifest.Adapter, 0, len(p.adapters))
	settings := map[string]string{}

	for setting, held := range p.settings {
		settings[setting] = held.expr()
	}

	for _, adapter := range p.adapters {
		adapters = append(adapters, cellmanifest.Adapter{
			Name:       rustname.AdapterName(p.Name, adapter.kind),
			Type:       p.structOf(adapter),
			Module:     modulePrefix + "adapter::" + p.Snake + "_" + adapter.kind,
			Implements: p.Name,
			Config:     adapter.config,
			Settings:   settings,
			Operations: p.operations(),
		})
	}

	return cellmanifest.Port{Trait: p.Name, Module: modulePrefix + "port::" + p.Snake, Infallible: p.Error == ""}, adapters
}

func execute(body *template.Template, name string, data bodyData) (string, error) {
	var buffer bytes.Buffer
	if err := body.ExecuteTemplate(&buffer, name, data); err != nil {
		return "", err
	}

	return buffer.String(), nil
}

var rustPort = template.Must(template.New("rust").Parse(`
{{- define "port" -}}
{{ .Header }}

{{ range .Imports -}}
use {{ $.CratePath }}types::{{ .Snake }}::{{ .Name }};
{{ end }}
{{- if .Imports }}
{{ end }}
{{- if .Port.Error }}#[derive(Debug)]
pub enum {{ .Port.Error }} {
    Refused { method: String, reason: String },
    Call {
        method: String,
        source: Box<dyn std::error::Error + Send + Sync>,
    },
    Unavailable {
        method: String,
        reason: &'static str,
        source: Box<dyn std::error::Error + Send + Sync>,
    },
}

impl std::fmt::Display for {{ .Port.Error }} {
    fn fmt(&self, f: &mut std::fmt::Formatter) -> std::fmt::Result {
        match self {
            Self::Refused { reason, .. } => f.write_str(reason),
            Self::Call { source, .. } => source.fmt(f),
            Self::Unavailable { reason, .. } => f.write_str(reason),
        }
    }
}

impl std::error::Error for {{ .Port.Error }} {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::Refused { .. } => None,
            Self::Call { source, .. } => source.source(),
            Self::Unavailable { source, .. } => Some(source.as_ref()),
        }
    }
}

impl {{ .Port.Error }} {
    pub fn subject(&self) -> String {
        match self {
            Self::Refused { method, .. } | Self::Call { method, .. } | Self::Unavailable { method, .. } => method.clone(),
        }
    }
}

{{ end -}}
#[cfg_attr(test, mockall::automock)]
pub trait {{ .Port.Name }}: Send + Sync {
{{- range .Methods }}
    fn {{ .Name }}(&self{{ if .Args }}, {{ .Args }}{{ end }}) -> {{ if $.Port.Error }}Result<{{ .Answers }}, {{ $.Port.Error }}>{{ else }}{{ .Answers }}{{ end }};
{{- end }}
}
{{ end -}}
`))
