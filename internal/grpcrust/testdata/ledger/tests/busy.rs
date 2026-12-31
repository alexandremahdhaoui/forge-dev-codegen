#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

mod common;

use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use ledger::adapter::ledger_client::{LedgerGrpcClient, LedgerGrpcClientConfig};
use ledger::controller::{
    AccountControllerPorts, AccountControllerWithPorts, ControllerError, MeasureController, MeasureControllerPorts,
    MeasureControllerWithPorts,
};
use ledger::driver::grpc::GrpcDriverConfig;
use ledger::port::ledger_client::{LedgerClient, LedgerClientError};
use ledger::types::ledger_messages::Measures as MeasuresMessage;
use ledger::types::measures::Measures;
use tokio::sync::oneshot;

const CONNECTIONS: usize = 2;
const REQUESTS_OF_A_CONNECTION: usize = 300;
const OPEN_REQUESTS: u32 = 256;
const PAUSE: Duration = Duration::from_secs(4);
const LONGEST_ANSWER: Duration = Duration::from_secs(40);

#[derive(Default)]
struct Slow {
    running: AtomicUsize,
    most: AtomicUsize,
    awaited: usize,
}

impl Slow {
    fn until_every_place_is_taken() -> Self {
        Self {
            awaited: OPEN_REQUESTS as usize,
            ..Self::default()
        }
    }
}

impl MeasureController for Slow {
    fn measure(&self, input: Measures) -> Result<Measures, ControllerError> {
        self.most.fetch_max(self.running.fetch_add(1, Ordering::SeqCst) + 1, Ordering::SeqCst);

        let end = Instant::now() + LONGEST_ANSWER / 2;
        while self.most.load(Ordering::SeqCst) < self.awaited && Instant::now() < end {
            std::thread::sleep(Duration::from_millis(10));
        }

        std::thread::sleep(PAUSE);
        self.running.fetch_sub(1, Ordering::SeqCst);

        Ok(input)
    }
}

fn message() -> MeasuresMessage {
    MeasuresMessage {
        flag: true,
        raw: vec![0, 255],
        ratio: 1.5,
        share: 0.25,
        fixed_small: 1,
        fixed_large: 1,
        small: 1,
        large: 1,
        signed_fixed_small: 1,
        signed_fixed_large: 1,
        signed_small: 1,
        signed_large: 1,
        count: 3,
        total: 1,
        r#type: "text".to_string(),
    }
}

struct Front(LedgerGrpcClient);

impl MeasureController for Front {
    fn measure(&self, input: Measures) -> Result<Measures, ControllerError> {
        self.0.measure(message()).unwrap();

        Ok(input)
    }
}

async fn serve(measures: Arc<dyn MeasureController>) -> String {
    serve_and_list(measures, Arc::default()).await
}

type LogTheEnd = Arc<dyn Fn() + Send + Sync>;

async fn serve_and_list(measures: Arc<dyn MeasureController>, running: Arc<Mutex<Vec<(&'static str, LogTheEnd)>>>) -> String {
    let accounts = Arc::new(AccountControllerWithPorts::new(AccountControllerPorts {}));
    let config = GrpcDriverConfig {
        addr: "127.0.0.1:0".to_string(),
        open_requests: OPEN_REQUESTS,
        request_time_limit: PAUSE / 2,
    };
    let mut driver = common::driver(config, accounts, measures, Arc::default());
    driver.list_running_in(running);
    driver.bind().await.unwrap();

    let endpoint = format!("http://127.0.0.1:{}", driver.local_port().unwrap());

    tokio::spawn(async move { driver.serve().await.unwrap() });

    endpoint
}

fn served_on_its_own_runtime(measures: Arc<dyn MeasureController>) -> oneshot::Receiver<String> {
    let (send, endpoint) = oneshot::channel();

    std::thread::spawn(move || {
        tokio::runtime::Runtime::new().unwrap().block_on(async move {
            send.send(serve(measures).await).unwrap();
            std::future::pending::<()>().await;
        });
    });

    endpoint
}

fn client(endpoint: String) -> LedgerGrpcClient {
    LedgerGrpcClient::new(LedgerGrpcClientConfig {
        endpoint,
        time_limit: LONGEST_ANSWER,
        max_concurrent_calls: None,
    })
    .unwrap()
}

fn answers_of_many(endpoint: String) -> oneshot::Receiver<(usize, usize)> {
    let (send, answered) = oneshot::channel();

    std::thread::spawn(move || {
        let runtime = tokio::runtime::Runtime::new().unwrap();
        let (told, answers) = std::sync::mpsc::channel();

        for _ in 0..CONNECTIONS {
            let client = {
                let _entered = runtime.enter();

                Arc::new(client(endpoint.clone()))
            };

            for _ in 0..REQUESTS_OF_A_CONNECTION {
                let (client, told, handle) = (client.clone(), told.clone(), runtime.handle().clone());

                std::thread::spawn(move || {
                    let _entered = handle.enter();

                    match client.measure(message()) {
                        Ok(_) => told.send(true).unwrap_or_default(),
                        Err(LedgerClientError::Refused { error_type, message, .. })
                            if error_type == "serviceUnavailable" && message == "Service Unavailable" =>
                        {
                            told.send(false).unwrap_or_default();
                        }
                        Err(other) => panic!("{other:?}"),
                    }
                });
            }
        }

        drop(told);

        let end = Instant::now() + LONGEST_ANSWER;
        let (mut answered, mut refused) = (0, 0);

        while let Ok(is_an_answer) = answers.recv_timeout(end.saturating_duration_since(Instant::now())) {
            *(if is_an_answer { &mut answered } else { &mut refused }) += 1;
        }

        let _ = send.send((answered, refused));
    });

    answered
}

#[tokio::test(flavor = "multi_thread")]
async fn four_hundred_connections_wait_for_a_server_that_accepts_none_yet() {
    let config = GrpcDriverConfig {
        addr: "localhost:0".to_string(),
        open_requests: OPEN_REQUESTS,
        request_time_limit: PAUSE / 2,
    };
    let accounts = Arc::new(AccountControllerWithPorts::new(AccountControllerPorts {}));
    let mut driver = common::driver(config, accounts, Arc::new(Slow::default()), Arc::default());
    driver.bind().await.unwrap();

    let port = driver.local_port().unwrap();
    let mut waiting = Vec::new();

    for _ in 0..400 {
        let connection = tokio::net::TcpStream::connect(("localhost", port));
        waiting.push(tokio::time::timeout(LONGEST_ANSWER, connection).await.unwrap().unwrap());
    }
}

async fn within(limit: Duration, is_reached: impl Fn() -> bool) -> bool {
    let end = Instant::now() + limit;

    while !is_reached() && Instant::now() < end {
        tokio::time::sleep(Duration::from_millis(10)).await;
    }

    is_reached()
}

#[tokio::test(flavor = "multi_thread")]
async fn a_method_that_has_started_runs_to_its_end_when_its_client_leaves() {
    let slow = Arc::new(Slow::default());
    let endpoint = served_on_its_own_runtime(slow.clone()).await.unwrap();
    let of_the_client = tokio::runtime::Runtime::new().unwrap();
    let handle = of_the_client.handle().clone();

    std::thread::spawn(move || {
        let _entered = handle.enter();
        client(endpoint).measure(message())
    });

    assert!(within(LONGEST_ANSWER, || slow.running.load(Ordering::SeqCst) == 1).await);
    of_the_client.shutdown_background();
    assert!(within(LONGEST_ANSWER, || slow.running.load(Ordering::SeqCst) == 0).await);
}

async fn check_the_limit(endpoint: String, slow: &Slow) {
    let (answered, refused) = answers_of_many(endpoint).await.unwrap();

    assert_eq!(answered + refused, CONNECTIONS * REQUESTS_OF_A_CONNECTION);
    assert!(answered >= OPEN_REQUESTS as usize && refused > 0, "{answered} answered and {refused} refused");
    assert_eq!(slow.most.load(Ordering::SeqCst), OPEN_REQUESTS as usize);
}

#[tokio::test(flavor = "multi_thread")]
async fn six_hundred_calls_get_an_answer_or_a_refusal_while_the_server_behind_a_client_is_slow() {
    let slow = Arc::new(Slow::until_every_place_is_taken());
    let behind = served_on_its_own_runtime(slow.clone()).await.unwrap();

    check_the_limit(serve(Arc::new(Front(client(behind)))).await, &slow).await;
}

#[tokio::test(flavor = "multi_thread")]
async fn a_server_refuses_each_call_above_its_limit() {
    let slow = Arc::new(Slow::until_every_place_is_taken());

    check_the_limit(serve(slow.clone()).await, &slow).await;
}

#[tokio::test(flavor = "multi_thread")]
async fn a_server_lists_a_call_until_its_method_ends() {
    let running = Arc::new(Mutex::new(Vec::new()));
    let endpoint = serve_and_list(Arc::new(Slow::default()), running.clone()).await;
    let handle = tokio::runtime::Handle::current();

    std::thread::spawn(move || {
        let _entered = handle.enter();
        client(endpoint).measure(message())
    });

    assert!(within(LONGEST_ANSWER, || running.lock().unwrap().iter().map(|(operation, _)| *operation).eq(["Measure"])).await);
    assert!(within(LONGEST_ANSWER, || running.lock().unwrap().is_empty()).await);
}

#[test]
fn a_call_ends_only_once() {
    let ids = ledger::types::request_ids::RequestIds::after(None, || 7);

    assert_eq!([ids.end(), ids.end()], [true, false]);
}

#[tokio::test(flavor = "multi_thread")]
async fn a_server_refuses_a_message_above_the_limit() {
    let endpoint = serve(Arc::new(MeasureControllerWithPorts::new(MeasureControllerPorts {}))).await;
    let too_long = MeasuresMessage {
        raw: vec![0; 4_194_304],
        ..message()
    };

    assert!(client(endpoint.clone()).measure(too_long).is_err());
    assert!(client(endpoint).measure(message()).is_ok());
}

#[tokio::test(flavor = "multi_thread")]
async fn a_call_after_many_calls_gets_an_answer() {
    let endpoint = serve(Arc::new(MeasureControllerWithPorts::new(MeasureControllerPorts {}))).await;

    answers_of_many(endpoint.clone()).await.unwrap();

    assert!(client(endpoint).measure(message()).is_ok());
}
