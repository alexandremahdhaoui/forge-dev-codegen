#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

use std::io::{Read, Write};
use std::sync::Arc;
use std::time::Duration;

use players::adapter::note_event_memory_feed::{NoteEventMemoryFeed, NoteEventMemoryFeedConfig};
use players::adapter::note_memory::{NoteMemoryStore, NoteMemoryStoreConfig};
use players::adapter::notes_client::{NotesRestClient, NotesRestClientConfig};
use players::controller::{
    AuthenticationController, AuthenticationControllerImpl, AuthenticationControllerPorts, NoteControllerImpl,
    NoteControllerPorts,
};
use players::driver::rest::{HttpDriver, HttpDriverConfig};
use players::port::ticket_verifier::{TicketVerifier, TicketVerifierError};
use players::port::notes_client::{NotesClient, NotesClientError};
use players::port::token_source::{TokenSource, TokenSourceError};
use players::types::notes_messages::{
    DropNoteRequest, FindNoteRequest, ListNotesRequest, RefuseRequest, WatchNotesRequest, WriteNoteRequest,
};
use players::types::subject::Subject;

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
    let feed = Arc::new(NoteEventMemoryFeed::new(NoteEventMemoryFeedConfig::default()));
    let store = NoteMemoryStore::new(NoteMemoryStoreConfig { capacity: 8 }, feed.clone()).unwrap();
    let authentication: Arc<dyn AuthenticationController> =
        Arc::new(AuthenticationControllerImpl::new(AuthenticationControllerPorts {
            ticket_verifier: Arc::new(Tickets),
        }));
    let notes = NoteControllerImpl::new(NoteControllerPorts {
        note_event_subscribe: feed,
        note_store: Arc::new(store),
    });
    let mut driver = HttpDriver::new(HttpDriverConfig::default(), authentication, Arc::new(notes));
    driver.bind().await.unwrap();

    let url = format!("http://127.0.0.1:{}", driver.local_port().unwrap());

    tokio::spawn(async move { driver.serve().await.unwrap() });

    url
}

fn client(url: &str, ticket: &'static str) -> NotesRestClient {
    NotesRestClient::new(
        NotesRestClientConfig {
            base_url: url.to_string(),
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
    assert!(matches!(&error, NotesClientError::NotFound { message, .. } if message == r#"no note has the id "bob-1""#), "{error:?}");
}

#[tokio::test(flavor = "multi_thread")]
async fn a_stream_gives_every_note_of_its_author() {
    let url = serve().await;
    let events = client(&url, "ticket-of-ada")
        .watch_notes(WatchNotesRequest { author: "bob".to_string() })
        .unwrap();

    client(&url, "ticket-of-ada").write_note(write("other")).unwrap();
    client(&url, "ticket-of-bob").write_note(write("1")).unwrap();

    let event = events.recv_timeout(Duration::from_secs(5)).unwrap();
    assert_eq!((event.id.as_str(), event.tone.as_str()), ("bob-1", "calm"));
}

#[tokio::test(flavor = "multi_thread")]
async fn a_ticket_is_checked_before_the_controller_runs() {
    let url = serve().await;

    let refused = client(&url, "wrong").write_note(write("1")).unwrap_err();
    assert!(matches!(&refused, NotesClientError::Authentication { message, .. } if message == "verifying the ticket: refused: it is unknown"), "{refused:?}");

    let broken = client(&url, "broken").write_note(write("1")).unwrap_err();
    assert!(matches!(&broken, NotesClientError::Runtime { message, .. } if message == "internal error"), "{broken:?}");

    client(&url, "ticket-of-bob").write_note(write("1")).unwrap();

    let another = client(&url, "ticket-of-ada").drop_note(DropNoteRequest { note_id: "bob-1".to_string() }).unwrap_err();
    assert!(matches!(another, NotesClientError::Authorization { .. }), "{another:?}");

    let without = reqwest::Client::new().delete(format!("{url}/notes/bob-1")).send().await.unwrap();
    assert_eq!(without.status().as_u16(), 401);
}

#[tokio::test(flavor = "multi_thread")]
async fn every_kind_of_an_error_has_its_status_and_its_type() {
    let url = serve().await;

    for (reason, status, kind, message) in [
        ("invalid", 422, "validation", "the reason is invalid"),
        ("stale", 409, "semantic", "the reason is stale"),
        ("many", 429, "rateLimiting", "too many reasons"),
        ("other", 501, "runtime", "no code handles the reason"),
    ] {
        let response = reqwest::Client::new().post(format!("{url}/refusals?reason={reason}")).send().await.unwrap();

        assert_eq!(response.status().as_u16(), status);
        assert_eq!(response.json::<serde_json::Value>().await.unwrap(), serde_json::json!({ "type": kind, "message": message }));
    }

    let refuse = |reason: &str| client(&url, "").refuse(RefuseRequest { reason: reason.to_string() }).unwrap_err();

    assert!(matches!(refuse("invalid"), NotesClientError::Invalid { .. }));
    assert!(matches!(refuse("stale"), NotesClientError::Semantic { .. }));
    assert!(matches!(refuse("many"), NotesClientError::RateLimited { .. }));
    assert!(matches!(refuse("other"), NotesClientError::NotImplemented { .. }));
}

#[tokio::test(flavor = "multi_thread")]
async fn a_query_parameter_is_refused_by_name() {
    let url = serve().await;

    for (method, path, status, message) in [
        ("GET", "/authors/bob/notes?limit=many", 400, r#"validating "limit": the value is not an integer"#),
        ("POST", "/refusals", 422, r#"validating "reason": the query parameter is required"#),
    ] {
        let response = reqwest::Client::new()
            .request(method.parse().unwrap(), format!("{url}{path}"))
            .send()
            .await
            .unwrap();

        assert_eq!(response.status().as_u16(), status);
        assert_eq!(response.json::<serde_json::Value>().await.unwrap()["message"], message);
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_rejection_whose_body_cannot_be_read_fails_by_name_and_never_answers_an_empty_text() {
    let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
    let url = format!("http://{}", listener.local_addr().unwrap());

    std::thread::spawn(move || {
        let (mut stream, _) = listener.accept().unwrap();
        let _ = stream.read(&mut [0u8; 4096]);
        let _ = stream.write_all(
            b"HTTP/1.1 500 Internal Server Error\r\ncontent-type: application/json\r\ncontent-length: 100\r\n\r\n{\"type\"",
        );
    });

    match client(&url, "").find_note(find("1")) {
        Err(NotesClientError::Runtime { message, source, .. }) => {
            assert!(message.contains("reading the rejection body"), "{message}");
            assert!(source.is_some(), "{message}");
        }
        other => panic!("wanted a failure that names the rejection body, got {other:?}"),
    }
}
