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
	"strconv"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/crateports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/repeats"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restapi"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

var cratesOfAClient = []string{"reqwest", "serde", "serde_json", "thiserror", "tokio"}

type clientOperation struct {
	ID         string
	Ident      string
	Method     string
	URL        string
	QueryLines []string
	Request    string
	UsesInput  bool
	Body       string
	Reply      string
	ReplyWire  string
	Shape      string
	Auth       bool
	Stream     bool
	Pauses     string
}

type clientView struct {
	shapes

	Header      string
	Trait       string
	Error       string
	Struct      string
	Port        string
	Messages    string
	Types       []string
	Wires       []string
	Operations  []clientOperation
	Auth        bool
	HasStream   bool
	HasQuery    bool
	HasSegment  bool
	HasAnswer   bool
	HasNoAnswer bool
	Repeated    string
}

type client struct {
	cell

	module    string
	converter *wire.Converter
	rpcs      []cellmanifest.Rpc
	requests  map[string]cellmanifest.Message
}

func (c cell) client(layout wire.Layout) ([]File, cellmanifest.Manifest, error) {
	manifest := cellmanifest.Manifest{}

	base, err := layout.Client()
	if err != nil {
		return nil, manifest, err
	}

	if err := portkinds.CheckCratesOf(c.root, "a client for HTTP", cratesOfAClient); err != nil {
		return nil, manifest, err
	}

	k := client{cell: c, module: "types::" + base + "_messages", requests: map[string]cellmanifest.Message{}}
	k.converter = wire.Mirror(c.messages, func(name string) string { return "crate::" + k.module + "::" + name })
	k.messages = k.converter.Messages

	v := clientView{
		Header: header, Trait: rustname.Pascal(c.name), Struct: rustname.Pascal(base) + "RestClient",
		Error: rustname.Pascal(c.name) + "Error", Port: "port::" + c.name, Messages: k.module,
		Repeated: repeats.Rust(slices.ContainsFunc(c.spec.Operations, restapi.Operation.IsARead)),
	}

	mistakes := []error{}

	for _, op := range c.spec.Operations {
		if err := k.addOperation(&v, op); err != nil {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("operation %s: %w", op.ID, err), op.Place()...))
		}
	}

	if err := errors.Join(mistakes...); err != nil {
		return nil, manifest, err
	}

	return k.files(v)
}

func (k *client) addOperation(v *clientView, op restapi.Operation) error {
	o := clientOperation{ID: op.ID, Ident: op.Ident, Method: op.Method, Auth: op.Auth, Stream: op.Stream}
	o.QueryLines = queryLines(op.Query)
	o.URL = urlOf(op)
	o.Pauses = repeats.PausesOf(op.IsARead())

	sources, err := k.spec.Sources(op, func(_, ident string) string { return "request." + ident })
	if err != nil {
		return err
	}

	request, err := k.requestOf(op, sources)
	if err != nil {
		return err
	}

	o.Request, o.UsesInput = request.Type, len(sources) > 0

	if op.Body != "" {
		if o.Body, err = k.bodyOf(op, request); err != nil {
			return err
		}
	}

	reply := cellmanifest.Message{Type: rustname.Pascal(op.ID) + "Reply", Module: k.module}
	o.Reply = reply.Type

	if op.Response == "" {
		v.HasNoAnswer = true

		if err := k.claim(reply); err != nil {
			return err
		}
	} else {
		if err := k.spec.RefuseUncheckedAnswer(op); err != nil {
			return err
		}

		v.HasAnswer = v.HasAnswer || !op.Stream
		o.Reply, o.ReplyWire, o.Shape = rustname.Pascal(op.Response), restapi.WireName(op.Response), shapeConst(op.Response)
		v.Wires = append(v.Wires, o.ReplyWire)
		v.needBody(op.Response, k.spec.FieldsByType())

		if reply, err = k.messageOf(op.Response); err != nil {
			return err
		}

		if _, _, err := k.converter.WholeInto("answer", op.Response, o.Reply); err != nil {
			return err
		}
	}

	k.rpcs = append(k.rpcs, cellmanifest.Rpc{Name: op.ID, Request: request, Reply: reply, Stream: op.Stream, ReadOnly: op.Method == http.MethodGet})
	v.Types = append(v.Types, o.Request, o.Reply)
	v.Auth, v.HasStream, v.HasQuery = v.Auth || op.Auth, v.HasStream || op.Stream, v.HasQuery || len(op.Query) > 0
	v.HasSegment = v.HasSegment || slices.ContainsFunc(op.Params, restapi.Param.IsAText)
	v.Operations = append(v.Operations, o)

	return nil
}

func (k *client) bodyOf(op restapi.Operation, request cellmanifest.Message) (string, error) {
	if request.Type == rustname.Pascal(op.Body) {
		code, _, err := k.converter.Whole("request", request.Type, op.Body)
		if code == "request.into()" {
			code = restapi.WireName(op.Body) + "::from(request)"
		}

		return code, err
	}

	fields, err := k.converter.Output("request", rustname.Pascal(op.Body), op.Body, nil, nil)

	return wire.Literal(restapi.WireName(op.Body), fields), err
}

func (k *client) requestOf(op restapi.Operation, sources []wire.Source) (cellmanifest.Message, error) {
	if op.Body != "" && len(op.Params)+len(op.Query) == 0 {
		return k.messageOf(op.Body)
	}

	request := cellmanifest.Message{Type: rustname.Pascal(op.ID) + "Request", Module: k.module}

	for _, s := range sources {
		if err := addField(&request, s.Name, s.Shape); err != nil {
			return request, err
		}
	}

	return request, k.claim(request)
}

func (k *client) claim(message cellmanifest.Message) error {
	for name := range k.messages {
		if rustname.Pascal(name) == message.Type && k.isReached(name) {
			same := fmt.Errorf("the generator writes the message %s, and components.schemas has a schema with this name, rename the schema", message.Type)

			return refusal.In(refusal.OpenAPI, same, "components", "schemas", name)
		}
	}

	if _, taken := k.requests[message.Type]; taken {
		return fmt.Errorf("two operations give the message %s", message.Type)
	}

	k.requests[message.Type] = message

	return nil
}

func (k *client) isReached(schema string) bool {
	reached := map[string]bool{}

	for _, op := range k.spec.Operations {
		if op.Response != "" {
			k.reach(wire.Shape{Kind: controllers.Named, Type: op.Response}, reached)
		}

		if op.Body != "" && len(op.Params)+len(op.Query) == 0 {
			k.reach(wire.Shape{Kind: controllers.Named, Type: op.Body}, reached)
		}

		for _, f := range k.messages[op.Body].Fields {
			k.reach(f.Shape, reached)
		}
	}

	return reached[schema]
}

func (k *client) reach(s wire.Shape, reached map[string]bool) {
	if s.Item != nil {
		k.reach(*s.Item, reached)

		return
	}

	if s.Kind != controllers.Named || reached[s.Type] {
		return
	}

	reached[s.Type] = true

	for _, f := range k.messages[s.Type].Fields {
		k.reach(f.Shape, reached)
	}
}

func (k *client) messageOf(schema string) (cellmanifest.Message, error) {
	message := cellmanifest.Message{Type: rustname.Pascal(schema), Module: k.module}

	for _, f := range k.messages[schema].Fields {
		if err := addField(&message, f.Name, f.Shape); err != nil {
			return message, refusal.In(refusal.OpenAPI, fmt.Errorf("schema %s: %w", schema, err), "components", "schemas", schema, "properties", f.Name)
		}
	}

	return message, nil
}

func addField(message *cellmanifest.Message, name string, s wire.Shape) error {
	f := cellmanifest.Field{Name: rustname.Snake(name), Number: len(message.Fields) + 1, Kind: cellmanifest.FieldKindScalar}

	declared := s

	for _, layer := range []*bool{&f.Optional, &f.Nullable} {
		if s.Kind == controllers.Optional {
			*layer = true
			s = *s.Item
		}
	}

	if s.Kind == controllers.List || s.Kind == controllers.Map {
		f.Repeated, f.Keyed = s.Kind == controllers.List, s.Kind == controllers.Map
		s = *s.Item
	}

	switch s.Kind {
	case controllers.String:
		f.Scalar = "string"
	case controllers.Integer:
		f.Scalar = "int64"
	case controllers.Number:
		f.Scalar = "double"
	case controllers.Boolean:
		f.Scalar = "bool"
	case controllers.Named:
		f.Kind, f.Message = cellmanifest.FieldKindMessage, rustname.Pascal(s.Type)
	default:
		return fmt.Errorf("the field %q is %s, a message of a client holds texts, numbers, booleans, messages and lists and maps of them", name, declared)
	}

	message.Fields = append(message.Fields, f)

	return nil
}

func (k *client) files(v clientView) ([]File, cellmanifest.Manifest, error) {
	manifest := cellmanifest.Manifest{}
	port := cellmanifest.Port{Trait: v.Trait, Module: v.Port, Rpcs: k.rpcs}
	used := []string{}

	for _, usage := range k.converter.Usages() {
		direct := slices.ContainsFunc(k.rpcs, func(rpc cellmanifest.Rpc) bool {
			return rpc.Request.Type == rustname.Pascal(usage.Message) || rpc.Reply.Type == rustname.Pascal(usage.Message)
		})

		used = append(used, usage.Message)

		if direct || !k.isReached(usage.Message) {
			continue
		}

		message, err := k.messageOf(usage.Message)
		if err != nil {
			return nil, manifest, err
		}

		port.Messages = append(port.Messages, message)
	}

	for _, op := range k.spec.Operations {
		if op.Body != "" && slices.Contains(used, op.Body) {
			v.Wires = append(v.Wires, restapi.WireName(op.Body))
		}
	}

	for _, names := range []*[]string{&v.Types, &v.Wires} {
		slices.Sort(*names)
		*names = slices.Compact(*names)
	}

	module, err := render("rest_client", v)
	if err != nil {
		return nil, manifest, err
	}

	wires, err := k.wireOf(k.converter, false)
	if err != nil {
		return nil, manifest, err
	}

	adapter := cellmanifest.Adapter{
		Name: k.name, Type: v.Struct, Module: "adapter::" + k.name, Implements: v.Trait,
		Config: map[string]cellmanifest.ConfigField{
			"base_url":                  {Type: cellmanifest.FieldTypeString, Default: DefaultBaseURL, Description: "The base url the " + k.name + " calls"},
			cellmanifest.TimeLimitField: cellmanifest.TimeLimit(k.name),
		},
	}

	if v.Auth {
		adapter.Ports = []string{crateports.TokenSourcePort}
	}

	manifest.Provides.Ports = []cellmanifest.Port{port}
	manifest.Provides.Adapters = []cellmanifest.Adapter{adapter}

	return []File{{Path: modFile, Content: module}, {Path: wireFile, Content: wires}}, manifest, nil
}

func urlOf(op restapi.Operation) string {
	arguments := []string{"self.base_url"}
	for _, p := range op.Params {
		argument := "request." + p.Ident
		if p.IsAText() {
			argument = "segment(operation, " + strconv.Quote(p.Name) + ", &" + argument + ")?"
		}

		arguments = append(arguments, argument)
	}

	url := fmt.Sprintf("format!(\"{}%s\", %s)", op.PathWith("{}"), strings.Join(arguments, ", "))
	if len(op.Query) > 0 {
		return "with_query(" + url + ", query)"
	}

	return url
}

func queryLines(query []restapi.QueryParam) []string {
	if len(query) == 0 {
		return nil
	}

	required, optional := []string{}, []string{}

	for _, q := range query {
		name := strconv.Quote(q.Name)

		if q.Required {
			required = append(required, "("+name+", request."+q.Ident+".to_string())")

			continue
		}

		optional = append(optional, fmt.Sprintf(
			"if let Some(value) = &request.%s {\n            query.push((%s, value.to_string()));\n        }", q.Ident, name,
		))
	}

	mutable, start := "", "vec!["+strings.Join(required, ", ")+"]"
	if len(optional) > 0 {
		mutable = "mut "
	}

	if len(required) == 0 {
		start = "Vec::new()"
	}

	return append([]string{"let " + mutable + "query: Vec<(&str, String)> = " + start + ";"}, optional...)
}

const clientTemplate = `
{{- define "rest_client" -}}
{{ .Header }}
{{ if .Auth }}
use std::sync::Arc;
{{ end }}
use reqwest::redirect::{Action, Attempt, Policy};
{{- if or .HasAnswer .HasStream }}
use serde::de::DeserializeOwned;
{{- end }}

use crate::{{ .Port }}::{{ "{" }}{{ .Trait }}, {{ .Error }}{{ "}" }};
{{- if .Auth }}
use crate::port::token_source::TokenSource;
{{- end }}
{{- if .HasStream }}
use crate::types::event_stream;
{{- end }}
use crate::{{ .Messages }}::{ {{- range $i, $t := .Types }}{{ if $i }}, {{ end }}{{ $t }}{{ end -}} };

mod zz_generated_wire;

use zz_generated_wire::{ {{- range .Wires }}{{ . }}, {{ end }}RejectionWire};

pub struct {{ .Struct }}Config {
    pub base_url: String,
    pub time_limit: std::time::Duration,
}

pub struct {{ .Struct }} {
    base_url: String,
    time_limit: std::time::Duration,
    client: reqwest::Client,
{{- if .Auth }}
    token_source: Arc<dyn TokenSource>,
{{- end }}
}

#[allow(dead_code)]
trait SystemWithoutTcpUserTimeout {
    fn tcp_user_timeout(self, time_limit: std::time::Duration) -> Self;
}

impl SystemWithoutTcpUserTimeout for reqwest::ClientBuilder {
    fn tcp_user_timeout(self, _: std::time::Duration) -> Self {
        self
    }
}

#[derive(Debug, thiserror::Error)]
#[error("stopped a redirect from {from} to {to}")]
struct StoppedRedirect {
    from: String,
    to: String,
}

fn stay_on_one_server(attempt: Attempt<'_>) -> Action {
    let to = attempt.url().origin().ascii_serialization();
    let from = attempt.previous().first().map(|url| url.origin().ascii_serialization());

    match from {
        Some(from) if from != to => attempt.error(StoppedRedirect { from, to }),
        _ => Policy::default().redirect(attempt),
    }
}

fn stopped_redirect(error: &reqwest::Error) -> Option<String> {
    let first: Option<&(dyn std::error::Error + 'static)> = Some(error);

    std::iter::successors(first, |error| error.source())
        .find_map(|error| error.downcast_ref::<StoppedRedirect>())
        .map(StoppedRedirect::to_string)
}

impl {{ .Struct }} {
    pub fn new(config: {{ .Struct }}Config{{ if .Auth }}, token_source: Arc<dyn TokenSource>{{ end }}) -> Self {
        let client = reqwest::Client::builder()
            .tcp_user_timeout(config.time_limit)
            .redirect(Policy::custom(stay_on_one_server))
            .build();

        Self {
            base_url: config.base_url.trim_end_matches('/').to_string(),
            time_limit: config.time_limit,
            client: client.expect("the settings of the client are valid"),
{{- if .Auth }}
            token_source,
{{- end }}
        }
    }
{{- if .Auth }}

    fn bearer(&self, operation: &str) -> Result<String, {{ .Error }}> {
        self.token_source
            .token()
            .map_err(|source| {{ .Error }}::Runtime {
                operation: operation.to_string(),
                message: "reading the token".to_string(),
                source: Some(Box::new(source)),
            })
    }
{{- end }}

    fn block<T>(
        &self,
        operation: &str,
        call: impl std::future::Future<Output = Result<T, {{ .Error }}>>,
    ) -> Result<T, {{ .Error }}> {
        let ended = |message| {{ .Error }}::Runtime {
            operation: operation.to_string(),
            message,
            source: None,
        };

        tokio::task::block_in_place(|| {
            tokio::runtime::Handle::current().block_on(within(self.time_limit, operation, call, ended))
        })
    }
}
{{ if .HasSegment }}
fn segment(operation: &str, name: &str, value: &str) -> Result<String, {{ .Error }}> {
    if matches!(value, "." | "..") {
        return Err({{ .Error }}::Refused {
            operation: operation.to_string(),
            error_type: "{{ requestNotValid }}".to_string(),
            message: format!("validating {name:?}: the value {value:?} is not allowed in a path"),
        });
    }

    Ok(encoded(value))
}
{{ end -}}
{{ if or .HasQuery .HasSegment }}
fn encoded(value: &str) -> String {
    let mut out = String::with_capacity(value.len());

    for byte in value.as_bytes() {
        match byte {
            b'A'..=b'Z' | b'a'..=b'z' | b'0'..=b'9' | b'-' | b'_' | b'.' | b'~' => {
                out.push(char::from(*byte))
            }
            other => out.push_str(&format!("%{other:02X}")),
        }
    }

    out
}
{{ end -}}
{{ if .HasQuery }}
fn with_query(url: String, pairs: Vec<(&str, String)>) -> String {
    if pairs.is_empty() {
        return url;
    }

    let query = pairs
        .iter()
        .map(|(name, value)| format!("{}={}", encoded(name), encoded(value)))
        .collect::<Vec<String>>()
        .join("&");

    format!("{url}?{query}")
}

{{ end -}}
{{ .Repeated }}
async fn send(operation: &str, request: reqwest::RequestBuilder) -> Result<reqwest::Response, Failure<{{ $.Error }}>> {
    let response = request
        .send()
        .await
        .map_err(|source| transport(operation, source))?;

    if response.status().is_success() {
        return Ok(response);
    }

    Err(rejection(operation, response).await)
}

{{ if .Bodies }}{{ template "shapes" . }}
{{ end -}}
{{ if .HasAnswer -}}
async fn answer<W: DeserializeOwned>(
    operation: &str,
    request: reqwest::RequestBuilder,
    shape: Shape,
) -> Result<W, Failure<{{ $.Error }}>> {
    let body = send(operation, request)
        .await?
        .bytes()
        .await
        .map_err(|source| transport(operation, source))?;

    serde_json::from_slice(&body)
        .map_err(|_| "the text is no JSON".to_string())
        .and_then(|value| read_value(value, &shape))
        .map_err(|fault| Failure {
            error: {{ $.Error }}::Runtime {
                operation: operation.to_string(),
                message: format!("reading the answer: {fault}"),
                source: None,
            },
            may_pass: false,
        })
}

{{ end -}}
fn transport(operation: &str, source: reqwest::Error) -> Failure<{{ $.Error }}> {
    if let Some(message) = stopped_redirect(&source) {
        return Failure {
            may_pass: false,
            error: {{ $.Error }}::Runtime {
                operation: operation.to_string(),
                message,
                source: None,
            },
        };
    }

    Failure {
        may_pass: !source.is_builder(),
        error: {{ $.Error }}::Runtime {
            operation: operation.to_string(),
            message: "transport failure".to_string(),
            source: Some(Box::new(source)),
        },
    }
}

async fn rejection(operation: &str, response: reqwest::Response) -> Failure<{{ $.Error }}> {
    let status = response.status();

    Failure {
        may_pass: status.is_server_error() || status == reqwest::StatusCode::TOO_MANY_REQUESTS,
        error: reason_of(operation, status, response).await,
    }
}

async fn reason_of(operation: &str, status: reqwest::StatusCode, response: reqwest::Response) -> {{ $.Error }} {
    let operation = operation.to_string();

    let text = match response.text().await {
        Ok(text) => text,
        Err(source) => {
            return {{ $.Error }}::Runtime {
                operation,
                message: format!("{status}: reading the rejection body"),
                source: Some(Box::new(source)),
            };
        }
    };

    let Ok(wire) = serde_json::from_str::<RejectionWire>(&text) else {
        return {{ $.Error }}::Runtime {
            operation,
            message: format!("{status}: {text}"),
            source: None,
        };
    };

    if wire.r#type == "{{ internalError }}" {
        return {{ .Error }}::Runtime {
            operation,
            message: wire.message,
            source: None,
        };
    }

    {{ .Error }}::Refused {
        operation,
        error_type: wire.r#type,
        message: wire.message,
    }
}
{{- if $.HasStream }}

async fn stream_events<W, T>(
    operation: &str,
    request: reqwest::RequestBuilder,
    shape: Shape,
) -> Result<event_stream::Events<T>, Failure<{{ $.Error }}>>
where
    W: DeserializeOwned + Send + 'static,
    T: From<W> + Send + 'static,
{
    let response = send(operation, request).await?;
    let (sender, events) = event_stream::Events::channel();

    tokio::spawn(forward_events::<W, T>(response, sender, shape));

    Ok(events)
}

async fn forward_events<W, T>(mut response: reqwest::Response, sender: event_stream::EventSender<T>, shape: Shape)
where
    W: DeserializeOwned + Send + 'static,
    T: From<W> + Send + 'static,
{
    let mut buffer: Vec<u8> = Vec::new();

    loop {
        let chunk = match response.chunk().await {
            Ok(Some(chunk)) => chunk,
            Ok(None) => return,
            Err(error) => {
                eprintln!("reading the event stream: {}", error_chain(&error));
                return;
            }
        };

        buffer.extend_from_slice(&chunk);

        while let Some(end) = frame_end(&buffer) {
            let frame: Vec<u8> = buffer.drain(..end + 2).collect();

            for event in parse_frame::<W>(&frame, &shape) {
                if !sender.send(T::from(event)) {
                    return;
                }
            }
        }
    }
}

fn error_chain(error: &dyn std::error::Error) -> String {
    let mut parts = vec![error.to_string()];
    let mut source = error.source();

    while let Some(current) = source {
        parts.push(current.to_string());
        source = current.source();
    }

    parts.join(": ")
}

fn frame_end(buffer: &[u8]) -> Option<usize> {
    buffer.windows(2).position(|pair| pair == b"\n\n")
}

fn parse_frame<W: DeserializeOwned>(frame: &[u8], shape: &Shape) -> Vec<W> {
    String::from_utf8_lossy(frame)
        .lines()
        .filter_map(|line| line.strip_prefix("data:"))
        .filter_map(|data| {
            let event = serde_json::from_str(data.trim_start())
                .map_err(|_| "the text is no JSON".to_string())
                .and_then(|value| read_value(value, shape));

            event.inspect_err(|fault| eprintln!("dropping an event of the stream: {fault}")).ok()
        })
        .collect()
}
{{- end }}

impl {{ .Trait }} for {{ .Struct }} {
{{- range .Operations }}
    fn {{ .Ident }}(&self, {{ if .UsesInput }}request{{ else }}_request{{ end }}: {{ .Request }}) -> Result<{{ if .Stream }}event_stream::Events<{{ .Reply }}>{{ else }}{{ .Reply }}{{ end }}, {{ $.Error }}> {
        let operation = "{{ .ID }}";
{{- range .QueryLines }}
        {{ . }}
{{- end }}
        let call = self
            .client
            .request(reqwest::Method::{{ .Method }}, {{ .URL }}){{ if .Body }}
            .json(&{{ .Body }}){{ end }}{{ if .Stream }}
            .header("accept", "text/event-stream"){{ end }};
{{- if .Auth }}
        let call = call.bearer_auth(self.bearer(operation)?);
{{- end }}

        self.block(operation, repeated({{ .Pauses }}, call, reqwest::RequestBuilder::try_clone, |call| {
{{- if .Stream }}
            stream_events::<{{ .ReplyWire }}, {{ .Reply }}>(operation, call, Shape::Object(&{{ .Shape }}))
        }))
{{- else if .ReplyWire }}
            answer::<{{ .ReplyWire }}>(operation, call, Shape::Object(&{{ .Shape }}))
        }))
        .map({{ .Reply }}::from)
{{- else }}
            send(operation, call)
        }))
        .map(|_| {{ .Reply }} {})
{{- end }}
    }
{{- end }}
}
{{ end -}}
`
