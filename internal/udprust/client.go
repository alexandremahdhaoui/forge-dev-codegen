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
	"slices"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/grpcrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

var cratesOfAClient = []string{"prost", "thiserror", "tokio"}

type clientRpc struct {
	Name     string
	Ident    string
	Hash     string
	Request  string
	Reply    string
	IsSilent bool
	Opens    bool
	Closes   bool
}

type clientView struct {
	Header   string
	Cell     string
	Trait    string
	Struct   string
	Messages string
	Types    []string
	Rpcs     []clientRpc
	Waits    bool
	Sessions bool
}

func (c cell) client(layout wire.Layout) ([]File, cellmanifest.Manifest, error) {
	manifest := cellmanifest.Manifest{}

	base, err := layout.Client()
	if err != nil {
		return nil, manifest, err
	}

	if err := portkinds.CheckCratesOf(c.root, "a client for UDP", cratesOfAClient); err != nil {
		return nil, manifest, err
	}

	module := "types::" + base + "_messages"
	v := clientView{
		Header: header, Cell: c.name, Trait: rustname.Pascal(c.name), Struct: rustname.Pascal(base) + "UdpClient", Messages: module,
		Sessions: c.hello != "",
	}
	converter := wire.Mirror(grpcrust.MessagesIn(c.module, c.spec), func(name string) string { return "crate::" + module + "::" + name })
	operations := []string{}

	for _, r := range c.service.Rpcs {
		rpc := clientRpc{
			Name: r.Name, Ident: rustname.RustIdent(r.Name), Hash: HashConst(r),
			Request: rustname.Pascal(r.Request), Reply: rustname.Pascal(r.Response), IsSilent: !c.hasFields(r.Response),
			Opens: r.Name == c.hello, Closes: r.Name == c.goodbye,
		}

		if _, _, err := converter.Whole("request", rpc.Request, r.Request); err != nil {
			return nil, manifest, err
		}

		if !rpc.IsSilent {
			if _, _, err := converter.WholeInto("reply", r.Response, rpc.Reply); err != nil {
				return nil, manifest, err
			}
		}

		if !rpc.IsSilent {
			v.Waits = true
			operations = append(operations, r.Name)
		}

		v.Rpcs = append(v.Rpcs, rpc)
		v.Types = append(v.Types, rpc.Request, rpc.Reply)
	}

	slices.Sort(v.Types)
	v.Types = slices.Compact(v.Types)

	port, err := grpcrust.PortOf(c.spec, c.name, module)
	if err != nil {
		return nil, manifest, err
	}

	files, err := c.files("client", v, converter, wireView{})

	config := map[string]cellmanifest.ConfigField{
		"address":    {Type: cellmanifest.FieldTypeString, Required: true, Description: "The host and port the " + c.name + " sends datagrams to"},
		"session_id": {Type: cellmanifest.FieldTypeString, Required: true, Description: "The session id of the " + c.name + ", sixteen bytes"},
	}
	if v.Waits {
		config[cellmanifest.TimeLimitField] = cellmanifest.TimeLimit(c.name)
		config[cellmanifest.MaxConcurrentCallsField] = cellmanifest.MaxConcurrentCalls(c.name)
	}

	if c.hello != "" {
		config["max_idle_ms"] = cellmanifest.ConfigField{Type: cellmanifest.FieldTypeDuration, Default: DefaultMaxIdleMs, Description: "The value of max_idle_ms of the server, the " + c.name + " sends a heartbeat after a third of this time"}
	}

	manifest.Provides.Ports = []cellmanifest.Port{port}
	manifest.Provides.Adapters = []cellmanifest.Adapter{{
		Name: c.name, Type: v.Struct, Module: "adapter::" + c.name, Implements: port.Trait, Fallible: true, Config: config,
		Operations: cellmanifest.OperationsThatRunOnce(operations...),
	}}

	return files, manifest, err
}

const clientTemplate = `
{{- define "client" -}}
{{ .Header }}

use std::io::{Error, ErrorKind};
use std::net::UdpSocket;
{{- if .Sessions }}
use std::sync::{Mutex, MutexGuard, PoisonError};
{{- end }}
{{- if .Waits }}
use std::time::{Duration, Instant};
{{- else if .Sessions }}
use std::time::Duration;
{{- end }}
{{- if or .Sessions .Waits }}

use tokio::runtime::Handle;
{{- end }}
{{- if and .Sessions .Waits }}
use tokio::sync::{watch, Semaphore};
{{- else if .Sessions }}
use tokio::sync::watch;
{{- else if .Waits }}
use tokio::sync::Semaphore;
{{- end }}

use crate::port::{{ .Cell }}::{ {{- .Trait }}, {{ .Trait }}Error};
use crate::types::logs;
use crate::{{ .Messages }}::{ {{- range $i, $t := .Types }}{{ if $i }}, {{ end }}{{ $t }}{{ end -}} };

mod zz_generated_wire;

use zz_generated_wire as wire;
{{- if .Sessions }}

const HEARTBEATS_IN_THE_IDLE_TIME: u32 = 3;
{{- end }}

pub struct {{ .Struct }}Config {
    pub address: String,
    pub session_id: String,
{{- if .Waits }}
    pub time_limit: Duration,
    pub max_concurrent_calls: Option<u32>,
{{- end }}
{{- if .Sessions }}
    pub max_idle_ms: i64,
{{- end }}
}

#[derive(Debug, thiserror::Error)]
pub enum {{ .Struct }}Error {
    #[error("reading the session id: it has {length} bytes, and a session id has {} bytes", wire::SESSION_ID_LEN)]
    SessionId { length: usize },
{{- if .Sessions }}
    #[error("reading the idle time of the server: max_idle_ms is {max_idle_ms}, and the smallest value is 1")]
    MaxIdle { max_idle_ms: i64 },
{{- end }}
}

pub struct {{ .Struct }} {
    address: String,
    session_id: [u8; wire::SESSION_ID_LEN],
{{- if .Waits }}
    time_limit: Duration,
    free_places: Option<(u32, Semaphore)>,
{{- end }}
{{- if .Sessions }}
    max_idle: Duration,
    heartbeat: Mutex<Option<watch::Sender<()>>>,
{{- end }}
}

impl {{ .Struct }} {
    pub fn new(config: {{ .Struct }}Config) -> Result<Self, {{ .Struct }}Error> {
        let session_id = config.session_id.as_bytes().try_into().map_err(|_| {{ .Struct }}Error::SessionId {
            length: config.session_id.len(),
        })?;
{{- if .Sessions }}
        let max_idle = u64::try_from(config.max_idle_ms)
            .ok()
            .filter(|time| *time > 0)
            .map(Duration::from_millis)
            .ok_or({{ .Struct }}Error::MaxIdle {
                max_idle_ms: config.max_idle_ms,
            })?;
{{- end }}

        Ok(Self {
            address: config.address,
            session_id,
{{- if .Waits }}
            time_limit: config.time_limit,
            free_places: config.max_concurrent_calls.map(|calls| (calls, Semaphore::new(calls as usize))),
{{- end }}
{{- if .Sessions }}
            max_idle,
            heartbeat: Mutex::new(None),
{{- end }}
        })
    }
{{- if .Sessions }}

    fn heartbeat(&self) -> MutexGuard<'_, Option<watch::Sender<()>>> {
        self.heartbeat.lock().unwrap_or_else(PoisonError::into_inner)
    }

    fn open_session<T>(&self, hello: impl FnOnce() -> Result<T, Error>) -> Result<T, Error> {
        let runtime = Handle::try_current().map_err(Error::other)?;
        let heartbeat = wire::datagram_of(&self.session_id, wire::HEARTBEAT_HASH, &()).map_err(Error::other)?;
        let answer = hello()?;
        let (sent, last_sent) = watch::channel(());

        runtime.spawn(beat(self.address.clone(), heartbeat, self.max_idle / HEARTBEATS_IN_THE_IDLE_TIME, last_sent));
        *self.heartbeat() = Some(sent);

        Ok(answer)
    }
{{- end }}

    fn send_datagram(&self, hash: u8, message: &impl prost::Message) -> Result<UdpSocket, Error> {
        let datagram = wire::datagram_of(&self.session_id, hash, message).map_err(|cause| Error::new(ErrorKind::InvalidInput, cause))?;
        let socket = UdpSocket::bind("0.0.0.0:0")?;
        socket.connect(&self.address)?;
        socket.send(&datagram)?;
{{- if .Sessions }}

        if let Some(sent) = self.heartbeat().as_ref() {
            sent.send_replace(());
        }
{{- end }}

        Ok(socket)
    }
{{- if .Waits }}

    fn too_slow(&self, operation: &str, waited: Duration) -> Error {
        let message = format!("no answer came within the timeLimit of {:?}", self.time_limit);
        let tenths = waited.min(self.time_limit).as_millis() / 100;

        let line = match &self.free_places {
            Some((calls, _)) if tenths > 0 => logs::warn(format_args!(
                "calling {operation}: {message}. The call waited {}.{}s of this time for a free place, because maxConcurrentCalls is {calls}",
                tenths / 10,
                tenths % 10
            )),
            _ => logs::warn(format_args!("calling {operation}: {message}")),
        };

        eprintln!("{line}");

        Error::new(ErrorKind::TimedOut, message)
    }

    fn wait_for_answer<M: prost::Message + Default>(&self, operation: &str, hash: u8, message: &impl prost::Message) -> Result<M, Error> {
        let started = Instant::now();
        let _place = match &self.free_places {
            Some((_, places)) => match Handle::current().block_on(tokio::time::timeout(self.time_limit, places.acquire())) {
                Ok(place) => place.ok(),
                Err(_) => return Err(self.too_slow(operation, self.time_limit)),
            },
            None => None,
        };
        let waited = started.elapsed();

        let socket = self.send_datagram(hash, message)?;
        let mut buffer = [0u8; wire::MAX_DATAGRAM_LEN + 1];

        loop {
            let left = self.time_limit.saturating_sub(started.elapsed());

            if left.is_zero() {
                return Err(self.too_slow(operation, waited));
            }

            socket.set_read_timeout(Some(left))?;

            let length = match socket.recv(&mut buffer) {
                Ok(length) => length,
                Err(error) if matches!(error.kind(), ErrorKind::WouldBlock | ErrorKind::TimedOut | ErrorKind::Interrupted) => continue,
                Err(error) => return Err(error),
            };

            let answer = wire::frame_of(&buffer[..length])
                .filter(|frame| (frame.version, frame.hash, frame.session_id) == (wire::SCHEMA_VERSION, hash, self.session_id));

            if let Some(frame) = answer {
                return M::decode(frame.payload).map_err(|error| Error::new(ErrorKind::InvalidData, error));
            }
        }
    }
{{- end }}
}

impl {{ .Trait }} for {{ .Struct }} {
{{- range $i, $rpc := .Rpcs }}
{{- if $i }}
{{ end }}
    fn {{ .Ident }}(&self, request: {{ .Request }}) -> Result<{{ .Reply }}, {{ $.Trait }}Error> {
{{- if .Closes }}
        *self.heartbeat() = None;
{{ end }}
{{- if .IsSilent }}
        {{ if .Opens }}self.open_session(|| self.send_datagram(wire::{{ .Hash }}, &wire::{{ .Request }}::from(request))){{ else }}self.send_datagram(wire::{{ .Hash }}, &wire::{{ .Request }}::from(request)){{ end }}
            .map(|_socket| {{ .Reply }} {})
{{- else }}
        tokio::task::block_in_place(|| {{ if .Opens }}self.open_session(|| {{ end }}self.wait_for_answer::<wire::{{ .Reply }}>("{{ .Name }}", wire::{{ .Hash }}, &wire::{{ .Request }}::from(request)){{ if .Opens }}){{ end }})
            .map({{ .Reply }}::from)
{{- end }}
            .map_err(|error| failed("{{ .Name }}", error))
    }
{{- end }}
}

{{ if .Sessions -}}
async fn beat(address: String, heartbeat: Vec<u8>, pause: Duration, mut last_sent: watch::Receiver<()>) {
    loop {
        match tokio::time::timeout(pause, last_sent.changed()).await {
            Ok(Ok(())) => {}
            Ok(Err(_)) => return,
            Err(_) => {
                if let Err(error) = send_heartbeat(&address, &heartbeat).await {
                    eprintln!("{}", logs::warn(format_args!("sending a heartbeat to {address}: {error}")));
                }
            }
        }
    }
}

async fn send_heartbeat(address: &str, heartbeat: &[u8]) -> Result<(), Error> {
    let socket = tokio::net::UdpSocket::bind("0.0.0.0:0").await?;
    socket.send_to(heartbeat, address).await?;

    Ok(())
}

{{ end -}}
fn failed(operation: &str, error: Error) -> {{ .Trait }}Error {
    {{ .Trait }}Error::Runtime {
        operation: operation.to_string(),
        message: error.to_string(),
        source: Some(Box::new(error)),
    }
}
{{ end -}}
`
