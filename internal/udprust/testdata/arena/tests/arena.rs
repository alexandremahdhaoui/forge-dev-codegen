#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

mod common;

use std::collections::HashSet;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use arena::adapter::arena_client::{ArenaUdpClient, ArenaUdpClientConfig, ArenaUdpClientError};
use arena::adapter::entry_verifier_secret::{EntryVerifierSecret, EntryVerifierSecretConfig};
use arena::controller::{
    ControllerError, GameController, SessionController, SessionControllerPorts, SessionControllerWithPorts,
};
use arena::driver::udp::{UdpDriverConfig, UdpDriverError};
use arena::port::arena_client::{ArenaClient, ArenaClientError};
use arena::types::arena_messages::{Hello, Measures as MeasuresMessage, Move as MoveMessage, Nothing, Place as PlaceMessage};
use arena::types::count::Count;
use arena::types::event_stream::{EventList, EventSender, Events};
use arena::types::listener::Listener;
use arena::types::measures::Measures;
use arena::types::place::Place;
use arena::types::step::Step;
use prost::Message;
use tokio::net::UdpSocket;

const ADA: &str = "0123456789abcdef";
const BOB: &str = "fedcba9876543210";
const PATIENCE: Duration = Duration::from_secs(60);

#[derive(Default)]
struct Game {
    listeners: Mutex<Vec<(String, EventSender<Count>)>>,
    moves: Mutex<Vec<Step>>,
    pause: Duration,
    events_at_once: usize,
    kept: Option<Arc<EventList<Count>>>,
}

fn count(total: i64) -> Count {
    let place = Place {
        name: "Hill".to_string(),
        height: 3,
    };

    Count { total, place }
}

impl Game {
    fn count_up(&self, session_id: &str, total: i64) -> Vec<bool> {
        self.listeners
            .lock()
            .unwrap()
            .iter()
            .filter(|(listener, _)| listener == session_id)
            .map(|(_, counts)| counts.send(count(total)))
            .collect()
    }

    fn moves(&self) -> Vec<Step> {
        self.moves.lock().unwrap().clone()
    }
}

impl GameController for Game {
    fn count(&self, input: Listener) -> Result<Events<Count>, ControllerError> {
        if let Some(kept) = &self.kept {
            let events = kept.subscribe("");

            for _ in 0..self.events_at_once {
                kept.add("", count(1));
            }

            return Ok(events);
        }

        let (sender, counts) = Events::channel();
        let listener = String::from_utf8(input.session_id).unwrap();
        let mut listeners = self.listeners.lock().unwrap();
        let hello = i64::try_from(listeners.len()).unwrap();

        for _ in 0..self.events_at_once {
            assert!(sender.send(count(hello)));
        }

        listeners.push((listener, sender));

        Ok(counts)
    }

    fn end(&self, _input: Listener) -> Result<(), ControllerError> {
        Ok(())
    }

    fn leave(&self) -> Result<(), ControllerError> {
        Ok(())
    }

    fn measure(&self, input: Measures) -> Result<Measures, ControllerError> {
        std::thread::sleep(self.pause);

        Ok(input)
    }

    fn r#move(&self, input: Step) -> Result<(), ControllerError> {
        self.moves.lock().unwrap().push(input);

        Ok(())
    }
}

#[derive(Clone, PartialEq, Message)]
struct Text {
    #[prost(string, tag = "1")]
    text: String,
}

#[derive(Clone, PartialEq, Message)]
struct CountMessage {
    #[prost(uint64, tag = "1")]
    total: u64,
    #[prost(message, optional, tag = "2")]
    place: Option<Hill>,
}

#[derive(Clone, PartialEq, Message)]
struct Hill {
    #[prost(string, tag = "1")]
    name: String,
    #[prost(uint32, tag = "2")]
    height: u32,
}

fn hash_of(rpc: &str) -> u8 {
    let hash = format!("sample.arena.v1.Arena/{rpc}")
        .bytes()
        .fold(2_166_136_261u32, |hash, byte| (hash ^ u32::from(byte)).wrapping_mul(16_777_619));

    hash.to_be_bytes().into_iter().fold(0, |folded, byte| folded ^ byte)
}

fn datagram_of(session_id: &str, version: u8, rpc: &str, message: &impl Message) -> Vec<u8> {
    let mut datagram = b"UUID".to_vec();
    datagram.extend(session_id.as_bytes());
    datagram.extend([version, hash_of(rpc)]);
    datagram.extend(message.encode_to_vec());
    datagram
}

fn hello(session_id: &str) -> Vec<u8> {
    datagram_of(session_id, 1, "Hello", &Text { text: "open".to_string() })
}

fn welcome_of(session_id: &str) -> Vec<u8> {
    datagram_of(session_id, 1, "Hello", &Text { text: format!("welcome {session_id}") })
}

fn count_of(session_id: &str, total: u64) -> Vec<u8> {
    let place = Some(Hill {
        name: "Hill".to_string(),
        height: 3,
    });

    datagram_of(session_id, 1, "Count", &CountMessage { total, place })
}

fn sessions() -> Arc<dyn SessionController> {
    let entry_verifier = Arc::new(EntryVerifierSecret::new(EntryVerifierSecretConfig {
        secret: "open".to_string(),
        greeting: "welcome".to_string(),
    }));

    Arc::new(SessionControllerWithPorts::new(SessionControllerPorts { entry_verifier }))
}

struct Server {
    address: String,
    game: Arc<Game>,
    recorded: Arc<common::Recorded>,
}

impl Server {
    async fn start(max_sessions: i64) -> Self {
        Self::start_with(max_sessions, Game::default()).await
    }

    async fn start_with(max_sessions: i64, game: Game) -> Self {
        let game = Arc::new(game);
        let sessions = sessions();
        let config = UdpDriverConfig {
            max_sessions,
            ..UdpDriverConfig::default()
        };
        let recorded = Arc::new(common::Recorded::default());
        let mut driver = common::driver(config, game.clone(), sessions, recorded.clone());
        driver.bind().await.unwrap();

        let address = format!("127.0.0.1:{}", driver.local_port().unwrap());

        tokio::spawn(async move { driver.serve().await.unwrap() });

        Self { address, game, recorded }
    }

    async fn peer(&self) -> Peer {
        let socket = UdpSocket::bind("127.0.0.1:0").await.unwrap();
        socket.connect(&self.address).await.unwrap();

        Peer { socket }
    }

    fn client(&self, session_id: &str) -> ArenaUdpClient {
        ArenaUdpClient::new(ArenaUdpClientConfig {
            address: self.address.clone(),
            session_id: session_id.to_string(),
            time_limit: PATIENCE,
            max_concurrent_calls: None,
            max_idle_ms: 60_000,
        })
        .unwrap()
    }
}

struct Peer {
    socket: UdpSocket,
}

impl Peer {
    async fn receive(&self) -> Vec<u8> {
        let mut buffer = [0u8; 1024];
        let length = tokio::time::timeout(PATIENCE, self.socket.recv(&mut buffer)).await.expect("a datagram").unwrap();

        buffer[..length].to_vec()
    }

    async fn send(&self, datagram: &[u8]) {
        self.socket.send(datagram).await.unwrap();
    }

    async fn answers_to(&self, datagram: &[u8]) -> Vec<Vec<u8>> {
        let mut probe = b"UUID".to_vec();
        probe.extend([0; 18]);

        self.send(datagram).await;
        self.send(&probe).await;

        let mut answers = vec![];

        loop {
            let answer = self.receive().await;

            if answer == probe {
                return answers;
            }

            answers.push(answer);
        }
    }

    async fn enter(&self, session_id: &str) {
        assert_eq!(self.answers_to(&hello(session_id)).await, [welcome_of(session_id)]);
    }
}

fn measures() -> MeasuresMessage {
    MeasuresMessage {
        flag: true,
        raw: vec![0, 255],
        ratio: 1.5,
        share: 0.25,
        fixed_small: u32::MAX,
        fixed_large: 1 << 40,
        small: i32::MIN,
        large: i64::MIN,
        signed_fixed_small: i32::MAX,
        signed_fixed_large: i64::MAX,
        signed_small: -1,
        signed_large: -2,
        count: 3,
        total: i64::MAX.unsigned_abs(),
        r#type: " text ".to_string(),
        place: Some(PlaceMessage {
            name: "Hill".to_string(),
            height: 7,
        }),
    }
}

fn measure_with(label: usize) -> Vec<u8> {
    #[derive(Clone, PartialEq, Message)]
    struct Label {
        #[prost(string, tag = "15")]
        label: String,
    }

    datagram_of(ADA, 1, "Measure", &Label { label: "a".repeat(label) })
}

#[tokio::test(flavor = "multi_thread")]
async fn a_client_enters_and_every_scalar_comes_back_as_it_was_sent() {
    let server = Server::start(64).await;
    let client = server.client(ADA);
    let secret = "open".to_string();

    assert_eq!(client.hello(Hello { secret }).unwrap().greeting, format!("welcome {ADA}"));
    assert_eq!(client.measure(measures()).unwrap(), measures());
    assert_eq!(client.leave(Nothing {}).unwrap(), Nothing {});
}

#[tokio::test(flavor = "multi_thread")]
async fn a_server_answers_after_six_hundred_slow_requests_at_once() {
    let pause = Duration::from_millis(5);
    let server = Server::start_with(64, Game { pause, ..Game::default() }).await;
    let peer = server.peer().await;

    peer.enter(ADA).await;

    for _ in 0..600 {
        peer.send(&measure_with(1)).await;
    }

    let last = async {
        loop {
            peer.send(&measure_with(2)).await;

            while let Ok(answer) = tokio::time::timeout(Duration::from_secs(1), peer.receive()).await {
                if answer == measure_with(2) {
                    return;
                }
            }
        }
    };

    tokio::time::timeout(PATIENCE, last).await.expect("an answer to the last request");
}

#[tokio::test(flavor = "multi_thread", worker_threads = 1)]
async fn a_method_that_waits_does_not_stop_the_other_work_of_the_program() {
    let pause = Duration::from_secs(4);
    let server = Server::start_with(64, Game { pause, ..Game::default() }).await;
    let peer = server.peer().await;

    peer.enter(ADA).await;
    peer.send(&measure_with(1)).await;
    std::thread::sleep(Duration::from_millis(500));

    tokio::spawn(tokio::time::sleep(Duration::from_millis(1))).await.unwrap();

    let early = tokio::time::timeout(Duration::from_millis(100), peer.receive()).await;
    assert!(early.is_err(), "the other work ends only after the method answered {early:?}");
    assert_eq!(peer.receive().await, measure_with(1));
}

#[tokio::test(flavor = "multi_thread")]
async fn a_client_that_gets_no_answer_fails_after_its_time() {
    let server = Server::start(64).await;
    let client = ArenaUdpClient::new(ArenaUdpClientConfig {
        address: server.address.clone(),
        session_id: ADA.to_string(),
        time_limit: Duration::from_millis(50),
        max_concurrent_calls: None,
        max_idle_ms: 60_000,
    })
    .unwrap();
    let error = client.hello(Hello { secret: "wrong".to_string() }).unwrap_err();

    assert!(
        matches!(&error, ArenaClientError::Runtime { operation, message, source: Some(_) } if operation == "Hello" && message == "no answer came within the timeLimit of 50ms"),
        "{error:?}"
    );
}

#[tokio::test(flavor = "multi_thread")]
async fn a_call_above_the_limit_sends_nothing_and_its_waiting_time_counts() {
    let silent = UdpSocket::bind("127.0.0.1:0").await.unwrap();
    let time_limit = Duration::from_secs(2);
    let client = Arc::new(
        ArenaUdpClient::new(ArenaUdpClientConfig {
            address: silent.local_addr().unwrap().to_string(),
            session_id: ADA.to_string(),
            time_limit,
            max_concurrent_calls: Some(2),
            max_idle_ms: 60_000,
        })
        .unwrap(),
    );
    let started = Instant::now();
    let calls: Vec<_> = (0..3)
        .map(|_| {
            let client = client.clone();

            tokio::spawn(async move { client.hello(Hello { secret: "wrong".to_string() }) })
        })
        .collect();
    let mut buffer = [0u8; 1024];
    let mut sent = 0;

    while tokio::time::timeout(time_limit / 4, silent.recv(&mut buffer)).await.is_ok() {
        sent += 1;
    }

    assert_eq!(sent, 2, "the third call waits for a free place");

    for call in calls {
        let error = call.await.unwrap().unwrap_err();

        assert!(
            matches!(&error, ArenaClientError::Runtime { message, .. } if message == "no answer came within the timeLimit of 2s"),
            "{error:?}"
        );
    }

    let waited = started.elapsed();
    assert!(waited >= time_limit && waited < time_limit * 2, "{waited:?}");
}

#[tokio::test(flavor = "multi_thread")]
async fn a_place_is_free_again_after_each_call() {
    let server = Server::start(64).await;
    let client = ArenaUdpClient::new(ArenaUdpClientConfig {
        address: server.address.clone(),
        session_id: ADA.to_string(),
        time_limit: PATIENCE,
        max_concurrent_calls: Some(1),
        max_idle_ms: 60_000,
    })
    .unwrap();

    for _ in 0..3 {
        client.hello(Hello { secret: "open".to_string() }).unwrap();
    }
}

#[test]
fn a_client_refuses_a_session_id_of_another_length() {
    for (session_id, length) in [("", 0), ("short", 5), ("0123456789abcdefg", 17)] {
        let config = ArenaUdpClientConfig {
            address: "127.0.0.1:1".to_string(),
            session_id: session_id.to_string(),
            time_limit: Duration::from_millis(1),
            max_concurrent_calls: None,
            max_idle_ms: 60_000,
        };

        assert!(
            matches!(ArenaUdpClient::new(config), Err(ArenaUdpClientError::SessionId { length: refused }) if refused == length),
            "{session_id:?}"
        );
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_message_that_does_not_fit_into_a_datagram_is_refused_by_the_client() {
    let server = Server::start(64).await;
    let place = Some(PlaceMessage {
        name: "a".repeat(600),
        height: 1,
    });
    let error = server.client(ADA).r#move(MoveMessage { mood: "calm".to_string(), place }).unwrap_err();

    assert!(error.to_string().contains("at most 508 bytes fit"), "{error}");
}

#[tokio::test(flavor = "multi_thread")]
async fn a_session_opens_only_after_the_controller_accepts_the_hello() {
    let server = Server::start(64).await;
    let peer = server.peer().await;
    let wrong = datagram_of(ADA, 1, "Hello", &Text { text: "wrong".to_string() });

    assert!(peer.answers_to(&measure_with(1)).await.is_empty());
    assert!(peer.answers_to(&wrong).await.is_empty());
    assert!(peer.answers_to(&measure_with(1)).await.is_empty());

    peer.enter(ADA).await;

    assert_eq!(peer.answers_to(&measure_with(1)).await, [measure_with(1)]);

    let messages = server.recorded.messages.lock().unwrap();
    let recorded: Vec<_> = messages
        .iter()
        .map(|message| (message.operation, message.is_failed, message.opened_trace.is_some()))
        .collect();

    assert_eq!(recorded, [(Some("Hello"), true, true), (Some("Hello"), false, true), (Some("Measure"), false, false)]);
    assert_eq!(*server.recorded.sessions.lock().unwrap(), [1]);
}

#[tokio::test(flavor = "multi_thread")]
async fn a_controller_reads_the_session_id_and_a_method_without_an_answer_sends_nothing() {
    let server = Server::start(64).await;
    let peer = server.peer().await;
    peer.enter(ADA).await;

    #[derive(Clone, PartialEq, Message)]
    struct MoveOnTheWire {
        #[prost(string, tag = "1")]
        mood: String,
        #[prost(message, optional, tag = "2")]
        place: Option<Hill>,
    }

    let place = Some(Hill {
        name: "Hill".to_string(),
        height: 3,
    });

    for (mood, place) in [("very-loud", place.clone()), ("wild", place), ("calm", None)] {
        let mood = mood.to_string();

        assert!(peer.answers_to(&datagram_of(ADA, 1, "Move", &MoveOnTheWire { mood, place })).await.is_empty());
    }

    let moves = server.game.moves();
    assert_eq!(moves.len(), 1, "{moves:?}");
    assert_eq!(moves[0].sender, ADA.as_bytes());
    assert_eq!((moves[0].mood.as_str(), moves[0].place.height), ("very-loud", 3));
}

#[tokio::test(flavor = "multi_thread")]
async fn an_event_reaches_only_its_session_at_the_latest_address_of_the_session() {
    let server = Server::start(64).await;
    let (ada, bob) = (server.peer().await, server.peer().await);
    ada.enter(ADA).await;
    bob.enter(BOB).await;

    assert_eq!(server.game.count_up(ADA, 1), [true]);
    assert_eq!(ada.receive().await, count_of(ADA, 1));

    let moved = server.peer().await;
    assert_eq!(moved.answers_to(&measure_with(1)).await, [measure_with(1)]);

    assert_eq!(server.game.count_up(ADA, 2), [true]);
    assert_eq!(moved.receive().await, count_of(ADA, 2));

    assert_eq!(server.game.count_up(BOB, 3), [true]);
    assert_eq!(bob.receive().await, count_of(BOB, 3));
    assert!(ada.answers_to(&[]).await.is_empty());
}

#[tokio::test(flavor = "multi_thread")]
async fn a_second_hello_ends_the_events_of_the_first_one() {
    let server = Server::start(64).await;
    let (first, second) = (server.peer().await, server.peer().await);
    first.enter(ADA).await;
    second.enter(ADA).await;

    let deadline = tokio::time::Instant::now() + PATIENCE;

    while server.game.count_up(ADA, 1) != [false, true] {
        assert!(tokio::time::Instant::now() < deadline, "the first stream never ended");
        tokio::time::sleep(Duration::from_millis(100)).await;
    }

    assert_eq!(second.receive().await, count_of(ADA, 1));
    assert!(first.answers_to(&[]).await.is_empty());
}

#[tokio::test(flavor = "multi_thread")]
async fn a_session_that_is_too_far_behind_continues_with_a_new_event() {
    let kept = Arc::new(EventList::new("a".to_string(), 1000));
    let game = Game {
        kept: Some(kept.clone()),
        events_at_once: 1000,
        ..Game::default()
    };
    let server = Server::start_with(64, game).await;
    let ada = server.peer().await;
    ada.enter(ADA).await;

    let deadline = tokio::time::Instant::now() + PATIENCE;

    loop {
        assert!(tokio::time::Instant::now() < deadline, "the session gets no new event");
        kept.add("", count(2));

        if let Ok(event) = tokio::time::timeout(Duration::from_millis(100), ada.receive()).await {
            assert_eq!(event, count_of(ADA, 2));
            return;
        }
    }
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn each_session_sends_at_most_one_event_after_the_next_hello() {
    let events_at_once = 100;
    let server = Server::start_with(64, Game { events_at_once, ..Game::default() }).await;
    let peer = server.peer().await;
    let mut sessions_with_a_late_event = HashSet::new();

    for hellos in 0..200 {
        let (mut is_welcome, mut new_events) = (false, 0);
        peer.send(&hello(ADA)).await;

        while new_events < 10 {
            let datagram = peer.receive().await;

            if datagram == welcome_of(ADA) {
                is_welcome = true;
            } else if datagram == count_of(ADA, hellos) {
                new_events += 1;
            } else {
                let session = (0..hellos)
                    .rev()
                    .find(|old| datagram == count_of(ADA, *old))
                    .expect("an event of a session");
                let has_ended = is_welcome || session + 1 < hellos;

                assert!(
                    !has_ended || sessions_with_a_late_event.insert(session),
                    "the session of hello {session} sent a second event after hello {hellos}"
                );
            }
        }

        assert!(is_welcome, "hello {hellos} got events and no answer");
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_full_driver_refuses_a_new_session_and_still_accepts_a_known_one() {
    let server = Server::start(1).await;
    let peer = server.peer().await;
    peer.enter(ADA).await;

    assert!(peer.answers_to(&hello(BOB)).await.is_empty());

    peer.enter(ADA).await;
}

#[tokio::test(flavor = "multi_thread")]
async fn a_datagram_that_breaks_the_frame_gets_no_answer() {
    let server = Server::start(64).await;
    let peer = server.peer().await;
    peer.enter(ADA).await;

    let mut magic = measure_with(1);
    magic[0] = b'X';
    let version = datagram_of(ADA, 2, "Measure", &Text::default());
    let unknown = datagram_of(ADA, 1, "Fly", &Text::default());
    let event = datagram_of(ADA, 1, "Count", &Text::default());
    let mut message = datagram_of(ADA, 1, "Measure", &Text::default());
    message.push(255);
    let short = measure_with(1)[..21].to_vec();

    for datagram in [magic, version, unknown, event, message, short, measure_with(600)] {
        assert!(peer.answers_to(&datagram).await.is_empty(), "{datagram:?}");
    }

    assert_eq!(peer.answers_to(&measure_with(480)).await, [measure_with(480)]);
    assert_eq!(measure_with(483).len(), 508);
    assert_eq!(peer.answers_to(&measure_with(483)).await, [measure_with(483)]);
}

#[tokio::test(flavor = "multi_thread")]
async fn a_text_that_is_not_valid_utf_8_gets_no_answer() {
    const TYPE_OF_MEASURES: u8 = 15 << 3 | 2;

    let server = Server::start(64).await;
    let peer = server.peer().await;
    peer.enter(ADA).await;

    for (letter, answers) in [(b'a', 1), (0xff, 0)] {
        let mut datagram = datagram_of(ADA, 1, "Measure", &Text::default());
        datagram.extend([TYPE_OF_MEASURES, 1, letter]);

        assert_eq!(peer.answers_to(&datagram).await.len(), answers, "{datagram:?}");
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_driver_without_a_place_for_a_session_does_not_start() {
    let game: Arc<dyn GameController> = Arc::new(Game::default());
    let sessions = sessions();
    let config = UdpDriverConfig {
        max_sessions: 0,
        ..UdpDriverConfig::default()
    };
    let mut driver = common::driver(config, game, sessions, Arc::default());

    assert!(matches!(driver.local_port(), Err(UdpDriverError::NotBound { .. })));
    assert!(matches!(driver.bind().await, Err(UdpDriverError::MaxSessions { max_sessions: 0 })));
}

#[tokio::test(flavor = "multi_thread")]
async fn an_address_that_cannot_be_read_is_never_shown() {
    let config = UdpDriverConfig {
        addr: "typed-secret".to_string(),
        ..UdpDriverConfig::default()
    };
    let mut driver = common::driver(config, Arc::new(Game::default()), sessions(), Arc::default());

    assert_eq!(
        driver.bind().await.unwrap_err().to_string(),
        "binding the udp driver to an address that is not shown because it may contain a secret, expected an IP address with a port like 127.0.0.1:8080"
    );
}
