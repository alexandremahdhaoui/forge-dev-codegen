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
	"errors"
	"fmt"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/observability"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type controllerView struct {
	Trait string
	Ident string
}

var cratesOfADriver = []string{"prost", "thiserror", "tokio", "tonic", "tonic-prost"}

func (c cell) driver(layout wire.Layout) ([]File, cellmanifest.Manifest, error) {
	manifest := cellmanifest.Manifest{}

	if err := portkinds.CheckCratesOf(c.root, "a driver for gRPC", cratesOfADriver); err != nil {
		return nil, manifest, err
	}

	program, err := controllers.Read(c.root)
	if err != nil {
		return nil, manifest, err
	}

	surface := make([]string, 0, len(c.service.Rpcs))
	for _, r := range c.service.Rpcs {
		surface = append(surface, r.Name)
	}

	bound, called, err := wire.Bind(layout.Calls, "rpc", surface, program)
	if err != nil {
		return nil, manifest, wire.InLayout(err)
	}

	traits, err := program.Traits(called)
	if err != nil {
		return nil, manifest, err
	}

	converter := wire.For(program, MessagesIn(c.module+"::pb", c.spec))
	view := c.protoView()
	rpcs := make([]rpcView, 0, len(c.service.Rpcs))
	mistakes := []error{}

	for _, r := range c.service.Rpcs {
		handler, err := c.handler(r, bound[r.Name], converter)
		if err != nil {
			wrong := fmt.Errorf("rpc %s calls %s.%s: %w", r.Name, bound[r.Name].Controller.Name, bound[r.Name].Method.Name, err)
			mistakes = append(mistakes, wire.InLayout(wrong, "calls", r.Name))
		}

		view["UsesInvalid"] = view["UsesInvalid"] == true || strings.Contains(strings.Join(handler.Lines, ""), "request_not_valid(")
		rpcs = append(rpcs, handler)
	}

	if err := errors.Join(mistakes...); err != nil {
		return nil, manifest, err
	}

	declared := make([]controllerView, 0, len(traits))
	for _, trait := range traits {
		declared = append(declared, controllerView{Trait: trait, Ident: rustname.Snake(trait)})
	}

	view["Rpcs"], view["Controllers"] = rpcs, declared

	files, err := c.filesOf("driver", view, converter)
	if err != nil {
		return nil, manifest, err
	}

	connection, err := render("connection", view)
	files = append(files, File{Path: connectionFile, Content: connection})

	manifest.Provides.Drivers = []cellmanifest.Driver{{
		Name: c.name, Type: "GrpcDriver", Module: "driver::" + c.name, Protocol: cellmanifest.ProtocolTCP, Drains: true, Calls: called,
		Metrics: observability.MetricsOfGRPC(), Operations: surface,
		Config: map[string]cellmanifest.ConfigField{
			"addr":                             {Type: cellmanifest.FieldTypeString, Default: DefaultAddress, Description: "The host and port the grpc driver binds"},
			cellmanifest.OpenRequestsField:     cellmanifest.OpenRequests(c.name),
			cellmanifest.RequestTimeLimitField: cellmanifest.RequestTimeLimit(c.name),
		},
	}}

	return files, manifest, err
}

func checkForm(r Rpc, call wire.BoundCall, reply wire.Message) error {
	switch method := call.Method; {
	case method.Changes:
		return fmt.Errorf("the method changes something, and only a command can show the changes and ask")
	case method.Subject:
		return fmt.Errorf("the method needs a subject, and a gRPC request carries no ticket")
	case method.Stream != "":
		return fmt.Errorf("the method gives a stream, and the rpc answers one message")
	case method.Answer == nil && len(reply.Fields) > 0:
		return fmt.Errorf("the rpc answers %s, and the method has no answer", r.Response)
	case len(reply.Fields) == 0:
		return call.RefuseReply("the message " + r.Response + " has no field")
	default:
		return nil
	}
}

func (c cell) handler(r Rpc, call wire.BoundCall, converter *wire.Converter) (rpcView, error) {
	request, reply := converter.Messages[r.Request], converter.Messages[r.Response]
	if err := checkForm(r, call, reply); err != nil {
		return rpcView{}, err
	}

	handler := c.rpc(r)
	handler.Parameter = "_request"

	sources := make([]wire.Source, 0, len(request.Fields))
	for _, f := range request.Fields {
		sources = append(sources, wire.Source{Field: f, Message: r.Request, Place: r.Request + "." + f.Name, Expr: "message." + f.Ident})
	}

	if len(sources) > 0 {
		handler.Parameter = "request"
		handler.Lines = []string{"let message = request.into_inner();"}
	}

	argument, err := converter.Argument(sources, call, atPlace)
	if err != nil {
		return rpcView{}, err
	}

	if argument != "" {
		lines, err := linesOfAnInput(converter, sources, call)
		if err != nil {
			return rpcView{}, err
		}

		handler.Lines = append(handler.Lines, lines...)
		argument = "input"
	}

	called := fmt.Sprintf("tokio::task::block_in_place(|| self.%s.%s(%s)).map_err(status_of)?;", rustname.Snake(call.Controller.Name+"Controller"), call.Method.Ident, argument)

	if len(reply.Fields) == 0 {
		handler.Lines = append(handler.Lines, called)
		handler.Answer = "pb::" + handler.Response + " {}"

		return handler, nil
	}

	handler.Lines = append(handler.Lines, "let answer = "+called)
	handler.Answer, err = converter.Answer("answer", *call.Method.Answer, call.Reply, r.Response, func(string) string { return "|cause| internal_error(&cause)" })

	return handler, err
}

func atPlace(place string) string {
	return fmt.Sprintf("|cause| mistakes.push((%q, cause))", place)
}

func linesOfAnInput(converter *wire.Converter, sources []wire.Source, call wire.BoundCall) ([]string, error) {
	fields, err := converter.Input(sources, call.Method.Input, call.Request, atPlace)
	if err != nil {
		return nil, err
	}

	checks, names, present := []string{}, []string{}, []string{}

	for i, field := range fields {
		code, canFail := strings.CutSuffix(field.Code, "?")
		if !canFail {
			continue
		}

		checks = append(checks, "let "+field.Ident+" = "+code+".ok();")
		names = append(names, field.Ident)
		present = append(present, "Some("+field.Ident+")")
		fields[i].Code = field.Ident
	}

	input := "let input = " + wire.Literal(converter.Path(call.Method.Input), fields) + ";"

	switch len(names) {
	case 0:
		return []string{input}, nil
	case 1:
		present[0] = "let " + present[0] + " = " + names[0]
	default:
		present[0] = "let (" + strings.Join(present, ", ") + ") = (" + strings.Join(names, ", ") + ")"
	}

	lines := append([]string{"let mut mistakes = Vec::new();"}, checks...)

	return append(lines, present[0]+" else {\n            return Err(request_not_valid(&mistakes));\n        };", input), nil
}

const driverTemplate = `
{{- define "driver" -}}
{{ .Header }}

use std::sync::Arc;
use std::time::{Instant, SystemTime};

use crate::controller::{ {{- range .Controllers }}{{ .Trait }}, {{ end }}ControllerError, ` + observability.Controller + `};
use crate::types::logs;
use crate::types::observability::Call;
use ` + wire.PathOfRequestIDs + `::{keep, with_ids, RequestIds};
{{ template "pb" . }}
mod zz_generated_connection;

fn metadata_of(error_type: &'static str) -> tonic::metadata::MetadataMap {
    let mut metadata = tonic::metadata::MetadataMap::new();
    metadata.insert(ERROR_TYPE, tonic::metadata::MetadataValue::from_static(error_type));

    metadata
}
{{ if .UsesInvalid }}
fn request_not_valid(mistakes: &[(&str, String)]) -> tonic::Status {
    let lines = mistakes.iter().map(|(field, cause)| format!("{field}: {cause}"));

    tonic::Status::with_metadata(
        tonic::Code::InvalidArgument,
        lines.collect::<Vec<String>>().join("\n"),
        metadata_of("{{ .RequestNotValid.Name }}"),
    )
}
{{ end }}
fn internal_error(cause: &impl std::fmt::Debug) -> tonic::Status {
    eprintln!("{}", logs::error(format_args!("{cause:?}")));

    tonic::Status::internal("{{ .InternalServerError.Title }}")
}

fn status_of(error: ControllerError) -> tonic::Status {
    let answer = error.answer();
    let code = match answer.http_status {
{{- range .Codes }}
        {{ range $i, $status := .HTTPStatuses }}{{ if $i }} | {{ end }}{{ $status }}{{ end }} => tonic::Code::{{ .Name }},
{{- end }}
        _ => return internal_error(&error),
    };

    if answer.is_standard {
        let line_of = if answer.http_status >= 500 { logs::error } else { logs::warn };
        eprintln!("{}", line_of(format_args!("{error:?}")));

        return tonic::Status::new(code, answer.title);
    }

    let mut metadata = metadata_of(error.error_type());

    for (name, value) in answer.values {
        if let Ok(key) = tonic::metadata::BinaryMetadataKey::from_bytes(key_of(name).as_bytes()) {
            metadata.insert_bin(key, tonic::metadata::BinaryMetadataValue::from_bytes(value.as_bytes()));
        }
    }

    if let Some(seconds) = answer.retry_after {
        metadata.insert("grpc-retry-pushback-ms", (u64::from(seconds) * 1000).into());
    }

    tonic::Status::with_metadata(code, error.to_string(), metadata)
}

fn key_of(value: &str) -> String {
    let mut key = String::new();

    for letter in value.chars() {
        if letter.is_ascii_uppercase() {
            key.push('-');
        }

        key.push(letter.to_ascii_lowercase());
    }

    key + "-bin"
}

pub struct GrpcDriverConfig {
    pub addr: String,
    pub open_requests: u32,
    pub request_time_limit: std::time::Duration,
}

fn readable(address: &str) -> &str {
    match address.parse::<std::net::SocketAddr>() {
        Ok(_) => address,
        Err(_) => "an address that is not shown because it may contain a secret, expected an IP address with a port like 127.0.0.1:8080",
    }
}

#[derive(Debug, thiserror::Error)]
pub enum GrpcDriverError {
    #[error("binding the grpc driver to {}", readable(.address))]
    Bind {
        address: String,
        #[source]
        source: std::io::Error,
    },
    #[error("reading the port the grpc driver bound on {address:?}")]
    Port {
        address: String,
        #[source]
        source: std::io::Error,
    },
    #[error("serving grpc on {address:?}")]
    Serve {
        address: String,
        #[source]
        source: tonic::transport::Error,
    },
    #[error("using the grpc driver for {address:?}: it is not bound yet")]
    NotBound { address: String },
}

const LONGEST_QUEUE_OF_CONNECTIONS: u32 = ` + wire.LongestQueueOfConnections + `;

#[derive(Clone)]
struct GrpcService {
{{- range .Controllers }}
    {{ .Ident }}: Arc<dyn {{ .Trait }}>,
{{- end }}
}

#[derive(Clone)]
struct Places {
    open_requests: u32,
    free: Arc<tokio::sync::Semaphore>,
}

impl Places {
    fn take(&self, operation: &str) -> Result<tokio::sync::SemaphorePermit<'_>, tonic::Status> {
        self.free.try_acquire().map_err(|_| {
            eprintln!("{}", logs::warn(format_args!("refusing {operation}: the limit of {} openRequests is reached", self.open_requests)));

            tonic::Status::unavailable("{{ .ServiceUnavailable.Title }}")
        })
    }
}

` + wire.Accepting + `

impl tonic::codegen::tokio_stream::Stream for Accepting {
    type Item = std::io::Result<tokio::net::TcpStream>;

    fn poll_next(mut self: std::pin::Pin<&mut Self>, context: &mut std::task::Context<'_>) -> std::task::Poll<Option<Self::Item>> {
        self.poll_accept(context).map(|(stream, _)| Some(Ok(stream)))
    }
}

pub struct GrpcDriver {
    config: GrpcDriverConfig,
    service: GrpcService,
    incoming: Option<Accepting>,
    stop: Option<tokio::sync::watch::Receiver<()>>,
    running: Running,
    random_number: fn() -> u64,
    now: fn() -> (SystemTime, Instant),
    observability_controller: Arc<dyn ` + observability.Controller + `>,
}

` + wire.RunningRequest + `

const LONGEST_MESSAGE: usize = 4_194_304;

const OPERATIONS: [&str; {{ len .Rpcs }}] = [
{{- range .Rpcs }}
    "{{ .Name }}",
{{- end }}
];

const STATUSES: [&str; 17] = [
    "OK",
    "CANCELLED",
    "UNKNOWN",
    "INVALID_ARGUMENT",
    "DEADLINE_EXCEEDED",
    "NOT_FOUND",
    "ALREADY_EXISTS",
    "PERMISSION_DENIED",
    "RESOURCE_EXHAUSTED",
    "FAILED_PRECONDITION",
    "ABORTED",
    "OUT_OF_RANGE",
    "UNIMPLEMENTED",
    "INTERNAL",
    "UNAVAILABLE",
    "DATA_LOSS",
    "UNAUTHENTICATED",
];

` + wire.LogALoss + `

#[derive(Clone)]
struct OpenCall {
    now: fn() -> (SystemTime, Instant),
    started_at: SystemTime,
    started: Instant,
    operation: Option<&'static str>,
    status: Option<tonic::Code>,
    ids: Arc<RequestIds>,
}

impl OpenCall {
    fn until_now(&self) -> Call {
        Call {
            started_at: self.started_at,
            duration: (self.now)().1.saturating_duration_since(self.started),
            operation: self.operation,
            method: self
                .operation
                .map(|operation| format!("{}/{operation}", <LoggedService as tonic::server::NamedService>::NAME)),
            status: self.status.map(|status| STATUSES[status as usize]),
            trace_id: self.ids.trace_id.clone(),
            span_id: self.ids.span_id.clone(),
            parent_span_id: self.ids.parent_span_id.clone(),
        }
    }

    fn log_the_end(&self) {
        if !self.ids.end() {
            return;
        }

        let call = self.until_now();
        let _kept = keep(Some(self.ids.clone()));

        eprintln!("{}", logs::ended(format_args!("request ended"), call.duration, call.attributes()));
    }
}

struct RecordedCall {
    observability_controller: Arc<dyn ` + observability.Controller + `>,
    open: OpenCall,
}

impl RecordedCall {
    fn end_with(&mut self, status: tonic::Code) {
        self.open.status = Some(status);
    }
}

impl Drop for RecordedCall {
    fn drop(&mut self) {
        let call = self.open.until_now();
        let _kept = keep(Some(self.open.ids.clone()));

        log_a_loss(call.operation.unwrap_or("an unknown rpc"), self.observability_controller.record_call(&call));
        self.open.log_the_end();
    }
}

#[derive(Clone)]
struct LoggedService {
    service: pb::{{ .ServerModule }}::{{ .Service }}Server<GrpcService>,
    places: Places,
    request_time_limit: std::time::Duration,
    running: Running,
    random_number: fn() -> u64,
    now: fn() -> (SystemTime, Instant),
    observability_controller: Arc<dyn ` + observability.Controller + `>,
}

impl LoggedService {
    fn record(&self, operation: Option<&'static str>, headers: &tonic::codegen::http::HeaderMap) -> RecordedCall {
        let trace_parent = headers.get("` + wire.TraceHeader + `").and_then(|sent| sent.to_str().ok());
        let (started_at, started) = (self.now)();

        RecordedCall {
            observability_controller: self.observability_controller.clone(),
            open: OpenCall {
                now: self.now,
                started_at,
                started,
                operation,
                status: None,
                ids: Arc::new(RequestIds::after(trace_parent, self.random_number)),
            },
        }
    }
}

impl tonic::server::NamedService for LoggedService {
    const NAME: &'static str = <pb::{{ .ServerModule }}::{{ .Service }}Server<GrpcService> as tonic::server::NamedService>::NAME;
}

impl tonic::codegen::Service<tonic::codegen::http::Request<tonic::body::Body>> for LoggedService {
    type Response = tonic::codegen::http::Response<tonic::body::Body>;
    type Error = std::convert::Infallible;
    type Future = tonic::codegen::BoxFuture<Self::Response, Self::Error>;

    fn poll_ready(&mut self, _: &mut std::task::Context<'_>) -> std::task::Poll<Result<(), Self::Error>> {
        std::task::Poll::Ready(Ok(()))
    }

    fn call(&mut self, request: tonic::codegen::http::Request<tonic::body::Body>) -> Self::Future {
        let called = request.uri().path().rsplit('/').next();
        let operation = OPERATIONS.into_iter().find(|operation| Some(*operation) == called);
        let mut record = self.record(operation, request.headers());
        let open = record.open.clone();
        let ids = open.ids.clone();
        let running = operation.map(|operation| RunningRequest::new(operation, Arc::new(move || open.log_the_end()), &self.running));

        if let Some(operation) = operation {
            ids.belong_to(operation);
        }

        let places = self.places.clone();
        let limit = self.request_time_limit;
        let answer = tokio::time::timeout(limit, tonic::codegen::Service::call(&mut self.service, request));

        Box::pin(with_ids(Some(ids.clone()), async move {
            let _running = running;
            let mut response = match operation.map(|operation| places.take(operation)).transpose() {
                Ok(_place) => match answer.await {
                    Ok(answered) => answered?,
                    Err(_) => {
                        eprintln!("{}", logs::warn(format_args!("refusing {}: the message did not arrive within {limit:?}", operation.unwrap_or("an unknown rpc"))));

                        tonic::Status::deadline_exceeded("{{ .RequestTimeout.Title }}").into_http()
                    }
                },
                Err(refusal) => refusal.into_http(),
            };
            let status = response
                .headers()
                .get("grpc-status")
                .map_or(tonic::Code::Ok, |code| tonic::Code::from_bytes(code.as_bytes()));

            if let (Some(operation), tonic::Code::OutOfRange) = (operation, status) {
                eprintln!("{}", logs::warn(format_args!("refusing {operation}: the message is longer than the limit of {LONGEST_MESSAGE} bytes")));
            }

            record.end_with(status);

            if let Ok(request_id) = ids.request_id.parse() {
                response.headers_mut().insert("` + wire.RequestIDHeader + `", request_id);
            }

            Ok(response)
        }))
    }
}

pub struct GrpcDriverParts {
    pub config: GrpcDriverConfig,
    pub random_number: fn() -> u64,
    pub now: fn() -> (SystemTime, Instant),
{{- range .Controllers }}
    pub {{ .Ident }}: Arc<dyn {{ .Trait }}>,
{{- end }}
    pub observability_controller: Arc<dyn ` + observability.Controller + `>,
}

impl GrpcDriver {
    pub fn new(parts: GrpcDriverParts) -> Self {
        Self {
            service: GrpcService {
{{- range .Controllers }}
                {{ .Ident }}: parts.{{ .Ident }},
{{- end }}
            },
            config: parts.config,
            incoming: None,
            stop: None,
            running: Running::default(),
            random_number: parts.random_number,
            now: parts.now,
            observability_controller: parts.observability_controller,
        }
    }

    pub fn list_running_in(&mut self, running: Running) {
        self.running = running;
    }

    pub fn stop_with(&mut self, stop: tokio::sync::watch::Receiver<()>) {
        self.stop = Some(stop);
    }

` + wire.Listen + `

    pub async fn bind(&mut self) -> Result<(), GrpcDriverError> {
        let listener = self.listen().await.map_err(|source| GrpcDriverError::Bind {
            address: self.config.addr.clone(),
            source,
        })?;

        self.incoming = Some(Accepting::on(listener));

        Ok(())
    }

    pub fn local_port(&self) -> Result<u16, GrpcDriverError> {
        let incoming = self
            .incoming
            .as_ref()
            .ok_or_else(|| GrpcDriverError::NotBound {
                address: self.config.addr.clone(),
            })?;

        incoming
            .listener
            .local_addr()
            .map(|addr| addr.port())
            .map_err(|source| GrpcDriverError::Port {
                address: self.config.addr.clone(),
                source,
            })
    }

    pub fn announce(&self) -> Result<(), GrpcDriverError> {
        println!("LISTENING_GRPC {}", self.local_port()?);

        Ok(())
    }

    pub async fn serve(self) -> Result<(), GrpcDriverError> {
        let address = self.config.addr.clone();

        let incoming = self.incoming.ok_or(GrpcDriverError::NotBound {
            address: address.clone(),
        })?;
        let (limit, now) = (self.config.request_time_limit, self.now);
        let incoming = tonic::codegen::tokio_stream::StreamExt::map(incoming, move |accepted| {
            accepted.map(|stream| zz_generated_connection::Connection::new(stream, limit, now))
        });

        let server = tonic::transport::Server::builder()
            .max_concurrent_streams(self.config.open_requests.saturating_mul(2))
            .http2_keepalive_interval(Some(zz_generated_connection::PAUSE_BEFORE_A_PING))
            .http2_keepalive_timeout(Some(zz_generated_connection::LONGER_THAN_ANY_CONNECTION))
            .add_service(LoggedService {
                service: pb::{{ .ServerModule }}::{{ .Service }}Server::new(self.service).max_decoding_message_size(LONGEST_MESSAGE),
                places: Places {
                    open_requests: self.config.open_requests,
                    free: Arc::new(tokio::sync::Semaphore::new(self.config.open_requests as usize)),
                },
                request_time_limit: self.config.request_time_limit,
                running: self.running,
                random_number: self.random_number,
                now: self.now,
                observability_controller: self.observability_controller,
            });
        let ended = match self.stop.clone() {
            Some(mut stop) => {
                server
                    .serve_with_incoming_shutdown(incoming, async move {
                        let _ = stop.changed().await;
                    })
                    .await
            }
            None => server.serve_with_incoming(incoming).await,
        };

        ended.map_err(|source| GrpcDriverError::Serve { address, source })
    }
}

#[tonic::async_trait]
impl pb::{{ .ServerModule }}::{{ .Service }} for GrpcService {
{{- range $i, $rpc := .Rpcs }}
{{- if $i }}
{{ end }}
    async fn {{ .Ident }}(&self, {{ .Parameter }}: tonic::Request<pb::{{ .Request }}>) -> Result<tonic::Response<pb::{{ .Response }}>, tonic::Status> {
{{- range .Lines }}
        {{ . }}
{{- end }}

        Ok(tonic::Response::new({{ .Answer }}))
    }
{{- end }}
}
{{ end -}}
`
