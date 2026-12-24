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
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/grpcrust"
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

type driverView struct {
	Header          string
	DefaultAddress  string
	DefaultSessions int
	Controllers     []controllerView
	Rpcs            []rpcView
	Events          []eventView
	Hello           string
	Decodes         bool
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

	if c.hello != "" && !slices.Contains(surface, c.hello) {
		return nil, manifest, fmt.Errorf("layout.%s names %s, the rpcs are %s", helloKey, c.hello, c.rpcNames())
	}

	bound, called, err := wire.Bind(layout.Calls, "rpc", surface, program)
	if err != nil {
		return nil, manifest, err
	}

	traits, err := program.Traits(called)
	if err != nil {
		return nil, manifest, err
	}

	v := driverView{Header: header, DefaultAddress: DefaultAddress, DefaultSessions: DefaultSessions}
	for _, trait := range traits {
		v.Controllers = append(v.Controllers, controllerView{Trait: trait, Ident: rustname.Snake(trait)})
	}

	converter := wire.For(program, grpcrust.MessagesIn(c.module, c.spec))

	for _, r := range c.service.Rpcs {
		if err := c.add(&v, r, bound[r.Name], converter); err != nil {
			return nil, manifest, fmt.Errorf("rpc %s calls %s.%s: %w", r.Name, bound[r.Name].Controller.Name, bound[r.Name].Method.Name, err)
		}
	}

	files, err := c.files("driver", v, converter, wireView{Server: true})

	config := map[string]cellmanifest.ConfigField{
		"addr": {Type: cellmanifest.FieldTypeString, Default: DefaultAddress, Description: "The host and port the udp driver binds"},
	}
	if c.hello != "" {
		config["max_sessions"] = cellmanifest.ConfigField{Type: cellmanifest.FieldTypeInteger, Default: DefaultSessions, Description: "The number of sessions the udp driver holds before it refuses a new one"}
	}

	manifest.Provides.Drivers = []cellmanifest.Driver{{
		Name: c.name, Type: "UdpDriver", Module: "driver::" + c.name, Protocol: cellmanifest.ProtocolUDP, Calls: called, Config: config,
	}}

	return files, manifest, err
}

func (c cell) checkForm(r grpcrust.Rpc, method controllers.Method) error {
	answers := c.hasFields(r.Response)

	switch {
	case method.Changes:
		return errors.New("the method changes something, and only a command can show the changes and ask")
	case method.Subject:
		return errors.New("the method needs a subject, and a datagram carries no ticket")
	case method.Stream == "" && method.Answer == nil && answers:
		return fmt.Errorf("the rpc answers %s, and the method has no answer", r.Response)
	case method.Stream == "":
		return nil
	case r.Name == c.hello:
		return fmt.Errorf("the method gives a stream, and the rpc in layout.%s answers one message", helloKey)
	case c.hello == "":
		return fmt.Errorf("the method gives a stream, and only an open session receives events, name the rpc that opens a session in layout.%s", helloKey)
	case answers:
		return fmt.Errorf("the method gives a stream, so the server sends %s, and nobody answers with %s, let the rpc return a message without a field", r.Request, r.Response)
	default:
		return nil
	}
}

func (c cell) add(v *driverView, r grpcrust.Rpc, call wire.BoundCall, converter *wire.Converter) error {
	if err := c.checkForm(r, call.Method); err != nil {
		return err
	}

	if call.Method.Stream != "" {
		event, err := c.event(r, call, converter)
		v.Events = append(v.Events, event)

		return err
	}

	rpc, err := c.rpc(r, call, converter)
	v.Rpcs = append(v.Rpcs, rpc)
	v.Decodes = v.Decodes || strings.Contains(rpc.Lines[0], "decoded")

	if r.Name == c.hello {
		v.Hello = HashConst(r)
	}

	return err
}

func (c cell) rpc(r grpcrust.Rpc, call wire.BoundCall, converter *wire.Converter) (rpcView, error) {
	request := converter.Messages[r.Request]
	rpc := rpcView{Name: r.Name, Ident: "on_" + rustname.Snake(r.Name), Hash: HashConst(r)}
	sources := make([]wire.Source, 0, len(request.Fields)+1)

	for _, f := range request.Fields {
		sources = append(sources, wire.Source{Field: f, Place: r.Request + "." + f.Name, Expr: "message." + f.Ident})
	}

	if len(sources) > 0 {
		converter.Read(r.Request)
		rpc.Lines = append(rpc.Lines, "let message = decoded::<wire::"+rustname.Pascal(r.Request)+">(frame)?;")
	}

	argument, err := argumentOf(converter, call, sources, "frame.session_id.to_vec()")
	if err != nil {
		return rpc, err
	}

	called := fmt.Sprintf("self.%s.%s(%s).map_err(|error| error_chain(&error))?;", rustname.Snake(call.Controller.Name+"Controller"), call.Method.Ident, argument)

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

	event.Call = fmt.Sprintf("self.%s.%s(%s)", rustname.Snake(call.Controller.Name+"Controller"), call.Method.Ident, argument)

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

func argumentOf(converter *wire.Converter, call wire.BoundCall, sources []wire.Source, sessionID string) (string, error) {
	if ReadsTheSession(converter.Program, call) {
		sources = append(sources, wire.Source{Field: SessionField, Place: "the session id of the datagram", Expr: sessionID})
	}

	return converter.Argument(sources, call, faultAt("validating"))
}

func ReadsTheSession(program wire.Program, call wire.BoundCall) bool {
	input, _ := program.Type(call.Method.Input)

	return slices.ContainsFunc(input.Fields, func(f controllers.Field) bool {
		renamed, isRenamed := call.Request[f.Name]

		return renamed == SessionField.Name || !isRenamed && f.Ident == SessionField.Ident
	})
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
{{- if .Events }}
use std::sync::mpsc::{Receiver, RecvTimeoutError};
{{- end }}
{{- if .Hello }}
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
{{- else }}
use std::sync::Arc;
{{- end }}
use std::time::Duration;

use tokio::net::UdpSocket;

use crate::controller::{ {{- range $i, $c := .Controllers }}{{ if $i }}, {{ end }}{{ $c.Trait }}{{ end -}} };

mod zz_generated_wire;

use zz_generated_wire as wire;

const PAUSE_AFTER_A_FAILURE: Duration = Duration::from_millis(50);
const MAX_FAILURES: usize = 100;
const MAX_CAUSES: usize = 256;

pub struct UdpDriverConfig {
    pub addr: String,
{{- if .Hello }}
    pub max_sessions: i64,
{{- end }}
}

impl Default for UdpDriverConfig {
    fn default() -> Self {
        Self {
            addr: "{{ .DefaultAddress }}".to_string(),
{{- if .Hello }}
            max_sessions: {{ .DefaultSessions }},
{{- end }}
        }
    }
}

#[derive(Debug, thiserror::Error)]
pub enum UdpDriverError {
    #[error("binding the udp driver to {address:?}")]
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
            eprintln!("dropping datagrams from {peer}: {cause}");
        }
    }
}
{{- if .Hello }}

type SessionId = [u8; wire::SESSION_ID_LEN];

#[derive(Clone, Copy)]
struct Peer {
    address: SocketAddr,
{{- if .Events }}
    hellos: u64,
{{- end }}
}

#[derive(Clone, Default)]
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
{{ if .Events }}
    fn open(&self, session_id: SessionId, address: SocketAddr) -> Peer {
        let mut peers = self.peers();
        let hellos = peers.get(&session_id).map_or(1, |peer| peer.hellos + 1);
        let peer = Peer { address, hellos };
        peers.insert(session_id, peer);

        peer
    }

    fn address_of(&self, session_id: &SessionId, hellos: u64) -> Option<SocketAddr> {
        self.peers().get(session_id).filter(|peer| peer.hellos == hellos).map(|peer| peer.address)
    }
{{- else }}
    fn open(&self, session_id: SessionId, address: SocketAddr) {
        self.peers().insert(session_id, Peer { address });
    }
{{- end }}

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

const PAUSE_BETWEEN_CHECKS: Duration = Duration::from_secs(1);

struct Listener {
    socket: Arc<UdpSocket>,
    sessions: Sessions,
    session_id: SessionId,
    hellos: u64,
}

impl Listener {
    fn forward<T, M>(self, rpc: &'static str, hash: u8, events: Receiver<T>, convert: fn(T) -> Result<M, String>)
    where
        T: Send + 'static,
        M: prost::Message + 'static,
    {
        std::thread::spawn(move || loop {
            let received = events.recv_timeout(PAUSE_BETWEEN_CHECKS);

            let Some(address) = self.sessions.address_of(&self.session_id, self.hellos) else {
                return;
            };

            let event = match received {
                Ok(event) => event,
                Err(RecvTimeoutError::Timeout) => continue,
                Err(RecvTimeoutError::Disconnected) => return,
            };

            let sent = convert(event)
                .and_then(|message| wire::datagram_of(&self.session_id, hash, &message))
                .and_then(|datagram| self.socket.try_send_to(&datagram, address).map_err(|error| error.to_string()));

            if let Err(cause) = sent {
                eprintln!("dropping an event of {rpc} for {address}: {cause}");
            }
        });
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
}

impl UdpDriver {
    pub fn new(config: UdpDriverConfig{{ range .Controllers }}, {{ .Ident }}: Arc<dyn {{ .Trait }}>{{ end }}) -> Self {
        Self {
            config,
{{- range .Controllers }}
            {{ .Ident }},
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
{{- end }}

    pub async fn serve(self) -> Result<(), UdpDriverError> {
        let socket = self.bound()?;
{{- if .Hello }}
        let limit = self.limit()?;
{{- end }}
        let mut buffer = [0u8; wire::MAX_DATAGRAM_LEN + 1];
        let mut failures = 0;
        let mut told = Told::default();

        loop {
            let (length, peer) = match socket.recv_from(&mut buffer).await {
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

            let Some(frame) = wire::frame_of(datagram) else {
                continue;
            };

            if frame.version != wire::SCHEMA_VERSION {
                told.drop_from(peer, format!("the peer speaks version {}, and this program speaks version {}", frame.version, wire::SCHEMA_VERSION));

                continue;
            }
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
{{- end }}

            match self.answer(&frame) {
                Err(cause) => told.drop_from(peer, cause),
{{- if .Hello }}
                Ok(answer) if opens => {
                    {{ if .Events }}let opened = {{ end }}self.sessions.open(frame.session_id, peer);

                    if let Some(answer) = answer {
                        send(&socket, &answer, peer).await;
                    }
{{- if .Events }}

                    self.send_events(&socket, frame.session_id, opened.hellos);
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

    fn send_events(&self, socket: &Arc<UdpSocket>, session_id: SessionId, hellos: u64) {
        let listener = || Listener {
            socket: socket.clone(),
            sessions: self.sessions.clone(),
            session_id,
            hellos,
        };
{{ range .Events }}
        match {{ .Call }} {
            Ok(events) => listener().forward::<_, wire::{{ .Message }}>("{{ .Name }}", wire::{{ .Hash }}, events, |{{ .Event }}| {{ .Convert }}),
            Err(error) => eprintln!("opening the events of {{ .Name }}: {}", error_chain(&error)),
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

async fn send(socket: &UdpSocket, datagram: &[u8], peer: SocketAddr) {
    if let Err(error) = socket.send_to(datagram, peer).await {
        eprintln!("sending a datagram to {peer}: {error}");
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
