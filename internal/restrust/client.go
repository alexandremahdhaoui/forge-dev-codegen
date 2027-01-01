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
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/repeats"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restapi"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restclient"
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

func (c cell) client(layout wire.Layout) ([]File, cellmanifest.Manifest, error) {
	manifest := cellmanifest.Manifest{}

	base, err := layout.Client()
	if err != nil {
		return nil, manifest, err
	}

	if err := portkinds.CheckCratesOf(c.root, "a client for HTTP", cratesOfAClient); err != nil {
		return nil, manifest, err
	}

	messages := "types::" + base + "_messages"

	plan, err := restclient.Plan(c.spec, messages, func(name string) string { return "crate::" + messages + "::" + name })
	if err != nil {
		return nil, manifest, err
	}

	program, err := controllers.Read(c.root)
	if err != nil {
		return nil, manifest, err
	}

	if err := plan.RefuseALoginWithoutUUID(program.Login, rustname.Pascal(c.name)); err != nil {
		return nil, manifest, err
	}

	v := clientView{
		Header: header, Trait: rustname.Pascal(c.name), Struct: rustname.Pascal(base) + "RestClient",
		Error: rustname.Pascal(c.name) + "Error", Port: "port::" + c.name, Messages: messages, Auth: plan.HasLogin(),
		Repeated: repeats.Rust(slices.ContainsFunc(c.spec.Operations, restapi.Operation.IsARead)),
	}

	for _, call := range plan.Calls {
		if err := v.add(call, plan.Converter); err != nil {
			return nil, manifest, err
		}

		if call.Response != "" {
			v.needBody(call.Response, c.spec.FieldsThatAClientChecks())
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

	c.messages = plan.Converter.Messages

	wires, err := c.wireOf(plan.Converter)
	if err != nil {
		return nil, manifest, err
	}

	port, err := plan.Port(v.Trait, v.Port)
	if err != nil {
		return nil, manifest, err
	}

	manifest.Provides.Ports = []cellmanifest.Port{port}
	manifest.Provides.Adapters = []cellmanifest.Adapter{plan.Adapter(c.name, v.Struct, "adapter::"+c.name, v.Trait)}

	return []File{{Path: modFile, Content: module}, {Path: wireFile, Content: wires}}, manifest, nil
}

func (v *clientView) add(call restclient.Call, converter *wire.Converter) error {
	o := clientOperation{
		ID: call.ID, Ident: call.Ident, Method: call.Method, URL: urlOf(call.Operation), QueryLines: queryLines(call.Query),
		Request: call.Request.Type, UsesInput: len(call.Sources) > 0, Reply: call.Reply.Type,
		Auth: call.Auth, Stream: call.Stream, Pauses: repeats.PausesOf(call.IsARead()),
	}

	if call.Body != "" {
		body, err := bodyOf(call, converter)
		if err != nil {
			return err
		}

		o.Body = body
		v.Wires = append(v.Wires, restapi.WireName(call.Body))
	}

	if call.Response == "" {
		v.HasNoAnswer = true
	} else {
		if _, _, err := converter.WholeInto("answer", call.Response, o.Reply); err != nil {
			return err
		}

		v.HasAnswer = v.HasAnswer || !call.Stream
		o.ReplyWire, o.Shape = restapi.WireName(call.Response), shapeConst(call.Response)
		v.Wires = append(v.Wires, o.ReplyWire)
	}

	v.Types = append(v.Types, o.Request, o.Reply)
	v.HasStream, v.HasQuery = v.HasStream || call.Stream, v.HasQuery || len(call.Query) > 0
	v.HasSegment = v.HasSegment || slices.ContainsFunc(call.Params, restapi.Param.IsAText)
	v.Operations = append(v.Operations, o)

	return nil
}

func bodyOf(call restclient.Call, converter *wire.Converter) (string, error) {
	if call.SendsItsRequest() {
		code, _, err := converter.Whole("request", call.Request.Type, call.Body)
		if code == "request.into()" {
			code = restapi.WireName(call.Body) + "::from(request)"
		}

		return code, err
	}

	fields, err := converter.Output("request", rustname.Pascal(call.Body), call.Body, nil, nil)

	return wire.Literal(restapi.WireName(call.Body), fields), err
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
use ` + wire.PathOfRequestIDs + `::RequestIds;

mod zz_generated_wire;

{{ with .Wires }}use zz_generated_wire::{ {{- range $i, $wire := . }}{{ if $i }}, {{ end }}{{ $wire }}{{ end -}} };
{{ end }}
pub struct {{ .Struct }}Config {
    pub base_url: String,
    pub time_limit: std::time::Duration,
    pub max_concurrent_calls: Option<u32>,
}

pub struct {{ .Struct }} {
    base_url: String,
    time_limit: std::time::Duration,
    free_places: Option<(u32, tokio::sync::Semaphore)>,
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
            free_places: config.max_concurrent_calls.map(|calls| (calls, tokio::sync::Semaphore::new(calls as usize))),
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
            tokio::runtime::Handle::current().block_on(within(self.time_limit, self.free_places.as_ref(), operation, call, ended))
        })
    }
}
{{ if .HasSegment }}
fn segment(operation: &str, name: &str, value: &str) -> Result<String, {{ .Error }}> {
    if matches!(value, "." | "..") {
        return Err({{ .Error }}::Refused {
            operation: operation.to_string(),
            error_type: "{{ requestNotValid }}".to_string(),
            message: format!("The value {name} must not be {value:?} in a path."),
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
fn with_trace(call: reqwest::RequestBuilder) -> reqwest::RequestBuilder {
    match RequestIds::current() {
        Some(ids) => call.header("` + wire.TraceHeader + `", ids.trace_parent()),
        None => call,
    }
}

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

{{ if .Bodies }}{{ template "mistakes" . }}{{ template "shapes" . }}{{ template "read_answer" . }}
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
        .map_err(|_| "The body {{ mustBeJSON }}.".to_string())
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
    let is_an_error_answer = response
        .headers()
        .get(reqwest::header::CONTENT_TYPE)
        .and_then(|value| value.to_str().ok())
        .and_then(|value| value.split(';').next())
        .is_some_and(|value| value.trim().eq_ignore_ascii_case("{{ contentTypeOfAnError }}"));

    let body = match response.bytes().await {
        Ok(body) => body,
        Err(source) => {
            return {{ $.Error }}::Runtime {
                operation,
                message: format!("{status}: reading the rejection body"),
                source: Some(Box::new(source)),
            };
        }
    };

    let Ok(text) = std::str::from_utf8(&body) else {
        return {{ $.Error }}::Runtime {
            operation,
            message: format!("{status}: the text is not valid UTF-8"),
            source: None,
        };
    };

    let fields = match serde_json::from_str(text) {
        Ok(serde_json::Value::Object(fields)) if is_an_error_answer => fields,
        _ => {
            return {{ $.Error }}::Runtime {
                operation,
                message: format!("{status}: {text}"),
                source: None,
            };
        }
    };

    let error_type = match text_of(&fields, "type") {
        None | Some("{{ noOwnType }}") => standard_error(status.as_u16()),
        Some(declared) => Some(declared.strip_prefix("{{ placeOfOwnTypes }}").unwrap_or(declared)),
    };
    let status = status.to_string();
    let mut sentences = vec![text_of(&fields, "detail").or_else(|| text_of(&fields, "title")).unwrap_or(&status)];

    if let Some(serde_json::Value::Array(listed)) = fields.get("errors") {
        sentences.extend(sentences_of(listed));
    }

    let message = sentences.join(" ");

    match error_type {
        None | Some("" | "{{ internalServerError }}") => {{ .Error }}::Runtime {
            operation,
            message,
            source: None,
        },
        Some(error_type) => {{ .Error }}::Refused {
            operation,
            error_type: error_type.to_string(),
            message,
        },
    }
}

fn text_of<'a>(fields: &'a serde_json::Map<String, serde_json::Value>, name: &str) -> Option<&'a str> {
    fields.get(name)?.as_str().filter(|text| !text.is_empty())
}

fn sentences_of(listed: &[serde_json::Value]) -> Vec<&str> {
    listed.iter().filter_map(|mistake| text_of(mistake.as_object()?, "detail")).collect()
}

fn standard_error(status: u16) -> Option<&'static str> {
    Some(match status {
{{- range standardErrors }}
        {{ .HTTPStatus }} => "{{ .Name }}",
{{- end }}
        _ => return None,
    })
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
                eprintln!("{}", crate::types::logs::warn(format_args!("reading the event stream: {}", error_chain(&error))));
                return;
            }
        };

        buffer.extend_from_slice(&chunk);

        while let Some(end) = frame_end(&buffer) {
            let frame: Vec<u8> = buffer.drain(..end + 2).collect();

            if is_a_reset(&frame) {
                sender.until_every_event_is_read().await;

                if !sender.reset() {
                    return;
                }

                continue;
            }

            for event in parse_frame::<W>(&frame, &shape) {
                sender.until_every_event_is_read().await;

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

fn is_a_reset(frame: &[u8]) -> bool {
    frame
        .split(|letter| *letter == b'\n')
        .filter_map(|line| line.strip_prefix(b"event:"))
        .next_back()
        .is_some_and(|name| name.trim_ascii() == b"reset")
}

fn parse_frame<W: DeserializeOwned>(frame: &[u8], shape: &Shape) -> Vec<W> {
    frame
        .split(|letter| *letter == b'\n')
        .filter_map(|line| line.strip_prefix(b"data:"))
        .filter_map(|data| {
            let event = std::str::from_utf8(data)
                .ok()
                .and_then(|text| serde_json::from_str(text.trim_start()).ok())
                .ok_or_else(|| "The body {{ mustBeJSON }}.".to_string())
                .and_then(|value| read_value(value, shape));

            event
                .inspect_err(|fault| eprintln!("{}", crate::types::logs::warn(format_args!("dropping an event of the stream: {fault}"))))
                .ok()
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
        let call = with_trace(call);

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
