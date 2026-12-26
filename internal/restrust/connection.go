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

const connectionTemplate = `
{{- define "connection" -}}
{{ .Header }}

use std::io;
use std::net::SocketAddr;
use std::pin::Pin;
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::task::{ready, Context, Poll, Waker};

use axum::extract::connect_info::{ConnectInfo, Connected};
use axum::extract::Extension;
use axum::serve::{IncomingStream, Listener};
use tokio::io::{AsyncRead, AsyncWrite, ReadBuf};
use tokio::net::{TcpListener, TcpStream};

pub type OfTheRequest = Option<Extension<ConnectInfo<Connection>>>;

#[derive(Default)]
struct Methods {
    running: usize,
    reader: Option<Waker>,
}

#[derive(Clone, Default)]
pub struct Connection(Arc<Mutex<Methods>>);

pub struct RunningMethod(Connection);

impl Connection {
    fn methods(&self) -> MutexGuard<'_, Methods> {
        self.0.lock().unwrap_or_else(PoisonError::into_inner)
    }
}

pub fn keep_open(connection: OfTheRequest) -> Option<RunningMethod> {
    let Extension(ConnectInfo(connection)) = connection?;
    connection.methods().running += 1;

    Some(RunningMethod(connection))
}

impl Drop for RunningMethod {
    fn drop(&mut self) {
        let mut methods = self.0.methods();
        methods.running -= 1;

        if let Some(reader) = methods.reader.take() {
            reader.wake();
        }
    }
}

pub struct Client {
    stream: TcpStream,
    connection: Connection,
    has_left: bool,
    is_sending: bool,
}

impl AsyncRead for Client {
    fn poll_read(mut self: Pin<&mut Self>, context: &mut Context<'_>, buffer: &mut ReadBuf<'_>) -> Poll<io::Result<()>> {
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
            if let Some(reader) = self.connection.methods().reader.take() {
                reader.wake();
            }
        }

        Poll::Ready(flushed)
    }

    fn poll_shutdown(mut self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<io::Result<()>> {
        Pin::new(&mut self.stream).poll_shutdown(context)
    }
}

pub struct Clients(pub TcpListener);

impl Listener for Clients {
    type Io = Client;
    type Addr = SocketAddr;

    async fn accept(&mut self) -> (Client, SocketAddr) {
        let (stream, address) = Listener::accept(&mut self.0).await;
        let client = Client {
            stream,
            connection: Connection::default(),
            has_left: false,
            is_sending: false,
        };

        (client, address)
    }

    fn local_addr(&self) -> io::Result<SocketAddr> {
        self.0.local_addr()
    }
}

impl Connected<IncomingStream<'_, Clients>> for Connection {
    fn connect_info(stream: IncomingStream<'_, Clients>) -> Self {
        stream.io().connection.clone()
    }
}
{{ end -}}
`
