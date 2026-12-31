#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

mod common;

use std::sync::Arc;

use ledger::adapter::ledger_client::{LedgerGrpcClient, LedgerGrpcClientConfig};
use ledger::controller::{
    AccountController, AccountControllerPorts, AccountControllerWithPorts, ControllerError, MeasureController,
    MeasureControllerPorts, MeasureControllerWithPorts,
};
use ledger::driver::grpc::GrpcDriverConfig;
use ledger::port::ledger_client::{LedgerClient, LedgerClientError};
use ledger::types::ledger_messages::{
    CloseAllReply, CloseAllRequest, ListRequest, Measures as MeasuresMessage, OpenRequest, Owner, RefuseRequest,
};
use ledger::types::account::Account;
use ledger::types::measures::Measures;
use ledger::types::refusal::Refusal;

const PATIENCE: std::time::Duration = std::time::Duration::from_secs(60);

struct Broken;

impl MeasureController for Broken {
    fn measure(&self, input: Measures) -> Result<Measures, ControllerError> {
        Ok(Measures {
            small: i64::from(i32::MAX) + 1,
            ..input
        })
    }
}

fn config(addr: &str) -> GrpcDriverConfig {
    GrpcDriverConfig {
        addr: addr.to_string(),
        open_requests: 256,
        request_time_limit: std::time::Duration::from_secs(30),
    }
}

async fn client_of(measures: Arc<dyn MeasureController>) -> LedgerGrpcClient {
    client_with(Arc::new(AccountControllerWithPorts::new(AccountControllerPorts {})), measures).await
}

async fn client_with(accounts: Arc<dyn AccountController>, measures: Arc<dyn MeasureController>) -> LedgerGrpcClient {
    client_with_limit(endpoint_of(accounts, measures).await, PATIENCE)
}

async fn endpoint_of(accounts: Arc<dyn AccountController>, measures: Arc<dyn MeasureController>) -> String {
    recorded_endpoint_of(accounts, measures, Arc::default()).await
}

async fn recorded_endpoint_of(accounts: Arc<dyn AccountController>, measures: Arc<dyn MeasureController>, recorded: Arc<common::Recorded>) -> String {
    let mut driver = common::driver(config("127.0.0.1:0"), accounts, measures, recorded);
    driver.bind().await.unwrap();

    let endpoint = format!("http://127.0.0.1:{}", driver.local_port().unwrap());

    tokio::spawn(async move { driver.serve().await.unwrap() });

    endpoint
}

fn client_with_limit(endpoint: String, time_limit: std::time::Duration) -> LedgerGrpcClient {
    LedgerGrpcClient::new(LedgerGrpcClientConfig { endpoint, time_limit, max_concurrent_calls: None }).unwrap()
}

async fn client()-> LedgerGrpcClient {
    client_of(Arc::new(MeasureControllerWithPorts::new(MeasureControllerPorts {}))).await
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
    }
}

fn owner(name: &str) -> Owner {
    Owner {
        name: name.to_string(),
        aliases: vec!["one".to_string(), "two".to_string()],
    }
}

fn open(owner: Option<Owner>, deputy: Option<Owner>, mood: &str) -> OpenRequest {
    OpenRequest {
        account_id: "one".to_string(),
        heirs: owner.iter().cloned().collect(),
        owner,
        deputy,
        mood: mood.to_string(),
    }
}

struct Front(LedgerGrpcClient);

impl MeasureController for Front {
    fn measure(&self, input: Measures) -> Result<Measures, ControllerError> {
        self.0.list(ListRequest {}).unwrap();

        Ok(input)
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_call_inside_of_a_call_keeps_the_trace() {
    let accounts = || Arc::new(AccountControllerWithPorts::new(AccountControllerPorts {}));
    let recorded = Arc::new(common::Recorded::default());
    let time_limit = std::time::Duration::from_secs(5);

    let behind = recorded_endpoint_of(accounts(), Arc::new(Broken), recorded.clone()).await;
    let front = Arc::new(Front(client_with_limit(behind, time_limit)));
    let endpoint = recorded_endpoint_of(accounts(), front, recorded.clone()).await;

    client_with_limit(endpoint, time_limit).measure(measures()).unwrap();

    let calls = recorded.0.lock().unwrap();
    let [inner, outer] = &calls[..] else {
        panic!("the servers recorded {calls:?}");
    };

    assert_eq!((inner.operation, outer.operation), (Some("List"), Some("Measure")));
    assert_eq!(inner.trace_id, outer.trace_id);
    assert_eq!(inner.parent_span_id.as_ref(), Some(&outer.span_id));
    assert_eq!(outer.parent_span_id, None);
}

#[tokio::test(flavor = "multi_thread")]
async fn every_scalar_comes_back_as_it_was_sent() {
    assert_eq!(client().await.measure(measures()).unwrap(), measures());
}

#[tokio::test(flavor = "multi_thread")]
async fn a_message_inside_a_message_and_a_list_of_messages_come_back() {
    let client = client().await;

    for deputy in [None, Some(owner("Bob"))] {
        let account = client.open(open(Some(owner("Ada")), deputy.clone(), "calm")).unwrap();

        assert_eq!(account.account_id, "one");
        assert_eq!(account.owner, Some(owner("Ada")));
        assert_eq!(account.deputy, deputy);
        assert_eq!(account.heirs, [owner("Ada")]);
        assert_eq!(account.mood, "calm");
    }

    let accounts = client.list(ListRequest {}).unwrap().accounts;
    assert_eq!((accounts.len(), accounts[0].mood.as_str()), (1, "very-loud"));

    assert_eq!(client.close_all(CloseAllRequest {}).unwrap(), CloseAllReply {});
}

#[tokio::test(flavor = "multi_thread")]
async fn a_request_that_the_type_of_the_program_cannot_hold_is_refused_naming_its_field() {
    let client = client().await;
    let invalid = |error: LedgerClientError, wanted: &str| match error {
        LedgerClientError::Refused { error_type, message, .. } => assert_eq!((error_type.as_str(), message.as_str()), ("requestNotValid", wanted)),
        other => panic!("wanted an invalid request, got {other:?}"),
    };

    invalid(
        client.open(open(None, None, "calm")).unwrap_err(),
        "owner: the field is missing",
    );
    invalid(
        client.open(open(Some(owner("Ada")), None, "wild")).unwrap_err(),
        "mood: the value is not one of calm, very-loud",
    );
    invalid(
        client.open(open(None, None, "wild")).unwrap_err(),
        "mood: the value is not one of calm, very-loud\nowner: the field is missing",
    );
    invalid(
        client
            .measure(MeasuresMessage {
                total: u64::MAX,
                ..measures()
            })
            .unwrap_err(),
        "total: the number is out of range",
    );
}

#[tokio::test(flavor = "multi_thread")]
async fn an_answer_that_the_message_cannot_hold_is_an_internal_error_without_its_cause() {
    let error = client_of(Arc::new(Broken)).await.measure(measures()).unwrap_err();

    assert!(
        matches!(&error, LedgerClientError::Runtime { operation, message, .. } if operation == "Measure" && message == "Internal: Internal Server Error"),
        "{error:?}"
    );
}

#[tokio::test(flavor = "multi_thread")]
async fn a_client_reads_back_the_name_of_every_error() {
    let client = client().await;

    for (reason, wanted_type, wanted) in [
        ("ticketIsMissing", "ticketIsMissing", "the ticket is missing"),
        ("accountIsOfAnother", "accountIsOfAnother", "the account belongs to another person"),
        ("accountIsUnknown", "accountIsUnknown", r#"no account has the id "one""#),
        ("reasonIsInvalid", "reasonIsInvalid", "the reason is invalid"),
        ("accountIsClosed", "accountIsClosed", "the account is closed"),
        ("callsAreTooMany", "callsAreTooMany", "too many calls"),
        ("other", "reasonIsMissing", "no code handles the reason"),
    ] {
        let refused = client.refuse(RefuseRequest { reason: reason.to_string() }).unwrap_err();

        assert!(
            matches!(&refused, LedgerClientError::Refused { operation, error_type, message } if operation == "Refuse" && error_type == wanted_type && message == wanted),
            "{refused:?}"
        );
        assert_eq!(refused.to_string(), format!("calling \"Refuse\": refused with {wanted_type}: {wanted}"));
    }
}

async fn status_of(reason: &[u8]) -> tonic::Status {
    let accounts = Arc::new(AccountControllerWithPorts::new(AccountControllerPorts {}));
    let endpoint = endpoint_of(accounts, Arc::new(Broken)).await;
    let channel = tonic::transport::Endpoint::from_shared(endpoint).unwrap().connect().await.unwrap();
    let mut client = tonic::client::Grpc::new(channel);
    client.ready().await.unwrap();

    let path = tonic::codegen::http::uri::PathAndQuery::from_static("/sample.ledger.v1.Ledger/Refuse");
    let codec: tonic_prost::ProstCodec<Vec<u8>, ()> = tonic_prost::ProstCodec::default();

    client.unary(tonic::Request::new(reason.to_vec()), path, codec).await.unwrap_err()
}

#[tokio::test(flavor = "multi_thread")]
async fn a_text_that_is_not_valid_utf_8_is_refused() {
    let status = status_of(b"a\xffb").await;

    assert_eq!(status.code(), tonic::Code::Internal, "{status}");
    assert!(status.message().contains("data is not UTF-8 encoded"), "{status}");
}

#[tokio::test(flavor = "multi_thread")]
async fn every_error_has_the_code_of_its_http_status_and_its_name_in_the_metadata() {
    for (name, code) in [
        ("ticketIsMissing", tonic::Code::Unauthenticated),
        ("accountIsOfAnother", tonic::Code::PermissionDenied),
        ("accountIsUnknown", tonic::Code::NotFound),
        ("reasonIsInvalid", tonic::Code::InvalidArgument),
        ("accountIsClosed", tonic::Code::FailedPrecondition),
        ("callsAreTooMany", tonic::Code::ResourceExhausted),
        ("reasonIsMissing", tonic::Code::Unimplemented),
    ] {
        let status = status_of(name.as_bytes()).await;

        assert_eq!(status.code(), code, "{status}");
        assert_eq!(status.metadata().get("type").unwrap(), name, "{status}");

        let account = status.metadata().get_bin("account-id-bin").map(|value| value.to_bytes().unwrap());
        assert_eq!(account.as_deref(), (name == "accountIsUnknown").then_some(&b"one"[..]), "{status}");

        let pause = status.metadata().get("grpc-retry-pushback-ms").map(|pause| pause.to_str().unwrap());
        assert_eq!(pause, (name == "callsAreTooMany").then_some("90000"), "{status}");
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_client_names_a_standard_error_by_the_code_of_the_server() {
    let answers = tonic::service::AxumRouter::new().fallback(|| async { tonic::Status::not_found("no page").into_http::<tonic::service::AxumBody>() });
    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let endpoint = format!("http://{}", listener.local_addr().unwrap());

    tokio::spawn(
        tonic::transport::Server::builder()
            .add_routes(answers.into())
            .serve_with_incoming(tonic::transport::server::TcpIncoming::from(listener)),
    );

    let refused = client_with_limit(endpoint, PATIENCE).list(ListRequest {}).unwrap_err();

    assert!(
        matches!(&refused, LedgerClientError::Refused { error_type, message, .. } if error_type == "notFound" && message == "no page"),
        "{refused:?}"
    );
}

#[tokio::test(flavor = "multi_thread")]
async fn an_address_and_an_endpoint_that_cannot_be_read_are_never_shown() {
    let accounts = Arc::new(AccountControllerWithPorts::new(AccountControllerPorts {}));
    let mut driver = common::driver(config("typed-secret"), accounts, Arc::new(Broken), Arc::default());

    assert_eq!(
        driver.bind().await.unwrap_err().to_string(),
        "binding the grpc driver to an address that is not shown because it may contain a secret, expected an IP address with a port like 127.0.0.1:8080"
    );

    let endpoint = "typed secret".to_string();
    assert_eq!(
        LedgerGrpcClient::new(LedgerGrpcClientConfig { endpoint, time_limit: PATIENCE, max_concurrent_calls: None }).err().unwrap().to_string(),
        "reading the endpoint of the grpc client, which is not shown because it may contain a secret, expected a URL like http://127.0.0.1:8080"
    );
}

#[tokio::test(flavor = "multi_thread")]
async fn a_server_that_stops_ends_without_an_error() {
    let accounts = Arc::new(AccountControllerWithPorts::new(AccountControllerPorts {}));
    let mut driver = common::driver(config("127.0.0.1:0"), accounts, Arc::new(Broken), Arc::default());
    driver.bind().await.unwrap();
    let (stop, stopped) = tokio::sync::watch::channel(());
    driver.stop_with(stopped);
    let server = tokio::spawn(driver.serve());

    stop.send(()).unwrap();

    tokio::time::timeout(PATIENCE, server).await.unwrap().unwrap().unwrap();
}

#[tokio::test(flavor = "multi_thread")]
async fn a_server_that_does_not_answer_is_a_runtime_error_that_keeps_its_cause() {
    let endpoint = "http://127.0.0.1:1".to_string();
    let client = client_with_limit(endpoint, PATIENCE);

    let error = client.list(ListRequest {}).unwrap_err();
    assert!(
        matches!(&error, LedgerClientError::Runtime { message, source: Some(_), .. } if message.starts_with("Unavailable: ")),
        "{error:?}"
    );
}

#[derive(Default)]
struct Busy {
    lists: std::sync::atomic::AtomicUsize,
    closings: std::sync::atomic::AtomicUsize,
}

impl AccountController for Busy {
    fn close_all(&self) -> Result<Account, ControllerError> {
        self.closings.fetch_add(1, std::sync::atomic::Ordering::SeqCst);

        Err(ControllerError::calls_are_too_many())
    }

    fn list(&self) -> Result<Vec<Account>, ControllerError> {
        match self.lists.fetch_add(1, std::sync::atomic::Ordering::SeqCst) {
            0 | 1 => Err(ControllerError::calls_are_too_many()),
            2 => Ok(Vec::new()),
            _ => Err(ControllerError::account_is_closed()),
        }
    }

    fn open(&self, _input: Account) -> Result<Account, ControllerError> {
        Err(ControllerError::account_is_closed())
    }

    fn refuse(&self, _input: Refusal) -> Result<(), ControllerError> {
        Err(ControllerError::account_is_closed())
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_client_repeats_only_an_rpc_that_the_proto_document_marks_as_reading() {
    let busy = Arc::new(Busy::default());
    let client = client_with(busy.clone(), Arc::new(MeasureControllerWithPorts::new(MeasureControllerPorts {}))).await;

    assert!(client.list(ListRequest {}).unwrap().accounts.is_empty());
    assert_eq!(busy.lists.load(std::sync::atomic::Ordering::SeqCst), 3);

    let closed = client.list(ListRequest {}).unwrap_err();
    assert!(matches!(&closed, LedgerClientError::Refused { error_type, .. } if error_type == "accountIsClosed"), "{closed:?}");
    assert_eq!(busy.lists.load(std::sync::atomic::Ordering::SeqCst), 4, "a refusal is no failure that passes");

    let many = client.close_all(CloseAllRequest {}).unwrap_err();
    assert!(matches!(&many, LedgerClientError::Refused { error_type, .. } if error_type == "callsAreTooMany"), "{many:?}");
    assert_eq!(busy.closings.load(std::sync::atomic::Ordering::SeqCst), 1);
}

#[tokio::test(flavor = "multi_thread")]
async fn a_call_to_a_silent_server_ends_after_the_time_limit() {
    let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
    let endpoint = format!("http://{}", listener.local_addr().unwrap());
    let client = client_with_limit(endpoint, std::time::Duration::from_millis(500));

    std::thread::spawn(move || listener.incoming().collect::<Vec<_>>());

    for call in [
        &(|| client.list(ListRequest {}).map(drop)) as &dyn Fn() -> Result<(), LedgerClientError>,
        &|| client.close_all(CloseAllRequest {}).map(drop),
    ] {
        let started = std::time::Instant::now();
        let error = call().unwrap_err();
        let waited = started.elapsed().as_millis();

        assert!(
            matches!(&error, LedgerClientError::Runtime { message, .. } if message == "no answer came within the timeLimit of 500ms"),
            "{error:?}"
        );
        assert!((500..5_000).contains(&waited), "{waited} ms");
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn all_repeated_calls_together_end_after_one_time_limit() {
    let answers = tonic::service::AxumRouter::new().fallback(|| async {
        tokio::time::sleep(std::time::Duration::from_millis(300)).await;
        tonic::Status::unavailable("no").into_http::<tonic::service::AxumBody>()
    });
    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let endpoint = format!("http://{}", listener.local_addr().unwrap());

    tokio::spawn(
        tonic::transport::Server::builder()
            .add_routes(answers.into())
            .serve_with_incoming(tonic::transport::server::TcpIncoming::from(listener)),
    );

    let error = client_with_limit(endpoint, std::time::Duration::from_millis(500)).list(ListRequest {}).unwrap_err();

    assert!(
        matches!(&error, LedgerClientError::Runtime { message, .. } if message == "no answer came within the timeLimit of 500ms"),
        "{error:?}"
    );
}

async fn largest_number_of_calls_at_the_same_time(max_concurrent_calls: Option<u32>) -> usize {
    let open = Arc::new(std::sync::atomic::AtomicUsize::new(0));
    let most = Arc::new(std::sync::atomic::AtomicUsize::new(0));
    let (counted, largest) = (open.clone(), most.clone());
    let answers = tonic::service::AxumRouter::new().fallback(move || {
        let counted = counted.clone();

        largest.fetch_max(counted.fetch_add(1, std::sync::atomic::Ordering::SeqCst) + 1, std::sync::atomic::Ordering::SeqCst);

        async move {
            tokio::time::sleep(std::time::Duration::from_millis(500)).await;
            counted.fetch_sub(1, std::sync::atomic::Ordering::SeqCst);

            tonic::Status::not_found("no").into_http::<tonic::service::AxumBody>()
        }
    });
    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let endpoint = format!("http://{}", listener.local_addr().unwrap());

    tokio::spawn(
        tonic::transport::Server::builder()
            .add_routes(answers.into())
            .serve_with_incoming(tonic::transport::server::TcpIncoming::from(listener)),
    );

    let client = Arc::new(LedgerGrpcClient::new(LedgerGrpcClientConfig { endpoint, time_limit: PATIENCE, max_concurrent_calls }).unwrap());
    let calls: Vec<_> = (0..4)
        .map(|_| {
            let client = client.clone();

            tokio::spawn(async move { client.close_all(CloseAllRequest {}) })
        })
        .collect();

    for call in calls {
        let error = call.await.unwrap().unwrap_err();

        assert!(
            matches!(&error, LedgerClientError::Refused { error_type, message, .. } if error_type == "notFound" && message == "no"),
            "{error:?}"
        );
    }

    most.load(std::sync::atomic::Ordering::SeqCst)
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn a_client_makes_only_the_declared_number_of_calls_at_the_same_time() {
    assert_eq!(largest_number_of_calls_at_the_same_time(Some(2)).await, 2);
    assert_eq!(largest_number_of_calls_at_the_same_time(None).await, 4);
}

async fn server_that_answers(code: tonic::Code) -> (LedgerGrpcClient, Arc<std::sync::atomic::AtomicUsize>) {
    let asked = Arc::new(std::sync::atomic::AtomicUsize::new(0));
    let counted = asked.clone();
    let answers = tonic::service::AxumRouter::new().fallback(move || {
        counted.fetch_add(1, std::sync::atomic::Ordering::SeqCst);

        async move { tonic::Status::new(code, "no").into_http::<tonic::service::AxumBody>() }
    });

    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let endpoint = format!("http://{}", listener.local_addr().unwrap());

    tokio::spawn(
        tonic::transport::Server::builder()
            .add_routes(answers.into())
            .serve_with_incoming(tonic::transport::server::TcpIncoming::from(listener)),
    );

    (client_with_limit(endpoint, PATIENCE), asked)
}

#[tokio::test(flavor = "multi_thread")]
async fn a_client_repeats_a_read_after_each_code_that_can_pass_and_after_no_other_code() {
    for code in (1..=16).map(tonic::Code::from) {
        let (client, asked) = server_that_answers(code).await;
        let tries = match code {
            tonic::Code::Unavailable
            | tonic::Code::DeadlineExceeded
            | tonic::Code::ResourceExhausted
            | tonic::Code::Internal
            | tonic::Code::Unknown => 3,
            _ => 1,
        };

        client.list(ListRequest {}).unwrap_err();
        assert_eq!(asked.load(std::sync::atomic::Ordering::SeqCst), tries, "{code:?}");
    }
}
