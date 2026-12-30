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
	localsOfAHandler = []string{"answer", "body", "connection", "error", "query", "running", "state", "subject"}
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

	Header       string
	Traits       []traitView
	Routes       []routeView
	WireImports  []string
	Patterns     []string
	Auth         bool
	HasStream    bool
	UsesPath     bool
	UsesQuery    bool
	UsesInteger  bool
	UsesRequired bool
	UsesOptional bool
	UsesEnum     bool
	UsesLength   bool
	UsesInvalid  bool
}

func (v driverView) RefusesInput() bool {
	return v.UsesPath || v.UsesQuery || v.UsesInvalid || v.UsesInteger || v.UsesEnum || v.UsesLength || v.ChecksParameter || len(v.Bodies)+len(v.Patterns) > 0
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

	checks := &checkWriter{fieldsByType: c.spec.FieldsByType()}

	mistakes := []error{}

	for _, op := range c.spec.Operations {
		route, err := c.route(&v, op, bound[op.ID], converter, checks)
		if err != nil {
			wrong := fmt.Errorf("operation %s calls %s.%s: %w", op.ID, bound[op.ID].Controller.Name, bound[op.ID].Method.Name, err)
			mistakes = append(mistakes, wire.InLayout(wrong, "calls", op.ID))
		}

		v.Routes = append(v.Routes, route)
	}

	if err := errors.Join(mistakes...); err != nil {
		return nil, manifest, err
	}

	if err := v.finish(c, checks); err != nil {
		return nil, manifest, err
	}

	return c.driverFiles(v, called, converter)
}

func (v *driverView) finish(c cell, checks *checkWriter) error {
	v.UsesEnum, v.UsesLength = checks.usesEnum, checks.usesLength
	slices.Sort(v.WireImports)
	v.WireImports = slices.Compact(v.WireImports)

	for at, portable := range checks.patterns {
		v.Patterns = append(v.Patterns, fmt.Sprintf(`static PATTERN_%d: LazyLock<Regex> = LazyLock::new(|| compiled("%s"));`, at+1, rustLiteral(portable)))
	}

	if v.HasStream {
		if err := portkinds.CheckCratesOf(c.root, "an operation that answers a stream", cratesOfAStream); err != nil {
			return err
		}
	}

	if len(v.Patterns) == 0 {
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

	wires, err := c.wireOf(converter, true)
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
			"addr":                         {Type: cellmanifest.FieldTypeString, Default: restapi.DefaultAddress, Description: restapi.DescriptionOfAddress},
			cellmanifest.OpenRequestsField: cellmanifest.OpenRequests(c.name),
		},
	}}

	return []File{{Path: modFile, Content: module}, {Path: connectionFile, Content: connection}, {Path: wireFile, Content: wires}}, manifest, nil
}

func (c cell) route(v *driverView, op restapi.Operation, call wire.BoundCall, converter *wire.Converter, checks *checkWriter) (routeView, error) {
	if err := op.CheckCall(call); err != nil {
		return routeView{}, err
	}

	route := routeView{ID: op.ID, Ident: op.Ident, Method: op.MethodLower, Path: op.Path}

	route.Lines = append(route.Lines, v.read(op, &route, checks.fieldsByType)...)

	for _, p := range op.Params {
		route.Lines = append(route.Lines, v.checkOfAParameter(p.Name, local(p.Ident), p.Kind, p.Bounds, false)...)
	}

	for _, q := range op.Query {
		route.Lines = append(route.Lines, v.checkOfAParameter(q.Name, local(q.Ident), q.Kind, q.Bounds, !q.Required)...)
	}

	route.Lines = append(route.Lines, checks.linesOf(op)...)

	arguments, err := c.argumentsOf(v, op, call, converter)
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

			if p.Kind == "integer" {
				v.UsesInteger = true
				lines = append(lines, fmt.Sprintf("let %s = parse_integer(%q, &%s)?;", ident, p.Name, ident))
			}
		}

		extractor := "ReadablePath(" + strings.Join(idents, ", ") + "): ReadablePath<" + strings.Join(types, ", ") + ">"
		if len(op.Params) > 1 {
			extractor = "ReadablePath((" + strings.Join(idents, ", ") + ")): ReadablePath<(" + strings.Join(types, ", ") + ")>"
		}

		extractors = append(extractors, extractor)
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
		extractors = append(extractors, fmt.Sprintf("LoggedIn(subject): LoggedIn<%d>", len(v.Routes)))
	}

	if op.Body != "" {
		v.WireImports = append(v.WireImports, restapi.WireName(op.Body))
		extractors = append(extractors, "RequestText(body): RequestText")
		lines = append(lines, readsBody(op.Body))
		v.needBody(op.Body, fieldsByType)
	}

	route.Extractors = strings.Join(extractors, ", ")

	return lines
}

func (v *driverView) queryLine(q restapi.QueryParam) string {
	name, line := fmt.Sprintf("%q", q.Name), ""

	switch {
	case q.Required && q.Kind == "string":
		v.UsesRequired = true
		line = fmt.Sprintf("required_query(&query, %s)?", name)
	case q.Required:
		v.UsesRequired, v.UsesInteger = true, true
		line = fmt.Sprintf("parse_integer(%s, &required_query(&query, %s)?)?", name, name)
	case q.Kind == "string":
		line = fmt.Sprintf("query_text(&query, %s)?", name)
	default:
		v.UsesInteger = true
		line = fmt.Sprintf("query_text(&query, %s)?.map(|raw| parse_integer(%s, &raw)).transpose()?", name, name)
	}

	return "let " + local(q.Ident) + " = " + line + ";"
}

func local(ident string) string {
	if slices.Contains(localsOfAHandler, ident) {
		return ident + "_value"
	}

	return ident
}

func (w *checkWriter) linesOf(op restapi.Operation) []string {
	lines := []string{}

	for _, p := range op.Params {
		lines = append(lines, w.value(restapi.FieldType{Kind: p.Kind, Bounds: p.Bounds}, false, local(p.Ident), p.Name, nil)...)
	}

	for _, q := range op.Query {
		lines = append(lines, w.value(restapi.FieldType{Kind: q.Kind, Bounds: q.Bounds}, !q.Required, local(q.Ident), q.Name, nil)...)
	}

	return append(lines, w.fields(op.Body, "body", "", nil)...)
}

func (c cell) argumentsOf(v *driverView, op restapi.Operation, call wire.BoundCall, converter *wire.Converter) ([]string, error) {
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

	input, err := converter.Argument(sources, call, func(place string) string {
		v.UsesInvalid = true

		return fmt.Sprintf("|cause| invalid_value(%q, cause)", place)
	})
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
		route.Return = "(StatusCode, Json<" + target + ">)"
		route.Answer = "(" + statusExpr(op.Status) + ", Json(" + code + "))"

		return nil
	}

	convert := "|event| " + code
	if code == "event.into()" {
		convert = target + "::from"
	}

	v.HasStream = true
	route.Return, route.Answer = "Response", "event_stream(running, answer, "+convert+")"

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

func ofTheServer(errorType string) (string, error) {
	own, known := controllers.ServerErrors()[errorType]
	if !known {
		return "", fmt.Errorf("a server gives no error %s itself", errorType)
	}

	return fmt.Sprintf("%s, %q", statusExpr(own.HTTPStatus), own.Type), nil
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
use axum::extract::path::ErrorKind;
use axum::extract::rejection::PathRejection;
{{ end -}}
use axum::extract::{Json, State};
{{ if .Auth -}}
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
use crate::` + wire.PathOfEvents + `;
{{- end }}
use crate::types::logs;
use crate::types::observability;
use ` + wire.PathOfRequestIDs + `::{keep, with_ids, RequestIds};
{{- if .Auth }}
use crate::types::subject::Subject;
{{- end }}

mod zz_generated_connection;
mod zz_generated_wire;

use zz_generated_wire::{ {{- range .WireImports }}{{ . }}, {{ end }}RejectionWire};

type Rejection = (StatusCode, Json<RejectionWire>);

fn reject(status: StatusCode, error_type: &str, message: String) -> Rejection {
    (
        status,
        Json(RejectionWire {
            r#type: error_type.to_string(),
            status: status.as_u16(),
            message,
        }),
    )
}

fn internal_error(cause: &impl std::fmt::Debug) -> Rejection {
    eprintln!("{}", logs::error(format_args!("{cause:?}")));

    reject({{ ofTheServer "internalError" }}, "internal error".to_string())
}

fn rejection_of(error: ControllerError) -> Rejection {
    let status = StatusCode::from_u16(error.http_status()).unwrap_or(StatusCode::INTERNAL_SERVER_ERROR);

    if error.error_type() == "{{ internalError }}" {
        return internal_error(&error);
    }

    if std::error::Error::source(&error).is_some() {
        let line_of = if status.is_server_error() { logs::error } else { logs::warn };
        eprintln!("{}", line_of(format_args!("{error:?}")));
    }

    reject(status, error.error_type(), error.to_string())
}

async fn path_not_found() -> Rejection {
    reject({{ ofTheServer "pathNotFound" }}, "no operation has this path".to_string())
}

async fn method_not_allowed() -> Rejection {
    reject({{ ofTheServer "methodNotAllowed" }}, "no operation of this path has this method".to_string())
}
{{ if .RefusesInput }}
fn not_valid(message: String) -> Rejection {
    reject({{ ofTheServer "requestNotValid" }}, message)
}
{{ end }}
{{- if .UsesInvalid }}
fn invalid_value(name: &str, cause: String) -> Rejection {
    not_valid(format!("validating {name:?}: {cause}"))
}
{{ end }}
{{- if or .UsesPath .UsesQuery }}
fn wrong_letters(name: &str) -> Rejection {
    not_valid(format!("validating {name:?}: the value is not valid UTF-8"))
}
{{ end }}
{{- if .UsesQuery }}
type QueryMap = std::collections::HashMap<Vec<u8>, Vec<u8>>;

fn query_of(raw: &str) -> QueryMap {
    raw.split('&')
        .map(|part| part.split_once('=').unwrap_or((part, "")))
        .map(|(name, value)| (query_bytes(name), query_bytes(value)))
        .collect()
}

fn query_bytes(raw: &str) -> Vec<u8> {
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

fn query_text(query: &QueryMap, name: &str) -> Result<Option<String>, Rejection> {
    query
        .get(name.as_bytes())
        .map(|value| String::from_utf8(value.clone()).map_err(|_| wrong_letters(name)))
        .transpose()
}
{{ end }}
{{- if .UsesRequired }}
fn required_query(query: &QueryMap, name: &str) -> Result<String, Rejection> {
    query_text(query, name)?
        .ok_or_else(|| not_valid(format!("validating {name:?}: the query parameter is required")))
}
{{ end }}
{{- if .UsesInteger }}
fn parse_integer(name: &str, raw: &str) -> Result<i64, Rejection> {
    raw.parse()
        .map_err(|_| not_valid(format!("validating {name:?}: the value is not an integer")))
}
{{ end }}
{{- if or .Bodies .ChecksParameter }}{{ template "shapes" . }}{{ end }}
{{- if .Bodies }}{{ template "read_body" . }}{{ end }}
{{- if .UsesEnum }}
fn one_of(name: &str, value: &str, allowed: &[&str]) -> Result<(), Rejection> {
    if allowed.contains(&value) {
        return Ok(());
    }

    Err(not_valid(format!(
        "validating {name:?}: the value is not one of {}",
        allowed.join(", ")
    )))
}
{{ end }}
{{- if .UsesLength }}
fn length_within(name: &str, value: &str, floor: usize, ceiling: Option<usize>) -> Result<(), Rejection> {
    let length = value.chars().count();

    if length >= floor && ceiling.is_none_or(|top| length <= top) {
        return Ok(());
    }

    let bounds = match ceiling {
        Some(top) => format!("{floor} to {top}"),
        None => format!("at least {floor}"),
    };

    Err(not_valid(format!(
        "validating {name:?}: the value holds {length} characters and the property takes {bounds}"
    )))
}
{{ end }}
{{- range .Patterns }}
{{ . }}
{{- end }}
{{- if .Patterns }}

fn compiled(pattern: &str) -> Regex {
    RegexBuilder::new(pattern)
        .size_limit(usize::MAX)
        .build()
        .expect("rest-rust compiled the pattern at generation")
}

fn matches_pattern(name: &str, value: &str, pattern: &Regex, declared: &str) -> Result<(), Rejection> {
    if pattern.is_match(value) {
        return Ok(());
    }

    Err(not_valid(format!(
        "validating {name:?}: the value does not match the pattern {declared}"
    )))
}
{{ end }}
pub struct HttpDriverConfig {
    pub addr: String,
    pub open_requests: u32,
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
    _logged: Option<Arc<LoggedRequest>>,
}

impl ActiveRequest {
    fn new(operation: &'static str, method: &axum::http::Method, state: &HttpState, logged: Option<Arc<LoggedRequest>>) -> Self {
        if let Some(ids) = RequestIds::current() {
            ids.belong_to(operation);
        }

        let active = Self {
            operation,
            method: method.to_string(),
            observability_controller: state.observability_controller.clone(),
            now: state.now,
            unanswered: Arc::new(RunningRequest::new(operation, &state.running)),
            _logged: logged,
        };

        log_a_loss(operation, active.observability_controller.begin(&active.counted()));

        active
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

struct Started<const AT: usize>(ActiveRequest);

impl<const AT: usize> axum::extract::FromRequestParts<HttpState> for Started<AT> {
    type Rejection = std::convert::Infallible;

    async fn from_request_parts(parts: &mut axum::http::request::Parts, state: &HttpState) -> Result<Self, Self::Rejection> {
        let logged = parts.extensions.get::<Arc<LoggedRequest>>().cloned();

        if let Some(logged) = &logged {
            let _ = logged.route.set(AT);
        }

        Ok(Self(ActiveRequest::new(OPERATIONS[AT], &parts.method, state, logged)))
    }
}

#[derive(Clone)]
struct HttpState {
    running: Running,
    open_requests: u32,
    free: Arc<tokio::sync::Semaphore>,
    random_number: fn() -> u64,
    now: fn() -> (SystemTime, Instant),
    observability_controller: Arc<dyn ` + observability.Controller + `>,
{{- range .Traits }}
    {{ .Ident }}: Arc<dyn {{ .Name }}>,
{{- end }}
}

impl HttpState {
    fn open(&self, operation: &str) -> Result<tokio::sync::SemaphorePermit<'_>, Rejection> {
        self.free.try_acquire().map_err(|_| {
            eprintln!("{}", logs::warn(format_args!("refusing {operation}: the limit of {} openRequests is reached", self.open_requests)));

            reject({{ ofTheServer unavailable }}, "too many open requests, try again".to_string())
        })
    }
}

pub struct HttpDriver {
    config: HttpDriverConfig,
    state: HttpState,
    listener: Option<tokio::net::TcpListener>,
    stop: Option<tokio::sync::watch::Receiver<()>>,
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
}

impl Drop for LoggedRequest {
    fn drop(&mut self) {
        let request = self.until_now();
        let mut attributes = request.attributes();

        if let Some(user_id) = self.ids.user_id.get() {
            attributes.insert("user.id", observability::AttributeValue::Text(user_id.clone()));
        }

        let _kept = keep(Some(self.ids.clone()));
        eprintln!("{}", logs::ended(format_args!("request ended"), request.duration, attributes));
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

#[derive(Clone, Default)]
struct TextIsRead(Arc<std::sync::atomic::AtomicBool>);

async fn with_an_end_after_an_unread_text(
    mut request: axum::extract::Request,
    next: axum::middleware::Next,
) -> axum::response::Response {
    let has_a_text = !axum::body::HttpBody::is_end_stream(request.body());
    let is_read = TextIsRead::default();
    request.extensions_mut().insert(is_read.clone());

    let mut response = next.run(request).await;

    if has_a_text && !is_read.0.load(std::sync::atomic::Ordering::SeqCst) {
        response
            .headers_mut()
            .insert(axum::http::header::CONNECTION, axum::http::HeaderValue::from_static("close"));
    }

    response
}
{{- if .UsesPath }}

struct ReadablePath<T>(T);

impl<T: serde::de::DeserializeOwned + Send> axum::extract::FromRequestParts<HttpState> for ReadablePath<T> {
    type Rejection = Rejection;

    async fn from_request_parts(parts: &mut axum::http::request::Parts, state: &HttpState) -> Result<Self, Rejection> {
        <axum::extract::Path<T> as axum::extract::FromRequestParts<HttpState>>::from_request_parts(parts, state)
            .await
            .map(|axum::extract::Path(values)| Self(values))
            .map_err(rejection_of_path)
    }
}

fn rejection_of_path(cause: PathRejection) -> Rejection {
    if let PathRejection::FailedToDeserializePathParams(unreadable) = &cause {
        if let ErrorKind::InvalidUtf8InPathParam { key } = unreadable.kind() {
            return wrong_letters(key);
        }
    }

    internal_error(&cause)
}
{{- end }}
{{- if .Bodies }}

struct RequestText(Result<Json<serde_json::Value>, JsonRejection>);

impl axum::extract::FromRequest<HttpState> for RequestText {
    type Rejection = std::convert::Infallible;

    async fn from_request(request: axum::extract::Request, state: &HttpState) -> Result<Self, Self::Rejection> {
        let is_read = request.extensions().get::<TextIsRead>().cloned();
        let text = <Json<serde_json::Value> as axum::extract::FromRequest<HttpState>>::from_request(request, state).await;
        let is_complete = !matches!(text, Err(JsonRejection::MissingJsonContentType(_) | JsonRejection::BytesRejection(_)));

        if let (true, Some(is_read)) = (is_complete, is_read) {
            is_read.0.store(true, std::sync::atomic::Ordering::SeqCst);
        }

        Ok(Self(text))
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

    pub fn list_running_in(&mut self, running: Arc<std::sync::Mutex<Vec<&'static str>>>) {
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
{{- if .Bodies }}
            .layer(axum::extract::DefaultBodyLimit::max(LONGEST_TEXT))
{{- end }}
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

        router = router
            .layer(axum::middleware::from_fn(with_an_end_after_an_unread_text))
            .layer(axum::middleware::from_fn(move |request, next| recorded(state.clone(), request, next)));

        let listener = self.listener.ok_or(HttpDriverError::NotBound {
            address: address.clone(),
        })?;

        let server = axum::serve(
            zz_generated_connection::Clients(zz_generated_connection::Accepting::on(listener)),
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

struct LoggedIn<const AT: usize>(Subject);

impl<const AT: usize> axum::extract::FromRequestParts<HttpState> for LoggedIn<AT> {
    type Rejection = Rejection;

    async fn from_request_parts(parts: &mut axum::http::request::Parts, state: &HttpState) -> Result<Self, Rejection> {
        let _open = state.open(OPERATIONS[AT])?;

        let subject = authenticate(state, &parts.headers)?;

        if let Some(ids) = RequestIds::current() {
            ids.log_in(&subject.id);
        }

        Ok(Self(subject))
    }
}

fn authenticate(state: &HttpState, headers: &HeaderMap) -> Result<Subject, Rejection> {
    let ticket = bearer_token(headers).ok_or_else(|| {
        reject(
            {{ ofTheServer "loginMissing" }},
            "missing bearer token in the authorization header".to_string(),
        )
    })?;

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

const EVENT_STREAM_BUFFER: usize = 16;

const EVENT_STREAM_KEEP_ALIVE: std::time::Duration = std::time::Duration::from_secs(15);

async fn event_frame<T, W: serde::Serialize>(events: &mut Events<T>, convert: fn(T) -> W) -> Option<Bytes> {
    let next = std::future::poll_fn(|context| events.poll_next(context));

    match tokio::time::timeout(EVENT_STREAM_KEEP_ALIVE, next).await {
        Ok(event) => serde_json::to_string(&convert(event?))
            .inspect_err(|error| eprintln!("{}", logs::error(format_args!("ending the event stream: {error}"))))
            .ok()
            .map(|json| Bytes::from(format!("data: {json}\n\n"))),
        Err(_) => Some(Bytes::from_static(b": keep-alive\n\n")),
    }
}

fn event_stream<T, W>(running: ActiveRequest, mut events: Events<T>, convert: fn(T) -> W) -> Response
where
    T: Send + 'static,
    W: serde::Serialize + 'static,
{
    let (mut sender, body) = http_body_util::channel::Channel::<Bytes>::new(EVENT_STREAM_BUFFER);

    tokio::spawn(with_ids(RequestIds::current(), async move {
        let _running = running;

        while let Some(frame) = event_frame(&mut events, convert).await {
            if sender.send_data(frame).await.is_err() {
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
async fn {{ .Ident }}(Started(running): Started<{{ $at }}>, {{ .Extractors }}) -> Result<{{ .Return }}, Rejection> {
    let _connection = zz_generated_connection::keep_open(connection, running.unanswered.clone());
    let _open = state.open(running.operation)?;
{{- range .Lines }}
    {{ . }}
{{- end }}

    Ok({{ .Answer }})
}
{{ end -}}
{{ end -}}
`
