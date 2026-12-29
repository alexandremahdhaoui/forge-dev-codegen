#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

mod common;

use std::sync::Arc;
use std::time::Duration;

use players::adapter::places_client::{PlacesRestClient, PlacesRestClientConfig};
use players::controller::{
    PlayerControllerPorts, PlayerControllerWithPorts, SlipControllerPorts, SlipControllerWithPorts,
};
use players::driver::players::{HttpDriver, HttpDriverConfig, HttpDriverParts};
use players::port::places_client::{PlacesClient, PlacesClientError};
use players::types::event_stream::NoEvent;
use players::types::places_messages::{GetPlaceRequest, WatchPlacesRequest};
use serde_json::{json, Value};
use tokio::io::{AsyncReadExt, AsyncWriteExt};

const ID: &str = "0b7c6a52-94DE-4e0f-9c3b-0123456789ab";

const VALUES: &[(&str, &str, &[&str], &[&str])] = &[
    (
        "id",
        "the value is not a uuid",
        &[ID],
        &["not-a-uuid", "", "0b7c6a52x94de-4e0f-9c3b-0123456789ab","0b7c6a5294de4e0f9c3b0123456789ab", "0b7c6a52-94de-4e0f-9c3b-0123456789ag", "{0b7c6a52-94de-4e0f-9c3b-0123456789ab}", "0b7c6a52-94de-4e0f-9c3b-0123456789é"],
    ),
    (
        "born",
        "the value is not a date like 2026-12-25",
        &["2026-12-25", "2024-02-29", "2000-02-29"],
        &["yesterday", "", "2026-02-29", "1900-02-29", "2026-13-01", "2026-00-10", "2026-04-31", "2026-01-00", "2026-1-1", "2026-12-25T00:00:00Z", "2026/12/25", "+026-12-25", "2026-12-é"],
    ),
    (
        "seenAt",
        "the value is not a date-time like 2026-12-25T09:30:00Z",
        &["2026-12-25T09:30:00Z", "2026-12-25T23:59:59.123456789+14:00", "2026-12-25T00:00:00-00:30"],
        &["yesterday", "", "2026-12-25", "2026-12-25 09:30:00Z", "2026-12-25T09:30:00", "2026-12-25T24:00:00Z", "2026-12-25T09:60:00Z", "2026-12-25T09:30:60Z", "2026-12-25T09:30:00.Z", "2026-12-25T09:30:00+1:00", "2026-12-25T09:30:00+24:00", "2026-02-30T09:30:00Z", "2026-12-25T09:30:00Zé"],
    ),
    (
        "photo",
        "the value is not base64",
        &["", "aGVsbG8=", "aGk=", "+/+/"],
        &["@@@", "aGk", "a===", "====", "aG=k", "aG-_", "aGk=\n"],
    ),
];

async fn serve() -> String {
    let players = Arc::new(PlayerControllerWithPorts::new(PlayerControllerPorts {}));
    let slips = Arc::new(SlipControllerWithPorts::new(SlipControllerPorts {
        places_client: Arc::new(places_client("http://127.0.0.1:8080".to_string())),
    }));
    let config = HttpDriverConfig {
        addr: "127.0.0.1:0".to_string(),
        open_requests: 256,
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

    let url = format!("http://127.0.0.1:{}/players/0042?cursor=ab", driver.local_port().unwrap());

    tokio::spawn(async move { driver.serve().await.unwrap() });

    url
}

async fn put(url: &str, query: &[(&str, &str)], property: &str, value: Value) -> (u16, Value) {
    let mut body = json!({ "alias": "Linus", "homes": [] });
    body[property] = value;

    let response = reqwest::Client::new().put(url).query(query).json(&body).send().await.unwrap();

    (response.status().as_u16(), response.json().await.unwrap())
}

fn refused(place: &str, fault: &str) -> (u16, Value) {
    (400, json!({ "type": "requestNotValid", "status": 400, "message": format!("validating {place:?}: {fault}") }))
}

#[tokio::test(flavor = "multi_thread")]
async fn a_text_reaches_the_controller_only_when_it_has_its_format() {
    let url = serve().await;

    for (property, fault, right, wrong) in VALUES {
        for text in *right {
            let (status, answer) = put(&url, &[], property, json!(text)).await;

            assert_eq!((status, &answer[property]), (200, &json!(text)), "{property} {text:?} {answer}");
        }

        for text in *wrong {
            assert_eq!(put(&url, &[], property, json!(text)).await, refused(property, fault), "{property} {text:?}");
        }
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn an_integer_reaches_the_controller_only_inside_its_range() {
    let url = serve().await;

    for (property, floor, ceiling, fault) in [
        ("level", i64::from(i32::MIN), i64::from(i32::MAX), "the value is not from -2147483648 to 2147483647"),
        ("steps", 1, i64::MAX, "the value is below 1"),
        ("rank", i64::MIN, 9, "the value is above 9"),
        ("score", 0, i64::from(i32::MAX), "the value is not from 0 to 2147483647"),
    ] {
        for value in [floor, ceiling] {
            assert_eq!(put(&url, &[], property, json!(value)).await.0, 200, "{property} {value}");
        }

        for value in [floor.checked_sub(1), ceiling.checked_add(1)].into_iter().flatten() {
            assert_eq!(put(&url, &[], property, json!(value)).await, refused(property, fault), "{property} {value}");
        }
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_number_reaches_the_controller_only_inside_its_range() {
    let url = serve().await;

    for (property, right, wrong, fault) in [
        ("warmth", [-50.0, 60.5, 0.1], [-300.0, -50.000001, 60.50001], "the value is not from -50 to 60.5"),
        ("share", [0.0, -0.0, f64::MAX], [-1e-300, -1.0, f64::MIN], "the value is below 0"),
        ("depth", [-3.25, -7.0, f64::MIN], [-3.125, 0.0, f64::MAX], "the value is above -3.14"),
    ] {
        for value in right {
            assert_eq!(put(&url, &[], property, json!(value)).await.0, 200, "{property} {value}");
        }

        for value in wrong {
            assert_eq!(put(&url, &[], property, json!(value)).await, refused(property, fault), "{property} {value}");
        }
    }

    assert_eq!(put(&url, &[], "warmth", json!(-300)).await, refused("warmth", "the value is not from -50 to 60.5"));
    assert_eq!(put(&url, &[], "warmth", json!(60)).await.0, 200);
}

#[tokio::test(flavor = "multi_thread")]
async fn nan_and_infinity_never_reach_the_controller() {
    let url = serve().await;

    for property in ["warmth", "share", "depth"] {
        for text in ["NaN", "Infinity", "-Infinity", "1e999", "-1e999"] {
            let body = format!("{{\"alias\": \"Linus\", \"homes\": [], \"{property}\": {text}}}");
            let sent = reqwest::Client::new().put(&url).header("content-type", "application/json").body(body).send().await.unwrap();

            assert_eq!(sent.status().as_u16(), 400, "{property} {text}");
        }

        assert_eq!(put(&url, &[], property, json!("NaN")).await, refused(property, "the value is not a number"));
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_format_is_checked_in_a_list_in_a_map_and_beside_null() {
    let url = serve().await;

    assert_eq!(put(&url, &[], "friends", json!([ID, null])).await.0, 200);
    assert_eq!(put(&url, &[], "friends", json!([ID, "x"])).await, refused("friends[]", "the value is not a uuid"));
    assert_eq!(put(&url, &[], "badges", json!({ "a": "2026-12-25" })).await.0, 200);
    assert_eq!(put(&url, &[], "badges", json!({ "a": "x" })).await, refused("badges.*", "the value is not a date like 2026-12-25"));
}

#[tokio::test(flavor = "multi_thread")]
async fn a_format_of_a_parameter_is_checked() {
    let url = serve().await;

    assert_eq!(put(&url, &[("visitor", ID), ("page", "0")], "alias", json!("Linus")).await.0, 200);
    assert_eq!(
        put(&url, &[("visitor", "x")], "alias", json!("Linus")).await,
        refused("visitor", "the value is not a uuid")
    );

    for page in ["-1", "2147483648"] {
        assert_eq!(
            put(&url, &[("page", page)], "alias", json!("Linus")).await,
            refused("page", "the value is not from 0 to 2147483647")
        );
    }
}

async fn client_that_reads(content_type: &'static str, answer: &'static str) -> PlacesRestClient {
    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let base_url = format!("http://{}", listener.local_addr().unwrap());

    tokio::spawn(async move {
        let (mut connection, _) = listener.accept().await.unwrap();
        let _ = connection.read(&mut [0; 4096]).await.unwrap();
        let length = answer.len();

        connection
            .write_all(format!("HTTP/1.1 200 OK\r\ncontent-type: {content_type}\r\ncontent-length: {length}\r\n\r\n{answer}").as_bytes())
            .await
            .unwrap();
    });

    places_client(base_url)
}

fn places_client(base_url: String) -> PlacesRestClient {
    PlacesRestClient::new(PlacesRestClientConfig {
        base_url,
        time_limit: Duration::from_secs(60),
        max_concurrent_calls: None,
    })
}

fn request() -> GetPlaceRequest {
    GetPlaceRequest { name: "home".to_string() }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_client_refuses_an_answer_with_a_wrong_format_and_names_its_place() {
    let right = r#"{"name": "home", "id": "0b7c6a52-94de-4e0f-9c3b-0123456789ab"}"#;
    let place = client_that_reads("application/json", right).await.get_place(request()).unwrap();
    assert_eq!(place.name, "home");

    for (answer, fault) in [
        (r#"{"name": "home", "id": "x"}"#, r#"validating "id": the value is not a uuid"#),
        (r#"{"id": null}"#, r#"validating "name": the property is required"#),
        (r#"{"name": "home", "inside": [{"name": "a", "id": "x"}]}"#, r#"validating "inside[].id": the value is not a uuid"#),
    ] {
        let error = client_that_reads("application/json", answer).await.get_place(request()).unwrap_err();

        assert!(
            matches!(&error, PlacesClientError::Runtime { operation, message, source: None } if operation == "getPlace" && *message == format!("reading the answer: {fault}")),
            "{error:?}"
        );
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_client_drops_an_event_with_a_wrong_format_and_reads_the_next_event() {
    let events = "data: {\"name\": \"a\", \"id\": \"x\"}\n\ndata: {\"name\": \"b\"}\n\n";
    let places = client_that_reads("text/event-stream", events).await.watch_places(WatchPlacesRequest {}).unwrap();

    assert_eq!(places.next_within(Duration::from_secs(60)).unwrap().name, "b");
    assert_eq!(places.next_within(Duration::from_secs(60)).unwrap_err(), NoEvent::Ended);
}

#[test]
fn a_dropped_event_and_its_fault_go_to_stderr() {
    let output = std::process::Command::new(std::env::current_exe().unwrap())
        .args(["--exact", "a_client_drops_an_event_with_a_wrong_format_and_reads_the_next_event", "--nocapture"])
        .output()
        .unwrap();
    let errors = String::from_utf8(output.stderr).unwrap();

    assert!(errors.contains("dropping an event of the stream: validating \"id\": the value is not a uuid"), "{errors}");
}
