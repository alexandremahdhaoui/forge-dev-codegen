// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package hexrust

import (
	"fmt"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type toolPort struct {
	concretePort

	Struct   string
	Program  string
	Failures []string
	Calls    []toolCall
}

type toolCall struct {
	concreteMethod

	Tool      string
	InputType string
	Fields    []fieldPlan
	Inputs    []string
	Reads     string
}

func (c *toolCall) takeOneInput(module string, takes []controllers.ConcreteArgument) {
	if len(takes) == 0 {
		return
	}

	for _, value := range takes {
		c.Fields = append(c.Fields, fieldPlan{Name: rustname.RustIdent(value.Name), Expr: value.Shape.Rust(rustOfType)})
	}

	c.InputType = rustname.Pascal(c.Name) + "Input"
	c.Takes = []fieldPlan{{Name: "input", Expr: "crate::" + module + "::" + c.InputType}}
}

func (w *writer) toolPortOf(declared controllers.ToolPort) toolPort {
	port := toolPort{
		concretePort: w.portOfConcrete(controllers.ConcretePort{Name: declared.Name, Methods: declared.Tools}),
		Struct:       declared.Name + rustname.Pascal(controllers.ToolAdapter),
		Program:      rustname.RustIdent(declared.Program),
		Failures:     []string{"NotStarted", "NoTool", "Refused", "TooSlow", "Ended", "WrongAnswer"},
	}

	for i, tool := range declared.Tools {
		call := toolCall{concreteMethod: port.Methods[i], Tool: configgen.Quote(tool.Name), Reads: ".map(drop)"}
		call.takeOneInput(rustlayers.Port+"::"+port.Snake, tool.Takes)
		port.Methods[i] = call.concreteMethod

		for _, argument := range tool.Takes {
			name, value := configgen.Quote(argument.Name), "input."+rustname.RustIdent(argument.Name)
			input := fmt.Sprintf("Some((%s, serde_json::json!(%s)))", name, value)

			if argument.Shape.Kind == controllers.Optional {
				input = fmt.Sprintf("%s.map(|value| (%s, serde_json::json!(value)))", value, name)
			}

			call.Inputs = append(call.Inputs, input)
		}

		switch {
		case tool.Answers == nil:
		case tool.Answers.Kind == controllers.String:
			call.Reads = ".and_then(tool_calls::Answer::text)"
		default:
			call.Reads = ".and_then(tool_calls::Answer::typed)"
		}

		port.Calls = append(port.Calls, call)
	}

	return port
}

func (w *writer) addToolPorts(program string) error {
	for _, declared := range w.spec.ToolPorts {
		user := fmt.Sprintf("%s port %q", controllers.ToolKind, declared.Name)
		if err := portkinds.CheckCratesOf(w.srcDir, user, []string{"rustix", "serde", "serde_json", "thiserror"}); err != nil {
			return err
		}

		port, name := w.toolPortOf(declared), rustname.AdapterName(declared.Name, controllers.ToolAdapter)
		if err := w.render(toolTemplates, rustlayers.Port, port.Snake, "port", port); err != nil {
			return err
		}

		if err := w.render(toolTemplates, rustlayers.Adapter, name, "adapter", port); err != nil {
			return err
		}

		if err := w.provide(cellmanifest.Port{Trait: port.Trait, Module: rustlayers.Port + "::" + port.Snake}); err != nil {
			return err
		}

		w.describe(port.injected())

		config := map[string]cellmanifest.ConfigField{}
		for name, field := range declared.Config {
			config[rustname.Snake(name)] = field
		}

		w.adapt(cellmanifest.Adapter{
			Name: name, Type: port.Struct, Module: rustlayers.Adapter + "::" + name, Implements: port.Trait, Config: config, Operations: declared.Operations(),
		})
	}

	if len(w.spec.ToolPorts) == 0 {
		return nil
	}

	for _, alias := range []string{"run_names", "run_programs", "tool_calls"} {
		if err := w.addRuntime(program, rustlayers.Adapter, alias); err != nil {
			return err
		}
	}

	return w.addRuntime(program, rustlayers.Port, failurePort)
}

var toolTemplates = template.Must(template.Must(concreteTemplates.Clone()).Parse(`
{{- define "port" -}}
{{ .Header }}

use crate::port::failure::Cause;

#[derive(Debug, thiserror::Error)]
pub enum {{ .Trait }}Error {
{{- range .Failures }}
    #[error("calling the tool {tool} of {program}")]
    {{ . }} {
        tool: &'static str,
        program: String,
        #[source]
        source: Cause,
    },
{{- end }}
}
{{- range .Calls }}{{ if .InputType }}

pub struct {{ .InputType }} {
{{- range .Fields }}
    pub {{ .Name }}: {{ .Expr }},
{{- end }}
}
{{- end }}{{ end }}

#[cfg_attr(test, mockall::automock)]
pub trait {{ .Trait }}: Send + Sync {
{{- $trait := .Trait }}
{{- range .Methods }}
    fn {{ .Name }}(&self{{ template "parameters" .Takes }}) -> Result<{{ .Answers }}, {{ $trait }}Error>;
{{- end }}
}
{{ end -}}

{{- define "adapter" -}}
{{ .Header }}

use std::path::{Path, PathBuf};
use std::time::Duration;

use crate::adapter::run_names::quoted_path;
use crate::adapter::tool_calls::{self, Failure};
use crate::port::{{ .Snake }}::{{ "{" }}{{ .Trait }}, {{ .Trait }}Error{{ "}" }};

pub struct {{ .Struct }}Config {
    pub {{ .Program }}: PathBuf,
    pub time_limit: Duration,
}

pub struct {{ .Struct }} {
    program: PathBuf,
    time_limit: Duration,
}

impl {{ .Struct }} {
    pub fn new(config: {{ .Struct }}Config) -> Self {
        Self {
            program: config.{{ .Program }},
            time_limit: config.time_limit,
        }
    }
}

fn failed(program: &Path, tool: &'static str) -> impl FnOnce(Failure) -> {{ .Trait }}Error {
    let program = quoted_path(program);

    move |failure| match failure {
{{- $trait := .Trait }}
{{- range .Failures }}
        Failure::{{ . }}(source) => {{ $trait }}Error::{{ . }} { tool, program, source },
{{- end }}
    }
}

impl {{ .Trait }} for {{ .Struct }} {
{{- range $i, $call := .Calls }}
{{- if $i }}
{{ end }}
    fn {{ .Name }}(&self{{ template "parameters" .Takes }}) -> Result<{{ .Answers }}, {{ $trait }}Error> {
        let input = tool_calls::input_of([
{{- range .Inputs }}
            {{ . }},
{{- end }}
        ]);
        tool_calls::call(&self.program, {{ .Tool }}, input, self.time_limit)
            {{ .Reads }}
            .map_err(self::failed(&self.program, {{ .Tool }}))
    }
{{- end }}
}
{{ end -}}
`))
