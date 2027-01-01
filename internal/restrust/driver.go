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

package restrust

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/observability"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restapi"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

var (
	localsOfAHandler = []string{"answer", "body", "connection", "error", "open", "query", "running", "state", "subject"}
	cratesOfADriver  = []string{"axum", "serde", "serde_json", "thiserror", "tokio"}
	cratesOfAStream  = []string{"http-body-util"}
)

type traitView struct {
	Name  string
	Ident string
}

type routeView struct {
	ID         string
	Ident      string
	Method     string
	Path       string
	Extractors string
	Lines      []string
	Return     string
	Answer     string
}

type driverView struct {
	shapes

	Header      string
	Traits      []traitView
	Routes      []routeView
	WireImports []string
	Auth        bool
	HasStream   bool
	AnswersJSON bool
	UsesPath    bool
	ChecksPath  bool
	UsesQuery   bool
	UsesInteger bool

	UsesIntegerInQuery bool
	UsesInternalError  bool
}

func (v driverView) RefusesInput() bool { return v.UsesPath || v.UsesShapes() }

func (v driverView) UsesShapes() bool {
	return v.UsesQuery || v.UsesInteger || v.ChecksPath || len(v.Bodies) > 0
}

func (c cell) driver(layout wire.Layout) ([]File, cellmanifest.Manifest, error) {
	manifest := cellmanifest.Manifest{}

	if err := portkinds.CheckCratesOf(c.root, "a driver for HTTP", cratesOfADriver); err != nil {
		return nil, manifest, err
	}

	program, err := controllers.Read(c.root)
	if err != nil {
		return nil, manifest, err
	}

	bound, called, err := wire.Bind(layout.Calls, "operation", c.spec.OperationIDs(), program)
	if err != nil {
		return nil, manifest, wire.InLayout(err)
	}

	traits, err := program.Traits(called)
	if err != nil {
		return nil, manifest, err
	}

	v := driverView{Header: header}

	for _, trait := range traits {
		v.Traits = append(v.Traits, traitView{Name: trait, Ident: rustname.Snake(trait)})
	}

	converter := wire.For(program, c.messages)

	checked, err := c.spec.WithEnumsOf(program, bound)
	if err != nil {
		return nil, manifest, err
	}

	fieldsByType := checked.FieldsByType()
	mistakes := []error{}

	for _, op := range checked.Operations {
		route, err := c.route(&v, op, bound[op.ID], converter, fieldsByType)
		if err != nil {
			wrong := fmt.Errorf("operation %s calls %s.%s: %w", op.ID, bound[op.ID].Controller.Name, bound[op.ID].Method.Name, err)
			mistakes = append(mistakes, wire.InLayout(wrong, "calls", op.ID))
		}

		v.Routes = append(v.Routes, route)
	}

	if err := errors.Join(mistakes...); err != nil {
		return nil, manifest, err
	}

	if err := v.finish(c); err != nil {
		return nil, manifest, err
	}

	return c.driverFiles(v, called, converter)
}

func (v *driverView) finish(c cell) error {
	slices.Sort(v.WireImports)
	v.WireImports = slices.Compact(v.WireImports)

	v.UsesInternalError = v.UsesPath || slices.ContainsFunc(v.Routes, func(r routeView) bool {
		return strings.Contains(strings.Join(append(r.Lines, r.Answer), ""), "internal_error(")
	})

	if v.HasStream {
		if err := portkinds.CheckCratesOf(c.root, "an operation that answers a stream", cratesOfAStream); err != nil {
			return err
		}
	}

	if len(v.patterns) == 0 {
		return nil
	}

	return portkinds.CheckCratesOf(c.root, "the check of a pattern", cratesOfAPattern)
}

func (c cell) driverFiles(v driverView, called []string, converter *wire.Converter) ([]File, cellmanifest.Manifest, error) {
	manifest := cellmanifest.Manifest{}

	module, err := render("http_driver", v)
	if err != nil {
		return nil, manifest, err
	}

	wires, err := c.wireOf(converter)
	if err != nil {
		return nil, manifest, err
	}

	connection, err := render("connection", v)
	if err != nil {
		return nil, manifest, err
	}

	manifest.Provides.Drivers = []cellmanifest.Driver{{
		Name: c.name, Type: "HttpDriver", Module: "driver::" + c.name, Protocol: cellmanifest.ProtocolTCP, Drains: true, Wraps: true, Calls: called,
		Metrics: observability.MetricsOfHTTP(), Operations: c.spec.OperationIDs(),
		Config: map[string]cellmanifest.ConfigField{
			"addr":                             {Type: cellmanifest.FieldTypeString, Default: restapi.DefaultAddress, Description: restapi.DescriptionOfAddress},
			cellmanifest.OpenRequestsField:     cellmanifest.OpenRequests(c.name),
			cellmanifest.RequestTimeLimitField: cellmanifest.RequestTimeLimit(c.name),
		},
	}}

	return []File{{Path: modFile, Content: module}, {Path: connectionFile, Content: connection}, {Path: wireFile, Content: wires}}, manifest, nil
}

func (c cell) route(v *driverView, op restapi.Operation, call wire.BoundCall, converter *wire.Converter, fieldsByType map[string][]restapi.Field) (routeView, error) {
	if err := op.CheckCall(call); err != nil {
		return routeView{}, err
	}

	route := routeView{ID: op.ID, Ident: op.Ident, Method: op.MethodLower, Path: op.Path}

	if lines := v.read(op, &route, fieldsByType); len(lines) > 0 {
		route.Lines = append(append(route.Lines, "let mut found = Mistakes::default();"), lines...)
		route.Lines = append(route.Lines, "found.end()?;")
	}

	if op.Body != "" {
		route.Lines = append(route.Lines, "let body: "+restapi.WireName(op.Body)+" = fitting(body)?;")
	}

	arguments, err := c.argumentsOf(op, call, converter)
	if err != nil {
		return routeView{}, err
	}

	if last := len(arguments) - 1; last >= 0 && arguments[last] != "subject" {
		route.Lines = append(route.Lines, "let input = "+arguments[last]+";")
		arguments[last] = "input"
	}

	called := fmt.Sprintf("tokio::task::block_in_place(|| state.%s.%s(%s)).map_err(rejection_of)?;",
		rustname.Snake(call.Controller.Name+"Controller"), call.Method.Ident, strings.Join(arguments, ", "))

	if op.Response == "" {
		route.Return, route.Answer = "StatusCode", statusExpr(op.Status)
		route.Lines = append(route.Lines, called)

		return route, nil
	}

	route.Lines = append(route.Lines, "let answer = "+called)

	return route, v.answer(op, call, converter, &route)
}

func (v *driverView) read(op restapi.Operation, route *routeView, fieldsByType map[string][]restapi.Field) []string {
	lines := []string{}
	extractors := []string{"State(state): State<HttpState>", "connection: zz_generated_connection::OfTheRequest"}

	if len(op.Params) > 0 {
		v.UsesPath = true
		idents, types := []string{}, []string{}

		for _, p := range op.Params {
			ident := local(p.Ident)
			idents, types = append(idents, ident), append(types, "String")

			shape := v.shapeOf(restapi.FieldType{Kind: p.Kind, Bounds: p.Bounds})

			switch {
			case p.Kind == "integer":
				v.UsesInteger = true
				lines = append(lines, fmt.Sprintf("let %s = found.integer(%q, &%s, &%s);", ident, p.Name, ident, shape))
			case shape != anyText:
				v.ChecksPath = true
				lines = append(lines, fmt.Sprintf("found.text(%q, &%s, &%s);", p.Name, ident, shape))
			}
		}

		name, held := strings.Join(idents, ", "), strings.Join(types, ", ")
		if len(op.Params) > 1 {
			name, held = "("+name+")", "("+held+")"
		}

		extractors = append(extractors, fmt.Sprintf("ReadablePath(%s): ReadablePath<%d, %s>", name, len(v.Routes), held))
	}

	if len(op.Query) > 0 {
		v.UsesQuery = true
		extractors = append(extractors, "axum::extract::RawQuery(query): axum::extract::RawQuery")
		lines = append(lines, "let query = query_of(query.as_deref().unwrap_or_default());")
	}

	for _, q := range op.Query {
		lines = append(lines, v.queryLine(q))
	}

	if op.Auth {
		v.Auth = true
		extractors = append(extractors, "LoggedIn(subject): LoggedIn")
	}

	if op.Body != "" {
		v.WireImports = append(v.WireImports, restapi.WireName(op.Body))
		extractors = append(extractors, "body: RequestText")
		lines = append(lines, "let body = found.body(running.operation, body, &Shape::Object(&"+shapeConst(op.Body)+"))?;")
		v.needBody(op.Body, fieldsByType)
	}

	if op.Stream {
		extractors = append(extractors, "headers: HeaderMap")
	}

	route.Extractors = strings.Join(extractors, ", ")

	return lines
}

func (v *driverView) queryLine(q restapi.QueryParam) string {
	method := "text_in"
	if q.Kind == "integer" {
		method = "integer_in"
		v.UsesInteger, v.UsesIntegerInQuery = true, true
	}

	shape := v.shapeOf(restapi.FieldType{Kind: q.Kind, Bounds: q.Bounds})
	line := fmt.Sprintf("let %s = found.%s(&query, %q, %t, &%s)", local(q.Ident), method, q.Name, q.Required, shape)

	if q.Required {
		line += ".unwrap_or_default()"
	}

	return line + ";"
}

func local(ident string) string {
	if slices.Contains(localsOfAHandler, ident) {
		return ident + "_value"
	}

	return ident
}

func (c cell) argumentsOf(op restapi.Operation, call wire.BoundCall, converter *wire.Converter) ([]string, error) {
	arguments := []string{}
	if call.Method.Subject {
		arguments = append(arguments, "subject")
	}

	sources, err := c.spec.Sources(op, func(what, ident string) string {
		if what == restapi.InBody {
			return "body." + ident
		}

		return local(ident)
	})
	if err != nil {
		return nil, err
	}

	if op.Body != "" {
		converter.Read(op.Body)
	}

	input, err := converter.Argument(sources, call, func(string) string { return "|cause| internal_error(&cause)" })
	if input != "" {
		arguments = append(arguments, input)
	}

	return arguments, err
}

func (v *driverView) answer(op restapi.Operation, call wire.BoundCall, converter *wire.Converter, route *routeView) error {
	target := restapi.WireName(op.Response)
	v.WireImports = append(v.WireImports, target)

	expr, shape := "event", controllers.Shape{Kind: controllers.Named, Type: call.Method.Stream}
	if !op.Stream {
		expr, shape = "answer", *call.Method.Answer
	}

	code, err := converter.Answer(expr, shape, call.Reply, op.Response, func(string) string { return "|cause| internal_error(&cause)" })
	if err != nil {
		return err
	}

	if !op.Stream {
		v.AnswersJSON = true
		route.Return = "(StatusCode, Json<" + target + ">)"
		route.Answer = "(" + statusExpr(op.Status) + ", Json(" + code + "))"

		return nil
	}

	convert := "|event| " + code
	if code == "event.into()" {
		convert = target + "::from"
	}

	v.HasStream = true
	route.Return, route.Answer = "Response", "event_stream(&headers, running, open, answer, "+convert+")"

	return nil
}

var namesOfStatuses = map[int]string{
	http.StatusOK:                    "OK",
	http.StatusCreated:               "CREATED",
	http.StatusAccepted:              "ACCEPTED",
	http.StatusNoContent:             "NO_CONTENT",
	http.StatusBadRequest:            "BAD_REQUEST",
	http.StatusUnauthorized:          "UNAUTHORIZED",
	http.StatusNotFound:              "NOT_FOUND",
	http.StatusMethodNotAllowed:      "METHOD_NOT_ALLOWED",
	http.StatusRequestTimeout:        "REQUEST_TIMEOUT",
	http.StatusRequestEntityTooLarge: "PAYLOAD_TOO_LARGE",
	http.StatusUnsupportedMediaType:  "UNSUPPORTED_MEDIA_TYPE",
	http.StatusInternalServerError:   "INTERNAL_SERVER_ERROR",
	http.StatusServiceUnavailable:    "SERVICE_UNAVAILABLE",
}

func statusExpr(status int) string {
	if name, known := namesOfStatuses[status]; known {
		return "StatusCode::" + name
	}

	return fmt.Sprintf("StatusCode::from_u16(%d).unwrap_or(StatusCode::OK)", status)
}

func standard(name string) (string, error) {
	declared, err := controllers.StandardErrorNamed(name)

	return fmt.Sprintf("%s, %q", statusExpr(declared.HTTPStatus), declared.Title), err
}

const driverTemplate = `
{{- define "http_driver" -}}
{{ .Header }}

use std::sync::{Arc,{{ if .Patterns }} LazyLock,{{ end }} OnceLock};
use std::time::{Instant, SystemTime};

{{ if .HasStream -}}
use axum::body::{Body, Bytes};
{{ end -}}
{{ if .Bodies -}}
use axum::extract::rejection::JsonRejection;
{{ end -}}
{{ if .UsesPath -}}
use axum::extract::rejection::PathRejection;
{{ end -}}
{{ if or .Bodies .AnswersJSON -}}
use axum::extract::{Json, State};
{{- else -}}
use axum::extract::State;
{{- end }}
{{ if or .Auth .HasStream -}}
use axum::http::HeaderMap;
{{ end -}}
use axum::http::StatusCode;
{{ if .HasStream -}}
use axum::http::{header, HeaderValue};
use axum::response::Response;
{{ end -}}
use axum::routing;
use axum::Router;
{{- if .Patterns }}
use regex::{Regex, RegexBuilder};
{{- end }}

use crate::controller::{ {{- range .Traits }}{{ .Name }}, {{ end }}ControllerError, ` + observability.Controller + `};
{{- if .HasStream }}
use crate::types::` + wire.ModuleOfEvents + `::{Events, NoEvent};
{{- end }}
use crate::types::logs;
use crate::types::observability;
use ` + wire.PathOfRequestIDs + `::{keep, with_ids, RequestIds};
{{- if .Auth }}
use crate::types::subject::Subject;
{{- end }}

mod zz_generated_connection;
mod zz_generated_wire;

{{ with .WireImports }}use zz_generated_wire::{ {{- range $i, $wire := . }}{{ if $i }}, {{ end }}{{ $wire }}{{ end -}} };

{{ end -}}
struct Rejection {
    status: StatusCode,
    challenge: &'static str,
    retry_after: Option<u32>,
    fields: serde_json::Map<String, serde_json::Value>,
}

impl axum::response::IntoResponse for Rejection {
    fn into_response(self) -> axum::response::Response {
        let content_type = [(axum::http::header::CONTENT_TYPE, "{{ contentTypeOfAnError }}")];
        let text = serde_json::Value::Object(self.fields).to_string();
        let mut response = (self.status, content_type, text).into_response();

        if self.status == StatusCode::UNAUTHORIZED {
            let challenge = axum::http::HeaderValue::from_static(self.challenge);
            response.headers_mut().insert(axum::http::header::WWW_AUTHENTICATE, challenge);
        }

        if let Some(seconds) = self.retry_after {
            response.headers_mut().insert(axum::http::header::RETRY_AFTER, seconds.into());
        }

        response
    }
}

fn answer_of(status: StatusCode, error_type: String, title: &str) -> Rejection {
    Rejection {
        status,
        challenge: "Bearer",
        retry_after: None,
        fields: serde_json::Map::from_iter([
            ("type".to_string(), error_type.into()),
            ("title".to_string(), title.into()),
            ("status".to_string(), status.as_u16().into()),
        ]),
    }
}

fn standard_error(status: StatusCode, title: &str) -> Rejection {
    answer_of(status, "{{ noOwnType }}".to_string(), title)
}

fn own_error(status: StatusCode, name: &str, title: &str, detail: String) -> Rejection {
    let mut rejection = answer_of(status, format!("{{ placeOfOwnTypes }}{name}"), title);
    rejection.fields.insert("detail".to_string(), detail.into());

    rejection
}
{{ if .UsesInternalError }}
fn internal_error(cause: &impl std::fmt::Debug) -> Rejection {
    eprintln!("{}", logs::error(format_args!("{cause:?}")));

    standard_error({{ standard "internalServerError" }})
}
{{ end }}
fn rejection_of(error: ControllerError) -> Rejection {
    let answer = error.answer();
    let status = StatusCode::from_u16(answer.http_status).unwrap_or(StatusCode::INTERNAL_SERVER_ERROR);

    if !answer.is_standard {
        let mut rejection = own_error(status, error.error_type(), answer.title, error.to_string());
        rejection.retry_after = answer.retry_after;
        rejection
            .fields
            .extend(answer.values.into_iter().map(|(name, value)| (name.to_string(), value.into())));

        return rejection;
    }

    if status == StatusCode::UNAUTHORIZED {
        eprintln!("{}", logs::warn(format_args!("{error}")));
    } else {
        let line_of = if status.is_server_error() { logs::error } else { logs::warn };
        eprintln!("{}", line_of(format_args!("{error:?}")));
    }

    Rejection {
        challenge: r#"Bearer error="invalid_token""#,
        ..standard_error(status, answer.title)
    }
}

async fn path_not_found() -> Rejection {
    standard_error({{ standard "notFound" }})
}

async fn method_not_allowed() -> Rejection {
    standard_error({{ standard "methodNotAllowed" }})
}
{{ if .RefusesInput }}{{ template "mistakes" . }}
impl Mistakes {
    fn rejection(self) -> Rejection {
        let detail = match self.count {
            1 => "1 value of the request is wrong.".to_string(),
            count if count > self.listed.len() => {
                format!("{count} values of the request are wrong. The list errors holds the first {}.", self.listed.len())
            }
            count => format!("{count} values of the request are wrong."),
        };
        let mut rejection = own_error(StatusCode::BAD_REQUEST, "{{ requestNotValid }}", "{{ requestNotValidTitle }}", detail);
        rejection.fields.insert("errors".to_string(), self.listed.into());

        rejection
    }
{{- if .UsesShapes }}

    fn end(self) -> Result<(), Rejection> {
        if self.count == 0 {
            return Ok(());
        }

        Err(self.rejection())
    }
{{- end }}
{{- if or .ChecksPath .UsesQuery }}

    fn text(&mut self, name: &str, text: &str, shape: &Shape) {
        shape.check(&text.into(), &PlaceOfAValue::Parameter(name), self);
    }
{{- end }}
{{- if .UsesInteger }}

    fn integer(&mut self, name: &str, text: &str, shape: &Shape) -> i64 {
        let value: serde_json::Value = text.parse::<i64>().map_or_else(|_| text.into(), Into::into);
        shape.check(&value, &PlaceOfAValue::Parameter(name), self);

        value.as_i64().unwrap_or_default()
    }
{{- end }}
{{- if .UsesQuery }}

    fn text_in(&mut self, query: &QueryMap, name: &str, is_required: bool, shape: &Shape) -> Option<String> {
        let must = match query.get(name.as_bytes()).map(|value| String::from_utf8(value.clone())) {
            Some(Ok(text)) => {
                self.text(name, &text, shape);

                return Some(text);
            }
            Some(Err(_)) => "{{ mustBeUTF8 }}",
            None if is_required => MUST_BE_PRESENT,
            None => return None,
        };

        self.add(&PlaceOfAValue::Parameter(name), must);

        None
    }
{{- end }}
{{- if .UsesIntegerInQuery }}

    fn integer_in(&mut self, query: &QueryMap, name: &str, is_required: bool, shape: &Shape) -> Option<i64> {
        let text = self.text_in(query, name, is_required, &Shape::Any)?;

        Some(self.integer(name, &text, shape))
    }
{{- end }}
}
{{ end }}
{{- if .UsesQuery }}
type QueryMap = std::collections::HashMap<Vec<u8>, Vec<u8>>;

fn query_of(raw: &str) -> QueryMap {
    raw.split('&')
        .map(|part| part.split_once('=').unwrap_or((part, "")))
        .map(|(name, value)| (decoded_bytes(name), decoded_bytes(value)))
        .collect()
}
{{ end }}
{{- if or .UsesPath .UsesQuery }}
fn decoded_bytes(raw: &str) -> Vec<u8> {
    let mut letters = raw.bytes();
    let mut decoded = Vec::with_capacity(raw.len());

    while let Some(letter) = letters.next() {
        let mut digits = letters.clone().map_while(|digit| char::from(digit).to_digit(16));

        match (letter, digits.next(), digits.next()) {
            (b'%', Some(high), Some(low)) => {
                decoded.push((high * 16 + low) as u8);
                letters.nth(1);
            }
            (b'+', ..) => decoded.push(b' '),
            _ => decoded.push(letter),
        }
    }

    decoded
}
{{ end }}
{{- if .UsesShapes }}{{ template "shapes" . }}{{ end }}
{{- if .Bodies }}{{ template "read_body" . }}{{ end }}
pub struct HttpDriverConfig {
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
pub enum HttpDriverError {
    #[error("binding the http driver to {}", readable(.address))]
    Bind {
        address: String,
        #[source]
        source: std::io::Error,
    },
    #[error("reading the port the http driver bound on {address:?}")]
    Port {
        address: String,
        #[source]
        source: std::io::Error,
    },
    #[error("serving http on {address:?}")]
    Serve {
        address: String,
        #[source]
        source: std::io::Error,
    },
    #[error("using the http driver for {address:?}: it is not bound yet")]
    NotBound { address: String },
}

const LONGEST_QUEUE_OF_CONNECTIONS: u32 = ` + wire.LongestQueueOfConnections + `;

` + wire.RunningRequest + `

const OPERATIONS: [&str; {{ len .Routes }}] = [
{{- range .Routes }}
    "{{ .ID }}",
{{- end }}
];

const ROUTES: [&str; {{ len .Routes }}] = [
{{- range .Routes }}
    "{{ .Path }}",
{{- end }}
];

struct ActiveRequest {
    operation: &'static str,
    method: String,
    observability_controller: Arc<dyn ` + observability.Controller + `>,
    now: fn() -> (SystemTime, Instant),
    unanswered: Arc<RunningRequest>,
    kept: Option<KeptText>,
    _logged: Option<Arc<LoggedRequest>>,
}

impl ActiveRequest {
    fn new(operation: &'static str, parts: &axum::http::request::Parts, state: &HttpState, logged: Option<Arc<LoggedRequest>>) -> Self {
        if let Some(ids) = RequestIds::current() {
            ids.belong_to(operation);
        }

        let open = logged.as_ref().map(Arc::downgrade);
        let log_the_end = Arc::new(move || {
            if let Some(logged) = open.as_ref().and_then(std::sync::Weak::upgrade) {
                logged.log_the_end();
            }
        });

        let active = Self {
            operation,
            method: parts.method.to_string(),
            observability_controller: state.observability_controller.clone(),
            now: state.now,
            unanswered: Arc::new(RunningRequest::new(operation, log_the_end, &state.running)),
            kept: parts.extensions.get().cloned(),
            _logged: logged,
        };

        log_a_loss(operation, active.observability_controller.begin(&active.counted()));

        active
    }

    fn accept(&self) {
        if let Some(kept) = &self.kept {
            let _ = kept.accepted_by.set(self.operation);
        }
    }

    fn counted(&self) -> observability::ActiveRequest {
        observability::ActiveRequest {
            time: (self.now)().0,
            operation: self.operation,
            method: self.method.clone(),
        }
    }
}

impl Drop for ActiveRequest {
    fn drop(&mut self) {
        log_a_loss(self.operation, self.observability_controller.end(&self.counted()));
    }
}

` + wire.LogALoss + `

struct Started<const AT: usize>(ActiveRequest, tokio::sync::OwnedSemaphorePermit);

impl<const AT: usize> axum::extract::FromRequestParts<HttpState> for Started<AT> {
    type Rejection = Rejection;

    async fn from_request_parts(parts: &mut axum::http::request::Parts, state: &HttpState) -> Result<Self, Rejection> {
        let logged = parts.extensions.get::<Arc<LoggedRequest>>().cloned();

        if let Some(logged) = &logged {
            let _ = logged.route.set(AT);
        }

        let running = ActiveRequest::new(OPERATIONS[AT], parts, state, logged);
        let place = state.open(running.operation)?;

        Ok(Self(running, place))
    }
}

#[derive(Clone)]
struct HttpState {
    running: Running,
    open_requests: u32,
    request_time_limit: std::time::Duration,
    free: Arc<tokio::sync::Semaphore>,
    random_number: fn() -> u64,
    now: fn() -> (SystemTime, Instant),
    observability_controller: Arc<dyn ` + observability.Controller + `>,
{{- range .Traits }}
    {{ .Ident }}: Arc<dyn {{ .Name }}>,
{{- end }}
}

impl HttpState {
    fn open(&self, operation: &str) -> Result<tokio::sync::OwnedSemaphorePermit, Rejection> {
        self.free.clone().try_acquire_owned().map_err(|_| {
            eprintln!("{}", logs::warn(format_args!("refusing {operation}: the limit of {} openRequests is reached", self.open_requests)));

            standard_error({{ standard "serviceUnavailable" }})
        })
    }
}

pub struct HttpDriver {
    config: HttpDriverConfig,
    state: HttpState,
    listener: Option<tokio::net::TcpListener>,
    stop: StopSignal,
    wrap: Option<fn(Router) -> Router>,
}

struct LoggedRequest {
    now: fn() -> (SystemTime, Instant),
    started_at: SystemTime,
    started: Instant,
    method: String,
    route: OnceLock<usize>,
    status: OnceLock<StatusCode>,
    ids: Arc<RequestIds>,
}

impl LoggedRequest {
    fn until_now(&self) -> observability::Request {
        let chosen = self.route.get();

        observability::Request {
            started_at: self.started_at,
            duration: (self.now)().1.saturating_duration_since(self.started),
            operation: chosen.map(|at| OPERATIONS[*at]),
            method: self.method.clone(),
            route: chosen.map(|at| ROUTES[*at]),
            status: self.status.get().map(|status| status.as_u16()),
            trace_id: self.ids.trace_id.clone(),
            span_id: self.ids.span_id.clone(),
            parent_span_id: self.ids.parent_span_id.clone(),
        }
    }

    fn log_the_end(&self) {
        if !self.ids.end() {
            return;
        }

        let request = self.until_now();
        let mut attributes = request.attributes();

        if let Some(user_id) = self.ids.user_id.get() {
            attributes.insert("user.id", observability::AttributeValue::Text(user_id.clone()));
        }

        let _kept = keep(Some(self.ids.clone()));
        eprintln!("{}", logs::ended(format_args!("request ended"), request.duration, attributes));
    }
}

impl Drop for LoggedRequest {
    fn drop(&mut self) {
        self.log_the_end();
    }
}

struct RecordedRequest {
    observability_controller: Arc<dyn ` + observability.Controller + `>,
    logged: Arc<LoggedRequest>,
}

impl Drop for RecordedRequest {
    fn drop(&mut self) {
        let request = self.logged.until_now();
        let _kept = keep(Some(self.logged.ids.clone()));

        log_a_loss(request.operation.unwrap_or("an unknown path"), self.observability_controller.record(&request));
    }
}

async fn recorded(
    state: HttpState,
    mut request: axum::extract::Request,
    next: axum::middleware::Next,
) -> axum::response::Response {
    let trace_parent = request
        .headers()
        .get("` + wire.TraceHeader + `")
        .and_then(|sent| sent.to_str().ok());
    let ids = Arc::new(RequestIds::after(trace_parent, state.random_number));
    let (started_at, started) = (state.now)();
    let logged = Arc::new(LoggedRequest {
        now: state.now,
        started_at,
        started,
        method: request.method().to_string(),
        route: OnceLock::new(),
        status: OnceLock::new(),
        ids: ids.clone(),
    });
    let record = RecordedRequest {
        observability_controller: state.observability_controller,
        logged: logged.clone(),
    };
    request.extensions_mut().insert(logged);

    let mut response = with_ids(Some(ids.clone()), next.run(request)).await;
    let _ = record.logged.status.set(response.status());

    if let Ok(request_id) = ids.request_id.parse() {
        response.headers_mut().insert("` + wire.RequestIDHeader + `", request_id);
    }

    response
}

enum TextOnItsWay {
    Arrived,
    Coming { text: axum::body::Body, is_allowed: bool },
    Lost,
}

#[derive(Clone)]
struct KeptText {
    text: Arc<std::sync::Mutex<TextOnItsWay>>,
    accepted_by: Arc<OnceLock<&'static str>>,
}

impl KeptText {
    fn of(request: &mut axum::extract::Request) -> Self {
        let text = std::mem::take(request.body_mut());
        let is_allowed = !request.headers().contains_key(axum::http::header::EXPECT);

        let text = if axum::body::HttpBody::is_end_stream(&text) {
            TextOnItsWay::Arrived
        } else {
            TextOnItsWay::Coming { text, is_allowed }
        };

        Self {
            text: Arc::new(std::sync::Mutex::new(text)),
            accepted_by: Arc::default(),
        }
    }

    fn replace(&self, next: TextOnItsWay) -> TextOnItsWay {
        std::mem::replace(&mut *self.text.lock().unwrap_or_else(std::sync::PoisonError::into_inner), next)
    }
}

async fn next_part(text: &mut axum::body::Body) -> Option<Result<axum::body::Bytes, axum::Error>> {
    let part = std::future::poll_fn(|context| axum::body::HttpBody::poll_frame(std::pin::Pin::new(&mut *text), context)).await?;

    Some(part.map(|part| part.into_data().unwrap_or_default()))
}

type StopSignal = Option<tokio::sync::watch::Receiver<()>>;

async fn stopped(stop: StopSignal) {
    match stop {
        Some(mut stop) => {
            let _ = stop.changed().await;
        }
        None => std::future::pending().await,
    }
}

async fn drop_the_rest<T>(mut text: axum::body::Body, latest: Instant, limit: std::time::Duration, stop: StopSignal, operation: &str, _held: T) {
    let rest = async { while let Some(Ok(_)) = next_part(&mut text).await {} };

    tokio::select! {
        biased;
        () = stopped(stop) => {
            eprintln!("{}", logs::warn(format_args!("ending {operation}: the server stops before the rest of the text has arrived")));
        }
        ended = tokio::time::timeout_at(latest.into(), rest) => {
            if ended.is_err() {
                eprintln!("{}", logs::warn(format_args!("refusing {operation}: the text did not arrive within {limit:?}")));
            }
        }
    }
}

async fn with_the_rest_of_the_text(
    state: HttpState,
    stop: StopSignal,
    mut request: axum::extract::Request,
    next: axum::middleware::Next,
) -> axum::response::Response {
    let open = request
        .extensions()
        .get::<axum::extract::ConnectInfo<zz_generated_connection::Connection>>()
        .map(|connection| connection.0.requests.open());
    let latest = zz_generated_connection::began(request.extensions(), state.now) + state.request_time_limit;
    let kept = KeptText::of(&mut request);
    request.extensions_mut().insert(kept.clone());

    let mut response = next.run(request).await;
    let text = kept.replace(TextOnItsWay::Lost);

    if matches!(text, TextOnItsWay::Arrived) {
        return response;
    }

    response
        .headers_mut()
        .insert(axum::http::header::CONNECTION, axum::http::HeaderValue::from_static("close"));

    let (TextOnItsWay::Coming { text, is_allowed: true }, Some(operation)) = (text, kept.accepted_by.get()) else {
        return response;
    };

    if let Ok(place) = state.free.clone().try_acquire_owned() {
        tokio::spawn(with_ids(
            RequestIds::current(),
            drop_the_rest(text, latest, state.request_time_limit, stop, operation, (place, open)),
        ));
    }

    response
}
{{- if .UsesPath }}

struct ReadablePath<const AT: usize, T>(T);

impl<const AT: usize, T: serde::de::DeserializeOwned + Send> axum::extract::FromRequestParts<HttpState> for ReadablePath<AT, T> {
    type Rejection = Rejection;

    async fn from_request_parts(parts: &mut axum::http::request::Parts, state: &HttpState) -> Result<Self, Rejection> {
        <axum::extract::Path<T> as axum::extract::FromRequestParts<HttpState>>::from_request_parts(parts, state)
            .await
            .map(|axum::extract::Path(values)| Self(values))
            .map_err(|cause| rejection_of_path(&cause, ROUTES[AT], parts.uri.path()))
    }
}

fn rejection_of_path(cause: &PathRejection, route: &str, path: &str) -> Rejection {
    let mut found = Mistakes::default();

    for (part, text) in route.split('/').zip(path.split('/')) {
        if let (Some(name), Err(_)) = (part.strip_prefix('{'), String::from_utf8(decoded_bytes(text))) {
            found.add(&PlaceOfAValue::Parameter(name.trim_end_matches('}')), "{{ mustBeUTF8 }}");
        }
    }

    match found.count {
        0 => internal_error(cause),
        _ => found.rejection(),
    }
}
{{- end }}
{{- if .Bodies }}

enum RequestText {
    Arrived(Result<Json<serde_json::Value>, JsonRejection>),
    Broken,
    TooLong,
    TooSlow(std::time::Duration),
}

async fn read_the_text(text: &mut axum::body::Body) -> Result<Vec<u8>, RequestText> {
    let mut read = Vec::new();

    while let Some(part) = next_part(text).await {
        let part = part.map_err(|_| RequestText::Broken)?;

        if read.len() + part.len() > LONGEST_TEXT {
            return Err(RequestText::TooLong);
        }

        read.extend_from_slice(&part);
    }

    Ok(read)
}

impl axum::extract::FromRequest<HttpState> for RequestText {
    type Rejection = std::convert::Infallible;

    async fn from_request(request: axum::extract::Request, state: &HttpState) -> Result<Self, Self::Rejection> {
        let latest = zz_generated_connection::began(request.extensions(), state.now) + state.request_time_limit;
        let (head, body) = request.into_parts();
        let kept = head.extensions.get::<KeptText>().cloned();
        let without_a_text = axum::extract::Request::from_parts(head, axum::body::Body::empty());
        let of_nothing = <Json<serde_json::Value> as axum::extract::FromRequest<HttpState>>::from_request(without_a_text, state).await;

        if matches!(of_nothing, Err(JsonRejection::MissingJsonContentType(_))) {
            return Ok(Self::Arrived(of_nothing));
        }

        let (mut text, mut is_allowed) = match kept.as_ref().map(|kept| kept.replace(TextOnItsWay::Lost)) {
            Some(TextOnItsWay::Coming { text, is_allowed }) => (text, is_allowed),
            _ => (body, true),
        };
        let read = if axum::body::HttpBody::size_hint(&text).lower() > LONGEST_TEXT as u64 {
            Err(Self::TooLong)
        } else {
            is_allowed = true;
            tokio::time::timeout_at(latest.into(), read_the_text(&mut text))
                .await
                .unwrap_or(Err(Self::TooSlow(state.request_time_limit)))
        };

        if let Some(kept) = kept {
            kept.replace(match read {
                Ok(_) => TextOnItsWay::Arrived,
                Err(Self::TooLong) => TextOnItsWay::Coming { text, is_allowed },
                Err(_) => TextOnItsWay::Lost,
            });
        }

        Ok(read.map_or_else(|refused| refused, |read| Self::Arrived(Json::from_bytes(&read))))
    }
}
{{- end }}

pub struct HttpDriverParts {
    pub config: HttpDriverConfig,
    pub random_number: fn() -> u64,
    pub now: fn() -> (SystemTime, Instant),
{{- range .Traits }}
    pub {{ .Ident }}: Arc<dyn {{ .Name }}>,
{{- end }}
    pub observability_controller: Arc<dyn ` + observability.Controller + `>,
}

impl HttpDriver {
    pub fn new(parts: HttpDriverParts) -> Self {
        Self {
            state: HttpState {
                running: Running::default(),
                open_requests: parts.config.open_requests,
                request_time_limit: parts.config.request_time_limit,
                free: Arc::new(tokio::sync::Semaphore::new(parts.config.open_requests as usize)),
                random_number: parts.random_number,
                now: parts.now,
                observability_controller: parts.observability_controller,
{{- range .Traits }}
                {{ .Ident }}: parts.{{ .Ident }},
{{- end }}
            },
            config: parts.config,
            listener: None,
            stop: None,
            wrap: None,
        }
    }

    pub fn stop_with(&mut self, stop: tokio::sync::watch::Receiver<()>) {
        self.stop = Some(stop);
    }

    pub fn list_running_in(&mut self, running: Running) {
        self.state.running = running;
    }

    pub fn wrap_with(&mut self, wrap: fn(Router) -> Router) {
        self.wrap = Some(wrap);
    }

    pub fn router(&self) -> Router {
        Router::new()
{{- range .Routes }}
            .route("{{ .Path }}", routing::{{ .Method }}({{ .Ident }}))
{{- end }}
            .fallback(path_not_found)
            .method_not_allowed_fallback(method_not_allowed)
            .with_state(self.state.clone())
    }

` + wire.Listen + `

    pub async fn bind(&mut self) -> Result<(), HttpDriverError> {
        let listener = self.listen().await.map_err(|source| HttpDriverError::Bind {
            address: self.config.addr.clone(),
            source,
        })?;

        self.listener = Some(listener);

        Ok(())
    }

    pub fn local_port(&self) -> Result<u16, HttpDriverError> {
        let listener = self
            .listener
            .as_ref()
            .ok_or_else(|| HttpDriverError::NotBound {
                address: self.config.addr.clone(),
            })?;

        listener
            .local_addr()
            .map(|addr| addr.port())
            .map_err(|source| HttpDriverError::Port {
                address: self.config.addr.clone(),
                source,
            })
    }

    pub fn announce(&self) -> Result<(), HttpDriverError> {
        println!("LISTENING {}", self.local_port()?);

        Ok(())
    }

    pub async fn serve(self) -> Result<(), HttpDriverError> {
        let mut router = self.router();
        let address = self.config.addr.clone();

        if let Some(wrap) = self.wrap {
            router = wrap(router);
        }

        let state = self.state.clone();
        let of_the_text = (self.state.clone(), self.stop.clone());

        router = router
            .layer(axum::middleware::from_fn(move |request, next| {
                let (state, stop) = of_the_text.clone();

                with_the_rest_of_the_text(state, stop, request, next)
            }))
            .layer(axum::middleware::from_fn(move |request, next| recorded(state.clone(), request, next)));

        let listener = self.listener.ok_or(HttpDriverError::NotBound {
            address: address.clone(),
        })?;

        let server = axum::serve(
            zz_generated_connection::Clients {
                accepting: zz_generated_connection::Accepting::on(listener),
                limit: self.config.request_time_limit,
                now: self.state.now,
            },
            router.into_make_service_with_connect_info::<zz_generated_connection::Connection>(),
        );
        let ended = match self.stop.clone() {
            Some(mut stop) => {
                server
                    .with_graceful_shutdown(async move {
                        let _ = stop.changed().await;
                    })
                    .await
            }
            None => server.await,
        };

        ended.map_err(|source| HttpDriverError::Serve { address, source })
    }
}
{{- if .Auth }}

struct LoggedIn(Subject);

impl axum::extract::FromRequestParts<HttpState> for LoggedIn {
    type Rejection = Rejection;

    async fn from_request_parts(parts: &mut axum::http::request::Parts, state: &HttpState) -> Result<Self, Rejection> {
        let subject = authenticate(state, &parts.headers)?;

        if let Some(ids) = RequestIds::current() {
            ids.log_in(&subject.id);
        }

        Ok(Self(subject))
    }
}

fn authenticate(state: &HttpState, headers: &HeaderMap) -> Result<Subject, Rejection> {
    let ticket = bearer_token(headers).ok_or_else(|| standard_error({{ standard "unauthorized" }}))?;

    tokio::task::block_in_place(|| state.authentication_controller.authenticate(ticket)).map_err(rejection_of)
}

fn bearer_token(headers: &HeaderMap) -> Option<&str> {
    let value = headers.get(axum::http::header::AUTHORIZATION)?.to_str().ok()?;
    let (scheme, token) = value.trim().split_once(' ')?;

    if !scheme.eq_ignore_ascii_case("bearer") {
        return None;
    }

    let token = token.trim();

    if token.is_empty() {
        return None;
    }

    Some(token)
}
{{- end }}
{{- if .HasStream }}

const EVENT_STREAM_BUFFER: usize = 1;

const EVENT_STREAM_KEEP_ALIVE: std::time::Duration = std::time::Duration::from_secs(15);

fn first_frame<T>(headers: &HeaderMap, events: &mut Events<T>) -> Option<Bytes> {
    let Some(position) = headers.get("last-event-id").filter(|sent| !sent.is_empty()) else {
        return events.position().map(|position| Bytes::from(format!("id: {position}\n\n")));
    };

    events.continue_after(&String::from_utf8_lossy(position.as_bytes()));

    None
}

async fn next_frame<T, W: serde::Serialize>(operation: &str, events: &mut Events<T>, convert: fn(T) -> W) -> Option<Bytes> {
    let next = std::future::poll_fn(|context| events.poll_next(context));
    let next = tokio::time::timeout(EVENT_STREAM_KEEP_ALIVE, next).await;
    let id = events.position().map(|position| format!("id: {position}\n")).unwrap_or_default();

    let frame = match next {
        Err(_) => format!(": keep-alive\n{id}\n"),
        Ok(Ok(event)) => {
            let json = serde_json::to_string(&convert(event))
                .inspect_err(|error| eprintln!("{}", logs::error(format_args!("ending the event stream: {error}"))))
                .ok()?;

            format!("{id}data: {json}\n\n")
        }
        Ok(Err(NoEvent::Reset(behind))) => {
            eprintln!("{}", logs::warn(format_args!("the stream {operation} is {behind} and must read the state again")));

            format!("event: reset\n{id}data: {{"{{}}"}}\n\n")
        }
        Ok(Err(NoEvent::Ended | NoEvent::NotYet)) => return None,
    };

    Some(Bytes::from(frame))
}

fn event_stream<T, W>(
    headers: &HeaderMap,
    running: ActiveRequest,
    open: Option<zz_generated_connection::OpenStream>,
    mut events: Events<T>,
    convert: fn(T) -> W,
) -> Response
where
    T: Send + 'static,
    W: serde::Serialize + 'static,
{
    let (mut sender, body) = http_body_util::channel::Channel::<Bytes>::new(EVENT_STREAM_BUFFER);
    let mut frame = first_frame(headers, &mut events);

    tokio::spawn(with_ids(RequestIds::current(), async move {
        let operation = running.operation;
        let _until_the_end = running;

        loop {
            if let Some(frame) = frame {
                if sender.send_data(frame).await.is_err() {
                    break;
                }
            }

            if let Some(open) = &open {
                open.until_the_client_has_room().await;
            }

            frame = next_frame(operation, &mut events, convert).await;

            if frame.is_none() {
                break;
            }
        }
    }));

    let mut response = Response::new(Body::new(body));
    response
        .headers_mut()
        .insert(header::CONTENT_TYPE, HeaderValue::from_static("text/event-stream"));
    response
        .headers_mut()
        .insert(header::CACHE_CONTROL, HeaderValue::from_static("no-cache"));

    response
}
{{- end }}
{{ range $at, $_ := .Routes }}
async fn {{ .Ident }}(Started(running, _place): Started<{{ $at }}>, {{ .Extractors }}) -> Result<{{ .Return }}, Rejection> {
{{- if eq .Return "Response" }}
    let open = zz_generated_connection::open_until_the_end(&connection);
{{- end }}
    let _connection = zz_generated_connection::keep_open(connection, running.unanswered.clone());
    running.accept();
{{- range .Lines }}
    {{ . }}
{{- end }}

    Ok({{ .Answer }})
}
{{ end -}}
{{ end -}}
`
