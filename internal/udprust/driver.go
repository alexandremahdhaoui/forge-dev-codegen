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

package udprust

import (
	"errors"
	"fmt"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/grpcrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/observability"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

var SessionField = wire.Field{Name: "sessionId", Ident: "session_id", Shape: wire.Shape{Kind: controllers.Bytes}}

var cratesOfADriver = []string{"prost", "thiserror", "tokio"}

type controllerView struct {
	Trait string
	Ident string
}

type rpcView struct {
	Name   string
	Ident  string
	Hash   string
	Lines  []string
	Answer string
}

func (r rpcView) ReadsFrame() bool {
	return strings.Contains(strings.Join(r.Lines, " ")+r.Answer, "frame")
}

type eventView struct {
	Name    string
	Hash    string
	Message string
	Call    string
	Event   string
	Convert string
}

type goodbyeView struct {
	Name string
	Hash string
	Call string
}

type driverView struct {
	Header           string
	DefaultAddress   string
	DefaultSessions  int
	DefaultMaxIdleMs int
	Controllers      []controllerView
	Rpcs             []rpcView
	Events           []eventView
	Hello            string
	Goodbye          *goodbyeView
	Decodes          bool
}

func (c cell) driver(layout wire.Layout) ([]File, cellmanifest.Manifest, error) {
	manifest := cellmanifest.Manifest{}

	if err := portkinds.CheckCratesOf(c.root, "a driver for UDP", cratesOfADriver); err != nil {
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

	v := driverView{Header: header, DefaultAddress: DefaultAddress, DefaultSessions: DefaultSessions, DefaultMaxIdleMs: DefaultMaxIdleMs}
	for _, trait := range traits {
		v.Controllers = append(v.Controllers, controllerView{Trait: trait, Ident: rustname.Snake(trait)})
	}

	converter := wire.For(program, grpcrust.MessagesIn(c.module, c.spec))

	mistakes := []error{}

	for _, r := range c.service.Rpcs {
		if err := c.add(&v, r, bound[r.Name], converter); err != nil {
			wrong := fmt.Errorf("rpc %s calls %s.%s: %w", r.Name, bound[r.Name].Controller.Name, bound[r.Name].Method.Name, err)
			mistakes = append(mistakes, wire.InLayout(wrong, "calls", r.Name))
		}
	}

	if err := errors.Join(mistakes...); err != nil {
		return nil, manifest, err
	}

	files, err := c.files("driver", v, converter, wireView{Server: true})

	config := map[string]cellmanifest.ConfigField{
		"addr": {Type: cellmanifest.FieldTypeString, Default: DefaultAddress, Description: "The host and port the udp driver binds"},
	}
	if c.hello != "" {
		config["max_sessions"] = cellmanifest.ConfigField{Type: cellmanifest.FieldTypeInteger, Default: DefaultSessions, Description: "The number of sessions the udp driver holds before it refuses a new one"}
		config["max_idle_ms"] = cellmanifest.ConfigField{Type: cellmanifest.FieldTypeDuration, Default: DefaultMaxIdleMs, Description: "The time without a valid datagram after which the udp driver ends a session"}
	}

	manifest.Provides.Drivers = []cellmanifest.Driver{{
		Name: c.name, Type: "UdpDriver", Module: "driver::" + c.name, Protocol: cellmanifest.ProtocolUDP, Calls: called, Config: config,
		Metrics: observability.MetricsOfUDP(c.hello != ""), Operations: surface,
	}}

	return files, manifest, err
}

func (c cell) checkForm(r grpcrust.Rpc, call wire.BoundCall) error {
	answers := c.hasFields(r.Response)

	switch method := call.Method; {
	case method.Changes:
		return errors.New("the method changes something, and only a command can show the changes and ask")
	case method.Subject:
		return errors.New("the method needs a subject, and a datagram carries no ticket")
	case method.Stream == "" && method.Answer == nil && answers:
		return fmt.Errorf("the rpc answers %s, and the method has no answer", r.Response)
	case method.Stream == "" && !answers:
		return call.RefuseReply("the message " + r.Response + " has no field")
	case method.Stream == "":
		return nil
	case r.Name == c.hello:
		return fmt.Errorf("the method gives a stream, and the rpc in layout.%s answers one message", helloKey)
	case r.Name == c.goodbye:
		return fmt.Errorf("the method gives a stream, and the rpc in layout.%s ends every stream", goodbyeKey)
	case c.hello == "":
		return fmt.Errorf("the method gives a stream, and only an open session receives events, name the rpc that opens a session in layout.%s", helloKey)
	case answers:
		return fmt.Errorf("the method gives a stream, so the server sends %s, and nobody answers with %s, let the rpc return a message without a field", r.Request, r.Response)
	default:
		return nil
	}
}

func (c cell) add(v *driverView, r grpcrust.Rpc, call wire.BoundCall, converter *wire.Converter) error {
	if err := c.checkForm(r, call); err != nil {
		return err
	}

	if r.Name == c.goodbye {
		if _, reads := wire.FieldFor(converter.Program, call, SessionField); !reads {
			return fmt.Errorf("the input of the method has no field %s, so the controller does not learn which session ended", SessionField.Name)
		}

		argument, err := argumentOf(converter, call, nil, "session_id.to_vec()")
		v.Goodbye = &goodbyeView{Name: r.Name, Hash: HashConst(r), Call: callOf(call, argument)}

		return err
	}

	if call.Method.Stream != "" {
		event, err := c.event(r, call, converter)
		v.Events = append(v.Events, event)

		return err
	}

	rpc, err := c.rpc(r, call, converter)
	if err != nil {
		return err
	}

	v.Rpcs = append(v.Rpcs, rpc)
	v.Decodes = v.Decodes || strings.Contains(rpc.Lines[0], "decoded")

	if r.Name == c.hello {
		v.Hello = HashConst(r)
	}

	return nil
}

func (c cell) rpc(r grpcrust.Rpc, call wire.BoundCall, converter *wire.Converter) (rpcView, error) {
	request := converter.Messages[r.Request]
	rpc := rpcView{Name: r.Name, Ident: "on_" + rustname.Snake(r.Name), Hash: HashConst(r)}
	sources := make([]wire.Source, 0, len(request.Fields)+1)

	for _, f := range request.Fields {
		sources = append(sources, wire.Source{Field: f, Message: r.Request, Place: r.Request + "." + f.Name, Expr: "message." + f.Ident})
	}

	if len(sources) > 0 {
		converter.Read(r.Request)
		rpc.Lines = append(rpc.Lines, "let message = decoded::<wire::"+rustname.Pascal(r.Request)+">(frame)?;")
	}

	argument, err := argumentOf(converter, call, sources, "frame.session_id.to_vec()")
	if err != nil {
		return rpc, err
	}

	if argument != "" {
		rpc.Lines = append(rpc.Lines, "let input = "+argument+";")
		argument = "input"
	}

	outcome := callOf(call, argument)

	if c.hello != "" && r.Name != c.hello {
		rpc.Lines = append(rpc.Lines, "let outcome = "+outcome+";", "self.sessions.extend(&frame.session_id);")
		outcome = "outcome"
	}

	called := outcome + ".map_err(|error| error_chain(&error))?;"

	if !c.hasFields(r.Response) {
		rpc.Lines, rpc.Answer = append(rpc.Lines, called), "Ok(None)"

		return rpc, nil
	}

	rpc.Lines = append(rpc.Lines, "let answer = "+called)

	answer, err := converter.Answer("answer", *call.Method.Answer, call.Reply, r.Response, faultAt("writing"))
	rpc.Answer = "wire::datagram_of(&frame.session_id, wire::" + rpc.Hash + ", &" + typed(answer, r.Response) + ").map(Some)"

	return rpc, err
}

func (c cell) event(r grpcrust.Rpc, call wire.BoundCall, converter *wire.Converter) (eventView, error) {
	event := eventView{Name: r.Name, Hash: HashConst(r), Message: rustname.Pascal(r.Request), Event: "event"}

	argument, err := argumentOf(converter, call, nil, "session_id.to_vec()")
	if err != nil {
		return event, err
	}

	event.Call = callOf(call, argument)

	code, err := converter.Answer("event", controllers.Shape{Kind: controllers.Named, Type: call.Method.Stream}, call.Reply, r.Request, faultAt("writing"))
	if !strings.Contains(code, "event") {
		event.Event = "_event"
	}

	fallible, isFallible := strings.CutSuffix(code, "?")
	if event.Convert = fallible; !isFallible {
		event.Convert = "Ok(" + code + ")"
	}

	return event, err
}

func callOf(call wire.BoundCall, argument string) string {
	return fmt.Sprintf("run_method(|| self.%s.%s(%s))", rustname.Snake(call.Controller.Name+"Controller"), call.Method.Ident, argument)
}

func argumentOf(converter *wire.Converter, call wire.BoundCall, sources []wire.Source, sessionID string) (string, error) {
	if _, reads := wire.FieldFor(converter.Program, call, SessionField); reads {
		sources = append(sources, wire.Source{Field: SessionField, Place: "the session id of the datagram", Expr: sessionID})
	}

	return converter.Argument(sources, call, faultAt("validating"))
}

func faultAt(action string) func(place string) string {
	return func(place string) string { return fmt.Sprintf(`|cause| format!("%s %s: {cause}")`, action, place) }
}

func typed(code, message string) string {
	if strings.HasSuffix(code, ".into()") {
		return "wire::" + rustname.Pascal(message) + "::from(" + strings.TrimSuffix(code, ".into()") + ")"
	}

	return code
}

const driverTemplate = `
{{- define "driver" -}}
{{ .Header }}

use std::collections::{ {{- if .Hello }}HashMap, {{ end }}HashSet};
use std::net::SocketAddr;
{{- if .Hello }}
use std::sync::{Arc, Mutex, MutexGuard, PoisonError{{ if .Events }}, Weak{{ end }}};
{{- else }}
use std::sync::Arc;
{{- end }}
use std::time::{Duration, Instant, SystemTime};

use tokio::net::UdpSocket;
{{- if .Events }}
use tokio::task::JoinSet;
{{- end }}
{{- if .Hello }}
use tokio::time::MissedTickBehavior;
{{- end }}

use crate::controller::{ {{- range .Controllers }}{{ .Trait }}, {{ end }}ControllerError, ` + observability.Controller + `};
{{- if .Events }}
use crate::types::event_stream::{Events, NoEvent};
{{- end }}
use crate::types::logs;
use crate::types::observability::{ {{- if .Hello }}AttributeValue, Attributes, {{ end }}Message, OpenedTrace{{ if .Hello }}, SessionsChanged{{ end }}};
use ` + wire.PathOfRequestIDs + `::{keep, with_ids, RequestIds};

mod zz_generated_wire;

use zz_generated_wire as wire;

const PAUSE_AFTER_A_FAILURE: Duration = Duration::from_millis(50);
const MAX_FAILURES: usize = 100;
const MAX_CAUSES: usize = 256;
{{- if .Hello }}
const TICK_MS: u64 = 1000;
const TICK: Duration = Duration::from_millis(TICK_MS);
const TICKS_FOR_THE_NETWORK: u64 = 2;
{{- end }}

pub struct UdpDriverConfig {
    pub addr: String,
{{- if .Hello }}
    pub max_sessions: i64,
    pub max_idle_ms: i64,
{{- end }}
}

impl Default for UdpDriverConfig {
    fn default() -> Self {
        Self {
            addr: "{{ .DefaultAddress }}".to_string(),
{{- if .Hello }}
            max_sessions: {{ .DefaultSessions }},
            max_idle_ms: {{ .DefaultMaxIdleMs }},
{{- end }}
        }
    }
}

fn readable(address: &str) -> &str {
    match address.parse::<std::net::SocketAddr>() {
        Ok(_) => address,
        Err(_) => "an address that is not shown because it may contain a secret, expected an IP address with a port like 127.0.0.1:8080",
    }
}

#[derive(Debug, thiserror::Error)]
pub enum UdpDriverError {
    #[error("binding the udp driver to {}", readable(.address))]
    Bind {
        address: String,
        #[source]
        source: std::io::Error,
    },
    #[error("reading the port the udp driver bound on {address:?}")]
    Port {
        address: String,
        #[source]
        source: std::io::Error,
    },
    #[error("receiving on {address:?} failed {count} times in a row")]
    Receive {
        address: String,
        count: usize,
        #[source]
        source: std::io::Error,
    },
    #[error("using the udp driver for {address:?}: it is not bound yet")]
    NotBound { address: String },
{{- if .Hello }}
    #[error("binding the udp driver: max_sessions is {max_sessions}, and the smallest value is 1")]
    MaxSessions { max_sessions: i64 },
    #[error("binding the udp driver: max_idle_ms is {max_idle_ms}, and the smallest value is 1")]
    MaxIdle { max_idle_ms: i64 },
{{- end }}
}

#[derive(Default)]
struct Told {
    causes: HashSet<(SocketAddr, String)>,
}

impl Told {
    fn drop_from(&mut self, peer: SocketAddr, cause: String) {
        if self.causes.len() >= MAX_CAUSES {
            self.causes.clear();
        }

        if self.causes.insert((peer, cause.clone())) {
            eprintln!("{}", logs::warn(format_args!("dropping datagrams from {peer}: {cause}")));
        }
    }
}
{{- if .Hello }}

type SessionId = [u8; wire::SESSION_ID_LEN];

struct Peer {
    address: SocketAddr,
    silent_ticks: u64,
{{- if .Events }}
    streams: JoinSet<()>,
{{- end }}
    logged: LoggedSession,
}

struct LoggedSession {
    ids: Arc<RequestIds>,
    now: fn() -> (SystemTime, Instant),
    started: Instant,
    messages: i64,
    silence: Option<i64>,
}

impl LoggedSession {
    fn start(ids: Arc<RequestIds>, now: fn() -> (SystemTime, Instant)) -> Self {
        let _kept = keep(Some(ids.clone()));
        eprintln!("{}", logs::info(format_args!("session started")));

        Self {
            ids,
            now,
            started: now().1,
            messages: 1,
            silence: None,
        }
    }
}

impl Drop for LoggedSession {
    fn drop(&mut self) {
        let _kept = keep(Some(self.ids.clone()));
        let duration = (self.now)().1.saturating_duration_since(self.started);
        let attributes = Attributes::from([("messages", AttributeValue::Integer(self.messages))]);

        let line = match self.silence {
            Some(limit) => logs::ended(format_args!("session ended: no valid datagram for {limit} ms"), duration, attributes),
            None => logs::ended(format_args!("session ended"), duration, attributes),
        };

        eprintln!("{line}");
    }
}

#[derive(Default)]
struct Sessions {
    peers: Arc<Mutex<HashMap<SessionId, Peer>>>,
}

impl Sessions {
    fn peers(&self) -> MutexGuard<'_, HashMap<SessionId, Peer>> {
        self.peers.lock().unwrap_or_else(PoisonError::into_inner)
    }

    fn has_room(&self, session_id: &SessionId, limit: usize) -> bool {
        let peers = self.peers();

        peers.len() < limit || peers.contains_key(session_id)
    }

    fn open(&self, session_id: SessionId, address: SocketAddr, ids: Arc<RequestIds>, now: fn() -> (SystemTime, Instant)) -> bool {
        let mut peers = self.peers();

        if let Some(peer) = peers.get_mut(&session_id) {
            peer.address = address;
            peer.silent_ticks = 0;
            peer.logged.messages += 1;
{{- if .Events }}
            peer.streams = JoinSet::new();
{{- end }}

            return false;
        }

        let logged = LoggedSession::start(ids, now);
        peers.insert(session_id, Peer { address, silent_ticks: 0{{ if .Events }}, streams: JoinSet::new(){{ end }}, logged });

        true
    }

    fn count_a_message(&self, session_id: &SessionId) {
        if let Some(peer) = self.peers().get_mut(session_id) {
            peer.logged.messages += 1;
        }
    }
{{- if .Events }}

    fn stream(&self, session_id: &SessionId, events: impl std::future::Future<Output = ()> + Send + 'static) {
        if let Some(peer) = self.peers().get_mut(session_id) {
            peer.streams.spawn(events);
        }
    }

    fn address_of(&self, session_id: &SessionId) -> Option<SocketAddr> {
        self.peers().get(session_id).map(|peer| peer.address)
    }
{{- end }}
{{- if .Goodbye }}

    fn close(&self, session_id: &SessionId) -> bool {
        self.count_a_message(session_id);

        self.peers().remove(session_id).is_some()
    }
{{- end }}

    fn extend(&self, session_id: &SessionId) {
        if let Some(peer) = self.peers().get_mut(session_id) {
            peer.silent_ticks = 0;
        }
    }

    fn ended_by_a_tick(&self, max_silent_ticks: u64, max_idle_ms: i64) -> Vec<SessionId> {
        let mut ended = vec![];

        self.peers().retain(|session_id, peer| {
            peer.silent_ticks += 1;

            let is_silent = peer.silent_ticks >= max_silent_ticks;

            if is_silent {
                peer.logged.silence = Some(max_idle_ms);
                ended.push(*session_id);
            }

            !is_silent
        });

        ended
    }

    fn follow(&self, session_id: &SessionId, address: SocketAddr) -> bool {
        let mut peers = self.peers();

        let Some(peer) = peers.get_mut(session_id) else {
            return false;
        };

        peer.address = address;

        true
    }
}
{{- end }}
{{- if .Events }}

struct Listener {
    socket: Arc<UdpSocket>,
    peers: Weak<Mutex<HashMap<SessionId, Peer>>>,
    session_id: SessionId,
}

impl Listener {
    fn address(&self) -> Option<SocketAddr> {
        let sessions = Sessions { peers: self.peers.upgrade()? };

        sessions.address_of(&self.session_id)
    }

    async fn forward<T, M: prost::Message>(self, rpc: &'static str, hash: u8, mut events: Events<T>, convert: fn(T) -> Result<M, String>) {
        loop {
            let event = match std::future::poll_fn(|context| events.poll_next(context)).await {
                Ok(event) => event,
                Err(NoEvent::Reset(behind)) => {
                    eprintln!("{}", logs::warn(format_args!("the stream {rpc} is {behind} and continues with the next event")));
                    continue;
                }
                Err(NoEvent::Ended | NoEvent::NotYet) => return,
            };
            let datagram = convert(event).and_then(|message| wire::datagram_of(&self.session_id, hash, &message));

            let Some(address) = self.address() else {
                return;
            };

            let sent = match datagram {
                Ok(datagram) => self.socket.send_to(&datagram, address).await.map_err(|error| error.to_string()),
                Err(cause) => Err(cause),
            };

            if let Err(cause) = sent {
                eprintln!("{}", logs::warn(format_args!("dropping an event of {rpc} for {address}: {cause}")));
            }

            tokio::task::yield_now().await;
        }
    }
}
{{- end }}

pub struct UdpDriver {
    config: UdpDriverConfig,
{{- range .Controllers }}
    {{ .Ident }}: Arc<dyn {{ .Trait }}>,
{{- end }}
{{- if .Hello }}
    sessions: Sessions,
{{- end }}
    socket: Option<Arc<UdpSocket>>,
    random_number: fn() -> u64,
    now: fn() -> (SystemTime, Instant),
    observability_controller: Arc<dyn ` + observability.Controller + `>,
}

` + wire.LogALoss + `

fn operation_of(hash: u8) -> Option<&'static str> {
    match hash {
{{- range .Rpcs }}
        wire::{{ .Hash }} => Some("{{ .Name }}"),
{{- end }}
{{- range .Events }}
        wire::{{ .Hash }} => Some("{{ .Name }}"),
{{- end }}
{{- with .Goodbye }}
        wire::{{ .Hash }} => Some("{{ .Name }}"),
{{- end }}
        _ => None,
    }
}

pub struct UdpDriverParts {
    pub config: UdpDriverConfig,
    pub random_number: fn() -> u64,
    pub now: fn() -> (SystemTime, Instant),
{{- range .Controllers }}
    pub {{ .Ident }}: Arc<dyn {{ .Trait }}>,
{{- end }}
    pub observability_controller: Arc<dyn ` + observability.Controller + `>,
}

impl UdpDriver {
    pub fn new(parts: UdpDriverParts) -> Self {
        Self {
            random_number: parts.random_number,
            now: parts.now,
            observability_controller: parts.observability_controller,
            config: parts.config,
{{- range .Controllers }}
            {{ .Ident }}: parts.{{ .Ident }},
{{- end }}
{{- if .Hello }}
            sessions: Sessions::default(),
{{- end }}
            socket: None,
        }
    }

    pub async fn bind(&mut self) -> Result<(), UdpDriverError> {
{{- if .Hello }}
        self.limit()?;
        self.max_silent_ticks()?;
{{ end }}
        let socket = UdpSocket::bind(&self.config.addr)
            .await
            .map_err(|source| UdpDriverError::Bind {
                address: self.config.addr.clone(),
                source,
            })?;

        self.socket = Some(Arc::new(socket));

        Ok(())
    }

    pub fn local_port(&self) -> Result<u16, UdpDriverError> {
        self.bound()?
            .local_addr()
            .map(|address| address.port())
            .map_err(|source| UdpDriverError::Port {
                address: self.config.addr.clone(),
                source,
            })
    }

    pub fn announce(&self) -> Result<(), UdpDriverError> {
        println!("LISTENING_UDP {}", self.local_port()?);

        Ok(())
    }

    fn bound(&self) -> Result<Arc<UdpSocket>, UdpDriverError> {
        self.socket.clone().ok_or_else(|| UdpDriverError::NotBound {
            address: self.config.addr.clone(),
        })
    }
{{- if .Hello }}

    fn limit(&self) -> Result<usize, UdpDriverError> {
        let max_sessions = self.config.max_sessions;

        usize::try_from(max_sessions)
            .ok()
            .filter(|limit| *limit > 0)
            .ok_or(UdpDriverError::MaxSessions { max_sessions })
    }

    fn max_silent_ticks(&self) -> Result<u64, UdpDriverError> {
        let max_idle_ms = self.config.max_idle_ms;

        u64::try_from(max_idle_ms)
            .ok()
            .filter(|time| *time > 0)
            .map(|time| time.div_ceil(TICK_MS) + TICKS_FOR_THE_NETWORK)
            .ok_or(UdpDriverError::MaxIdle { max_idle_ms })
    }

    fn count_sessions(&self, by: i32) {
        let changed = SessionsChanged { time: (self.now)().0, by };

        log_a_loss("the open sessions", self.observability_controller.count_sessions(&changed));
    }

    fn end_silent_sessions(&self, max_silent_ticks: u64) {
        for {{ if not .Goodbye }}_{{ end }}session_id in self.sessions.ended_by_a_tick(max_silent_ticks, self.config.max_idle_ms) {
            self.count_sessions(-1);
{{- if .Goodbye }}
            self.tell_the_end_of(&session_id);
{{- end }}
        }
    }
{{- end }}
{{- with .Goodbye }}

    fn tell_the_end_of(&self, session_id: &SessionId) -> bool {
        let told = {{ .Call }};

        if let Err(error) = &told {
            eprintln!("{}", logs::error(format_args!("running {{ .Name }} after the end of a session: {}", error_chain(error))));
        }

        told.is_ok()
    }
{{- end }}

    fn ids_of(&self, hash: u8) -> Arc<RequestIds> {
        let ids = RequestIds::after(None, self.random_number);

        if let Some(operation) = operation_of(hash) {
            ids.belong_to(operation);
        }

        Arc::new(ids)
    }

    fn record(&self, hash: u8, is_failed: bool, (started_at, started): (SystemTime, Instant), opened: Option<&RequestIds>) {
        let message = Message {
            started_at,
            duration: (self.now)().1.saturating_duration_since(started),
            operation: operation_of(hash),
            is_failed,
            opened_trace: opened.map(|ids| OpenedTrace {
                trace_id: ids.trace_id.clone(),
                span_id: ids.span_id.clone(),
            }),
        };

        log_a_loss(message.operation.unwrap_or("an unknown rpc"), self.observability_controller.record_message(&message));
    }

    pub async fn serve(self) -> Result<(), UdpDriverError> {
        let socket = self.bound()?;
{{- if .Hello }}
        let limit = self.limit()?;
        let max_silent_ticks = self.max_silent_ticks()?;
        let mut ticks = tokio::time::interval(TICK);
        ticks.set_missed_tick_behavior(MissedTickBehavior::Delay);
{{- end }}
        let mut buffer = [0u8; wire::MAX_DATAGRAM_LEN + 1];
        let mut failures = 0;
        let mut told = Told::default();

        loop {
{{- if .Hello }}
            tokio::select! {
                biased;
                _ = ticks.tick() => self.end_silent_sessions(max_silent_ticks),
                () = std::future::ready(()) => {}
            }

            let received = tokio::select! {
                biased;
                received = socket.recv_from(&mut buffer) => received,
                _ = ticks.tick() => {
                    self.end_silent_sessions(max_silent_ticks);

                    continue;
                }
            };
{{ else }}
            let received = socket.recv_from(&mut buffer).await;
{{ end }}
            let (length, peer) = match received {
                Ok(received) => received,
                Err(source) => {
                    failures += 1;

                    if failures >= MAX_FAILURES {
                        return Err(UdpDriverError::Receive {
                            address: self.config.addr,
                            count: failures,
                            source,
                        });
                    }

                    eprintln!("{}", logs::error(format_args!("receiving no datagram for {PAUSE_AFTER_A_FAILURE:?}: {source}")));
                    tokio::time::sleep(PAUSE_AFTER_A_FAILURE).await;

                    continue;
                }
            };

            failures = 0;

            let datagram = &buffer[..length];

            if wire::is_health_probe(datagram) {
                send(&socket, datagram, peer).await;

                continue;
            }

            if length > wire::MAX_DATAGRAM_LEN {
                told.drop_from(peer, format!("a datagram is longer than the limit of {} bytes", wire::MAX_DATAGRAM_LEN));

                continue;
            }

            let Some(frame) = wire::frame_of(datagram) else {
                continue;
            };

            if frame.version != wire::SCHEMA_VERSION {
                told.drop_from(peer, format!("the peer speaks version {}, and this program speaks version {}", frame.version, wire::SCHEMA_VERSION));

                continue;
            }
{{- with .Goodbye }}

            if frame.hash == wire::{{ .Hash }} {
                if self.sessions.close(&frame.session_id) {
                    let start = (self.now)();
                    let ids = self.ids_of(frame.hash);
                    let is_told = with_ids(Some(ids.clone()), async { self.tell_the_end_of(&frame.session_id) }).await;
                    let _kept = keep(Some(ids));

                    self.count_sessions(-1);
                    self.record(frame.hash, !is_told, start, None);
                }

                continue;
            }
{{- end }}
{{- if .Hello }}

            let opens = frame.hash == wire::{{ .Hello }};

            if opens && !self.sessions.has_room(&frame.session_id, limit) {
                told.drop_from(peer, format!("{limit} sessions are open, and max_sessions allows no other session"));

                continue;
            }

            if !opens && !self.sessions.follow(&frame.session_id, peer) {
                told.drop_from(peer, "the session is not open".to_string());

                continue;
            }

            if frame.hash == wire::HEARTBEAT_HASH {
                self.sessions.extend(&frame.session_id);

                continue;
            }

            if !opens {
                self.sessions.count_a_message(&frame.session_id);
            }
{{- end }}

            let start = (self.now)();
            let ids = self.ids_of(frame.hash);
            let answered = with_ids(Some(ids.clone()), async { self.answer(&frame) }).await;

            {
                let _kept = keep(Some(ids.clone()));
                self.record(frame.hash, answered.is_err(), start, {{ if .Hello }}opens.then_some(&*ids){{ else }}None{{ end }});
            }

            match answered {
                Err(cause) => {
                    let _kept = keep(Some(ids));
                    told.drop_from(peer, cause);
                }
{{- if .Hello }}
                Ok(answer) if opens => {
                    if self.sessions.open(frame.session_id, peer, ids.clone(), self.now) {
                        self.count_sessions(1);
                    }

                    if let Some(answer) = answer {
                        send(&socket, &answer, peer).await;
                    }
{{- if .Events }}

                    with_ids(Some(ids), async { self.send_events(&socket, frame.session_id) }).await;
{{- end }}
                }
{{- end }}
                Ok(Some(answer)) => send(&socket, &answer, peer).await,
                Ok(None) => {}
            }
        }
    }

    fn answer(&self, frame: &wire::Frame<'_>) -> Result<Option<Vec<u8>>, String> {
        match frame.hash {
{{- range .Rpcs }}
            wire::{{ .Hash }} => self.{{ .Ident }}(frame).map_err(|cause| format!("running {{ .Name }}: {cause}")),
{{- end }}
{{- range .Events }}
            wire::{{ .Hash }} => Err("only the server sends {{ .Name }}".to_string()),
{{- end }}
            hash => Err(format!("the function hash {hash} names no rpc")),
        }
    }
{{- if .Events }}

    fn send_events(&self, socket: &Arc<UdpSocket>, session_id: SessionId) {
        let listener = || Listener {
            socket: socket.clone(),
            peers: Arc::downgrade(&self.sessions.peers),
            session_id,
        };
{{ range .Events }}
        match {{ .Call }} {
            Ok(events) => self.sessions.stream(&session_id, listener().forward::<_, wire::{{ .Message }}>("{{ .Name }}", wire::{{ .Hash }}, events, |{{ .Event }}| {{ .Convert }})),
            Err(error) => eprintln!("{}", logs::error(format_args!("opening the events of {{ .Name }}: {}", error_chain(&error)))),
        }
{{- end }}
    }
{{- end }}
{{- range .Rpcs }}

    fn {{ .Ident }}(&self, {{ if not .ReadsFrame }}_{{ end }}frame: &wire::Frame<'_>) -> Result<Option<Vec<u8>>, String> {
{{- range .Lines }}
        {{ . }}
{{- end }}

        {{ .Answer }}
    }
{{- end }}
}
{{- if .Decodes }}

fn decoded<M: prost::Message + Default>(frame: &wire::Frame<'_>) -> Result<M, String> {
    M::decode(frame.payload).map_err(|error| format!("decoding the message: {error}"))
}
{{- end }}

fn run_method<T>(method: impl FnOnce() -> T) -> T {
    match tokio::runtime::Handle::current().runtime_flavor() {
        tokio::runtime::RuntimeFlavor::CurrentThread => method(),
        _ => tokio::task::block_in_place(method),
    }
}

async fn send(socket: &UdpSocket, datagram: &[u8], peer: SocketAddr) {
    if let Err(error) = socket.send_to(datagram, peer).await {
        eprintln!("{}", logs::warn(format_args!("sending a datagram to {peer}: {error}")));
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
{{ end -}}
`
