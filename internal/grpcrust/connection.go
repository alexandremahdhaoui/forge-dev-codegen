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

` + wire.TimedStream + `

pub struct Connection {
    stream: TimedStream,
    first_bytes: usize,
    open: Option<OpenRequest>,
}

impl Connection {
    pub fn new(stream: tokio::net::TcpStream, limit: std::time::Duration, now: Clock) -> Self {
        Self {
            stream: TimedStream::new(stream, limit, now),
            first_bytes: 0,
            open: None,
        }
    }

    fn socket(self: Pin<&mut Self>) -> Pin<&mut tokio::net::TcpStream> {
        Pin::new(&mut self.get_mut().stream.stream)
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
        self.socket().poll_write(context, bytes)
    }

    fn poll_write_vectored(self: Pin<&mut Self>, context: &mut Context<'_>, parts: &[io::IoSlice<'_>]) -> Poll<io::Result<usize>> {
        self.socket().poll_write_vectored(context, parts)
    }

    fn is_write_vectored(&self) -> bool {
        self.stream.stream.is_write_vectored()
    }

    fn poll_flush(self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<io::Result<()>> {
        self.socket().poll_flush(context)
    }

    fn poll_shutdown(self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<io::Result<()>> {
        self.socket().poll_shutdown(context)
    }
}
{{ end }}`
