// Copyright 2024 Alexandre Mahdhaoui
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

package udprust_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/udprust"
)

const cargoSessionControllerImpl = `use crate::udp::controller::{
    HelloDatagramController, HelloDatagramControllerError, HelloDatagramControllerImpl,
};
use crate::udp::types::context::Context;
use crate::udp::types::hello_datagram_messages::{Counter, Echo, Hello, Welcome};
use crate::udp::types::hello_datagram_push::HelloDatagramPush;

impl HelloDatagramController for HelloDatagramControllerImpl {
    fn hello(&self, request: Hello, context: &Context) -> Result<Welcome, HelloDatagramControllerError> {
        let _ = context;

        if request.secret == "explode" {
            return Err(HelloDatagramControllerError::Invalid {
                field: "secret".to_string(),
                reason: "explodes on purpose".to_string(),
            });
        }

        Ok(Welcome {
            greeting: "welcome".to_string(),
        })
    }

    fn echo(&self, request: Echo, context: &Context) -> Result<Echo, HelloDatagramControllerError> {
        let _ = context;

        Ok(Echo {
            payload: request.payload,
        })
    }

    fn on_tick(&self) -> Result<(), HelloDatagramControllerError> {
        let tick = self.tick_counter.next();

        self.hello_datagram_broadcast
            .send_all(HelloDatagramPush::Counter(Counter { tick }))?;

        Ok(())
    }
}
`

const cargoSessionTest = `use std::sync::Arc;
use std::time::Duration;

use songe_hello::udp::adapter::hello_datagram_udp_broadcast::{
    HelloDatagramUdpBroadcast, HelloDatagramUdpBroadcastConfig,
};
use songe_hello::udp::adapter::hello_datagram_udp_client::{
    HelloDatagramUdpClient, HelloDatagramUdpClientConfig,
};
use songe_hello::udp::adapter::hello_datagram_udp_peer_table::{
    HelloDatagramUdpPeerTable, HelloDatagramUdpPeerTableConfig,
};
use songe_hello::udp::types::hello_datagram_codec as codec;
use songe_hello::udp::controller::{
    HelloDatagramController, HelloDatagramControllerImpl, HelloDatagramControllerPorts,
    HelloDatagramSessionController, HelloDatagramSessionControllerError,
    HelloDatagramSessionControllerImpl, HelloDatagramSessionControllerPorts,
};
use songe_hello::udp::driver::hello_datagram_tick_driver::{
    HelloDatagramTickDriver, HelloDatagramTickDriverConfig, HelloDatagramTickDriverError,
};
use songe_hello::udp::driver::hello_datagram_udp_driver::{
    HelloDatagramUdpDriver, HelloDatagramUdpDriverConfig,
};
use songe_hello::udp::port::hello_datagram_broadcast::HelloDatagramBroadcast;
use songe_hello::udp::port::hello_datagram_client::HelloDatagramClient;
use songe_hello::udp::port::hello_datagram_peer_table::{
    HelloDatagramPeerTable, HelloDatagramPeerTableError,
};
use songe_hello::udp::port::hello_datagram_session_gate::{
    HelloDatagramSessionGate, HelloDatagramSessionGateError,
};
use songe_hello::udp::port::tick_counter::TickCounter;
use songe_hello::udp::types::admission::Admission;
use songe_hello::udp::types::hello_datagram_messages::{Counter, Echo, Hello, Welcome};
use songe_hello::udp::types::hello_datagram_push::HelloDatagramPush;

const SECRET: &str = "open";
const SESSION: &str = "0123456789abcdef";
const OTHER: &str = "fedcba9876543210";

#[derive(Default)]
struct SevenTicks;

impl TickCounter for SevenTicks {
    fn next(&self) -> u64 {
        7
    }
}

struct SecretGate;

impl HelloDatagramSessionGate for SecretGate {
    fn admit(
        &self,
        _session_id: &[u8; 16],
        request: &Hello,
        _peer: std::net::SocketAddr,
    ) -> Result<Admission, HelloDatagramSessionGateError> {
        if request.secret == "wrong" {
            return Ok(Admission::Refused {
                reason: "the secret does not match".to_string(),
            });
        }

        Ok(Admission::Admitted)
    }
}

struct Stack {
    port: u16,
    peer_table: Arc<HelloDatagramUdpPeerTable>,
    controller: Arc<dyn HelloDatagramController + Send + Sync>,
}

fn session_controller(
    peer_table: Arc<HelloDatagramUdpPeerTable>,
) -> Arc<dyn HelloDatagramSessionController + Send + Sync> {
    Arc::new(HelloDatagramSessionControllerImpl::new(HelloDatagramSessionControllerPorts {
        hello_datagram_session_gate: Arc::new(SecretGate),
        hello_datagram_peer_table: peer_table,
    }))
}

fn peer_table(max_sessions: i64) -> Arc<HelloDatagramUdpPeerTable> {
    Arc::new(
        HelloDatagramUdpPeerTable::new(HelloDatagramUdpPeerTableConfig { max_sessions })
            .expect("a peer table"),
    )
}

fn controller(peer_table: Arc<HelloDatagramUdpPeerTable>) -> Arc<dyn HelloDatagramController + Send + Sync> {
    let broadcast = HelloDatagramUdpBroadcast::new(HelloDatagramUdpBroadcastConfig {}, peer_table);

    Arc::new(HelloDatagramControllerImpl::new(HelloDatagramControllerPorts {
        hello_datagram_broadcast: Arc::new(broadcast),
        tick_counter: Arc::new(SevenTicks),
    }))
}

async fn stand_up(max_sessions: i64) -> Stack {
    let peer_table = peer_table(max_sessions);
    let controller = controller(peer_table.clone());

    let mut driver = HelloDatagramUdpDriver::new(
        HelloDatagramUdpDriverConfig {
            addr: "127.0.0.1:0".to_string(),
        },
        controller.clone(),
        session_controller(peer_table.clone()),
    );

    driver.bind().await.expect("a bound socket");

    let port = driver.local_port().expect("a bound port");

    tokio::spawn(async move {
        let _ = driver.serve().await;
    });

    Stack {
        port,
        peer_table,
        controller,
    }
}

fn client(port: u16, session: &str, timeout_ms: i64) -> HelloDatagramUdpClient {
    HelloDatagramUdpClient::new(HelloDatagramUdpClientConfig {
        address: format!("127.0.0.1:{port}"),
        session_id: session.to_string(),
        timeout_ms,
    })
}

fn hello(secret: &str) -> Hello {
    Hello {
        secret: secret.to_string(),
    }
}

async fn raw_hello(port: u16, session: &str) -> tokio::net::UdpSocket {
    let socket = tokio::net::UdpSocket::bind("127.0.0.1:0")
        .await
        .expect("a bound socket");

    let datagram = codec::encode_hello_request(&codec::session_id_from(session), &hello(SECRET))
        .expect("a datagram");

    socket
        .send_to(&datagram, format!("127.0.0.1:{port}"))
        .await
        .expect("a sent hello");

    let mut buffer = [0u8; codec::MAX_DATAGRAM_LEN + 1];

    let read = tokio::time::timeout(Duration::from_secs(2), socket.recv(&mut buffer))
        .await
        .expect("a welcome in time")
        .expect("a welcome");

    let welcome: Welcome =
        codec::decode_hello_reply(&codec::session_id_from(session), &buffer[..read])
            .expect("a decoded welcome");

    assert_eq!(welcome.greeting, "welcome");

    socket
}

async fn recv_push(socket: &tokio::net::UdpSocket, session: &str) -> Option<HelloDatagramPush> {
    let mut buffer = [0u8; codec::MAX_DATAGRAM_LEN + 1];

    let read = tokio::time::timeout(Duration::from_millis(1500), socket.recv(&mut buffer))
        .await
        .ok()?
        .ok()?;

    Some(
        codec::decode_push(&codec::session_id_from(session), &buffer[..read])
            .expect("a decoded push"),
    )
}

#[tokio::test]
async fn a_hello_with_the_secret_is_admitted_and_welcomed() {
    let stack = stand_up(64).await;

    let welcome = client(stack.port, SESSION, 2000)
        .hello(hello(SECRET))
        .await
        .expect("a welcome");

    assert_eq!(welcome.greeting, "welcome");
    assert_eq!(stack.peer_table.sessions().expect("a count"), 1);
}

#[tokio::test]
async fn a_hello_with_a_wrong_secret_is_refused_and_never_answered() {
    let stack = stand_up(64).await;

    let error = client(stack.port, SESSION, 300)
        .hello(hello("wrong"))
        .await
        .expect_err("no welcome");

    assert!(error.to_string().contains("Hello"));
    assert_eq!(stack.peer_table.sessions().expect("a count"), 0);
}

#[tokio::test]
async fn a_hello_the_controller_refuses_leaves_no_session_behind() {
    let stack = stand_up(64).await;

    client(stack.port, SESSION, 300)
        .hello(hello("explode"))
        .await
        .expect_err("no welcome");

    assert_eq!(stack.peer_table.sessions().expect("a count"), 0);
}

#[tokio::test]
async fn an_echo_from_a_session_never_admitted_is_dropped() {
    let stack = stand_up(64).await;

    client(stack.port, SESSION, 300)
        .echo(Echo {
            payload: "songe".to_string(),
        })
        .await
        .expect_err("no echo");
}

#[tokio::test]
async fn an_echo_after_a_hello_is_answered_and_follows_the_latest_address() {
    let stack = stand_up(64).await;

    raw_hello(stack.port, SESSION).await;

    let echo = client(stack.port, SESSION, 2000)
        .echo(Echo {
            payload: "songe".to_string(),
        })
        .await
        .expect("an echo");

    assert_eq!(echo.payload, "songe");
}

#[tokio::test]
async fn a_hello_again_from_a_new_address_replaces_the_peer() {
    let stack = stand_up(64).await;

    let first = raw_hello(stack.port, SESSION).await;
    let second = raw_hello(stack.port, SESSION).await;

    assert_eq!(
        stack.peer_table.peer_of(&codec::session_id_from(SESSION)).expect("a peer"),
        Some(second.local_addr().expect("an address"))
    );

    let broadcast = HelloDatagramUdpBroadcast::new(HelloDatagramUdpBroadcastConfig {}, stack.peer_table.clone());

    broadcast
        .send_to(
            &codec::session_id_from(SESSION),
            HelloDatagramPush::Counter(Counter { tick: 7 }),
        )
        .expect("a push");

    assert_eq!(
        recv_push(&second, SESSION).await,
        Some(HelloDatagramPush::Counter(Counter { tick: 7 }))
    );
    assert_eq!(recv_push(&first, SESSION).await, None);
}

#[tokio::test]
async fn a_full_peer_table_refuses_a_new_session_and_keeps_the_known_one() {
    let stack = stand_up(1).await;

    raw_hello(stack.port, SESSION).await;

    client(stack.port, OTHER, 300)
        .hello(hello(SECRET))
        .await
        .expect_err("no welcome");

    assert_eq!(stack.peer_table.sessions().expect("a count"), 1);
}

#[tokio::test]
async fn the_tick_driver_pushes_the_counter_to_every_admitted_session() {
    let stack = stand_up(64).await;

    let first = raw_hello(stack.port, SESSION).await;
    let second = raw_hello(stack.port, OTHER).await;

    let mut tick = HelloDatagramTickDriver::new(
        HelloDatagramTickDriverConfig { interval_ms: 10 },
        stack.controller.clone(),
        session_controller(stack.peer_table.clone()),
    );

    tick.bind().await.expect("a bound interval");
    tick.announce().expect("an announced interval");

    tokio::spawn(async move {
        let _ = tick.serve().await;
    });

    assert_eq!(
        recv_push(&first, SESSION).await,
        Some(HelloDatagramPush::Counter(Counter { tick: 7 }))
    );
    assert_eq!(
        recv_push(&second, OTHER).await,
        Some(HelloDatagramPush::Counter(Counter { tick: 7 }))
    );
}

#[tokio::test]
async fn the_tick_driver_waits_ten_intervals_for_a_socket_then_refuses_to_serve() {
    let peer_table = peer_table(4);

    let mut tick = HelloDatagramTickDriver::new(
        HelloDatagramTickDriverConfig { interval_ms: 10 },
        controller(peer_table.clone()),
        session_controller(peer_table),
    );

    tick.bind().await.expect("a bound interval");

    let started = std::time::Instant::now();

    let error = tokio::time::timeout(Duration::from_secs(2), tick.serve())
        .await
        .expect("serve ends in time")
        .expect_err("a refusal");

    assert!(started.elapsed() >= Duration::from_millis(100));
    assert!(matches!(error, HelloDatagramTickDriverError::NotAttached { waited: 10 }));
    assert!(error.to_string().contains("driver_udp"));
}

#[tokio::test]
async fn the_tick_driver_serves_when_the_udp_driver_attaches_the_socket_after_it_started() {
    let peer_table = peer_table(4);

    let mut tick = HelloDatagramTickDriver::new(
        HelloDatagramTickDriverConfig { interval_ms: 10 },
        controller(peer_table.clone()),
        session_controller(peer_table.clone()),
    );

    tick.bind().await.expect("a bound interval");

    let serving = tokio::spawn(async move { tick.serve().await });

    tokio::time::sleep(Duration::from_millis(30)).await;

    peer_table
        .attach(Box::new(|datagram, _peer| Ok(datagram.len())))
        .expect("an attached sender");

    let ended = tokio::time::timeout(Duration::from_millis(300), serving).await;

    assert!(ended.is_err(), "serve ended instead of ticking: {ended:?}");
}

#[tokio::test]
async fn a_failing_on_tick_is_logged_and_the_tick_driver_keeps_serving() {
    let peer_table = peer_table(4);

    peer_table
        .attach(Box::new(|_datagram, _peer| {
            Err(std::io::Error::other("the socket is gone"))
        }))
        .expect("an attached sender");

    let session = codec::session_id_from(SESSION);
    let peer: std::net::SocketAddr = "127.0.0.1:9".parse().expect("an address");
    peer_table
        .admit_peer(&session, peer)
        .expect("an admission");

    let mut tick = HelloDatagramTickDriver::new(
        HelloDatagramTickDriverConfig { interval_ms: 10 },
        controller(peer_table.clone()),
        session_controller(peer_table),
    );

    tick.bind().await.expect("a bound interval");

    let serving = tokio::spawn(async move { tick.serve().await });

    let ended = tokio::time::timeout(Duration::from_millis(200), serving).await;

    assert!(ended.is_err(), "serve ended on a failing tick: {ended:?}");
}

#[tokio::test]
async fn a_tick_interval_below_one_millisecond_is_refused_at_bind() {
    let peer_table = peer_table(4);

    let mut tick = HelloDatagramTickDriver::new(
        HelloDatagramTickDriverConfig { interval_ms: 0 },
        controller(peer_table.clone()),
        session_controller(peer_table),
    );

    let error = tick.bind().await.expect_err("a refusal");

    assert_eq!(
        error.to_string(),
        "binding the hello_datagram tick driver: interval_ms 0 is below 1"
    );
}

#[test]
fn a_push_sent_before_the_driver_is_bound_names_the_unbound_driver() {
    let peer_table = peer_table(4);
    let session = codec::session_id_from(SESSION);
    let peer: std::net::SocketAddr = "127.0.0.1:9".parse().expect("an address");

    peer_table
        .admit_peer(&session, peer)
        .expect("an admission");

    let broadcast = HelloDatagramUdpBroadcast::new(HelloDatagramUdpBroadcastConfig {}, peer_table);

    let error = broadcast
        .send_to(&session, HelloDatagramPush::Counter(Counter { tick: 1 }))
        .expect_err("a refusal");

    assert_eq!(
        error.to_string(),
        "sending Counter to session [48, 49, 50, 51, 52, 53, 54, 55, 56, 57, 97, 98, 99, 100, 101, 102]"
    );
    assert!(std::error::Error::source(&error)
        .expect("a cause")
        .to_string()
        .contains("udp driver is not bound"));
}

#[test]
fn a_peer_table_sized_below_one_is_refused() {
    let error = HelloDatagramUdpPeerTable::new(HelloDatagramUdpPeerTableConfig { max_sessions: 0 })
        .err()
        .expect("a refusal");

    assert_eq!(
        error.to_string(),
        "sizing the hello_datagram peer table: max_sessions 0 is below 1"
    );
}

#[test]
fn a_full_peer_table_refuses_a_new_session_by_naming_max_sessions_and_the_session_id() {
    let peer_table = peer_table(1);
    let peer: std::net::SocketAddr = "127.0.0.1:9".parse().expect("an address");

    peer_table
        .admit_peer(&codec::session_id_from(SESSION), peer)
        .expect("an admission");

    let error = peer_table
        .admit_peer(&codec::session_id_from(OTHER), peer)
        .expect_err("a refusal");

    assert_eq!(
        error.to_string(),
        "admitting session [102, 101, 100, 99, 98, 97, 57, 56, 55, 54, 53, 52, 51, 50, 49, 48] from 127.0.0.1:9: the hello_datagram peer table holds its max_sessions of 1 and this session is a new one"
    );
}

#[test]
fn a_full_peer_table_still_admits_a_session_it_already_holds() {
    let peer_table = peer_table(1);
    let session = codec::session_id_from(SESSION);
    let first: std::net::SocketAddr = "127.0.0.1:9".parse().expect("an address");
    let moved: std::net::SocketAddr = "127.0.0.1:10".parse().expect("an address");

    peer_table.admit_peer(&session, first).expect("an admission");
    peer_table.admit_peer(&session, moved).expect("an admission");

    assert_eq!(peer_table.peer_of(&session).expect("a peer"), Some(moved));
}

#[test]
fn the_session_controller_repeats_every_message_of_the_peer_table() {
    let peer_table = peer_table(1);
    let sessions = session_controller(peer_table.clone());
    let peer: std::net::SocketAddr = "127.0.0.1:9".parse().expect("an address");
    let other = codec::session_id_from(OTHER);

    sessions
        .attach_sender(Box::new(|datagram, _peer| Ok(datagram.len())))
        .expect("an attached sender");
    sessions
        .open_session(&codec::session_id_from(SESSION), peer)
        .expect("an open session");

    assert_eq!(
        sessions.open_session(&other, peer).expect_err("a refusal").to_string(),
        peer_table.admit_peer(&other, peer).expect_err("a refusal").to_string()
    );
    assert_eq!(
        sessions
            .attach_sender(Box::new(|_datagram, _peer| Ok(0)))
            .expect_err("a refusal")
            .to_string(),
        "attaching a sender to the hello_datagram peer table: one is attached already"
    );
}

struct BrokenGate;

fn broken_gate_error(peer: std::net::SocketAddr) -> HelloDatagramSessionGateError {
    let reset = std::io::Error::new(std::io::ErrorKind::ConnectionReset, "the peer hung up");

    HelloDatagramSessionGateError::Admit {
        session_id: codec::session_id_from(SESSION),
        peer,
        source: Box::new(std::io::Error::other(AskingTheAccounts(reset))),
    }
}

#[derive(Debug, thiserror::Error)]
#[error("asking the accounts")]
struct AskingTheAccounts(#[source] std::io::Error);

impl HelloDatagramSessionGate for BrokenGate {
    fn admit(
        &self,
        _session_id: &[u8; 16],
        _request: &Hello,
        peer: std::net::SocketAddr,
    ) -> Result<Admission, HelloDatagramSessionGateError> {
        Err(broken_gate_error(peer))
    }
}

fn causes(error: &dyn std::error::Error) -> Vec<String> {
    std::iter::successors(Some(error), |cause| cause.source())
        .map(|cause| cause.to_string())
        .collect()
}

#[test]
fn the_session_controller_keeps_every_cause_of_a_failed_gate_and_of_a_failed_peer_table() {
    let peer: std::net::SocketAddr = "127.0.0.1:9".parse().expect("an address");
    let sessions = HelloDatagramSessionControllerImpl::new(HelloDatagramSessionControllerPorts {
        hello_datagram_session_gate: Arc::new(BrokenGate),
        hello_datagram_peer_table: peer_table(1),
    });

    let of_the_gate = causes(
        &sessions
            .check_admission(&codec::session_id_from(SESSION), &hello("open"), peer)
            .expect_err("a failed gate"),
    );

    assert_eq!(of_the_gate, causes(&broken_gate_error(peer)));
    assert_eq!(of_the_gate.last().map(String::as_str), Some("the peer hung up"));

    let unsent = || HelloDatagramPeerTableError::Send {
        length: 4,
        peer,
        source: std::io::Error::other("the network is down"),
    };
    let of_the_table = causes(&HelloDatagramSessionControllerError::from(unsent()));

    assert_eq!(of_the_table, causes(&unsent()));
    assert_eq!(of_the_table.last().map(String::as_str), Some("the network is down"));
}
`

const cargoAllocationTest = `use std::alloc::{GlobalAlloc, Layout, System};
use std::cell::Cell;
use std::net::SocketAddr;
use std::sync::Arc;

use songe_hello::udp::adapter::hello_datagram_udp_peer_table::{
    HelloDatagramUdpPeerTable, HelloDatagramUdpPeerTableConfig,
};
use songe_hello::udp::controller::{
    HelloDatagramSessionController, HelloDatagramSessionControllerImpl,
    HelloDatagramSessionControllerPorts,
};
use songe_hello::udp::port::hello_datagram_session_gate::{
    HelloDatagramSessionGate, HelloDatagramSessionGateError,
};
use songe_hello::udp::types::admission::Admission;
use songe_hello::udp::types::hello_datagram_messages::Hello;

thread_local! {
    static ALLOCATIONS: Cell<usize> = const { Cell::new(0) };
}

struct Counting;

unsafe impl GlobalAlloc for Counting {
    unsafe fn alloc(&self, layout: Layout) -> *mut u8 {
        ALLOCATIONS.with(|count| count.set(count.get() + 1));
        System.alloc(layout)
    }

    unsafe fn dealloc(&self, pointer: *mut u8, layout: Layout) {
        System.dealloc(pointer, layout)
    }
}

#[global_allocator]
static COUNTING: Counting = Counting;

struct OpenGate;

impl HelloDatagramSessionGate for OpenGate {
    fn admit(
        &self,
        _session_id: &[u8; 16],
        _request: &Hello,
        _peer: SocketAddr,
    ) -> Result<Admission, HelloDatagramSessionGateError> {
        Ok(Admission::Admitted)
    }
}

fn allocations_of(work: impl FnOnce()) -> usize {
    let before = ALLOCATIONS.with(Cell::get);
    work();
    ALLOCATIONS.with(Cell::get) - before
}

#[test]
fn a_datagram_costs_no_allocation_in_the_session_controller_even_when_the_table_is_full() {
    let table = HelloDatagramUdpPeerTable::new(HelloDatagramUdpPeerTableConfig { max_sessions: 1 })
        .expect("a peer table");
    let sessions: Arc<dyn HelloDatagramSessionController + Send + Sync> =
        Arc::new(HelloDatagramSessionControllerImpl::new(
            HelloDatagramSessionControllerPorts {
                hello_datagram_session_gate: Arc::new(OpenGate),
                hello_datagram_peer_table: Arc::new(table),
            },
        ));

    let hello = Hello {
        secret: "open".to_string(),
    };
    let peer: SocketAddr = "127.0.0.1:9".parse().expect("an address");
    let (known, stranger) = ([1u8; 16], [2u8; 16]);

    sessions.open_session(&known, peer).expect("an open session");

    let mut answers = (false, false, false, false, false);

    let allocations = allocations_of(|| {
        answers = (
            sessions.check_admission(&known, &hello, peer).is_ok(),
            sessions.open_session(&known, peer).is_ok(),
            sessions.open_session(&stranger, peer).is_err(),
            matches!(sessions.follow_session(&known, peer), Ok(true)),
            matches!(sessions.follow_session(&stranger, peer), Ok(false)),
        );
    });

    assert_eq!(answers, (true, true, true, true, true));
    assert_eq!(allocations, 0);
}
`

const cargoSecretGateTest = `use songe_hello::udp::adapter::hello_datagram_session_gate_secret::{
    HelloDatagramSessionGateSecret, HelloDatagramSessionGateSecretConfig,
};
use songe_hello::udp::port::hello_datagram_session_gate::HelloDatagramSessionGate;
use songe_hello::udp::types::admission::Admission;
use songe_hello::udp::types::hello_datagram_messages::Hello;

fn admits(offered: &str) -> bool {
    let gate = HelloDatagramSessionGateSecret::new(HelloDatagramSessionGateSecretConfig {
        secret: "open sesame".to_string(),
    });
    let request = Hello {
        secret: offered.to_string(),
    };
    let peer = "127.0.0.1:4000".parse().expect("a peer");

    match gate.admit(&[1; 16], &request, peer).expect("an answer") {
        Admission::Admitted => true,
        Admission::Refused { reason } => {
            assert_eq!(reason, "the offered secret does not open this session");

            false
        }
    }
}

#[test]
fn the_secret_gate_admits_the_configured_secret_and_nothing_else() {
    assert!(admits("open sesame"));

    for wrong in ["open barley", "open", "open sesame seed", ""] {
        assert!(!admits(wrong), "{wrong:?} opened the session");
    }
}
`

func withAwsLcRs(manifest string) string {
	return strings.Replace(manifest, "[dependencies]\n", "[dependencies]\naws-lc-rs = \"1\"\n", 1)
}

func standUpTheSessionCell(t *testing.T) (string, string) {
	t.Helper()

	cargo, err := exec.LookPath("cargo")
	if err != nil {
		t.Skip("cargo is not on PATH")
	}

	root := t.TempDir()
	write := writeUnder(t, root)

	write("Cargo.toml", withAwsLcRs(cargoCrateManifest)+layerFeatures)

	opts := sessionOptions()
	opts.Ports = []udprust.PortSpec{counterPort()}
	opts.Gate = secretGate()
	opts.SrcDir = root

	files, err := udprust.Generate([]byte(sessionProto), opts)
	if err != nil {
		t.Fatalf("generating the cell: %v", err)
	}

	write("src/lib.rs", cargoCellLib)
	write("tests/session.rs", cargoSessionTest)
	write("tests/allocations.rs", cargoAllocationTest)
	write("tests/secret_gate.rs", cargoSecretGateTest)

	for _, f := range files {
		if strings.HasSuffix(f.Path, ".yaml") {
			continue
		}

		write(filepath.Join("src", "udp", f.Path), f.Content)
	}

	write("src/udp/controller/hello_datagram_controller.rs", cargoSessionControllerImpl)

	return cargo, root
}

func TestTheGeneratedSessionCellGatesAHelloFollowsThePeerAndPushesOnTick(t *testing.T) {
	t.Parallel()

	cargo, root := standUpTheSessionCell(t)

	runCargo(t, cargo, root, "test", "--workspace")
}
