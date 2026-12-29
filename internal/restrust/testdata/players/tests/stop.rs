#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

use std::sync::Arc;
use std::time::Duration;

use players::adapter::places_client::{PlacesRestClient, PlacesRestClientConfig};
use players::controller::{
    PlayerControllerPorts, PlayerControllerWithPorts, SlipControllerPorts, SlipControllerWithPorts,
};
use players::driver::players::{HttpDriver, HttpDriverConfig};
use tokio::io::{AsyncReadExt, AsyncWriteExt};

const SENT: &str = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01";

fn number() -> u64 {
    0
}

async fn driver() -> (HttpDriver, String) {
    let players = Arc::new(PlayerControllerWithPorts::new(PlayerControllerPorts {}));
    let slips = Arc::new(SlipControllerWithPorts::new(SlipControllerPorts {
        places_client: Arc::new(PlacesRestClient::new(PlacesRestClientConfig {
            base_url: "http://127.0.0.1:8080".to_string(),
            time_limit: Duration::from_secs(5),
            max_concurrent_calls: None,
        })),
    }));
    let config = HttpDriverConfig {
        addr: "127.0.0.1:0".to_string(),
        open_requests: 256,
    };
    let mut driver = HttpDriver::new(config, players, slips);
    driver.bind().await.unwrap();

    let address = format!("127.0.0.1:{}", driver.local_port().unwrap());

    (driver, address)
}

#[tokio::test(flavor = "multi_thread")]
async fn a_server_that_stops_finishes_the_open_request_and_accepts_no_new_one() {
    let (mut driver, address) = driver().await;
    let (stop, stopped) = tokio::sync::watch::channel(());
    driver.stop_with(stopped);
    let mut server = tokio::spawn(driver.serve());

    let mut open = tokio::net::TcpStream::connect(&address).await.unwrap();
    open.write_all(b"PUT /players/a HTTP/1.1\r\nhost: a\r\nconnection: close\r\ncontent-type: application/json\r\ncontent-length: 2\r\n\r\n{")
        .await
        .unwrap();
    tokio::time::sleep(Duration::from_millis(200)).await;

    stop.send(()).unwrap();

    assert!(tokio::time::timeout(Duration::from_millis(300), &mut server).await.is_err());
    assert!(tokio::net::TcpStream::connect(&address).await.is_err());

    open.write_all(b"}").await.unwrap();
    let mut answer = String::new();
    open.read_to_string(&mut answer).await.unwrap();

    assert!(answer.starts_with("HTTP/1.1 4"), "{answer}");
    server.await.unwrap().unwrap();
    stop.closed().await;
}

#[tokio::test(flavor = "multi_thread")]
async fn a_server_keeps_the_trace_of_the_client_and_gives_the_answer_its_own_span() {
    let (mut driver, address) = driver().await;
    driver.trace_with(number);
    tokio::spawn(driver.serve());

    let fresh = "00-00000000000000010000000000000000-0000000000000001-01";

    for (sent, answered) in [
        (SENT, "00-4bf92f3577b34da6a3ce929d0e0e4736-0000000000000001-01"),
        ("00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-00", "00-4bf92f3577b34da6a3ce929d0e0e4736-0000000000000001-00"),
        ("", fresh),
        ("a-b-c-d", fresh),
        ("00-00000000000000000000000000000000-00f067aa0ba902b7-01", fresh),
        ("00-4BF92F3577B34DA6A3CE929D0E0E4736-00f067aa0ba902b7-01", fresh),
        ("01-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01", fresh),
    ] {
        let response = reqwest::Client::new()
            .get(format!("http://{address}/nothing"))
            .header("traceparent", sent)
            .send()
            .await
            .unwrap();

        assert_eq!(response.headers()["traceparent"], answered, "{sent}");
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_driver_without_a_source_of_numbers_answers_no_trace() {
    let (driver, address) = driver().await;
    tokio::spawn(driver.serve());

    let response = reqwest::Client::new()
        .get(format!("http://{address}/nothing"))
        .header("traceparent", SENT)
        .send()
        .await
        .unwrap();

    assert!(!response.headers().contains_key("traceparent"));
}
