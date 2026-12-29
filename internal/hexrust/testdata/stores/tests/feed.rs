#![allow(clippy::disallowed_methods)]

use std::sync::Arc;
use std::time::Duration;

use stores::adapter::line_memory::{LineMemoryStore, LineMemoryStoreConfig};
use stores::adapter::line_memory_feed::{LineMemoryFeed, LineMemoryFeedConfig};
use stores::adapter::line_sqlite::{LineSqliteStore, LineSqliteStoreConfig};
use stores::port::line_store::LineStore;
use stores::port::line_subscribe::LineSubscribe;
use stores::types::event_stream::NoEvent;
use stores::types::line::Line;

fn line() -> Line {
    Line {
        chat_id: "chat-1".to_string(),
        line_id: "line-1".to_string(),
        text: "hello".to_string(),
    }
}

fn feed() -> Arc<LineMemoryFeed> {
    Arc::new(LineMemoryFeed::new(LineMemoryFeedConfig::default()))
}

fn a_put_reaches_the_chat_subscriber_and_never_the_line_subscriber(store: &dyn LineStore, feed: &LineMemoryFeed) {
    let by_chat = feed.subscribe("chat-1").expect("subscribing under the chat id");
    let by_line = feed.subscribe("line-1").expect("subscribing under the line id");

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
