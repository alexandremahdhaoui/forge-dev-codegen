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

pub type Clock = fn() -> (std::time::SystemTime, std::time::Instant);

#[derive(Clone)]
pub struct Requests {
    arrival: std::sync::Arc<std::sync::Mutex<Arrival>>,
    now: Clock,
}

pub struct OpenRequest(Requests);

impl Requests {
    fn new(now: Clock) -> Self {
        let arrival = Arrival { open: 0, began: now().1 };

        Self {
            arrival: std::sync::Arc::new(std::sync::Mutex::new(arrival)),
            now,
        }
    }

    fn arrival(&self) -> std::sync::MutexGuard<'_, Arrival> {
        self.arrival.lock().unwrap_or_else(std::sync::PoisonError::into_inner)
    }

    fn are_open(&self) -> bool {
        self.arrival().open > 0
    }

    fn waits_since(&self) -> std::time::Instant {
        let arrival = self.arrival();

        if arrival.open > 0 {
            (self.now)().1
        } else {
            arrival.began
        }
    }

    fn begin_to_wait(&self) {
        let mut arrival = self.arrival();

        if arrival.open == 0 {
            arrival.began = (self.now)().1;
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
        arrival.began = (self.0.now)().1;
    }
}

pub struct TimedStream {
    stream: tokio::net::TcpStream,
    limit: std::time::Duration,
    requests: Requests,
    has_started: bool,
    end: Pin<Box<tokio::time::Sleep>>,
}

impl TimedStream {
    pub fn new(stream: tokio::net::TcpStream, limit: std::time::Duration, now: Clock) -> Self {
        Self {
            stream,
            limit,
            requests: Requests::new(now),
            has_started: true,
            end: Box::pin(tokio::time::sleep(limit)),
        }
    }

    pub fn requests(&self) -> Requests {
        self.requests.clone()
    }

    fn wait_for_a_request(&mut self) {
        self.has_started = false;
        self.requests.begin_to_wait();
    }

    fn poll_end(&mut self, context: &mut Context<'_>) -> Poll<()> {
        let latest = tokio::time::Instant::from(self.requests.waits_since() + self.limit);

        if self.end.deadline() != latest {
            self.end.as_mut().reset(latest);
        }

        std::future::Future::poll(self.end.as_mut(), context)
    }
}

impl AsyncRead for TimedStream {
    fn poll_read(self: Pin<&mut Self>, context: &mut Context<'_>, buffer: &mut ReadBuf<'_>) -> Poll<io::Result<()>> {
        let client = self.get_mut();
        let before = buffer.filled().len();
        let read = Pin::new(&mut client.stream).poll_read(context, buffer);

        if client.requests.are_open() {
            client.has_started = false;

            return read;
        }

        if read.is_ready() {
            if !client.has_started && buffer.filled().len() > before {
                client.has_started = true;
                client.requests.begin_to_wait();
            }

            return read;
        }

        ready!(client.poll_end(context));

        if std::mem::take(&mut client.has_started) {
            let line = logs::warn(format_args!("ending a connection: the headers of a request did not arrive within {:?}", client.limit));

            eprintln!("{line}");
        }

        Poll::Ready(Err(io::ErrorKind::TimedOut.into()))
    }
}

impl AsyncWrite for TimedStream {
    fn poll_write(self: Pin<&mut Self>, context: &mut Context<'_>, bytes: &[u8]) -> Poll<io::Result<usize>> {
        let client = self.get_mut();
        client.wait_for_a_request();

        Pin::new(&mut client.stream).poll_write(context, bytes)
    }

    fn poll_write_vectored(self: Pin<&mut Self>, context: &mut Context<'_>, parts: &[io::IoSlice<'_>]) -> Poll<io::Result<usize>> {
        let client = self.get_mut();
        client.wait_for_a_request();

        Pin::new(&mut client.stream).poll_write_vectored(context, parts)
    }

    fn is_write_vectored(&self) -> bool {
        self.stream.is_write_vectored()
    }

    fn poll_flush(self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<io::Result<()>> {
        let client = self.get_mut();
        let flushed = ready!(Pin::new(&mut client.stream).poll_flush(context));

        if client.poll_end(context).is_ready() {
            context.waker().wake_by_ref();
        }

        Poll::Ready(flushed)
    }

    fn poll_shutdown(self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<io::Result<()>> {
        Pin::new(&mut self.get_mut().stream).poll_shutdown(context)
    }
}`
