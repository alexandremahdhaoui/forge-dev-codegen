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

const TimedStream = socket + `struct Arrival {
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

const LONGEST_HEADERS: usize = 65_536;

const HEADERS_TOO_LONG: &[u8] = b"HTTP/1.1 431 Request Header Fields Too Large\r\nconnection: close\r\ncontent-length: 0\r\n\r\n";

const MOST_UNREAD_BYTES: usize = 262_144;

const LONGEST_WAIT_FOR_UNREAD_BYTES: std::time::Duration = std::time::Duration::from_millis(500);

struct UnreadBytes {
    count: usize,
    end: Pin<Box<tokio::time::Sleep>>,
}

impl UnreadBytes {
    fn new() -> Self {
        Self {
            count: 0,
            end: Box::pin(tokio::time::sleep(LONGEST_WAIT_FOR_UNREAD_BYTES)),
        }
    }

    fn poll_until_the_client_leaves(&mut self, context: &mut Context<'_>, stream: &mut (impl AsyncRead + Unpin)) -> Poll<bool> {
        while self.count < MOST_UNREAD_BYTES {
            let mut unread = [0; 8_192];
            let mut buffer = ReadBuf::new(&mut unread);

            match Pin::new(&mut *stream).poll_read(context, &mut buffer) {
                Poll::Pending => break,
                Poll::Ready(Ok(())) if !buffer.filled().is_empty() => self.count += buffer.filled().len(),
                Poll::Ready(_) => return Poll::Ready(true),
            }
        }

        std::future::Future::poll(self.end.as_mut(), context).map(|()| false)
    }
}

struct Refusal {
    unsent: &'static [u8],
    unread: UnreadBytes,
}

impl Refusal {
    fn of_long_headers() -> Self {
        let line = logs::warn(format_args!("refusing a request: its headers are longer than the limit of {LONGEST_HEADERS} bytes"));
        eprintln!("{line}");

        Self {
            unsent: HEADERS_TOO_LONG,
            unread: UnreadBytes::new(),
        }
    }

    fn poll(&mut self, context: &mut Context<'_>, stream: &mut Socket) -> Poll<io::Result<()>> {
        while !self.unsent.is_empty() {
            let count = ready!(Pin::new(&mut *stream).poll_write(context, self.unsent))?;
            self.unsent = &self.unsent[count..];
        }

        ready!(Pin::new(&mut *stream).poll_shutdown(context))?;
        ready!(self.unread.poll_until_the_client_leaves(context, stream));

        Poll::Ready(Err(io::ErrorKind::InvalidData.into()))
    }
}

struct UnreadAnswer {
    _open: OpenRequest,
    end: Pin<Box<tokio::time::Sleep>>,
}

fn log_an_unread_answer(limit: std::time::Duration) {
    let line = logs::warn(format_args!("ending a connection: the client did not read its answer within {limit:?}"));

    eprintln!("{line}");
}

pub struct TimedStream {
    stream: Socket,
    limit: std::time::Duration,
    requests: Requests,
    has_started: bool,
    headers: usize,
    has_more_headers: bool,
    refusal: Option<Refusal>,
    is_ending: bool,
    unread_answer: Option<UnreadAnswer>,
    end: Pin<Box<tokio::time::Sleep>>,
}

impl TimedStream {
    pub fn new(stream: tokio::net::TcpStream, limit: std::time::Duration, now: Clock) -> Self {
        Self {
            stream: Socket::new(stream),
            limit,
            requests: Requests::new(now),
            has_started: true,
            headers: 0,
            has_more_headers: false,
            refusal: None,
            is_ending: false,
            unread_answer: None,
            end: Box::pin(tokio::time::sleep(limit)),
        }
    }

    pub fn requests(&self) -> Requests {
        self.requests.clone()
    }

    fn wait_for_a_request(&mut self) {
        self.has_started = false;
        self.forget_the_headers();
        self.requests.begin_to_wait();
    }

    fn forget_the_headers(&mut self) {
        self.headers = 0;
        self.has_more_headers = false;
    }

    fn poll_headers(&mut self, context: &mut Context<'_>, buffer: &mut ReadBuf<'_>) -> Poll<io::Result<()>> {
        let free = LONGEST_HEADERS - self.headers;

        if free > 0 {
            let mut part = ReadBuf::new(buffer.initialize_unfilled_to(free.min(buffer.remaining())));
            ready!(Pin::new(&mut self.stream).poll_read(context, &mut part))?;
            let count = part.filled().len();
            buffer.advance(count);
            self.headers += count;

            return Poll::Ready(Ok(()));
        }

        let mut next = [0; 1];
        if ready!(self.stream.poll_peek(context, &mut ReadBuf::new(&mut next)))? == 0 {
            return Poll::Ready(Ok(()));
        }

        if std::mem::replace(&mut self.has_more_headers, true) {
            return self.refusal.insert(Refusal::of_long_headers()).poll(context, &mut self.stream);
        }

        context.waker().wake_by_ref();

        Poll::Pending
    }

    fn poll_end(&mut self, context: &mut Context<'_>) -> Poll<()> {
        let latest = tokio::time::Instant::from(self.requests.waits_since() + self.limit);

        if self.end.deadline() != latest {
            self.end.as_mut().reset(latest);
        }

        std::future::Future::poll(self.end.as_mut(), context)
    }

    fn poll_until_the_client_reads(&mut self, context: &mut Context<'_>, written: Poll<io::Result<usize>>) -> Poll<io::Result<usize>> {
        if written.is_ready() {
            self.unread_answer = None;

            return written;
        }

        if self.unread_answer.is_none() && !self.requests.are_open() {
            self.unread_answer = Some(UnreadAnswer {
                _open: self.requests.open(),
                end: Box::pin(tokio::time::sleep(self.limit)),
            });
        }

        let Some(unread) = &mut self.unread_answer else {
            return Poll::Pending;
        };

        ready!(std::future::Future::poll(unread.end.as_mut(), context));
        log_an_unread_answer(self.limit);

        Poll::Ready(Err(io::ErrorKind::TimedOut.into()))
    }
}

impl AsyncRead for TimedStream {
    fn poll_read(self: Pin<&mut Self>, context: &mut Context<'_>, buffer: &mut ReadBuf<'_>) -> Poll<io::Result<()>> {
        let client = self.get_mut();

        if let Some(refusal) = &mut client.refusal {
            return refusal.poll(context, &mut client.stream);
        }

        if client.is_ending || client.requests.are_open() {
            client.has_started = false;
            client.forget_the_headers();

            return Pin::new(&mut client.stream).poll_read(context, buffer);
        }

        let before = buffer.filled().len();
        let read = client.poll_headers(context, buffer);

        if read.is_ready() {
            if !client.has_started && buffer.filled().len() > before {
                client.has_started = true;
                client.requests.begin_to_wait();
            }

            return read;
        }

        ready!(client.poll_end(context));

        if std::mem::take(&mut client.has_started) {
            let line = logs::warn(format_args!("ending a connection: {AWAITED} did not arrive within {:?}", client.limit));

            eprintln!("{line}");
        }

        Poll::Ready(Err(io::ErrorKind::TimedOut.into()))
    }
}

impl AsyncWrite for TimedStream {
    fn poll_write(self: Pin<&mut Self>, context: &mut Context<'_>, bytes: &[u8]) -> Poll<io::Result<usize>> {
        let client = self.get_mut();
        client.wait_for_a_request();
        let written = Pin::new(&mut client.stream).poll_write(context, bytes);

        client.poll_until_the_client_reads(context, written)
    }

    fn poll_write_vectored(self: Pin<&mut Self>, context: &mut Context<'_>, parts: &[io::IoSlice<'_>]) -> Poll<io::Result<usize>> {
        let client = self.get_mut();
        client.wait_for_a_request();
        let written = Pin::new(&mut client.stream).poll_write_vectored(context, parts);

        client.poll_until_the_client_reads(context, written)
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
        let client = self.get_mut();
        client.is_ending = true;

        Pin::new(&mut client.stream).poll_shutdown(context)
    }
}`
