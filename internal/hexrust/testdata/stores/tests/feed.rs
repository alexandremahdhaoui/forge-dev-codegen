#![allow(clippy::disallowed_methods)]

use std::sync::Arc;
use std::time::Duration;

use stores::adapter::line_memory::{LineMemoryStore, LineMemoryStoreConfig};
use stores::adapter::line_memory_feed::{LineMemoryError, LineMemoryFeed, LineMemoryFeedConfig};
use stores::adapter::line_sqlite::{LineSqliteStore, LineSqliteStoreConfig};
use stores::port::line_store::LineStore;
use stores::port::line_subscribe::LineSubscribe;
use stores::types::event_stream::{Events, NoEvent};
use stores::types::line::Line;

fn line() -> Line {
    Line {
        chat_id: "chat-1".to_string(),
        line_id: "line-1".to_string(),
        text: "hello".to_string(),
    }
}

fn feed_of(size: &str) -> Result<LineMemoryFeed, LineMemoryError> {
    LineMemoryFeed::new(LineMemoryFeedConfig {
        kept_events: size.to_string(),
    })
}

fn feed() -> Arc<LineMemoryFeed> {
    Arc::new(feed_of("8MB").unwrap())
}

fn publish(feed: &LineMemoryFeed, chat: &str, numbers: std::ops::Range<usize>) {
    for number in numbers {
        let event = Line {
            line_id: number.to_string(),
            text: "a".repeat(1000),
            ..line()
        };

        feed.publish(chat, event).unwrap();
    }
}

fn waiting(events: &mut Events<Line>) -> Vec<String> {
    let mut seen = Vec::new();

    loop {
        match events.try_next() {
            Ok(event) => seen.push(event.line_id),
            Err(NoEvent::Reset(behind)) => seen.push(behind.to_string()),
            Err(NoEvent::NotYet | NoEvent::Ended) => return seen,
        }
    }
}

#[test]
fn a_subscriber_that_is_too_far_behind_gets_a_reset_and_then_the_new_events() {
    let feed = feed_of("10kB").unwrap();
    let mut silent = feed.subscribe("chat-1").unwrap();
    let mut other = feed.subscribe("chat-2").unwrap();

    publish(&feed, "chat-1", 0..5);
    assert_eq!(waiting(&mut silent), ["0", "1", "2", "3", "4"]);

    publish(&feed, "chat-1", 5..45);
    assert_eq!(waiting(&mut silent), ["40 events behind"]);
    assert!(waiting(&mut other).is_empty());

    publish(&feed, "chat-1", 45..46);
    assert_eq!(waiting(&mut silent), ["45"]);
}

#[test]
fn a_subscriber_continues_after_the_position_that_it_has() {
    let feed = feed_of("10kB").unwrap();
    let mut first = feed.subscribe("chat-1").unwrap();
    let opened = first.position().unwrap();

    publish(&feed, "chat-1", 0..2);
    assert_eq!(first.try_next().unwrap().line_id, "0");

    let position = first.position().unwrap();
    drop(first);

    let after = |position: &str| {
        let mut events = feed.subscribe("chat-1").unwrap();
        events.continue_after(position);

        waiting(&mut events)
    };

    assert_eq!(after(&position), ["1"]);
    assert_eq!(after(&opened), ["0", "1"]);

    let (start, _) = position.split_once('-').unwrap();

    for unknown in ["", "1", "7f3a-1", &format!("{start}-3"), &format!("{start}-"), &format!("{start}--1")] {
        assert_eq!(after(unknown), ["an unknown number of events behind"], "{unknown:?}");
    }

    publish(&feed, "chat-1", 2..42);
    assert_eq!(after(&position), ["41 events behind"]);
}

#[test]
fn a_chat_that_the_list_forgot_and_that_is_written_again_resets_an_old_subscriber() {
    let feed = feed_of("10kB").unwrap();
    let old = feed.subscribe("chat-2").unwrap().position().unwrap();

    publish(&feed, "chat-1", 0..1);
    publish(&feed, "chat-2", 1..41);
    publish(&feed, "chat-1", 41..42);

    let mut events = feed.subscribe("chat-1").unwrap();
    events.continue_after(&old);
    assert_eq!(waiting(&mut events), ["42 events behind"]);
}

#[test]
fn a_busy_chat_resets_no_open_stream_of_a_quiet_chat() {
    let feed = feed_of("10kB").unwrap();
    let mut quiet = feed.subscribe("chat-1").unwrap();

    publish(&feed, "chat-2", 0..40);
    publish(&feed, "chat-1", 40..41);
    assert_eq!(waiting(&mut quiet), ["40"]);

    publish(&feed, "chat-2", 41..81);
    assert!(waiting(&mut quiet).is_empty());
}

#[test]
fn an_event_that_is_larger_than_the_list_gives_a_reset() {
    let feed = feed_of("1kB").unwrap();
    let mut events = feed.subscribe("chat-1").unwrap();

    publish(&feed, "chat-1", 0..1);
    assert_eq!(waiting(&mut events), ["1 event behind"]);
}

#[test]
fn a_size_without_a_known_unit_is_refused() {
    for size in ["", "8", "MB", "0MB", "8mb", "8 MB", "1.5MB", "-1MB", "8M", "99999999999999999999MB"] {
        let refused = feed_of(size).err().expect(size).to_string();
        let wanted = format!(
            "opening the line memory feed: the size of the kept events is {size:?}, write a number above 0 with one of the units kB, MB, GB, KiB, MiB and GiB, such as 8MB"
        );

        assert_eq!(refused, wanted);
    }

    for size in ["1kB", "1MB", "1GB", "1KiB", "1MiB", "1GiB"] {
        assert!(feed_of(size).is_ok(), "{size}");
    }
}

fn a_put_reaches_the_chat_subscriber_and_never_the_line_subscriber(store: &dyn LineStore, feed: &LineMemoryFeed) {
    let mut by_chat = feed.subscribe("chat-1").expect("subscribing under the chat id");
    let mut by_line = feed.subscribe("line-1").expect("subscribing under the line id");

    store.put(line()).expect("putting the line");

    assert_eq!(by_chat.next_within(Duration::from_secs(60)), Ok(line()));
    assert_eq!(by_line.try_next(), Err(NoEvent::NotYet));
}

#[test]
fn the_sqlite_store_publishes_a_put_line_under_its_chat_id_and_never_under_its_line_id() {
    let feed = feed();
    let path = std::path::Path::new(env!("CARGO_TARGET_TMPDIR")).join("feed.db");
    let _ = std::fs::remove_file(&path);
    let store = LineSqliteStore::new(
        LineSqliteStoreConfig {
            path: path.display().to_string(),
            create_missing_tables: false,
        },
        &Default::default(),
        feed.clone(),
    )
    .expect("opening the sqlite store");

    a_put_reaches_the_chat_subscriber_and_never_the_line_subscriber(&store, &feed);
}

#[test]
fn the_memory_store_publishes_a_put_line_under_its_chat_id_and_never_under_its_line_id() {
    let feed = feed();
    let store = LineMemoryStore::new(LineMemoryStoreConfig { capacity: 8 }, &Default::default(), feed.clone())
        .expect("sizing the memory store");

    a_put_reaches_the_chat_subscriber_and_never_the_line_subscriber(&store, &feed);
}
