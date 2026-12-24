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

package grpcrust

import (
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

var cratesOfAClient = []string{"prost", "thiserror", "tokio", "tonic", "tonic-prost"}

func (c cell) client(layout wire.Layout) ([]File, cellmanifest.Manifest, error) {
	manifest := cellmanifest.Manifest{}

	base, err := layout.Client()
	if err != nil {
		return nil, manifest, err
	}

	if err := portkinds.CheckCratesOf(c.root, "a client for gRPC", cratesOfAClient); err != nil {
		return nil, manifest, err
	}

	module := "types::" + base + "_messages"
	converter := wire.Mirror(MessagesIn(c.module+"::pb", c.spec), func(name string) string { return "crate::" + module + "::" + name })
	view := c.protoView()
	rpcs := make([]rpcView, 0, len(c.service.Rpcs))
	roots := []string{}

	for _, r := range c.service.Rpcs {
		if _, _, err := converter.Whole("request", rustname.Pascal(r.Request), r.Request); err != nil {
			return nil, manifest, err
		}

		if _, _, err := converter.WholeInto("reply", r.Response, rustname.Pascal(r.Response)); err != nil {
			return nil, manifest, err
		}

		rpcs = append(rpcs, c.rpc(r))
		roots = append(roots, r.Request, r.Response)
	}

	port, err := PortOf(c.spec, c.name, module)
	if err != nil {
		return nil, manifest, err
	}

	types := []string{}
	for _, name := range roots {
		types = append(types, rustname.Pascal(name))
	}

	slices.Sort(types)

	view["Rpcs"], view["Types"], view["Messages"] = rpcs, slices.Compact(types), module
	view["Trait"], view["Struct"] = port.Trait, rustname.Pascal(base)+"GrpcClient"

	files, err := c.filesOf("client", view, converter)

	manifest.Provides.Ports = []cellmanifest.Port{port}
	manifest.Provides.Adapters = []cellmanifest.Adapter{{
		Name: c.name, Type: rustname.Pascal(base) + "GrpcClient", Module: "adapter::" + c.name, Implements: port.Trait, Fallible: true,
		Config: map[string]cellmanifest.ConfigField{
			"endpoint": {Type: cellmanifest.FieldTypeString, Required: true, Description: "The grpc endpoint the " + c.name + " dials"},
		},
	}}

	return files, manifest, err
}

func PortOf(spec *Spec, cell, module string) (cellmanifest.Port, error) {
	port := cellmanifest.Port{Trait: rustname.Pascal(cell), Module: "port::" + cell}
	roots := []string{}

	for _, r := range spec.Services[0].Rpcs {
		request, err := manifestMessage(spec, r.Request, module)
		if err != nil {
			return port, err
		}

		reply, err := manifestMessage(spec, r.Response, module)
		if err != nil {
			return port, err
		}

		port.Rpcs = append(port.Rpcs, cellmanifest.Rpc{Name: r.Name, Request: request, Reply: reply})
		roots = append(roots, r.Request, r.Response)
	}

	reached, err := Closure(spec, roots)
	if err != nil {
		return port, err
	}

	for _, m := range reached {
		if slices.Contains(roots, m.Name) {
			continue
		}

		message, err := manifestMessage(spec, m.Name, module)
		if err != nil {
			return port, err
		}

		port.Messages = append(port.Messages, message)
	}

	return port, nil
}

const clientTemplate = `
{{- define "client" -}}
{{ .Header }}

use crate::port::{{ .Cell }}::{ {{- .Trait }}, {{ .Trait }}Error};
use crate::{{ .Messages }}::{ {{- range $i, $t := .Types }}{{ if $i }}, {{ end }}{{ $t }}{{ end -}} };
{{ template "pb" . }}
pub struct {{ .Struct }}Config {
    pub endpoint: String,
}

#[derive(Debug, thiserror::Error)]
pub enum {{ .Struct }}Error {
    #[error("reading the grpc endpoint {endpoint:?}")]
    Endpoint {
        endpoint: String,
        #[source]
        source: tonic::transport::Error,
    },
}

pub struct {{ .Struct }} {
    channel: tonic::transport::Channel,
}

impl {{ .Struct }} {
    pub fn new(config: {{ .Struct }}Config) -> Result<Self, {{ .Struct }}Error> {
        let endpoint = config.endpoint;

        let channel = tonic::transport::Endpoint::from_shared(endpoint.clone())
            .map_err(|source| {{ .Struct }}Error::Endpoint { endpoint, source })?
            .connect_lazy();

        Ok(Self { channel })
    }
}

impl {{ .Trait }} for {{ .Struct }} {
{{- $c := . }}
{{- range $i, $rpc := .Rpcs }}
{{- if $i }}
{{ end }}
    fn {{ .Ident }}(&self, request: {{ .Request }}) -> Result<{{ .Response }}, {{ $c.Trait }}Error> {
        let channel = self.channel.clone();

        tokio::task::block_in_place(|| {
            tokio::runtime::Handle::current().block_on(async move {
                let mut client = pb::{{ $c.ClientModule }}::{{ $c.Service }}Client::new(channel);

                client
                    .{{ .Ident }}(pb::{{ .Request }}::from(request))
                    .await
                    .map(|response| {{ .Response }}::from(response.into_inner()))
                    .map_err(|status| decode_status("{{ .Name }}", status))
            })
        })
    }
{{- end }}
}

fn decode_status(operation: &str, status: tonic::Status) -> {{ .Trait }}Error {
    let operation = operation.to_string();
    let message = status.message().to_string();

    match status.code() {
        tonic::Code::{{ .Runtime.GrpcCode }} => {{ .Trait }}Error::{{ .Runtime.Variant }} {
            operation,
            message,
            source: None,
        },
{{- range .Taxonomy }}
        tonic::Code::{{ .GrpcCode }} => {{ $c.Trait }}Error::{{ .Variant }} { operation, message },
{{- end }}
        code => {{ .Trait }}Error::{{ .Runtime.Variant }} {
            operation,
            message: format!("{code:?}: {message}"),
            source: Some(Box::new(status)),
        },
    }
}
{{ end -}}
`
