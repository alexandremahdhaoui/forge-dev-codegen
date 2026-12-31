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

package wire

const socket = `const PAUSE_BETWEEN_WRITES: std::time::Duration = std::time::Duration::from_secs(1);

pub struct Socket {
    stream: Option<tokio::net::TcpStream>,
    next_write: Option<Pin<Box<tokio::time::Sleep>>>,
}

impl Socket {
    fn new(stream: tokio::net::TcpStream) -> Self {
        Self {
            stream: Some(stream),
            next_write: None,
        }
    }

    fn poll_stream<T>(&mut self, poll: impl FnOnce(Pin<&mut tokio::net::TcpStream>) -> Poll<io::Result<T>>) -> Poll<io::Result<T>> {
        match &mut self.stream {
            Some(stream) => poll(Pin::new(stream)),
            None => Poll::Ready(Err(io::ErrorKind::NotConnected.into())),
        }
    }

    fn poll_peek(&mut self, context: &mut Context<'_>, buffer: &mut ReadBuf<'_>) -> Poll<io::Result<usize>> {
        self.poll_stream(|stream| stream.poll_peek(context, buffer))
    }

    fn write_before_the_system_reports_room(&mut self, bytes: &[u8]) -> io::Result<usize> {
        let mut stream = self.stream.take().ok_or(io::ErrorKind::NotConnected)?.into_std()?;
        let written = io::Write::write(&mut stream, bytes);
        self.stream = Some(tokio::net::TcpStream::from_std(stream)?);

        written
    }

    fn poll_until_there_is_room(&mut self, context: &mut Context<'_>, written: Poll<io::Result<usize>>, bytes: &[u8]) -> Poll<io::Result<usize>> {
        if written.is_ready() {
            self.next_write = None;

            return written;
        }

        let next_write = self.next_write.get_or_insert_with(|| Box::pin(tokio::time::sleep(PAUSE_BETWEEN_WRITES)));
        ready!(std::future::Future::poll(next_write.as_mut(), context));
        self.next_write = None;

        let written = self.write_before_the_system_reports_room(bytes);
        context.waker().wake_by_ref();

        match written {
            Err(error) if error.kind() == io::ErrorKind::WouldBlock => Poll::Pending,
            written => Poll::Ready(written),
        }
    }
}

impl AsyncRead for Socket {
    fn poll_read(self: Pin<&mut Self>, context: &mut Context<'_>, buffer: &mut ReadBuf<'_>) -> Poll<io::Result<()>> {
        self.get_mut().poll_stream(|stream| stream.poll_read(context, buffer))
    }
}

impl AsyncWrite for Socket {
    fn poll_write(self: Pin<&mut Self>, context: &mut Context<'_>, bytes: &[u8]) -> Poll<io::Result<usize>> {
        let socket = self.get_mut();
        let written = socket.poll_stream(|stream| stream.poll_write(context, bytes));

        socket.poll_until_there_is_room(context, written, bytes)
    }

    fn poll_write_vectored(self: Pin<&mut Self>, context: &mut Context<'_>, parts: &[io::IoSlice<'_>]) -> Poll<io::Result<usize>> {
        let socket = self.get_mut();
        let written = socket.poll_stream(|stream| stream.poll_write_vectored(context, parts));
        let bytes = parts.iter().find(|part| !part.is_empty()).map_or(&[][..], |part| part);

        socket.poll_until_there_is_room(context, written, bytes)
    }

    fn is_write_vectored(&self) -> bool {
        self.stream.as_ref().is_some_and(AsyncWrite::is_write_vectored)
    }

    fn poll_flush(self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<io::Result<()>> {
        self.get_mut().poll_stream(|stream| stream.poll_flush(context))
    }

    fn poll_shutdown(self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<io::Result<()>> {
        self.get_mut().poll_stream(|stream| stream.poll_shutdown(context))
    }
}

`
