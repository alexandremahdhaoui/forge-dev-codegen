#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::Arc;
use std::time::{Duration, Instant};

use ledger::adapter::ledger_client::{LedgerGrpcClient, LedgerGrpcClientConfig};
use ledger::controller::{
    AccountControllerPorts, AccountControllerWithPorts, ControllerError, MeasureController, MeasureControllerPorts,
    MeasureControllerWithPorts,
};
use ledger::driver::grpc::{GrpcDriver, GrpcDriverConfig};
use ledger::port::ledger_client::LedgerClient;
use ledger::types::ledger_messages::Measures as MeasuresMessage;
use ledger::types::measures::Measures;
use tokio::sync::oneshot;

const CONNECTIONS: usize = 2;
const REQUESTS_OF_A_CONNECTION: usize = 300;
const PLACES: usize = 256;
const PAUSE: Duration = Duration::from_secs(4);
const LONGEST_ANSWER: Duration = Duration::from_secs(40);

#[derive(Default)]
struct Slow {
    running: AtomicUsize,
    most: AtomicUsize,
}

impl MeasureController for Slow {
    fn measure(&self, input: Measures) -> Result<Measures, ControllerError> {
        self.most.fetch_max(self.running.fetch_add(1, Ordering::SeqCst) + 1, Ordering::SeqCst);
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
    let accounts = Arc::new(AccountControllerWithPorts::new(AccountControllerPorts {}));
    let mut driver = GrpcDriver::new(GrpcDriverConfig::default(), accounts, measures);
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

fn answers_of_many(endpoint: String) -> oneshot::Receiver<usize> {
    let (send, answered) = oneshot::channel();

    std::thread::spawn(move || {
        let runtime = tokio::runtime::Runtime::new().unwrap();
        let (told, answers) = std::sync::mpsc::channel();

        for _ in 0..CONNECTIONS {
            let client = {
                let _entered = runtime.enter();

                Arc::new(LedgerGrpcClient::new(LedgerGrpcClientConfig { endpoint: endpoint.clone() }).unwrap())
            };

            for _ in 0..REQUESTS_OF_A_CONNECTION {
                let (client, told, handle) = (client.clone(), told.clone(), runtime.handle().clone());

                std::thread::spawn(move || {
                    let _entered = handle.enter();

                    if client.measure(message()).is_ok() {
                        let _ = told.send(());
                    }
                });
            }
        }

        drop(told);

        let end = Instant::now() + LONGEST_ANSWER;
        let mut count = 0;

        while answers.recv_timeout(end.saturating_duration_since(Instant::now())).is_ok() {
            count += 1;
        }

        let _ = send.send(count);
    });

    answered
}

#[tokio::test(flavor = "multi_thread")]
async fn four_hundred_connections_wait_for_a_server_that_accepts_none_yet() {
    let config = GrpcDriverConfig {
        addr: "localhost:0".to_string(),
    };
    let accounts = Arc::new(AccountControllerWithPorts::new(AccountControllerPorts {}));
    let mut driver = GrpcDriver::new(config, accounts, Arc::new(Slow::default()));
    driver.bind().await.unwrap();

    let port = driver.local_port().unwrap();
    let mut waiting = Vec::new();

    for _ in 0..400 {
        let connection = tokio::net::TcpStream::connect(("localhost", port));
        waiting.push(tokio::time::timeout(Duration::from_millis(500), connection).await.unwrap().unwrap());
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
        let client = LedgerGrpcClient::new(LedgerGrpcClientConfig { endpoint }).unwrap();

        client.measure(message())
    });

    assert!(within(LONGEST_ANSWER, || slow.running.load(Ordering::SeqCst) == 1).await);
    of_the_client.shutdown_background();
    assert!(within(PAUSE * 2, || slow.running.load(Ordering::SeqCst) == 0).await);
}

#[tokio::test(flavor = "multi_thread")]
async fn six_hundred_calls_get_an_answer_while_the_server_behind_a_client_is_slow() {
    let slow = Arc::new(Slow::default());
    let behind = served_on_its_own_runtime(slow.clone()).await.unwrap();
    let endpoint = serve(Arc::new(Front(LedgerGrpcClient::new(LedgerGrpcClientConfig { endpoint: behind }).unwrap()))).await;

    assert_eq!(answers_of_many(endpoint).await.unwrap(), CONNECTIONS * REQUESTS_OF_A_CONNECTION);
}

#[tokio::test(flavor = "multi_thread")]
async fn a_server_runs_only_as_many_methods_as_it_has_places() {
    let slow = Arc::new(Slow::default());
    let endpoint = serve(slow.clone()).await;

    assert_eq!(answers_of_many(endpoint).await.unwrap(), CONNECTIONS * REQUESTS_OF_A_CONNECTION);
    assert_eq!(slow.most.load(Ordering::SeqCst), PLACES);
}

#[tokio::test(flavor = "multi_thread")]
async fn a_call_after_many_calls_gets_an_answer() {
    let endpoint = serve(Arc::new(MeasureControllerWithPorts::new(MeasureControllerPorts {}))).await;

    answers_of_many(endpoint.clone()).await.unwrap();

    let client = LedgerGrpcClient::new(LedgerGrpcClientConfig { endpoint }).unwrap();
    assert!(client.measure(message()).is_ok());
}
