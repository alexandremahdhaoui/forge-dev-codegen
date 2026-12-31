#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

mod common;

use std::sync::Arc;
use std::time::Duration;

use players::adapter::places_client::{PlacesRestClient, PlacesRestClientConfig};
use players::controller::{
    PlayerControllerPorts, PlayerControllerWithPorts, SlipControllerPorts, SlipControllerWithPorts,
};
use players::driver::players::{HttpDriver, HttpDriverConfig, HttpDriverParts};
use tokio::io::{AsyncReadExt, AsyncWriteExt};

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
        request_time_limit: Duration::from_secs(30),
    };
    let mut driver = HttpDriver::new(HttpDriverParts {
        config,
        random_number: common::random_number,
        now: common::now,
        player_controller: players,
        slip_controller: slips,
        observability_controller: Arc::new(common::NothingRecorded),
    });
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
