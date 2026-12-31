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
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/repeats"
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
	view["Repeated"] = repeats.Rust(slices.ContainsFunc(c.service.Rpcs, func(r Rpc) bool { return r.OnlyReads }))

	files, err := c.filesOf("client", view, converter)

	operations := make([]cellmanifest.Operation, 0, len(c.service.Rpcs))
	for _, r := range c.service.Rpcs {
		operations = append(operations, cellmanifest.Operation{Name: r.Name, MayBeRepeated: r.OnlyReads})
	}

	manifest.Provides.Ports = []cellmanifest.Port{port}
	manifest.Provides.Adapters = []cellmanifest.Adapter{{
		Name: c.name, Type: rustname.Pascal(base) + "GrpcClient", Module: "adapter::" + c.name, Implements: port.Trait, Fallible: true, Operations: operations,
		Config: map[string]cellmanifest.ConfigField{
			"endpoint":                  {Type: cellmanifest.FieldTypeString, Required: true, Description: "The grpc endpoint the " + c.name + " dials"},
			cellmanifest.TimeLimitField: cellmanifest.TimeLimit(c.name),

			cellmanifest.MaxConcurrentCallsField: cellmanifest.MaxConcurrentCalls(c.name),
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

		port.Rpcs = append(port.Rpcs, cellmanifest.Rpc{Name: r.Name, Request: request, Reply: reply, ReadOnly: r.OnlyReads})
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
use ` + wire.PathOfRequestIDs + `::RequestIds;
{{ template "pb" . }}
pub struct {{ .Struct }}Config {
    pub endpoint: String,
    pub time_limit: std::time::Duration,
    pub max_concurrent_calls: Option<u32>,
}

#[derive(Debug, thiserror::Error)]
pub enum {{ .Struct }}Error {
    #[error("reading the endpoint of the grpc client, which is not shown because it may contain a secret, expected a URL like http://127.0.0.1:8080")]
    Endpoint {
        #[source]
        source: tonic::transport::Error,
    },
}

pub struct {{ .Struct }} {
    channel: tonic::transport::Channel,
    time_limit: std::time::Duration,
    free_places: Option<(u32, tokio::sync::Semaphore)>,
}

impl {{ .Struct }} {
    pub fn new(config: {{ .Struct }}Config) -> Result<Self, {{ .Struct }}Error> {
        let channel = tonic::transport::Endpoint::from_shared(config.endpoint)
            .map_err(|source| {{ .Struct }}Error::Endpoint { source })?
            .connect_lazy();

        Ok(Self {
            channel,
            time_limit: config.time_limit,
            free_places: config.max_concurrent_calls.map(|calls| (calls, tokio::sync::Semaphore::new(calls as usize))),
        })
    }
}

impl {{ .Trait }} for {{ .Struct }} {
{{- $c := . }}
{{- range $i, $rpc := .Rpcs }}
{{- if $i }}
{{ end }}
    fn {{ .Ident }}(&self, request: {{ .Request }}) -> Result<{{ .Response }}, {{ $c.Trait }}Error> {
        let attempt = |request: pb::{{ .Request }}| {
            let mut client = pb::{{ $c.ClientModule }}::{{ $c.Service }}Client::new(self.channel.clone());

            async move { client.{{ .Ident }}(with_trace(request)).await.map_err(|status| failure("{{ .Name }}", status)) }
        };

        let call = repeated(
            {{ .Pauses }},
            pb::{{ .Request }}::from(request),
            |request| Some(request.to_owned()),
            attempt,
        );

        let ended = |message| {{ $c.Trait }}Error::Runtime {
            operation: "{{ .Name }}".to_string(),
            message,
            source: None,
        };

        tokio::task::block_in_place(|| {
            tokio::runtime::Handle::current().block_on(within(self.time_limit, self.free_places.as_ref(), "{{ .Name }}", call, ended))
        })
        .map(|response| {{ .Response }}::from(response.into_inner()))
    }
{{- end }}
}

fn with_trace<T>(message: T) -> tonic::Request<T> {
    let mut request = tonic::Request::new(message);

    if let Some(trace_parent) = RequestIds::current().and_then(|ids| ids.trace_parent().parse().ok()) {
        request.metadata_mut().insert("` + wire.TraceHeader + `", trace_parent);
    }

    request
}

{{ .Repeated }}
fn failure(operation: &str, status: tonic::Status) -> Failure<{{ .Trait }}Error> {
    Failure {
        may_pass: matches!(
            status.code(),
            tonic::Code::Unavailable
                | tonic::Code::DeadlineExceeded
                | tonic::Code::ResourceExhausted
                | tonic::Code::Internal
                | tonic::Code::Unknown
        ),
        error: decode_status(operation, status),
    }
}

fn decode_status(operation: &str, status: tonic::Status) -> {{ .Trait }}Error {
    let operation = operation.to_string();
    let message = status.message().to_string();
    let own_type = status.metadata().get(ERROR_TYPE).and_then(|value| value.to_str().ok());
    let error_type = match status.code() {
        _ if own_type.is_some() => own_type,
        _ if std::error::Error::source(&status).is_some() => None,
{{- range .Codes }}
        tonic::Code::{{ .Name }} => Some("{{ .StandardError.Name }}"),
{{- end }}
        _ => None,
    };

    match error_type {
        Some(error_type) => {{ .Trait }}Error::Refused {
            operation,
            error_type: error_type.to_string(),
            message,
        },
        None => {{ .Trait }}Error::Runtime {
            operation,
            message: format!("{:?}: {message}", status.code()),
            source: Some(Box::new(status)),
        },
    }
}
{{ end -}}
`
