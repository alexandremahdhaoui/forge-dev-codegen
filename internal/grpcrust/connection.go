// Copyright 2026 Alexandre Mahdhaoui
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

import "github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"

const connectionTemplate = `
{{- define "connection" -}}
{{ .Header }}

use std::io;
use std::pin::Pin;
use std::task::{ready, Context, Poll};

use tokio::io::{AsyncRead, AsyncWrite, ReadBuf};
use tonic::transport::server::{Connected, TcpConnectInfo};

use crate::types::logs;

const AWAITED: &str = "the first bytes of HTTP/2";

const COUNT_OF_THE_FIRST_BYTES: usize = 24;

pub const PAUSE_BEFORE_A_PING: std::time::Duration = std::time::Duration::from_secs(60);

pub const LONGEST_WAIT_FOR_AN_ANSWER: std::time::Duration = std::time::Duration::from_secs(20);

const START_OF_A_PING: [u8; 9] = [0, 0, 8, 6, 0, 0, 0, 0, 0];

const START_OF_AN_ANSWER: [u8; 9] = [0, 0, 8, 6, 1, 0, 0, 0, 0];

fn holds(bytes: &[u8], start: &[u8]) -> bool {
    bytes.windows(start.len()).any(|part| part == start)
}

` + wire.TimedStream + `

pub struct Connection {
    stream: TimedStream,
    first_bytes: usize,
    open: Option<OpenRequest>,
    unanswered_since: Option<std::time::Instant>,
}

impl Connection {
    pub fn new(stream: tokio::net::TcpStream, limit: std::time::Duration, now: Clock) -> Self {
        Self {
            stream: TimedStream::new(stream, limit, now),
            first_bytes: 0,
            open: None,
            unanswered_since: None,
        }
    }

    fn socket(&mut self) -> Pin<&mut tokio::net::TcpStream> {
        Pin::new(&mut self.stream.stream)
    }

    fn now(&self) -> std::time::Instant {
        (self.stream.requests.now)().1
    }

    fn has_sent(&mut self, bytes: &[u8]) {
        if holds(bytes, &START_OF_A_PING) {
            self.unanswered_since = Some(self.now());
        }
    }

    fn has_received(&mut self, bytes: &[u8]) {
        if self.unanswered_since.is_some() && (bytes.is_empty() || holds(bytes, &START_OF_AN_ANSWER)) {
            self.unanswered_since = None;
        }
    }

    fn log_a_missing_answer(&mut self) {
        let now = self.now();

        if self.unanswered_since.take().is_some_and(|since| now - since > LONGEST_WAIT_FOR_AN_ANSWER / 2) {
            let line = logs::warn(format_args!("ending a connection: the client did not answer a ping within {LONGEST_WAIT_FOR_AN_ANSWER:?}"));

            eprintln!("{line}");
        }
    }
}

impl Connected for Connection {
    type ConnectInfo = TcpConnectInfo;

    fn connect_info(&self) -> TcpConnectInfo {
        self.stream.stream.connect_info()
    }
}

impl AsyncRead for Connection {
    fn poll_read(self: Pin<&mut Self>, context: &mut Context<'_>, buffer: &mut ReadBuf<'_>) -> Poll<io::Result<()>> {
        let client = self.get_mut();
        let before = buffer.filled().len();
        ready!(Pin::new(&mut client.stream).poll_read(context, buffer))?;
        client.has_received(&buffer.filled()[before..]);

        if client.open.is_none() {
            client.first_bytes += buffer.filled().len() - before;

            if client.first_bytes >= COUNT_OF_THE_FIRST_BYTES {
                client.open = Some(client.stream.requests().open());
            }
        }

        Poll::Ready(Ok(()))
    }
}

impl AsyncWrite for Connection {
    fn poll_write(self: Pin<&mut Self>, context: &mut Context<'_>, bytes: &[u8]) -> Poll<io::Result<usize>> {
        let client = self.get_mut();
        let count = ready!(client.socket().poll_write(context, bytes))?;
        client.has_sent(&bytes[..count]);

        Poll::Ready(Ok(count))
    }

    fn poll_write_vectored(self: Pin<&mut Self>, context: &mut Context<'_>, parts: &[io::IoSlice<'_>]) -> Poll<io::Result<usize>> {
        let client = self.get_mut();
        let count = ready!(client.socket().poll_write_vectored(context, parts))?;

        if let Some(part) = parts.first() {
            client.has_sent(&part[..count.min(part.len())]);
        }

        Poll::Ready(Ok(count))
    }

    fn is_write_vectored(&self) -> bool {
        self.stream.stream.is_write_vectored()
    }

    fn poll_flush(self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<io::Result<()>> {
        self.get_mut().socket().poll_flush(context)
    }

    fn poll_shutdown(self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<io::Result<()>> {
        let client = self.get_mut();
        client.log_a_missing_answer();

        client.socket().poll_shutdown(context)
    }
}
{{ end }}`
