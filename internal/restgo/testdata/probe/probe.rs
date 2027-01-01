#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

use std::error::Error;
use std::sync::Arc;
use std::time::Duration;

use players::adapter::injection::Injection;
use players::adapter::log_lines::json_of;
use players::adapter::notes_client::{NotesRestClient, NotesRestClientConfig};
use players::adapter::notes_client_injected::NotesClientInjected;
use players::adapter::places_client::{PlacesRestClient, PlacesRestClientConfig};
use players::adapter::places_client_injected::PlacesClientInjected;
use players::port::notes_client::NotesClient;
use players::port::places_client::PlacesClient;
use players::port::token_source::{TokenSource, TokenSourceError};
use players::types::event_stream::{Events, NoEvent};
use players::types::injection;
use players::types::logs;
use players::types::notes_messages::{
    DropNoteRequest, FindNoteRequest, ListNotesRequest, Note, RefuseRequest, WatchNotesRequest, WriteNoteRequest,
};
use players::types::places_messages::{GetPlaceRequest, Place, WatchPlacesRequest};

struct Token(String);

impl TokenSource for Token {
    fn token(&self) -> Result<String, TokenSourceError> {
        match self.0.strip_prefix('!') {
            Some(reason) => Err(TokenSourceError::Unavailable { reason: reason.to_string() }),
            None => Ok(self.0.clone()),
        }
    }
}

fn note(note: &Note) -> String {
    format!("{}, {}, {:?}, {}, {}, {}", note.id, note.author, note.links, note.text, note.pages, note.tone)
}

fn place(place: &Place) -> String {
    let inside = place.inside.as_ref().map(|places| places.iter().map(self::place).collect::<Vec<_>>().join(", "));

    format!("{} with the id {} inside [{}]", place.name, place.id.as_deref().unwrap_or("none"), inside.as_deref().unwrap_or("none"))
}

fn print<E: Error>(answer: Result<String, E>) {
    match answer {
        Ok(text) => println!("{text}"),
        Err(error) => {
            let shown = format!("{error:?}");
            let kind = shown.split(' ').next().unwrap_or_default();

            println!("{kind}: {error}, with a cause: {}", error.source().is_some());
        }
    }
}

fn events<T>(events: &mut Events<T>, show: impl Fn(&T) -> String) -> String {
    let mut shown = Vec::new();

    loop {
        let longest = Duration::from_secs(if shown.is_empty() { 60 } else { 2 });

        match events.next_within(longest) {
            Ok(event) => shown.push(show(&event)),
            Err(NoEvent::Reset(behind)) => shown.push(behind.to_string()),
            Err(NoEvent::Ended) => return shown.join(", ") + ", the end",
            Err(_) => return shown.join(", ") + ", and still open",
        }
    }
}

#[tokio::main]
async fn main() {
    let words: Vec<String> = std::env::args().skip(1).collect();
    let [base_url, time_limit, token, calls @ ..] = &words[..] else {
        panic!("the probe needs an address, a time limit in milliseconds, a token and calls");
    };
    let time_limit = Duration::from_millis(time_limit.parse().unwrap());
    let token = Arc::new(Token(token.clone()));
    let mut notes: Arc<dyn NotesClient + Send + Sync> =
        Arc::new(NotesRestClient::new(NotesRestClientConfig { base_url: base_url.clone(), time_limit, max_concurrent_calls: None }, token));
    let mut places: Arc<dyn PlacesClient + Send + Sync> =
        Arc::new(PlacesRestClient::new(PlacesRestClientConfig { base_url: base_url.clone(), time_limit, max_concurrent_calls: Some(1) }));

    if let Ok(wish) = std::env::var(injection::VARIABLE) {
        let injected = Arc::new(Injection::default());

        injection::keep(Some(injection::wish_of(&wish).unwrap()));
        notes = Arc::new(NotesClientInjected::new(notes, injected.clone()));
        places = Arc::new(PlacesClientInjected::new(places, injected));
    }

    for call in calls.split(|word| word == "then") {
        play(&*notes, &*places, &call[0], &call[1..]);
    }
}

fn play(notes: &dyn NotesClient, places: &dyn PlacesClient, operation: &str, input: &[String]) {
    let text = |at: usize| input.get(at).cloned().unwrap_or_default();
    let write = |text: String, pages: Option<i64>| WriteNoteRequest {
        links: [("a", "1"), ("ü b", "")].map(|(name, link)| (name.to_string(), link.to_string())).into(),
        pages,
        text,
        tone: "calm".to_string(),
    };

    println!("{operation} {input:?}");

    match operation {
        "writeNote" => {
            let pages = input.get(1).map(|pages| pages.parse().unwrap());
            print(notes.write_note(write(text(0), pages)).map(|written| note(&written)));
        }
        "findNote" => print(notes.find_note(FindNoteRequest { note_id: text(0) }).map(|found| format!("{}, {}", found.note_id, found.text))),
        "dropNote" => print(notes.drop_note(DropNoteRequest { note_id: text(0) }).map(|_| "nothing".to_string())),
        "listNotes" => {
            let request = ListNotesRequest {
                author: text(0),
                after: input.get(1).filter(|after| *after != "none").cloned(),
                limit: input.get(2).map(|limit| limit.parse().unwrap()),
            };

            print(notes.list_notes(request).map(|page| page.notes.iter().map(note).collect::<Vec<_>>().join("\n")));
        }
        "refuse" => print(notes.refuse(RefuseRequest { reason: text(0) }).map(|_| "nothing".to_string())),
        "watchNotes" => print(notes.watch_notes(WatchNotesRequest { author: text(0) }).map(|mut stream| {
            if let Some(written) = input.get(1) {
                notes.write_note(write(written.clone(), None)).unwrap();
            }

            events(&mut stream, |event| format!("{} {}", event.id, event.tone))
        })),
        "getPlace" => print(places.get_place(GetPlaceRequest { name: text(0) }).map(|found| place(&found))),
        "getPlaceBesideAStream" => {
            let mut stream = places.watch_places(WatchPlacesRequest {}).unwrap();

            print(places.get_place(GetPlaceRequest { name: text(0) }).map(|found| place(&found) + ", " + &events(&mut stream, place)));
        }
        "watchPlaces" => print(places.watch_places(WatchPlacesRequest {}).map(|mut stream| events(&mut stream, place))),
        "log" => {
            logs::write_as(|line| json_of("probe", "0.1.0", line));
            eprintln!("{}", logs::error(format_args!("{}", text(0).repeat(text(1).parse().unwrap()))));
        }
        other => panic!("no operation has the name {other}"),
    }
}
