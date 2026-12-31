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

const TimedStream = `struct Arrival {
    open: usize,
    began: std::time::Instant,
}

#[derive(Clone)]
pub struct Requests(std::sync::Arc<std::sync::Mutex<Arrival>>);

pub struct OpenRequest(Requests);

impl Default for Requests {
    fn default() -> Self {
        let began = std::time::Instant::now();

        Self(std::sync::Arc::new(std::sync::Mutex::new(Arrival { open: 0, began })))
    }
}

impl Requests {
    fn arrival(&self) -> std::sync::MutexGuard<'_, Arrival> {
        self.0.lock().unwrap_or_else(std::sync::PoisonError::into_inner)
    }

    fn are_open(&self) -> bool {
        self.arrival().open > 0
    }

    fn begin_to_wait(&self) {
        let mut arrival = self.arrival();

        if arrival.open == 0 {
            arrival.began = std::time::Instant::now();
        }
    }

    pub fn open(&self) -> OpenRequest {
        self.arrival().open += 1;

        OpenRequest(self.clone())
    }
}

impl Drop for OpenRequest {
    fn drop(&mut self) {
        let mut arrival = self.0.arrival();
        arrival.open -= 1;
        arrival.began = std::time::Instant::now();
    }
}

pub struct TimedStream {
    stream: tokio::net::TcpStream,
    limit: std::time::Duration,
    requests: Requests,
    has_started: bool,
    end: Option<Pin<Box<tokio::time::Sleep>>>,
}

impl TimedStream {
    pub fn new(stream: tokio::net::TcpStream, limit: std::time::Duration) -> Self {
        Self {
            stream,
            limit,
            requests: Requests::default(),
            has_started: true,
            end: None,
        }
    }

    pub fn requests(&self) -> Requests {
        self.requests.clone()
    }

    fn wait_again(&mut self) {
        self.end = None;
        self.requests.begin_to_wait();
    }
}

impl AsyncRead for TimedStream {
    fn poll_read(self: Pin<&mut Self>, context: &mut Context<'_>, buffer: &mut ReadBuf<'_>) -> Poll<io::Result<()>> {
        let client = self.get_mut();
        let before = buffer.filled().len();
        let read = Pin::new(&mut client.stream).poll_read(context, buffer);

        if client.requests.are_open() {
            client.has_started = false;
            client.end = None;

            return read;
        }

        if read.is_ready() {
            if !client.has_started && buffer.filled().len() > before {
                client.has_started = true;
                client.wait_again();
            }

            return read;
        }

        let limit = client.limit;
        let latest = client.requests.arrival().began + limit;
        let end = client.end.get_or_insert_with(|| Box::pin(tokio::time::sleep_until(latest.into())));
        ready!(std::future::Future::poll(end.as_mut(), context));

        if std::mem::take(&mut client.has_started) {
            eprintln!("{}", logs::warn(format_args!("ending a connection: the headers of a request did not arrive within {limit:?}")));
        }

        Poll::Ready(Err(io::ErrorKind::TimedOut.into()))
    }
}

impl AsyncWrite for TimedStream {
    fn poll_write(self: Pin<&mut Self>, context: &mut Context<'_>, bytes: &[u8]) -> Poll<io::Result<usize>> {
        let client = self.get_mut();
        client.wait_again();

        Pin::new(&mut client.stream).poll_write(context, bytes)
    }

    fn poll_write_vectored(self: Pin<&mut Self>, context: &mut Context<'_>, parts: &[io::IoSlice<'_>]) -> Poll<io::Result<usize>> {
        let client = self.get_mut();
        client.wait_again();

        Pin::new(&mut client.stream).poll_write_vectored(context, parts)
    }

    fn is_write_vectored(&self) -> bool {
        self.stream.is_write_vectored()
    }

    fn poll_flush(self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<io::Result<()>> {
        Pin::new(&mut self.get_mut().stream).poll_flush(context)
    }

    fn poll_shutdown(self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<io::Result<()>> {
        Pin::new(&mut self.get_mut().stream).poll_shutdown(context)
    }
}`
