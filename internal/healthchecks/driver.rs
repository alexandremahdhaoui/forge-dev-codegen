use std::io::{Error, ErrorKind, Result};
use std::panic::{catch_unwind, AssertUnwindSafe};
use std::sync::{Arc, OnceLock};
use std::time::Duration;

use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::{TcpListener, TcpStream};
use tokio::sync::watch::Receiver;

const END_OF_HEAD: &[u8] = b"\r\n\r\n";
const LONGEST_REQUEST: usize = 8192;
const LONGEST_WAIT: Duration = Duration::from_secs(1);
const PAUSE_AFTER_A_FAILURE: Duration = Duration::from_millis(100);

type Stopped = Arc<OnceLock<Receiver<()>>>;

pub struct HealthDriver {
    stopped: Stopped,
}

impl HealthDriver {
    pub fn start(address: &str, after_a_crash: fn() -> !) -> Result<Self> {
        let listener = std::net::TcpListener::bind(address)?;
        listener.set_nonblocking(true)?;

        let stopped = Stopped::default();
        let watched = stopped.clone();
        let (ready, prepared) = std::sync::mpsc::channel();

        std::thread::Builder::new().name("health".to_string()).spawn(move || {
            let listening = tokio::runtime::Builder::new_current_thread()
                .enable_all()
                .build()
                .and_then(|runtime| {
                    let listener = runtime.block_on(async { TcpListener::from_std(listener) })?;

                    Ok((runtime, listener))
                });

            match listening {
                Ok((runtime, listener)) => {
                    let _ = ready.send(Ok(()));

                    let ended = catch_unwind(AssertUnwindSafe(|| {
                        runtime.block_on(answer_each(listener, watched))
                    }));

                    if ended.is_err() {
                        after_a_crash();
                    }
                }
                Err(error) => {
                    let _ = ready.send(Err(error));
                }
            }
        })?;

        prepared.recv().map_err(Error::other)??;

        Ok(Self { stopped })
    }

    pub fn ready_until(&self, stopped: Receiver<()>) {
        let _ = self.stopped.set(stopped);
    }
}

async fn answer_each(listener: TcpListener, stopped: Stopped) {
    loop {
        match listener.accept().await {
            Ok((connection, _)) => {
                tokio::spawn(answer_in_time(connection, stopped.clone()));
            }
            Err(error) => {
                eprintln!("{}", logs::error(format_args!("accepting no health check for {PAUSE_AFTER_A_FAILURE:?}: {error}")));
                tokio::time::sleep(PAUSE_AFTER_A_FAILURE).await;
            }
        }
    }
}

async fn answer_in_time(connection: TcpStream, stopped: Stopped) {
    if tokio::time::timeout(LONGEST_WAIT, answer(connection, stopped)).await.is_err() {
        eprintln!("{}", logs::warn(format_args!("ending a health check: it took longer than {LONGEST_WAIT:?}")));
    }
}

async fn answer(mut connection: TcpStream, stopped: Stopped) -> Result<()> {
    let head = head_of(&mut connection).await?;
    let is_ready = stopped
        .get()
        .is_some_and(|stopped| matches!(stopped.has_changed(), Ok(false)));

    connection.write_all(answer_to(&head, is_ready).as_bytes()).await?;
    connection.shutdown().await
}

async fn head_of(connection: &mut TcpStream) -> Result<String> {
    let mut head = Vec::new();
    let mut searched = 0;

    while !head[searched..].windows(END_OF_HEAD.len()).any(|part| part == END_OF_HEAD) {
        if head.len() > LONGEST_REQUEST {
            eprintln!("{}", logs::warn(format_args!("ending a health check: its request is longer than {LONGEST_REQUEST} bytes")));

            return Err(ErrorKind::InvalidData.into());
        }

        searched = head.len().saturating_sub(END_OF_HEAD.len());

        if connection.read_buf(&mut head).await? == 0 {
            return Err(ErrorKind::UnexpectedEof.into());
        }
    }

    Ok(String::from_utf8_lossy(&head).into_owned())
}

fn answer_to(head: &str, is_ready: bool) -> String {
    let mut words = head.split(' ');
    let method = words.next().unwrap_or_default();
    let target = words.next().unwrap_or_default();

    let (status, text) = match target.split('?').next().unwrap_or_default() {
        "/healthz" => ("200 OK", "ok"),
        "/readyz" if is_ready => ("200 OK", "ok"),
        "/readyz" => ("500 Internal Server Error", "not ready"),
        _ => ("404 Not Found", "not found"),
    };

    let body = if method == "HEAD" { "" } else { text };

    format!(
        "HTTP/1.1 {status}\r\ncontent-type: text/plain; charset=utf-8\r\ncontent-length: {}\r\nconnection: close\r\n\r\n{body}",
        text.len()
    )
}
