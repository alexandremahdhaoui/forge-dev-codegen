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
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/commands"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const readOnlySuffix = "_read_only"

type readOnlyField struct {
	Name      string
	Trait     string
	Snake     string
	IsWrapped bool
}

func (w *writer) describe(port injectedPort) {
	port.Header, port.Snake = header, rustname.Snake(port.Trait)
	w.described[port.Trait] = port
}

func (w *writer) describeReads(c controllers.Controller) {
	functions, imports := w.functions.RustReads(c.Name, "crate::")
	if len(functions) == 0 {
		return
	}

	trait := c.Name + "Reads"
	port := injectedPort{Trait: trait, Error: "Cause", Uses: []string{"port::" + c.Snake + "_reads::" + trait, "port::failure::Cause"}}

	if imports != "" {
		port.Uses = append(port.Uses, "types::run::"+imports)
	}

	for _, function := range functions {
		onlyReads := commands.OnlyReads(function.Kind)
		port.Methods = append(port.Methods, injectedMethod{Ident: function.Name, Takes: function.Args, Answers: function.Answers, ReadOnly: onlyReads, Unproven: !onlyReads})
	}

	w.describe(port)
}

func (w *writer) isReadOnly(controller, method string) bool {
	return w.merged.Tool != nil && slices.ContainsFunc(w.merged.Tool.Tool.Commands, func(c cellmanifest.Command) bool {
		return c.ReadOnly && c.Calls == controller+"."+method
	})
}

func (w *writer) readOnlyFields(c controllers.Controller) []readOnlyField {
	w.describeReads(c)

	fields := []readOnlyField{{Name: "reads", Trait: c.Name + "Reads"}}
	for _, trait := range c.Ports {
		fields = append(fields, readOnlyField{Name: rustname.Snake(trait), Trait: trait})
	}

	kept := []readOnlyField{}

	for _, field := range fields {
		port, isDescribed := w.described[field.Trait]
		isCallable := slices.ContainsFunc(port.Methods, func(m injectedMethod) bool { return m.ReadOnly || m.Unproven })

		if !isCallable && (isDescribed || !w.merged.Ports[field.Trait].Port.Infallible) {
			continue
		}

		field.Snake = rustname.Snake(field.Trait)
		field.IsWrapped = slices.ContainsFunc(port.Methods, func(m injectedMethod) bool { return !m.ReadOnly })
		kept = append(kept, field)
	}

	return kept
}

func (w *writer) addReadOnlyPorts(views []controllerView) error {
	added := map[string]bool{}

	for _, view := range views {
		if !view.HasReadOnlyMethods() {
			continue
		}

		for _, field := range view.ReadOnlyFields {
			if !field.IsWrapped || added[field.Trait] {
				continue
			}

			added[field.Trait] = true

			if err := w.render(readOnlyTemplates, rustlayers.Port, field.Snake+readOnlySuffix, "port", w.described[field.Trait]); err != nil {
				return err
			}
		}
	}

	return nil
}

func (p injectedPort) Fails() string {
	if p.Error != "" {
		return p.Error
	}

	return p.Trait + "Error"
}

func (p injectedPort) HasUnproven() bool {
	return slices.ContainsFunc(p.Methods, func(m injectedMethod) bool { return m.Unproven })
}

var readOnlyTemplates = template.Must(template.New("read_only").Parse(`
{{- define "port" -}}
{{ .Header }}
{{ range .Uses }}
#[allow(unused_imports)]
use crate::{{ . }};
{{- end }}
{{- if .HasUnproven }}

mod proof {
    #[diagnostic::on_unimplemented(
        message = "nobody can prove that this function of {{ .Trait }} only reads",
        label = "a command with readOnly: true cannot call this function"
    )]
    pub trait OnlyReads {}
}
{{- end }}

#[derive(Clone, Copy)]
pub struct {{ .Trait }}ReadOnly<'a>(&'a dyn {{ .Trait }});

impl<'a> {{ .Trait }}ReadOnly<'a> {
    pub fn new(port: &'a dyn {{ .Trait }}) -> Self {
        Self(port)
    }
{{- $port := . }}
{{- range .Methods }}{{ if or .ReadOnly .Unproven }}

    pub fn {{ .Ident }}(&self{{ if .Takes }}, {{ .Takes }}{{ end }}) -> Result<{{ .Answers }}, {{ $port.Fails }}>
{{- if .Unproven }}
    where
        Self: proof::OnlyReads,
    {
{{- else }} {
{{- end }}
        self.0.{{ .Ident }}({{ .Passes }})
    }
{{- end }}{{ end }}
}
{{ end -}}
`))
