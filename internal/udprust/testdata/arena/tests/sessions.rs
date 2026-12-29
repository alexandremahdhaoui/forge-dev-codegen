#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

mod common;

use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::mpsc::{channel, Sender};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use arena::adapter::arena_client::{ArenaUdpClient, ArenaUdpClientConfig, ArenaUdpClientError};
use arena::controller::{ControllerError, GameController, SessionController};
use arena::driver::udp::{UdpDriverConfig, UdpDriverError};
use arena::port::arena_client::{ArenaClient, ArenaClientError};
use arena::types::arena_messages::{Hello, Measures as MeasuresMessage, Nothing};
use arena::types::count::Count;
use arena::types::entry::Entry;
use arena::types::event_stream::{EventSender, Events};
use arena::types::listener::Listener;
use arena::types::measures::Measures;
use arena::types::observability::OpenedTrace;
use arena::types::place::Place;
use arena::types::request_ids::RequestIds;
use arena::types::step::Step;
use arena::types::welcome::Welcome;
use tokio::net::UdpSocket;

const ADA: &str = "0123456789abcdef";
const BOB: &str = "fedcba9876543210";
const IDLE_MS: i64 = 60_000;
const PATIENCE: Duration = Duration::from_secs(60);

#[derive(Default)]
struct Game {
    listeners: Mutex<Vec<EventSender<Count>>>,
    ended: Mutex<Vec<String>>,
    opened: Mutex<Vec<Option<OpenedTrace>>>,
}

impl Game {
    fn ended(&self) -> Vec<String> {
        let mut ended = self.ended.lock().unwrap().clone();
        ended.sort();

        ended
    }

    async fn wait_for_streams(&self, wanted: &[bool]) {
        let deadline = Instant::now() + PATIENCE;

        loop {
            let place = Place {
                name: "Hill".to_string(),
                height: 3,
            };
            let count = Count { total: 1, place };
            let open: Vec<bool> = self.listeners.lock().unwrap().iter().map(|counts| counts.send(count.clone())).collect();

            if open == wanted {
                return;
            }

            assert!(Instant::now() < deadline, "the open streams are {open:?}, and the test expects {wanted:?}");
            tokio::task::yield_now().await;
        }
    }
}

impl GameController for Game {
    fn count(&self, _input: Listener) -> Result<Events<Count>, ControllerError> {
        let (sender, counts) = Events::channel();
        self.listeners.lock().unwrap().push(sender);
        self.opened.lock().unwrap().push(RequestIds::current().map(|ids| OpenedTrace {
            trace_id: ids.trace_id.clone(),
            span_id: ids.span_id.clone(),
        }));

        Ok(counts)
    }

    fn end(&self, input: Listener) -> Result<(), ControllerError> {
        self.ended.lock().unwrap().push(String::from_utf8(input.session_id).unwrap());

        Ok(())
    }

    fn leave(&self) -> Result<(), ControllerError> {
        Ok(())
    }

    fn measure(&self, input: Measures) -> Result<Measures, ControllerError> {
        Ok(input)
    }

    fn r#move(&self, input: Step) -> Result<(), ControllerError> {
        Err(ControllerError::place_is_closed(input.place.name))
    }
}

struct Door;

impl SessionController for Door {
    fn open(&self, input: Entry) -> Result<Welcome, ControllerError> {
        if input.secret.is_empty() {
            return Err(ControllerError::secret_is_wrong());
        }

        Ok(Welcome {
            greeting: "welcome".to_string(),
        })
    }
}

fn hash_of(rpc: &str) -> u8 {
    let hash = format!("sample.arena.v1.Arena/{rpc}")
        .bytes()
        .fold(2_166_136_261u32, |hash, byte| (hash ^ u32::from(byte)).wrapping_mul(16_777_619));

    hash.to_be_bytes().into_iter().fold(0, |folded, byte| folded ^ byte)
}

fn datagram_of(session_id: &str, rpc: &str, message: &[u8]) -> Vec<u8> {
    [b"UUID", session_id.as_bytes(), &[1, hash_of(rpc)], message].concat()
}

fn hello(session_id: &str) -> Vec<u8> {
    datagram_of(session_id, "Hello", b"\x0a\x04open")
}

fn hello_with_a_wrong_secret(session_id: &str) -> Vec<u8> {
    datagram_of(session_id, "Hello", &[])
}

fn measure(session_id: &str) -> Vec<u8> {
    datagram_of(session_id, "Measure", &[])
}

fn goodbye(session_id: &str) -> Vec<u8> {
    datagram_of(session_id, "Goodbye", &[])
}

struct StoppedClock {
    _held: Sender<()>,
}

impl StoppedClock {
    fn hold() -> Self {
        let (held, release) = channel::<()>();
        tokio::task::spawn_blocking(move || release.recv());

        Self { _held: held }
    }
}

struct Server {
    address: String,
    game: Arc<Game>,
    peer: Peer,
    recorded: Arc<common::Recorded>,
}

impl Server {
    async fn start(max_sessions: i64, max_idle_ms: i64) -> Self {
        let game = Arc::new(Game::default());
        let config = UdpDriverConfig {
            max_sessions,
            max_idle_ms,
            ..UdpDriverConfig::default()
        };
        let recorded = Arc::new(common::Recorded::default());
        let mut driver = common::driver(config, game.clone(), Arc::new(Door), recorded.clone());
        driver.bind().await.unwrap();

        let address = format!("127.0.0.1:{}", driver.local_port().unwrap());

        tokio::spawn(async move { driver.serve().await.unwrap() });

        let peer = Peer::of(&address).await;

        Self { address, game, peer, recorded }
    }

    async fn pass(&self, seconds: u64) {
        for _ in 0..seconds {
            tokio::time::advance(Duration::from_secs(1)).await;

            for _ in 0..4 {
                self.peer.answers_to(&[]).await;
            }
        }
    }

    async fn is_open(&self, session_id: &str) -> bool {
        self.peer.answers_to(&measure(session_id)).await == [measure(session_id)]
    }

    async fn enter(&self, session_id: &str) -> bool {
        !self.peer.answers_to(&hello(session_id)).await.is_empty()
    }
}

struct Peer {
    socket: UdpSocket,
}

impl Peer {
    async fn of(address: &str) -> Self {
        let socket = UdpSocket::bind("127.0.0.1:0").await.unwrap();
        socket.connect(address).await.unwrap();

        Self { socket }
    }

    async fn answers_to(&self, datagram: &[u8]) -> Vec<Vec<u8>> {
        let probe = [b"UUID".as_slice(), &[0; 18]].concat();

        self.socket.send(datagram).await.unwrap();
        self.socket.send(&probe).await.unwrap();

        let mut answers = vec![];
        let mut buffer = [0u8; 1024];

        loop {
            let length = self.socket.recv(&mut buffer).await.unwrap();

            if buffer[..length] == probe {
                return answers;
            }

            answers.push(buffer[..length].to_vec());
        }
    }
}

struct Cable {
    address: String,
    heartbeats: Arc<AtomicUsize>,
    losses: Arc<AtomicUsize>,
}

impl Cable {
    async fn to(server: &Server) -> Self {
        let near = UdpSocket::bind("127.0.0.1:0").await.unwrap();
        let far = UdpSocket::bind("127.0.0.1:0").await.unwrap();
        far.connect(&server.address).await.unwrap();

        let cable = Self {
            address: near.local_addr().unwrap().to_string(),
            heartbeats: Arc::default(),
            losses: Arc::default(),
        };
        let (heartbeats, losses) = (cable.heartbeats.clone(), cable.losses.clone());

        tokio::spawn(async move {
            let (mut asked, mut answered) = ([0u8; 1024], [0u8; 1024]);
            let mut client = None;

            loop {
                tokio::select! {
                    received = near.recv_from(&mut asked) => {
                        let (length, address) = received.unwrap();
                        let is_heartbeat = asked[..length] == datagram_of(ADA, "Heartbeat", &[]);
                        client = Some(address);

                        if is_heartbeat {
                            heartbeats.fetch_add(1, Ordering::SeqCst);
                        }

                        if is_heartbeat && losses.load(Ordering::SeqCst) > 0 {
                            losses.fetch_sub(1, Ordering::SeqCst);

                            continue;
                        }

                        far.send(&asked[..length]).await.unwrap();
                    }
                    received = far.recv(&mut answered) => {
                        near.send_to(&answered[..received.unwrap()], client.unwrap()).await.unwrap();
                    }
                }
            }
        });

        cable
    }

    fn client(&self, max_idle_ms: i64) -> Player {
        let config = ArenaUdpClientConfig {
            address: self.address.clone(),
            session_id: ADA.to_string(),
            time_limit: PATIENCE,
            max_concurrent_calls: None,
            max_idle_ms,
        };

        Player(Arc::new(ArenaUdpClient::new(config).unwrap()))
    }

    fn lose(&self, heartbeats: usize) {
        self.losses.store(heartbeats, Ordering::SeqCst);
    }

    fn heartbeats(&self) -> usize {
        self.heartbeats.load(Ordering::SeqCst)
    }
}

struct Player(Arc<ArenaUdpClient>);

impl Player {
    async fn run<T: Send + 'static>(&self, call: impl FnOnce(&ArenaUdpClient) -> Result<T, ArenaClientError> + Send + 'static) -> Result<T, ArenaClientError> {
        let client = self.0.clone();

        tokio::task::spawn_blocking(move || call(&client)).await.unwrap()
    }

    async fn enter(&self) {
        self.run(|client| client.hello(Hello { secret: "open".to_string() })).await.unwrap();
    }

    async fn plays(&self) -> bool {
        self.run(|client| client.measure(measures())).await.is_ok()
    }

    async fn say_goodbye(&self) {
        self.run(|client| client.goodbye(Nothing {})).await.unwrap();
    }
}

fn measures() -> MeasuresMessage {
    MeasuresMessage {
        flag: true,
        raw: vec![],
        ratio: 0.0,
        share: 0.0,
        fixed_small: 0,
        fixed_large: 0,
        small: 0,
        large: 0,
        signed_fixed_small: 0,
        signed_fixed_large: 0,
        signed_small: 0,
        signed_large: 0,
        count: 0,
        total: 0,
        r#type: String::new(),
        place: None,
    }
}

fn running_tasks() -> usize {
    tokio::runtime::Handle::current().metrics().num_alive_tasks()
}

#[tokio::test(start_paused = true)]
async fn sixty_four_silent_sessions_end_and_a_new_player_enters() {
    let _clock = StoppedClock::hold();
    let server = Server::start(64, IDLE_MS).await;
    let silent: Vec<String> = (0..64).map(|number| format!("{number:016}")).collect();

    for session_id in &silent {
        assert!(server.enter(session_id).await);
    }

    server.pass(60).await;

    assert!(!server.enter(ADA).await);
    assert!(server.game.ended().is_empty());

    server.pass(2).await;

    assert!(server.enter(ADA).await);
    assert_eq!(server.game.ended(), silent);
}

#[tokio::test(start_paused = true)]
async fn a_client_without_heartbeats_keeps_its_session_with_any_valid_datagram() {
    let _clock = StoppedClock::hold();
    let server = Server::start(64, IDLE_MS).await;
    let refused = datagram_of(ADA, "Move", b"\x0a\x04calm\x12\x00");
    server.enter(ADA).await;

    for datagram in [measure(ADA), refused, datagram_of(ADA, "Leave", &[]), hello(ADA), datagram_of(ADA, "Heartbeat", &[])] {
        server.pass(50).await;
        server.peer.answers_to(&datagram).await;
    }

    assert!(server.game.ended().is_empty());

    server.pass(62).await;

    assert!(!server.is_open(ADA).await);
    assert_eq!(server.game.ended(), [ADA]);
}

#[tokio::test(start_paused = true)]
async fn a_datagram_in_the_moment_of_the_end_keeps_the_session() {
    let _clock = StoppedClock::hold();
    let server = Server::start(64, IDLE_MS).await;
    server.enter(ADA).await;
    server.pass(61).await;

    server.peer.socket.send(&measure(ADA)).await.unwrap();
    tokio::time::advance(Duration::from_secs(1)).await;

    assert_eq!(server.peer.answers_to(&[]).await, [measure(ADA)]);

    server.pass(59).await;

    assert!(server.game.ended().is_empty());
}

#[tokio::test(start_paused = true)]
async fn the_events_of_a_session_open_with_the_trace_of_its_hello() {
    let _clock = StoppedClock::hold();
    let server = Server::start(64, IDLE_MS).await;

    for session_id in [ADA, BOB] {
        assert!(server.enter(session_id).await);
        assert!(server.is_open(session_id).await);
        assert_eq!(RequestIds::current(), None);
    }

    let recorded = server.recorded.messages.lock().unwrap();
    let hellos: Vec<_> = recorded.iter().map(|message| message.opened_trace.clone()).filter(Option::is_some).collect();

    assert_eq!(hellos.len(), 2);
    assert_ne!(hellos[0], hellos[1]);
    assert_eq!(*server.game.opened.lock().unwrap(), hellos);
}

#[tokio::test(start_paused = true)]
async fn a_stranger_neither_closes_nor_extends_a_session() {
    let _clock = StoppedClock::hold();
    let server = Server::start(64, IDLE_MS).await;
    let stranger = Peer::of(&server.address).await;
    let mut broken = measure(ADA);
    broken.push(255);
    let mut other_version = measure(ADA);
    other_version[20] = 2;
    server.enter(ADA).await;

    for second in 0..63 {
        assert_eq!(server.game.ended().is_empty(), second < 62, "after {second} seconds");

        for datagram in [
            goodbye(BOB),
            measure(BOB),
            datagram_of(BOB, "Heartbeat", &[]),
            hello_with_a_wrong_secret(ADA),
            datagram_of(ADA, "Fly", &[]),
            datagram_of(ADA, "Count", &[]),
            broken.clone(),
            other_version.clone(),
        ] {
            assert!(stranger.answers_to(&datagram).await.is_empty(), "{datagram:?}");
        }

        server.pass(1).await;
    }

    assert_eq!(server.game.ended(), [ADA]);
}

#[tokio::test(start_paused = true)]
async fn a_goodbye_frees_the_place_and_a_second_goodbye_changes_nothing() {
    let _clock = StoppedClock::hold();
    let server = Server::start(1, IDLE_MS).await;
    server.enter(ADA).await;

    assert!(server.peer.answers_to(&goodbye(ADA)).await.is_empty());
    assert!(server.peer.answers_to(&goodbye(ADA)).await.is_empty());
    assert!(!server.is_open(ADA).await);
    assert!(server.enter(BOB).await);

    server.pass(10).await;

    assert_eq!(server.game.ended(), [ADA]);
    assert!(server.is_open(BOB).await);
    assert_eq!(*server.recorded.sessions.lock().unwrap(), [1, -1, 1]);
}

#[tokio::test(start_paused = true)]
async fn the_events_of_a_silent_session_end_with_the_session() {
    let _clock = StoppedClock::hold();
    let server = Server::start(64, IDLE_MS).await;
    server.enter(ADA).await;
    server.game.wait_for_streams(&[true]).await;
    server.pass(62).await;

    server.game.wait_for_streams(&[false]).await;
    assert_eq!(server.game.ended(), [ADA]);
    assert_eq!(*server.recorded.sessions.lock().unwrap(), [1, -1]);
}

#[test]
fn the_end_of_a_silent_session_goes_to_stderr() {
    let run = std::process::Command::new(std::env::current_exe().unwrap())
        .args(["--exact", "the_events_of_a_silent_session_end_with_the_session", "--nocapture"])
        .output()
        .unwrap();
    let said = String::from_utf8(run.stderr).unwrap();

    assert!(said.contains("ending the session of 127.0.0.1:") && said.contains(": no valid datagram for 60000 ms\n"), "{said}");
}

#[tokio::test(start_paused = true)]
async fn a_client_that_starts_again_with_its_session_id_gets_only_the_new_events() {
    let _clock = StoppedClock::hold();
    let server = Server::start(64, IDLE_MS).await;
    server.enter(ADA).await;
    server.peer.answers_to(&goodbye(ADA)).await;

    assert!(server.enter(ADA).await);
    server.game.wait_for_streams(&[false, true]).await;

    server.pass(50).await;
    assert!(server.enter(ADA).await);
    server.game.wait_for_streams(&[false, false, true]).await;

    server.pass(50).await;
    assert!(server.is_open(ADA).await);
    assert_eq!(server.game.ended(), [ADA]);
}

#[tokio::test]
async fn a_client_that_repeats_its_hello_keeps_one_stream() {
    let server = Server::start(64, IDLE_MS).await;
    let before = running_tasks();

    for _ in 0..5_000 {
        assert!(server.enter(ADA).await);
    }

    assert!(running_tasks() < before + 10, "{} tasks became {}", before, running_tasks());
    assert!(server.game.ended().is_empty());
}

#[tokio::test]
async fn sessions_that_end_at_once_leave_no_stream_behind() {
    let server = Server::start(4, IDLE_MS).await;
    let before = running_tasks();

    for number in 0..1_000 {
        let session_id = format!("{number:016}");
        assert!(server.enter(&session_id).await, "{session_id}");
        server.peer.answers_to(&goodbye(&session_id)).await;
    }

    assert!(running_tasks() < before + 10, "{} tasks became {}", before, running_tasks());
}

#[tokio::test]
async fn the_streams_end_with_the_server() {
    let game = Arc::new(Game::default());
    let mut driver = common::driver(UdpDriverConfig::default(), game.clone(), Arc::new(Door), Arc::default());
    driver.bind().await.unwrap();
    let peer = Peer::of(&format!("127.0.0.1:{}", driver.local_port().unwrap())).await;
    let serving = tokio::spawn(async move { driver.serve().await.unwrap() });
    peer.answers_to(&hello(ADA)).await;
    game.wait_for_streams(&[true]).await;

    serving.abort();

    game.wait_for_streams(&[false]).await;
}

#[tokio::test]
#[ignore = "a_server_sends_events_without_a_new_thread starts this test without memory for threads"]
async fn a_server_without_memory_for_threads_still_sends_events() {
    let answers = async {
        let server = Server::start(64, IDLE_MS).await;
        let are_open = server.enter(ADA).await && server.is_open(ADA).await && server.enter(BOB).await;
        server.game.wait_for_streams(&[true, true]).await;
        let mut event = [0u8; 1024];
        let length = server.peer.socket.recv(&mut event).await.unwrap();

        are_open && [ADA, BOB].iter().any(|session_id| event[..length].starts_with(&datagram_of(session_id, "Count", &[])))
    };

    assert_eq!(tokio::time::timeout(PATIENCE, answers).await, Ok(true));
    assert!(std::thread::Builder::new().spawn(|| {}).is_err());
}

#[test]
fn a_server_sends_events_without_a_new_thread() {
    let run = std::process::Command::new(std::env::current_exe().unwrap())
        .args(["--ignored", "--exact", "a_server_without_memory_for_threads_still_sends_events", "--test-threads=1"])
        .env("RUST_MIN_STACK", (1u64 << 46).to_string())
        .output()
        .unwrap();
    let said = String::from_utf8_lossy(&run.stdout).into_owned();

    assert!(said.contains("1 passed"), "{said}\n{}", String::from_utf8_lossy(&run.stderr));
}

#[tokio::test(start_paused = true)]
async fn a_silent_client_keeps_its_session_for_an_hour() {
    let _clock = StoppedClock::hold();
    let server = Server::start(64, IDLE_MS).await;
    let cable = Cable::to(&server).await;
    let player = cable.client(IDLE_MS);
    player.enter().await;
    server.pass(3_600).await;

    assert!(player.plays().await);
    assert!(server.game.ended().is_empty());
    assert!((175..=180).contains(&cable.heartbeats()), "{} heartbeats", cable.heartbeats());
}

#[tokio::test(start_paused = true)]
async fn a_session_survives_two_lost_heartbeats_and_ends_after_three() {
    let _clock = StoppedClock::hold();
    let server = Server::start(64, IDLE_MS).await;
    let cable = Cable::to(&server).await;
    let player = cable.client(IDLE_MS);
    player.enter().await;

    for lost in [1, 2] {
        cable.lose(lost);
        server.pass(100).await;

        assert!(server.game.ended().is_empty(), "{lost} lost heartbeats end the session");
    }

    cable.lose(3);
    server.pass(100).await;

    assert_eq!(server.game.ended(), [ADA]);
}

#[tokio::test(start_paused = true)]
async fn a_busy_client_sends_no_heartbeat() {
    let _clock = StoppedClock::hold();
    let server = Server::start(64, IDLE_MS).await;
    let cable = Cable::to(&server).await;
    let player = cable.client(IDLE_MS);
    player.enter().await;

    for _ in 0..30 {
        server.pass(15).await;

        assert!(player.plays().await);
    }

    assert_eq!(cable.heartbeats(), 0);
}

#[tokio::test(start_paused = true)]
async fn a_client_follows_the_idle_time_in_its_configuration() {
    let _clock = StoppedClock::hold();
    let server = Server::start(64, 6_000).await;
    let cable = Cable::to(&server).await;
    let player = cable.client(6_000);
    player.enter().await;
    server.pass(60).await;

    assert!(server.game.ended().is_empty());
    assert!((25..=30).contains(&cable.heartbeats()), "{} heartbeats", cable.heartbeats());

    drop(player);
    cable.client(IDLE_MS).enter().await;
    server.pass(10).await;

    assert_eq!(server.game.ended(), [ADA]);
}

#[tokio::test(start_paused = true)]
async fn the_heartbeat_ends_with_the_session_and_with_the_client() {
    const HEARTBEAT_AND_STREAM: usize = 2;

    let _clock = StoppedClock::hold();
    let server = Server::start(64, IDLE_MS).await;
    let cable = Cable::to(&server).await;
    let player = cable.client(IDLE_MS);
    let tasks = running_tasks();
    server.pass(30).await;

    assert_eq!((running_tasks(), cable.heartbeats()), (tasks, 0));

    player.enter().await;
    player.enter().await;
    server.pass(1).await;
    assert_eq!(running_tasks(), tasks + HEARTBEAT_AND_STREAM);

    player.say_goodbye().await;
    server.pass(100).await;
    assert_eq!((running_tasks(), cable.heartbeats()), (tasks, 0));
    assert_eq!(server.game.ended(), [ADA]);

    player.enter().await;
    server.pass(1).await;
    assert_eq!(running_tasks(), tasks + HEARTBEAT_AND_STREAM);

    drop(player);
    server.pass(100).await;
    assert_eq!((running_tasks(), cable.heartbeats()), (tasks, 0));
    assert_eq!(server.game.ended(), [ADA, ADA]);
}

#[tokio::test]
async fn an_idle_time_below_one_millisecond_is_refused_by_name() {
    for max_idle_ms in [0, -1] {
        let config = UdpDriverConfig {
            max_idle_ms,
            ..UdpDriverConfig::default()
        };
        let refused = common::driver(config, Arc::new(Game::default()), Arc::new(Door), Arc::default()).bind().await.unwrap_err();

        assert!(matches!(refused, UdpDriverError::MaxIdle { max_idle_ms: given } if given == max_idle_ms), "{refused}");

        let config = ArenaUdpClientConfig {
            address: "127.0.0.1:1".to_string(),
            session_id: ADA.to_string(),
            time_limit: Duration::from_millis(1),
            max_concurrent_calls: None,
            max_idle_ms,
        };

        assert!(matches!(ArenaUdpClient::new(config), Err(ArenaUdpClientError::MaxIdle { max_idle_ms: given }) if given == max_idle_ms));
    }
}
