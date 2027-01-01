#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

mod common;
mod errors;

use std::io::{Read, Write};
use std::sync::Arc;
use std::time::Duration;

use players::adapter::note_event_memory_feed::{NoteEventMemoryFeed, NoteEventMemoryFeedConfig};
use players::adapter::note_memory::{NoteMemoryStore, NoteMemoryStoreConfig};
use players::adapter::notes_client::{NotesRestClient, NotesRestClientConfig};
use players::controller::{
    AuthenticationController, AuthenticationControllerImpl, AuthenticationControllerPorts, NoteControllerPorts,
    NoteControllerWithPorts,
};
use players::driver::rest::{HttpDriver, HttpDriverConfig, HttpDriverParts};
use players::port::transaction::{Transaction, Transactional};
use players::port::ticket_verifier::{TicketVerifier, TicketVerifierError};
use players::port::notes_client::{NotesClient, NotesClientError};
use players::port::token_source::{TokenSource, TokenSourceError};
use players::types::notes_messages::{
    DropNoteRequest, FindNoteRequest, ListNotesRequest, RefuseRequest, WatchNotesRequest, WriteNoteRequest,
};
use players::types::subject::Subject;

const PATIENCE: Duration = Duration::from_secs(60);

struct Tickets;

impl TicketVerifier for Tickets {
    fn verify(&self, ticket: &str) -> Result<Subject, TicketVerifierError> {
        match ticket.strip_prefix("ticket-of-") {
            Some(id) => Ok(Subject { id: id.to_string() }),
            None if ticket == "broken" => Err(TicketVerifierError::Call {
                method: "verify".to_string(),
                source: "the network is down".into(),
            }),
            None => Err(TicketVerifierError::Refused {
                method: "verify".to_string(),
                reason: "it is unknown".to_string(),
            }),
        }
    }
}

struct Token(&'static str);

impl TokenSource for Token {
    fn token(&self) -> Result<String, TokenSourceError> {
        Ok(self.0.to_string())
    }
}

async fn serve() -> String {
    serve_with_store().await.0
}

async fn serve_with_store() -> (String, NoteMemoryStore) {
    let feed = Arc::new(NoteEventMemoryFeed::new(NoteEventMemoryFeedConfig { kept_events: "8MB".to_string() }).unwrap());
    let store = NoteMemoryStore::new(NoteMemoryStoreConfig { capacity: 8 }, &Default::default(), feed.clone()).unwrap();
    let authentication: Arc<dyn AuthenticationController> =
        Arc::new(AuthenticationControllerImpl::new(AuthenticationControllerPorts {
            ticket_verifier: Arc::new(Tickets),
        }));
    let notes = NoteControllerWithPorts::new(NoteControllerPorts {
        note_event_subscribe: feed,
        note_store: Arc::new(store.clone()),
    });
    let config = HttpDriverConfig {
        addr: "127.0.0.1:0".to_string(),
        open_requests: 256,
        request_time_limit: Duration::from_secs(30),
    };
    let mut driver = HttpDriver::new(HttpDriverParts {
        config,
        random_number: common::random_number,
        now: common::now,
        authentication_controller: authentication,
        note_controller: Arc::new(notes),
        observability_controller: Arc::new(common::NothingRecorded),
    });
    driver.bind().await.unwrap();

    let url = format!("http://127.0.0.1:{}", driver.local_port().unwrap());

    tokio::spawn(async move { driver.serve().await.unwrap() });

    (url, store)
}

fn client(url: &str, ticket: &'static str) -> NotesRestClient {
    client_with_limit(url, ticket, PATIENCE)
}

fn client_with_limit(url: &str, ticket: &'static str, time_limit: Duration) -> NotesRestClient {
    NotesRestClient::new(
        NotesRestClientConfig {
            base_url: url.to_string(),
            time_limit,
            max_concurrent_calls: None,
        },
        Arc::new(Token(ticket)),
    )
}

fn links() -> std::collections::BTreeMap<String, String> {
    [("a", "1"), ("ü b", "")]
        .map(|(name, text)| (name.to_string(), text.to_string()))
        .into()
}

fn write(text: &str) -> WriteNoteRequest {
    WriteNoteRequest {
        links: links(),
        pages: None,
        text: text.to_string(),
        tone: "calm".to_string(),
    }
}

fn find(id: &str) -> FindNoteRequest {
    FindNoteRequest {
        note_id: id.to_string(),
    }
}

fn list(author: &str, after: Option<&str>, limit: Option<i64>) -> ListNotesRequest {
    ListNotesRequest {
        after: after.map(str::to_string),
        author: author.to_string(),
        limit,
    }
}

#[track_caller]
fn refused(error: NotesClientError, wanted_type: &str, wanted: &str) {
    match error {
        NotesClientError::Refused { error_type, message, .. } => assert_eq!((error_type.as_str(), message.as_str()), (wanted_type, wanted)),
        other => panic!("wanted the refusal {wanted_type}, got {other:?}"),
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_text_in_the_path_never_reaches_another_path() {
    let bob = client(&serve().await, "ticket-of-bob");
    bob.write_note(write("1")).unwrap();

    for text in ["a b/ü", "../1", "?after=1", "#1", "%2e%2e", "a+b", "\\1"] {
        let id = bob.write_note(write(text)).unwrap().id;
        assert_eq!(bob.find_note(find(&id)).unwrap().note_id, id);
    }

    for id in ["bob-1?after=1", "bob-1#1", "x/../bob-1", "bob%2D1"] {
        refused(bob.find_note(find(id)).unwrap_err(), "noteIsUnknown", &format!("no note has the id \"{id}\""));
    }

    for id in [".", ".."] {
        let message = format!("The value noteId must not be \"{id}\" in a path.");
        refused(bob.find_note(find(id)).unwrap_err(), "requestNotValid", &message);
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_client_writes_finds_lists_and_drops_a_note() {
    let bob = client(&serve().await, "ticket-of-bob");
    let note = bob.write_note(write("a b/ü")).unwrap();

    assert_eq!((note.id.as_str(), note.author.as_str(), note.pages, note.tone.as_str()), ("bob-a b/ü", "bob", 1, "calm"));
    assert_eq!(note.links, links());

    let first = bob.write_note(write("1")).unwrap();
    bob.write_note(write("2")).unwrap();

    assert_eq!(bob.find_note(find("bob-1")).unwrap().note_id, "bob-1");

    let page = bob.list_notes(list("bob", None, Some(1))).unwrap();
    assert_eq!(page.notes, [first]);

    let page = bob.list_notes(list("bob", Some("bob-1"), None)).unwrap();
    assert_eq!(page.notes.len(), 2);

    bob.drop_note(DropNoteRequest { note_id: "bob-1".to_string() }).unwrap();

    let error = bob.find_note(find("bob-1")).unwrap_err();
    refused(error, "noteIsUnknown", r#"no note has the id "bob-1""#);
}

#[tokio::test(flavor = "multi_thread")]
async fn a_stream_gives_every_note_of_its_author() {
    let url = serve().await;
    let mut events = client(&url, "ticket-of-ada")
        .watch_notes(WatchNotesRequest { author: "bob".to_string() })
        .unwrap();

    client(&url, "ticket-of-ada").write_note(write("other")).unwrap();
    client(&url, "ticket-of-bob").write_note(write("1")).unwrap();

    let event = events.next_within(PATIENCE).unwrap();
    assert_eq!((event.id.as_str(), event.tone.as_str()), ("bob-1", "calm"));
}

#[tokio::test(flavor = "multi_thread")]
async fn a_ticket_is_checked_before_the_controller_runs() {
    let url = serve().await;

    let unknown = client(&url, "wrong").write_note(write("1")).unwrap_err();
    refused(unknown, "unauthorized", "Unauthorized");

    let broken = client(&url, "broken").write_note(write("1")).unwrap_err();
    assert!(matches!(&broken, NotesClientError::Runtime { message, .. } if message == "Internal Server Error"), "{broken:?}");

    client(&url, "ticket-of-bob").write_note(write("1")).unwrap();

    let another = client(&url, "ticket-of-ada").drop_note(DropNoteRequest { note_id: "bob-1".to_string() }).unwrap_err();
    refused(another, "noteIsOfAnother", "the note belongs to another person");

    for (ticket, challenge) in [(None, "Bearer"), (Some("wrong"), r#"Bearer error="invalid_token""#)] {
        let request = reqwest::Client::new().delete(format!("{url}/notes/bob-1"));
        let response = match ticket {
            Some(ticket) => request.bearer_auth(ticket),
            None => request,
        }
        .send()
        .await
        .unwrap();

        assert_eq!(response.status().as_u16(), 401);
        assert_eq!(response.headers()["www-authenticate"], challenge);
        assert_eq!(response.json::<serde_json::Value>().await.unwrap(), standard(401, "Unauthorized"));
    }
}

fn standard(status: u16, title: &str) -> serde_json::Value {
    serde_json::json!({ "type": "about:blank", "title": title, "status": status })
}

#[tokio::test(flavor = "multi_thread")]
async fn every_error_has_its_own_status_and_its_name_as_the_type() {
    let url = serve().await;

    for (reason, status, error_type, title, message, retry_after) in [
        ("invalid", 422, "reasonIsInvalid", "Reason is invalid", "the reason is invalid", None),
        ("stale", 409, "reasonIsStale", "Reason is stale", "the reason is stale", None),
        ("many", 429, "reasonsAreTooMany", "Reasons are too many", "too many reasons", Some("90")),
        ("other", 501, "reasonIsMissing", "Reason is missing", "no code handles the reason", None),
    ] {
        let response = reqwest::Client::new().post(format!("{url}/refusals?reason={reason}")).send().await.unwrap();

        assert_eq!(response.status().as_u16(), status);
        assert_eq!(response.headers()["content-type"], "application/problem+json");
        assert_eq!(response.headers().get("retry-after").map(|seconds| seconds.to_str().unwrap()), retry_after);
        assert_eq!(
            response.json::<serde_json::Value>().await.unwrap(),
            serde_json::json!({ "type": format!("/errors/{error_type}"), "title": title, "status": status, "detail": message })
        );

        refused(client(&url, "").refuse(RefuseRequest { reason: reason.to_string() }).unwrap_err(), error_type, message);
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn the_values_of_an_error_stand_beside_its_type() {
    let url = serve().await;
    let response = reqwest::Client::new().get(format!("{url}/notes/a%22b")).send().await.unwrap();

    assert_eq!(
        response.json::<serde_json::Value>().await.unwrap(),
        serde_json::json!({
            "type": "/errors/noteIsUnknown",
            "title": "Note is unknown",
            "status": 404,
            "detail": "no note has the id \"a\"b\"",
            "noteId": "a\"b",
        })
    );
}

const PROBLEM: &str = "application/problem+json; charset=utf-8";

#[tokio::test(flavor = "multi_thread")]
async fn a_client_reads_the_error_answers_of_any_server_that_follows_the_standard() {
    let own = r#"{"type":"https://api.example.org/errors/noteIsOld","title":"Note is old","detail":"the note is old","age":7}"#;
    let listed = r#"{"type":"/errors/requestNotValid","detail":"2 values of the request are wrong.","errors":[{"detail":"The value a is required."},{"other":1},{"detail":"The value b must be a text."}]}"#;

    for (status, content_type, body, wanted) in [
        ("409 Conflict", PROBLEM, own, Some(("https://api.example.org/errors/noteIsOld", "the note is old"))),
        ("404 Not Found", PROBLEM, r#"{"type":"about:blank","title":"Not Found"}"#, Some(("notFound", "Not Found"))),
        ("403 Forbidden", "APPLICATION/PROBLEM+JSON", r#"{"title":"No"}"#, Some(("forbidden", "No"))),
        ("410 Gone", PROBLEM, "{}", Some(("gone", "410 Gone"))),
        ("400 Bad Request", PROBLEM, listed, Some(("requestNotValid", "2 values of the request are wrong. The value a is required. The value b must be a text."))),
        ("499 Unknown", PROBLEM, r#"{"title":"Closed"}"#, None),
        ("409 Conflict", "application/json", own, None),
        ("409 Conflict", PROBLEM, "[]", None),
    ] {
        let length = body.len();
        let answer = format!("HTTP/1.1 {status}\r\nconnection: close\r\ncontent-type: {content_type}\r\ncontent-length: {length}\r\n\r\n{body}");
        let (url, _) = server_with(vec![Box::leak(answer.into_boxed_str())]);
        let error = client(&url, "").find_note(find("1")).unwrap_err();

        match wanted {
            Some((error_type, message)) => refused(error, error_type, message),
            None => assert!(matches!(error, NotesClientError::Runtime { source: None, .. }), "{status} {body} gives {error:?}"),
        }
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_busy_database_has_the_status_503_and_keeps_its_details_in_the_program() {
    let (url, store) = serve_with_store().await;
    let transaction = Arc::new(Transaction::default());
    let _ = store.in_transaction(&transaction).get("bob-1").unwrap();

    let response = reqwest::Client::new().get(format!("{url}/notes/bob-1")).send().await.unwrap();

    assert_eq!(response.status().as_u16(), 503);
    assert_eq!(response.json::<serde_json::Value>().await.unwrap(), standard(503, "Service Unavailable"));

    let busy = client(&url, "ticket-of-bob").write_note(write("1")).unwrap_err();
    refused(busy, "serviceUnavailable", "Service Unavailable");

    drop(transaction);
    client(&url, "ticket-of-bob").write_note(write("1")).unwrap();
}

#[tokio::test(flavor = "multi_thread")]
async fn a_wrong_parameter_is_refused_by_name() {
    let url = serve().await;

    for (method, path, mistakes) in [
        ("GET", "/notes/%FF", &[("noteId", "must be valid UTF-8")][..]),
        ("GET", "/authors/%C3/notes", &[("author", "must be valid UTF-8")]),
        ("GET", "/authors/bob/notes?limit=many", &[("limit", "must be an integer")]),
        ("GET", "/authors/bob/notes?limit=many&after=%FF", &[("after", "must be valid UTF-8"), ("limit", "must be an integer")]),
        ("POST", "/refusals", &[("reason", "is required")]),
    ] {
        let response = reqwest::Client::new()
            .request(method.parse().unwrap(), format!("{url}{path}"))
            .send()
            .await
            .unwrap();

        assert_eq!((response.status().as_u16(), response.json().await.unwrap()), errors::wrong(mistakes));
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_rejection_whose_body_cannot_be_read_fails_by_name_and_never_answers_an_empty_text() {
    let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
    let url = format!("http://{}", listener.local_addr().unwrap());

    std::thread::spawn(move || {
        for stream in listener.incoming() {
            let mut stream = stream.unwrap();
            let _ = stream.read(&mut [0u8; 4096]);
            let _ = stream.write_all(
                b"HTTP/1.1 500 Internal Server Error\r\ncontent-type: application/json\r\ncontent-length: 100\r\n\r\n{\"type\"",
            );
        }
    });

    match client(&url, "").find_note(find("1")) {
        Err(NotesClientError::Runtime { message, source, .. }) => {
            assert!(message.contains("reading the rejection body"), "{message}");
            assert!(source.is_some(), "{message}");
        }
        other => panic!("wanted a failure that names the rejection body, got {other:?}"),
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_client_shortens_a_long_name_of_a_wrong_answer() {
    let note = serde_json::json!({ "id": "1", "author": "bob", "links": { "a".repeat(60_000): 1 }, "text": "hey", "pages": 1, "tone": "calm" }).to_string();
    let answer = format!("HTTP/1.1 201 Created\r\nconnection: close\r\ncontent-length: {}\r\n\r\n{note}", note.len());
    let (url, _) = server_with(vec![Box::leak(answer.into_boxed_str())]);

    let error = client(&url, "ticket").write_note(write("1")).unwrap_err();
    let wanted = format!("reading the answer: The value links/{}... must be a text.", "a".repeat(64));

    assert!(matches!(&error, NotesClientError::Runtime { message, .. } if *message == wanted), "{error:?}");
}

const BUSY: &str = "HTTP/1.1 503 Service Unavailable\r\nconnection: close\r\ncontent-length: 4\r\n\r\nbusy";
const TOO_MANY: &str = "HTTP/1.1 429 Too Many Requests\r\nconnection: close\r\ncontent-length: 4\r\n\r\nbusy";
const MISSING: &str = "HTTP/1.1 404 Not Found\r\nconnection: close\r\ncontent-length: 4\r\n\r\ngone";
const HALF: &str = "HTTP/1.1 200 OK\r\nconnection: close\r\ncontent-length: 90\r\n\r\n{\"noteId\"";
const NO_JSON: &str = "HTTP/1.1 200 OK\r\nconnection: close\r\ncontent-length: 4\r\n\r\ntext";
const NOTHING: &str = "";
const FOUND: &str = "HTTP/1.1 200 OK\r\nconnection: close\r\ncontent-length: 27\r\n\r\n{\"noteId\":\"1\",\"text\":\"hey\"}";

fn server_that_answers(answers: &'static [&'static str]) -> (String, Arc<std::sync::atomic::AtomicUsize>) {
    let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
    let url = format!("http://{}", listener.local_addr().unwrap());
    let asked = Arc::new(std::sync::atomic::AtomicUsize::new(0));
    let counted = asked.clone();

    std::thread::spawn(move || {
        for stream in listener.incoming() {
            let mut stream = stream.unwrap();
            let _ = stream.read(&mut [0u8; 4096]);
            let at = counted.fetch_add(1, std::sync::atomic::Ordering::SeqCst);
            let _ = stream.write_all(answers[at.min(answers.len() - 1)].as_bytes());
        }
    });

    (url, asked)
}

fn redirect_to(address: &str) -> &'static str {
    let answer = format!("HTTP/1.1 307 Temporary Redirect\r\nconnection: close\r\nlocation: {address}\r\ncontent-length: 0\r\n\r\n");

    Box::leak(answer.into_boxed_str())
}

fn server_with(answers: Vec<&'static str>) -> (String, Arc<std::sync::atomic::AtomicUsize>) {
    server_that_answers(Box::leak(answers.into_boxed_slice()))
}

#[tokio::test(flavor = "multi_thread")]
async fn a_client_never_follows_a_redirect_to_another_server() {
    const DONE: &str = "HTTP/1.1 204 No Content\r\nconnection: close\r\n\r\n";

    let count = |asked: &std::sync::atomic::AtomicUsize| asked.load(std::sync::atomic::Ordering::SeqCst);
    let drop_note = |url: &str| client(url, "ticket-of-bob").drop_note(DropNoteRequest { note_id: "1".to_string() });

    let (url, asked) = server_with(vec![redirect_to("/notes/2"), redirect_to("/notes/3"), DONE]);
    drop_note(&url).unwrap();
    assert_eq!(count(&asked), 3);

    let (other, asked_other) = server_with(vec![FOUND]);
    let secure = other.replace("http:", "https:");

    for (address, wanted) in [
        (format!("{other}/notes/1?secret=1"), other.as_str()),
        (format!("{secure}/notes/1"), &secure),
        ("http://sub.example.org:80/notes/1".to_string(), "http://sub.example.org"),
        ("//127.0.0.1/notes/1".to_string(), "http://127.0.0.1"),
    ] {
        let (url, asked) = server_with(vec![redirect_to("/notes/2"), redirect_to(&address)]);
        let error = drop_note(&url.replace("//", "//user:password@")).unwrap_err();

        assert_eq!(error.to_string(), format!("calling \"dropNote\": stopped a redirect from {url} to {wanted}"));
        assert!(matches!(error, NotesClientError::Runtime { source: None, .. }), "{error:?}");

        client(&url, "").find_note(find("1")).unwrap_err();
        assert_eq!(count(&asked), 3, "a stopped redirect runs twice");
    }

    assert_eq!(count(&asked_other), 0);

    let (url, _) = server_with(vec![redirect_to("http://[::1")]);
    assert_eq!(drop_note(&url).unwrap_err().to_string(), "calling \"dropNote\": 307 Temporary Redirect: ");
}

fn silent_server() -> String {
    let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
    let url = format!("http://{}", listener.local_addr().unwrap());

    std::thread::spawn(move || listener.incoming().collect::<Vec<_>>());

    url
}

const TIME_LIMIT: Duration = Duration::from_millis(500);

fn check_time_limit<T>(call: impl FnOnce() -> Result<T, NotesClientError>) {
    let started = std::time::Instant::now();
    let Err(error) = call() else {
        panic!("a call without an answer succeeded");
    };
    let waited = started.elapsed();

    assert!(
        matches!(&error, NotesClientError::Runtime { message, source: None, .. } if message == "no answer came within the timeLimit of 500ms"),
        "{error:?}"
    );
    assert!(waited >= TIME_LIMIT && waited < TIME_LIMIT * 10, "{waited:?}");
}

#[tokio::test(flavor = "multi_thread")]
async fn a_call_to_a_silent_server_ends_after_the_time_limit() {
    let bob = client_with_limit(&silent_server(), "ticket-of-bob", TIME_LIMIT);

    check_time_limit(|| bob.find_note(find("1")));
    check_time_limit(|| bob.write_note(write("secret text")));
    check_time_limit(|| bob.watch_notes(WatchNotesRequest { author: "bob".to_string() }));
}

#[tokio::test(flavor = "multi_thread")]
async fn all_repeated_calls_together_end_after_one_time_limit() {
    let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
    let url = format!("http://{}", listener.local_addr().unwrap());

    std::thread::spawn(move || {
        for stream in listener.incoming() {
            let mut stream = stream.unwrap();
            let _ = stream.read(&mut [0u8; 4096]);
            std::thread::sleep(Duration::from_millis(300));
            let _ = stream.write_all(BUSY.as_bytes());
        }
    });

    check_time_limit(|| client_with_limit(&url, "", TIME_LIMIT).find_note(find("1")));
}

#[tokio::test(flavor = "multi_thread")]
async fn a_stream_stays_open_longer_than_the_time_limit() {
    let time_limit = TIME_LIMIT * 10;
    let url = serve().await;
    let mut events = client_with_limit(&url, "ticket-of-ada", time_limit)
        .watch_notes(WatchNotesRequest { author: "bob".to_string() })
        .unwrap();

    tokio::time::sleep(time_limit * 2).await;
    client(&url, "ticket-of-bob").write_note(write("1")).unwrap();

    assert_eq!(events.next_within(PATIENCE).unwrap().id, "bob-1");
}

#[tokio::test(flavor = "multi_thread")]
async fn a_client_repeats_a_failed_call_that_only_reads_and_no_other_call() {
    for (answers, tries, is_found) in [
        (&[BUSY, TOO_MANY, FOUND][..], 3, true),
        (&[NOTHING, HALF, FOUND], 3, true),
        (&[BUSY], 3, false),
        (&[MISSING, FOUND], 1, false),
        (&[NO_JSON, FOUND], 1, false),
    ] {
        let (url, asked) = server_that_answers(answers);
        let found = client(&url, "").find_note(find("1"));

        assert_eq!(found.is_ok(), is_found, "{answers:?} gives {found:?}");
        assert_eq!(asked.load(std::sync::atomic::Ordering::SeqCst), tries, "{answers:?}");
    }

    for answer in [&[BUSY][..], &[NOTHING], &[TOO_MANY]] {
        let (url, asked) = server_that_answers(answer);
        let bob = client(&url, "ticket-of-bob");

        bob.write_note(write("1")).unwrap_err();
        assert_eq!(asked.load(std::sync::atomic::Ordering::SeqCst), 1, "a created note could exist twice after {answer:?}");

        bob.drop_note(DropNoteRequest { note_id: "1".to_string() }).unwrap_err();
        assert_eq!(asked.load(std::sync::atomic::Ordering::SeqCst), 2, "a deletion ran twice after {answer:?}");

        bob.watch_notes(WatchNotesRequest { author: "bob".to_string() }).unwrap_err();
        assert_eq!(asked.load(std::sync::atomic::Ordering::SeqCst), 3, "a stream started twice after {answer:?}");
    }
}
