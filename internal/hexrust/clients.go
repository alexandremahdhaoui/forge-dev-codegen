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
	"fmt"
	"slices"
	"strings"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/crateports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type messageView struct {
	Name   string
	Fields []messageFieldView
}

type messageFieldView struct {
	Ident string
	Type  string
}

type clientMethodView struct {
	Ident    string
	Request  string
	Reply    string
	ReadOnly bool
}

type clientView struct {
	Header   string
	Trait    string
	Messages string
	Types    []string
	Methods  []clientMethodView
}

func portsOf(merged cellmanifest.Merged) []cellmanifest.Port {
	ports := []cellmanifest.Port{}
	for _, trait := range sortedKeys(merged.Ports) {
		ports = append(ports, merged.Ports[trait].Port)
	}

	return ports
}

func (w *writer) addClients() error {
	for _, trait := range sortedKeys(w.merged.Ports) {
		entry := w.merged.Ports[trait]
		if len(entry.Port.Rpcs) == 0 {
			continue
		}

		if err := w.addClient(entry.Port); err != nil {
			return fmt.Errorf("cell %q: port %s: %w", entry.Cell, trait, err)
		}
	}

	return nil
}

func (w *writer) addClient(port cellmanifest.Port) error {
	v := clientView{Header: header, Trait: port.Trait}
	messages := slices.Clone(port.Messages)

	for _, rpc := range port.Rpcs {
		reply := rpc.Reply.Type
		if rpc.Stream {
			reply = "crate::" + wire.PathOfEvents + "<" + reply + ">"

			if err := w.addEvents(); err != nil {
				return err
			}
		}

		v.Methods = append(v.Methods, clientMethodView{Ident: rustname.RustIdent(rpc.Name), Request: rpc.Request.Type, Reply: reply, ReadOnly: rpc.ReadOnly})
		v.Types = append(v.Types, rpc.Request.Type, rpc.Reply.Type)
		messages = append(messages, rpc.Request, rpc.Reply)
	}

	slices.Sort(v.Types)
	v.Types = slices.Compact(v.Types)

	views := map[string]messageView{}

	for _, message := range messages {
		if message.Module != messages[0].Module {
			return fmt.Errorf("its messages %s and %s stand in two modules, one client has one module", messages[0].Type, message.Type)
		}

		views[message.Type] = viewOfMessage(message)
	}

	module, inTypes := strings.CutPrefix(messages[0].Module, "types::")
	portModule, inPorts := strings.CutPrefix(port.Module, "port::")

	if !inTypes || !inPorts {
		return fmt.Errorf("the module of a port starts with port:: and the module of a message with types::, not %s and %s", port.Module, messages[0].Module)
	}

	v.Messages = messages[0].Module
	sorted := []messageView{}

	for _, name := range sortedKeys(views) {
		sorted = append(sorted, views[name])
	}

	if err := w.render(clientTemplates, "types", module, "messages", map[string]any{"Header": header, "Messages": sorted}); err != nil {
		return err
	}

	w.injectInto(v.injected(port.Module))

	return w.render(clientTemplates, "port", portModule, "client_port", v)
}

func viewOfMessage(message cellmanifest.Message) messageView {
	v := messageView{Name: message.Type}

	for _, f := range message.Fields {
		v.Fields = append(v.Fields, messageFieldView{Ident: rustname.RustIdent(f.Name), Type: crateports.FieldType(f, "")})
	}

	return v
}

func (w *writer) addLogin(clients []cellmanifest.Port) error {
	login := w.spec.Login
	if login == nil {
		return nil
	}

	trait := crateports.TicketVerifierPort
	ofTheTable := slices.DeleteFunc(slices.Clone(login.Adapters), func(kind string) bool { return kind == crateports.ClientAdapterKind })

	port, err := crateports.TicketVerifier(portkinds.Rust, ofTheTable)
	if err != nil {
		return fmt.Errorf("login: %w", err)
	}

	files, err := port.RustFiles(header, "crate::")
	if err != nil {
		return fmt.Errorf("login: %w", err)
	}

	if err := w.addPortFiles(files); err != nil {
		return err
	}

	declared, adapters := port.Provides("")
	if err := w.provide(declared); err != nil {
		return err
	}

	for i := range adapters {
		adapters[i].Fallible = true
	}

	w.adapt(adapters...)
	w.injectInto(injectedKind(port))

	if err := w.add("types", "subject", crateports.SubjectSource(header)); err != nil {
		return err
	}

	if login.Client == nil {
		return nil
	}

	call, err := crateports.ResolveClient(trait, *login.Client, clients, crateports.TicketVerifierSources())
	if err != nil {
		return fmt.Errorf("login: %w", err)
	}

	assigned, err := crateports.ResolveSubject(trait, *login.Client, call.Rpc.Reply)
	if err != nil {
		return fmt.Errorf("login: %w", err)
	}

	shape := crateports.TicketVerifierClientShape(call, *login.Client, assigned, crateports.LoginServerErrors{
		Unavailable: controllers.ServiceUnavailable.Name, NotAboutTheTicket: controllers.ErrorsNotAboutTheTicket(),
	})
	module := crateports.ClientModule(trait)

	w.adapt(cellmanifest.Adapter{
		Name:       rustname.AdapterName(trait, crateports.ClientAdapterKind),
		Type:       shape.Struct,
		Module:     "adapter::" + module,
		Implements: trait,
		Ports:      []string{call.Port.Trait},
		Rpc:        call.Rpc.Name,
	})

	return w.add("adapter", module, crateports.ClientSource(shape, header))
}

var clientTemplates = template.Must(template.New("clients").Parse(`
{{- define "messages" -}}
{{ .Header }}
{{ range .Messages }}
#[derive(Debug, Clone, PartialEq)]
pub struct {{ .Name }} {
{{- range .Fields }}
    pub {{ .Ident }}: {{ .Type }},
{{- end }}
}
{{ end -}}
{{ end -}}

{{- define "client_port" -}}
{{ .Header }}

{{ range .Types -}}
use crate::{{ $.Messages }}::{{ . }};
{{ end }}
#[derive(Debug, thiserror::Error)]
pub enum {{ .Trait }}Error {
    #[error("calling {operation:?}: {message}")]
    Runtime {
        operation: String,
        message: String,
        #[source]
        source: Option<Box<dyn std::error::Error + Send + Sync>>,
    },
    #[error("calling {operation:?}: refused with {error_type}: {message}")]
    Refused {
        operation: String,
        error_type: String,
        message: String,
    },
}

impl {{ .Trait }}Error {
    pub fn subject(&self) -> String {
        match self {
            Self::Runtime { operation, .. } | Self::Refused { operation, .. } => operation.clone(),
        }
    }
}

#[cfg_attr(test, mockall::automock)]
pub trait {{ .Trait }}: Send + Sync {
{{- range .Methods }}
    fn {{ .Ident }}(&self, request: {{ .Request }}) -> Result<{{ .Reply }}, {{ $.Trait }}Error>;
{{- end }}
}
{{ end -}}
`))
