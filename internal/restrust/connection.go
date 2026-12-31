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

package restrust

import "github.com/alexandremahdhaoui/forge-dev-codegen/internal/wire"

const connectionTemplate = `
{{- define "connection" -}}
{{ .Header }}

use std::future::Future;
use std::io;
use std::net::SocketAddr;
use std::pin::Pin;
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::task::{ready, Context, Poll, Waker};

use axum::extract::connect_info::{ConnectInfo, Connected};
use axum::extract::Extension;
use axum::serve::{IncomingStream, Listener};
use tokio::io::{AsyncRead, AsyncWrite, ReadBuf};

use super::RunningRequest;
use crate::types::logs;

const AWAITED: &str = "the headers of a request";

const MOST_UNREAD_BYTES: usize = 262_144;

const LONGEST_WAIT_FOR_UNREAD_BYTES: std::time::Duration = std::time::Duration::from_millis(500);

const HEADERS_TOO_LONG: &[u8] = b"HTTP/1.1 431 Request Header Fields Too Large\r\nconnection: close\r\ncontent-length: 0\r\n\r\n";

pub type OfTheRequest = Option<Extension<ConnectInfo<Connection>>>;

#[derive(Default)]
struct Methods {
    running: usize,
    reader: Option<Waker>,
    unsent: Vec<Arc<RunningRequest>>,
}

#[derive(Clone)]
pub struct Connection {
    methods: Arc<Mutex<Methods>>,
    pub requests: Requests,
}

pub struct RunningMethod {
    connection: Connection,
    request: Arc<RunningRequest>,
}

impl Connection {
    fn methods(&self) -> MutexGuard<'_, Methods> {
        self.methods.lock().unwrap_or_else(PoisonError::into_inner)
    }
}

pub fn began(extensions: &axum::http::Extensions, now: Clock) -> std::time::Instant {
    extensions
        .get::<ConnectInfo<Connection>>()
        .map_or_else(|| now().1, |ConnectInfo(connection)| connection.requests.arrival().began)
}
{{- if .HasStream }}

pub fn open_until_the_end(connection: &OfTheRequest) -> Option<OpenRequest> {
    connection.as_ref().map(|Extension(ConnectInfo(connection))| connection.requests.open())
}
{{- end }}

pub fn keep_open(connection: OfTheRequest, request: Arc<RunningRequest>) -> Option<RunningMethod> {
    let Extension(ConnectInfo(connection)) = connection?;
    connection.methods().running += 1;

    Some(RunningMethod { connection, request })
}

impl Drop for RunningMethod {
    fn drop(&mut self) {
        let mut methods = self.connection.methods();
        methods.running -= 1;
        methods.unsent.push(self.request.clone());

        if let Some(reader) = methods.reader.take() {
            reader.wake();
        }
    }
}

` + wire.TimedStream + `

pub struct Client {
    stream: TimedStream,
    connection: Connection,
    has_left: bool,
    is_sending: bool,
    unsent_refusal: Option<&'static [u8]>,
    discarded: usize,
    end: Option<Pin<Box<tokio::time::Sleep>>>,
}

impl Client {
    fn poll_refusal(mut self: Pin<&mut Self>, context: &mut Context<'_>, refusal: &'static [u8]) -> Poll<io::Result<()>> {
        let mut unsent = refusal;

        while !unsent.is_empty() {
            let count = ready!(Pin::new(&mut self.stream).poll_write(context, unsent))?;
            unsent = &unsent[count..];
            self.unsent_refusal = Some(unsent);
        }

        ready!(self.poll_shutdown(context))?;

        Poll::Ready(Err(io::ErrorKind::InvalidData.into()))
    }
}

impl AsyncRead for Client {
    fn poll_read(mut self: Pin<&mut Self>, context: &mut Context<'_>, buffer: &mut ReadBuf<'_>) -> Poll<io::Result<()>> {
        if let Some(refusal) = self.unsent_refusal {
            return self.poll_refusal(context, refusal);
        }

        if self.has_left {
            let mut methods = self.connection.methods();
            if methods.running == 0 && !self.is_sending {
                return Poll::Ready(Ok(()));
            }

            methods.reader = Some(context.waker().clone());

            return Poll::Pending;
        }

        let before = buffer.filled().len();
        let read = ready!(Pin::new(&mut self.stream).poll_read(context, buffer));
        if read.is_ok() && (buffer.filled().len() > before || buffer.remaining() == 0) {
            return Poll::Ready(Ok(()));
        }

        if matches!(&read, Err(error) if error.kind() == io::ErrorKind::InvalidData) {
            self.unsent_refusal = Some(HEADERS_TOO_LONG);

            return self.poll_refusal(context, HEADERS_TOO_LONG);
        }

        self.has_left = true;
        context.waker().wake_by_ref();

        Poll::Pending
    }
}

impl AsyncWrite for Client {
    fn poll_write(mut self: Pin<&mut Self>, context: &mut Context<'_>, bytes: &[u8]) -> Poll<io::Result<usize>> {
        self.is_sending = true;

        Pin::new(&mut self.stream).poll_write(context, bytes)
    }

    fn poll_write_vectored(
        mut self: Pin<&mut Self>,
        context: &mut Context<'_>,
        parts: &[io::IoSlice<'_>],
    ) -> Poll<io::Result<usize>> {
        self.is_sending = true;

        Pin::new(&mut self.stream).poll_write_vectored(context, parts)
    }

    fn is_write_vectored(&self) -> bool {
        self.stream.is_write_vectored()
    }

    fn poll_flush(mut self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<io::Result<()>> {
        let flushed = ready!(Pin::new(&mut self.stream).poll_flush(context));

        if std::mem::take(&mut self.is_sending) {
            let mut methods = self.connection.methods();
            methods.unsent.clear();

            if let Some(reader) = methods.reader.take() {
                reader.wake();
            }
        }

        Poll::Ready(flushed)
    }

    fn poll_shutdown(mut self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<io::Result<()>> {
        let client = &mut *self;

        if client.end.is_none() {
            ready!(Pin::new(&mut client.stream).poll_shutdown(context))?;
        }

        let end = client.end.get_or_insert_with(|| Box::pin(tokio::time::sleep(LONGEST_WAIT_FOR_UNREAD_BYTES)));

        while client.discarded < MOST_UNREAD_BYTES {
            let mut unread = [0; 8_192];
            let mut buffer = ReadBuf::new(&mut unread);

            match Pin::new(&mut client.stream).poll_read(context, &mut buffer) {
                Poll::Pending => break,
                Poll::Ready(Ok(())) if !buffer.filled().is_empty() => client.discarded += buffer.filled().len(),
                Poll::Ready(_) => return Poll::Ready(Ok(())),
            }
        }

        ready!(end.as_mut().poll(context));

        if client.discarded > 0 {
            let line = logs::warn(format_args!(
                "ending a connection: the client kept it open for {LONGEST_WAIT_FOR_UNREAD_BYTES:?} after the answer, and at least {} bytes of its request are dropped",
                client.discarded
            ));

            eprintln!("{line}");
        }

        Poll::Ready(Ok(()))
    }
}

` + wire.Accepting + `

pub struct Clients {
    pub accepting: Accepting,
    pub limit: std::time::Duration,
    pub now: Clock,
}

impl Listener for Clients {
    type Io = Client;
    type Addr = SocketAddr;

    async fn accept(&mut self) -> (Client, SocketAddr) {
        let (stream, address) = std::future::poll_fn(|context| self.accepting.poll_accept(context)).await;
        let stream = TimedStream::new(stream, self.limit, self.now);
        let connection = Connection {
            methods: Arc::default(),
            requests: stream.requests(),
        };
        let client = Client {
            stream,
            connection,
            has_left: false,
            is_sending: false,
            unsent_refusal: None,
            discarded: 0,
            end: None,
        };

        (client, address)
    }

    fn local_addr(&self) -> io::Result<SocketAddr> {
        self.accepting.listener.local_addr()
    }
}

impl Connected<IncomingStream<'_, Clients>> for Connection {
    fn connect_info(stream: IncomingStream<'_, Clients>) -> Self {
        stream.io().connection.clone()
    }
}
{{ end -}}
`
