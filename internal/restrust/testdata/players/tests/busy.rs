#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

mod common;

use std::future::Future;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::Arc;
use std::time::{Duration, Instant};

use axum::extract::{Path, State};
use axum::routing::get;
use axum::{Json, Router};
use players::adapter::note_event_memory_feed::{NoteEventMemoryFeed, NoteEventMemoryFeedConfig};
use players::adapter::note_memory::{NoteMemoryStore, NoteMemoryStoreConfig};
use players::adapter::places_client::{PlacesRestClient, PlacesRestClientConfig};
use players::controller::{
    AuthenticationControllerImpl, AuthenticationControllerPorts, ControllerError, NoteControllerPorts,
    NoteControllerWithPorts, PlayerControllerPorts, PlayerControllerWithPorts, SlipController, SlipControllerPorts,
    SlipControllerWithPorts,
};
use players::driver::{players as players_driver, rest as notes_driver};
use players::port::ticket_verifier::{TicketVerifier, TicketVerifierError};
use players::types::echo_slip::EchoSlip;
use players::types::place::Place;
use players::types::slip::Slip;
use players::types::subject::Subject;
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::TcpStream;
use tokio::sync::oneshot;

const REQUESTS: usize = 600;
const STREAMS: usize = 600;
const OPEN_REQUESTS: u32 = 256;
const PAUSE: Duration = Duration::from_secs(4);
const LONGEST_ANSWER: Duration = Duration::from_secs(40);

#[derive(Clone, Default)]
struct Behind {
    running: Arc<AtomicUsize>,
    most: Arc<AtomicUsize>,
    awaited: usize,
}

impl Behind {
    fn until_every_place_is_taken() -> Self {
        Self {
            awaited: OPEN_REQUESTS as usize,
            ..Self::default()
        }
    }
}

async fn slow_place(State(behind): State<Behind>, Path(name): Path<String>) -> Json<serde_json::Value> {
    behind.most.fetch_max(behind.running.fetch_add(1, Ordering::SeqCst) + 1, Ordering::SeqCst);

    let end = Instant::now() + LONGEST_ANSWER / 2;
    while behind.most.load(Ordering::SeqCst) < behind.awaited && Instant::now() < end {
        tokio::time::sleep(Duration::from_millis(10)).await;
    }

    tokio::time::sleep(PAUSE).await;
    behind.running.fetch_sub(1, Ordering::SeqCst);

    Json(serde_json::json!({ "name": name }))
}

fn on_its_own_runtime<T: Send + 'static>(work: impl Future<Output = T> + Send + 'static) -> oneshot::Receiver<T> {
    let (send, answer) = oneshot::channel();

    std::thread::spawn(move || {
        let runtime = tokio::runtime::Runtime::new().unwrap();
        let _ = send.send(runtime.block_on(work));
    });

    answer
}

async fn slow_server(behind: Behind) -> String {
    let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
    let url = format!("http://{}", listener.local_addr().unwrap());
    listener.set_nonblocking(true).unwrap();

    drop(on_its_own_runtime(async move {
        let router = Router::new().route("/places/{name}", get(slow_place)).with_state(behind);

        axum::serve(tokio::net::TcpListener::from_std(listener).unwrap(), router).await.unwrap();
    }));

    url
}

async fn players(behind: &Behind) -> String {
    let places_client = PlacesRestClient::new(PlacesRestClientConfig {
        base_url: slow_server(behind.clone()).await,
        time_limit: LONGEST_ANSWER,
        max_concurrent_calls: None,
    });

    players_with(Arc::new(SlipControllerWithPorts::new(SlipControllerPorts {
        places_client: Arc::new(places_client),
    })))
    .await
}

struct SleepingSlips;

impl SlipController for SleepingSlips {
    fn echo(&self, _: EchoSlip) -> Result<Slip, ControllerError> {
        unreachable!("no test sends a slip")
    }

    fn find_place(&self, input: Place) -> Result<Place, ControllerError> {
        std::thread::sleep(PAUSE);

        Ok(input)
    }
}

fn players_driver_with(slips: Arc<dyn SlipController>) -> players_driver::HttpDriver {
    players_driver::HttpDriver::new(players_driver::HttpDriverParts {
        config: players_driver::HttpDriverConfig {
            addr: "127.0.0.1:0".to_string(),
            open_requests: OPEN_REQUESTS,
            request_time_limit: Duration::from_secs(30),
        },
        random_number: common::random_number,
        now: common::now,
        player_controller: Arc::new(PlayerControllerWithPorts::new(PlayerControllerPorts {})),
        slip_controller: slips,
        observability_controller: Arc::new(common::NothingRecorded),
    })
}

async fn players_with(slips: Arc<dyn SlipController>) -> String {
    let mut driver = players_driver_with(slips);
    driver.bind().await.unwrap();

    let address = format!("127.0.0.1:{}", driver.local_port().unwrap());

    tokio::spawn(async move { driver.serve().await.unwrap() });

    address
}

struct Everybody {
    pause: Duration,
}

impl TicketVerifier for Everybody {
    fn verify(&self, ticket: &str) -> Result<Subject, TicketVerifierError> {
        std::thread::sleep(self.pause);

        Ok(Subject { id: ticket.to_string() })
    }
}

async fn notes(pause: Duration) -> String {
    let feed = Arc::new(NoteEventMemoryFeed::new(NoteEventMemoryFeedConfig { kept_events: "8MB".to_string() }).unwrap());
    let store = NoteMemoryStore::new(NoteMemoryStoreConfig { capacity: 8 }, &Default::default(), feed.clone()).unwrap();
    let mut driver = notes_driver::HttpDriver::new(notes_driver::HttpDriverParts {
        config: notes_driver::HttpDriverConfig {
            addr: "127.0.0.1:0".to_string(),
            open_requests: OPEN_REQUESTS,
            request_time_limit: Duration::from_secs(30),
        },
        random_number: common::random_number,
        now: common::now,
        authentication_controller: Arc::new(AuthenticationControllerImpl::new(AuthenticationControllerPorts {
            ticket_verifier: Arc::new(Everybody { pause }),
        })),
        note_controller: Arc::new(NoteControllerWithPorts::new(NoteControllerPorts {
            note_event_subscribe: feed,
            note_store: Arc::new(store),
        })),
        observability_controller: Arc::new(common::NothingRecorded),
    });
    driver.bind().await.unwrap();

    let address = format!("127.0.0.1:{}", driver.local_port().unwrap());

    tokio::spawn(async move { driver.serve().await.unwrap() });

    address
}

async fn sent(address: &str, target: &str) -> TcpStream {
    let mut stream = TcpStream::connect(address).await.unwrap();
    let request = format!("GET {target} HTTP/1.1\r\nhost: a\r\nconnection: close\r\nauthorization: Bearer ada\r\n\r\n");
    stream.write_all(request.as_bytes()).await.unwrap();

    stream
}

async fn status(address: &str, target: &str) -> String {
    let answer = async {
        let mut answer = String::new();
        sent(address, target).await.read_to_string(&mut answer).await.unwrap();

        answer
    };

    match tokio::time::timeout(LONGEST_ANSWER, answer).await {
        Ok(answer) => answer.chars().take(12).collect(),
        Err(_) => "no answer".to_string(),
    }
}

async fn many(address: String, target: &'static str) -> Vec<String> {
    let mut asked = tokio::task::JoinSet::new();

    for _ in 0..REQUESTS {
        let address = address.clone();
        asked.spawn(async move { status(&address, target).await });
    }

    asked.join_all().await
}

fn check_the_limit(answers: &[String], behind: &Behind) {
    let count = |status: &str| answers.iter().filter(|answer| *answer == status).count();
    let (answered, refused) = (count("HTTP/1.1 200"), count("HTTP/1.1 503"));

    assert_eq!(answered + refused, REQUESTS, "{answers:?}");
    assert!(answered >= OPEN_REQUESTS as usize && refused > 0, "{answered} answered and {refused} refused");
    assert_eq!(behind.most.load(Ordering::SeqCst), OPEN_REQUESTS as usize);
}

fn work_of_the_server() -> Duration {
    let runtime = tokio::runtime::Handle::current().metrics();

    (0..runtime.num_workers()).map(|worker| runtime.worker_total_busy_duration(worker)).sum()
}

#[tokio::test(flavor = "multi_thread")]
async fn a_server_refuses_each_request_above_its_limit_and_answers_again_afterwards() {
    let behind = Behind::until_every_place_is_taken();
    let address = players(&behind).await;
    let busy = on_its_own_runtime(many(address.clone(), "/places/a"));

    while behind.running.load(Ordering::SeqCst) < OPEN_REQUESTS as usize {
        tokio::time::sleep(Duration::from_millis(10)).await;
    }

    let mut refused = String::new();
    sent(&address, "/places/secret-place").await.read_to_string(&mut refused).await.unwrap();

    assert!(refused.starts_with("HTTP/1.1 503"), "{refused}");
    assert!(refused.ends_with(r#"{"status":503,"title":"Service Unavailable","type":"about:blank"}"#), "{refused}");
    assert_eq!(status(&address, "/unknown").await, "HTTP/1.1 404");

    check_the_limit(&busy.await.unwrap(), &behind);
    assert_eq!(status(&address, "/places/a").await, "HTTP/1.1 200");
}

#[tokio::test(flavor = "multi_thread")]
async fn a_handler_whose_client_left_uses_no_processor_time_while_it_waits() {
    let address = players(&Behind::default()).await;
    let left = sent(&address, "/places/left").await;

    tokio::time::sleep(Duration::from_millis(500)).await;
    drop(left);
    tokio::time::sleep(Duration::from_millis(100)).await;

    let before = work_of_the_server();
    tokio::time::sleep(Duration::from_secs(1)).await;
    let worked = work_of_the_server() - before;

    assert!(worked < Duration::from_millis(300), "the server works {worked:?} in one second for a client that left");
}

#[derive(Default)]
struct CountedSlips {
    echoed: AtomicUsize,
    found: AtomicUsize,
}

impl SlipController for CountedSlips {
    fn echo(&self, _: EchoSlip) -> Result<Slip, ControllerError> {
        self.echoed.fetch_add(1, Ordering::SeqCst);

        Err(ControllerError::reason_is_stale())
    }

    fn find_place(&self, input: Place) -> Result<Place, ControllerError> {
        self.found.fetch_add(1, Ordering::SeqCst);

        Ok(input)
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn each_request_that_arrived_completely_runs_when_its_client_left_at_once() {
    const CLIENTS: usize = 40;

    let slips = Arc::new(CountedSlips::default());
    let mut driver = players_driver_with(slips.clone());
    driver.bind().await.unwrap();

    let address = format!("127.0.0.1:{}", driver.local_port().unwrap());
    let slip = r#"{"text":"a","pinned":null,"mood":null,"count":null,"tags":[],"place":null}"#;
    let without_a_body = "GET /places/a HTTP/1.1\r\nhost: a\r\n\r\n".to_string();
    let with_a_body = format!(
        "POST /slips/a HTTP/1.1\r\nhost: a\r\ncontent-type: application/json\r\ncontent-length: {}\r\n\r\n{slip}",
        slip.len()
    );
    let half_a_body = with_a_body[..with_a_body.len() - 1].to_string();

    for request in [&without_a_body, &with_a_body, &half_a_body] {
        for _ in 0..CLIENTS {
            let mut client = TcpStream::connect(&address).await.unwrap();
            client.write_all(request.as_bytes()).await.unwrap();
        }
    }

    tokio::spawn(async move { driver.serve().await.unwrap() });

    let end = Instant::now() + LONGEST_ANSWER;
    let count = || (slips.found.load(Ordering::SeqCst), slips.echoed.load(Ordering::SeqCst));

    while count() != (CLIENTS, CLIENTS) && Instant::now() < end {
        tokio::time::sleep(Duration::from_millis(10)).await;
    }

    tokio::time::sleep(Duration::from_millis(500)).await;
    assert_eq!(count(), (CLIENTS, CLIENTS), "the requests that found a place and echoed a slip");
}

async fn all_that_arrives_after_the_client_ends(address: &str, request: &str) -> (String, Duration) {
    let mut client = TcpStream::connect(address).await.unwrap();
    let mut answer = String::new();
    client.write_all(request.as_bytes()).await.unwrap();
    tokio::time::sleep(Duration::from_millis(500)).await;

    let ended = Instant::now();
    client.shutdown().await.unwrap();
    tokio::time::timeout(LONGEST_ANSWER, client.read_to_string(&mut answer)).await.unwrap().unwrap();

    (answer, ended.elapsed())
}

#[tokio::test(flavor = "multi_thread")]
async fn a_connection_closes_directly_when_its_client_ends_and_no_method_runs() {
    let slips = players_with(Arc::new(SleepingSlips)).await;
    let notes = notes(Duration::ZERO).await;
    let stream = "GET /authors/bob/notes/stream HTTP/1.1\r\nhost: a\r\nauthorization: Bearer ada\r\n\r\n";

    for (address, request, start) in [
        (&slips, "", ""),
        (&slips, "GET /places/a HTTP", ""),
        (&notes, stream, "HTTP/1.1 200"),
    ] {
        let (answer, waited) = all_that_arrives_after_the_client_ends(address, request).await;

        assert!(answer.starts_with(start) && (answer.is_empty() == start.is_empty()), "{request}: {answer}");
        assert!(waited < Duration::from_secs(1), "{request}: {waited:?}");
    }

    let (answer, waited) = all_that_arrives_after_the_client_ends(&slips, "GET /places/a HTTP/1.1\r\nhost: a\r\n\r\n").await;

    assert!(answer.starts_with("HTTP/1.1 200") && answer.ends_with(r#"{"name":"a"}"#), "{answer}");
    assert!(waited < PAUSE + Duration::from_secs(1), "{waited:?}");
}

#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn a_method_or_a_login_that_waits_on_each_worker_thread_does_not_stop_another_request() {
    let slips = players_with(Arc::new(SleepingSlips)).await;
    let notes = notes(PAUSE).await;

    for (address, slow, answer) in [
        (slips, "/places/a", "HTTP/1.1 200"),
        (notes, "/authors/bob/notes/stream", "HTTP/1.1 200"),
    ] {
        let mut waiting: Vec<_> = (0..8)
            .map(|_| {
                let address = address.clone();
                on_its_own_runtime(async move {
                    let mut start = [0; 12];
                    sent(&address, slow).await.read_exact(&mut start).await.unwrap();

                    String::from_utf8(start.to_vec()).unwrap()
                })
            })
            .collect();

        std::thread::sleep(Duration::from_millis(500));

        let other = on_its_own_runtime(async move { status(&address, "/unknown").await });

        assert_eq!(other.await.unwrap(), "HTTP/1.1 404");
        for start in &mut waiting {
            assert_eq!(start.try_recv(), Err(oneshot::error::TryRecvError::Empty), "{slow} answers before the other request");
        }

        for start in waiting {
            assert_eq!(start.await.unwrap(), answer);
        }
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn open_streams_do_not_stop_a_request() {
    let behind = Behind::until_every_place_is_taken();
    let (players, notes) = (players(&behind).await, notes(Duration::ZERO).await);
    let mut streams = Vec::new();

    for _ in 0..STREAMS {
        let mut stream = sent(&notes, "/authors/bob/notes/stream").await;
        let mut start = [0; 12];
        tokio::time::timeout(LONGEST_ANSWER, stream.read_exact(&mut start)).await.unwrap().unwrap();

        assert_eq!(&start, b"HTTP/1.1 200");
        streams.push(stream);
    }

    assert_eq!(status(&notes, "/authors/bob/notes").await, "HTTP/1.1 200");
    check_the_limit(&on_its_own_runtime(many(players, "/places/a")).await.unwrap(), &behind);
    assert_eq!(status(&notes, "/authors/bob/notes").await, "HTTP/1.1 200");
}
