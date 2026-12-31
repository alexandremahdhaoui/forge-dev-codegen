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

use std::collections::HashSet;
use std::io;
use std::pin::Pin;
use std::task::{ready, Context, Poll};

use tokio::io::{AsyncRead, AsyncWrite, ReadBuf};
use tonic::transport::server::Connected;

use crate::types::logs;

const AWAITED: &str = "the first bytes of HTTP/2";

const COUNT_OF_THE_FIRST_BYTES: usize = 24;

pub const PAUSE_BEFORE_A_PING: std::time::Duration = std::time::Duration::from_secs(60);

const LONGEST_WAIT_FOR_AN_ANSWER: std::time::Duration = std::time::Duration::from_secs(20);

const SLOWEST_READER_IN_BYTES_EACH_SECOND: usize = 8_192;

const MOST_BYTES_ON_THEIR_WAY: usize = 10_485_760;

pub const LONGER_THAN_ANY_CONNECTION: std::time::Duration = std::time::Duration::from_secs(10 * 365 * 24 * 60 * 60);

const DATA: u8 = 0;
const HEADERS: u8 = 1;
const RESET: u8 = 3;
const PING: u8 = 6;

const IS_THE_LAST: u8 = 1;
const IS_AN_ANSWER: u8 = 1;

struct Frame {
    kind: u8,
    flags: u8,
    call: u32,
}

struct Frames {
    head: [u8; 9],
    known: usize,
    rest: usize,
}

impl Frames {
    fn after(first_bytes: usize) -> Self {
        Self {
            head: [0; 9],
            known: 0,
            rest: first_bytes,
        }
    }

    fn frame(&self) -> Frame {
        let [_, _, _, kind, flags, call @ ..] = self.head;

        Frame {
            kind,
            flags,
            call: u32::from_be_bytes(call) & 0x7fff_ffff,
        }
    }

    fn is_inside_of_data(&self) -> bool {
        self.rest > 0 && self.frame().kind == DATA
    }

    fn follow(&mut self, mut bytes: &[u8], mut begin: impl FnMut(Frame)) {
        while !bytes.is_empty() {
            if self.rest > 0 {
                let count = self.rest.min(bytes.len());
                self.rest -= count;
                bytes = &bytes[count..];

                continue;
            }

            let count = (self.head.len() - self.known).min(bytes.len());
            self.head[self.known..self.known + count].copy_from_slice(&bytes[..count]);
            self.known += count;
            bytes = &bytes[count..];

            if self.known == self.head.len() {
                self.known = 0;
                self.rest = u32::from_be_bytes([0, self.head[0], self.head[1], self.head[2]]) as usize;
                begin(self.frame());
            }
        }
    }
}

` + wire.TimedStream + `

pub struct Connection {
    stream: TimedStream,
    first_bytes: usize,
    open: Option<OpenRequest>,
    received: Frames,
    sent: Frames,
    silent_since: Option<std::time::Instant>,
    bytes_before_the_ping: usize,
    bytes_after_the_ping: usize,
    latest_call: u32,
    open_calls: HashSet<u32>,
    unread_answers: HashSet<u32>,
    client_read_at: std::time::Instant,
    end: Pin<Box<tokio::time::Sleep>>,
}

impl Connection {
    pub fn new(stream: tokio::net::TcpStream, limit: std::time::Duration, now: Clock) -> Self {
        Self {
            stream: TimedStream::new(stream, limit, now),
            first_bytes: 0,
            open: None,
            received: Frames::after(COUNT_OF_THE_FIRST_BYTES),
            sent: Frames::after(0),
            silent_since: None,
            bytes_before_the_ping: 0,
            bytes_after_the_ping: 0,
            latest_call: 0,
            open_calls: HashSet::new(),
            unread_answers: HashSet::new(),
            client_read_at: now().1,
            end: Box::pin(tokio::time::sleep(limit)),
        }
    }

    fn socket(&mut self) -> Pin<&mut Socket> {
        Pin::new(&mut self.stream.stream)
    }

    fn now(&self) -> std::time::Instant {
        (self.stream.requests.now)().1
    }

    fn has_sent(&mut self, bytes: &[u8]) {
        if bytes.is_empty() {
            return;
        }

        let now = self.now();
        let mut is_read = self.unread_answers.is_empty() || self.sent.is_inside_of_data();
        self.silent_since = self.silent_since.map(|_| now);
        self.bytes_after_the_ping += bytes.len();

        self.sent.follow(bytes, |frame| match frame.kind {
            PING if frame.flags & IS_AN_ANSWER == 0 => {
                self.silent_since = Some(now);
                self.bytes_before_the_ping += std::mem::take(&mut self.bytes_after_the_ping);
            }
            HEADERS if frame.flags & IS_THE_LAST == 0 => {
                if self.open_calls.contains(&frame.call) {
                    self.unread_answers.insert(frame.call);
                }
            }
            DATA if frame.flags & IS_THE_LAST == 0 => is_read = true,
            DATA | HEADERS | RESET => {
                is_read = true;
                self.open_calls.remove(&frame.call);
                self.unread_answers.remove(&frame.call);
            }
            _ => {}
        });

        if is_read {
            self.client_read_at = now;
        }
    }

    fn has_received(&mut self, bytes: &[u8]) {
        let now = self.now();
        self.silent_since = self.silent_since.map(|_| now);

        self.received.follow(bytes, |frame| match frame.kind {
            PING if frame.flags & IS_AN_ANSWER != 0 => {
                self.silent_since = None;
                self.bytes_before_the_ping = 0;
            }
            HEADERS if frame.call > self.latest_call => {
                self.latest_call = frame.call;
                self.open_calls.insert(frame.call);
            }
            RESET => {
                self.open_calls.remove(&frame.call);
                self.unread_answers.remove(&frame.call);
            }
            _ => {}
        });
    }

    fn longest_silence(&self) -> std::time::Duration {
        let seconds = self.bytes_before_the_ping.min(MOST_BYTES_ON_THEIR_WAY) / SLOWEST_READER_IN_BYTES_EACH_SECOND;

        LONGEST_WAIT_FOR_AN_ANSWER + std::time::Duration::from_secs(seconds as u64)
    }

    fn poll_end<T>(&mut self, context: &mut Context<'_>, is_blocked: bool) -> Poll<io::Result<T>> {
        let is_unread = is_blocked || !self.unread_answers.is_empty();
        let end_of_an_answer = is_unread.then(|| self.client_read_at + self.stream.limit);
        let end_of_a_ping = self.silent_since.map(|since| since + self.longest_silence());
        let Some(latest) = end_of_an_answer.into_iter().chain(end_of_a_ping).min() else {
            return Poll::Pending;
        };

        if self.end.deadline() != latest.into() {
            self.end.as_mut().reset(latest.into());
        }

        ready!(std::future::Future::poll(self.end.as_mut(), context));

        if end_of_an_answer == Some(latest) {
            log_an_unread_answer(self.stream.limit);
        } else {
            let line = logs::warn(format_args!("ending a connection: the client did not answer a ping within {:?}", self.longest_silence()));

            eprintln!("{line}");
        }

        Poll::Ready(Err(io::ErrorKind::TimedOut.into()))
    }
}

impl Connected for Connection {
    type ConnectInfo = ();

    fn connect_info(&self) {}
}

impl AsyncRead for Connection {
    fn poll_read(self: Pin<&mut Self>, context: &mut Context<'_>, buffer: &mut ReadBuf<'_>) -> Poll<io::Result<()>> {
        let client = self.get_mut();
        let before = buffer.filled().len();
        let read = Pin::new(&mut client.stream).poll_read(context, buffer);

        if read.is_pending() {
            return client.poll_end(context, false);
        }

        ready!(read)?;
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
        let written = client.socket().poll_write(context, bytes);

        if written.is_pending() {
            return client.poll_end(context, true);
        }

        let count = ready!(written)?;
        client.has_sent(&bytes[..count]);

        Poll::Ready(Ok(count))
    }

    fn poll_write_vectored(self: Pin<&mut Self>, context: &mut Context<'_>, parts: &[io::IoSlice<'_>]) -> Poll<io::Result<usize>> {
        let client = self.get_mut();
        let written = client.socket().poll_write_vectored(context, parts);

        if written.is_pending() {
            return client.poll_end(context, true);
        }

        let count = ready!(written)?;
        let mut unfollowed = count;

        for part in parts {
            let followed = unfollowed.min(part.len());
            client.has_sent(&part[..followed]);
            unfollowed -= followed;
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
        self.get_mut().socket().poll_shutdown(context)
    }
}
{{ end }}`
