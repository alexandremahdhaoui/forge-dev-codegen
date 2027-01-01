use std::fmt::Write;
use std::sync::Arc;
use std::time::{Duration, Instant};

use stores::adapter::chat_line_sqlite::{ChatLineSqliteStore, ChatLineSqliteStoreConfig};
use stores::adapter::pass_change_memory_feed::{PassChangeMemoryFeed, PassChangeMemoryFeedConfig};
use stores::adapter::pass_sqlite::{PassSqliteStore, PassSqliteStoreConfig};
use stores::adapter::profile_sqlite::{ProfileSqliteStore, ProfileSqliteStoreConfig};
use stores::adapter::sqlite::SqliteDatabases;
use stores::port::chat_line_store::{ChatLineCursor, ChatLineStore};
use stores::port::pass_store::PassStore;
use stores::port::profile_store::ProfileStore;
use stores::types::chat_line::ChatLine;
use stores::types::mood::Mood;
use stores::types::pass::{Pass, StoredPass};
use stores::types::profile::Profile;

const TEXTS: [&str; 6] = [
    "",
    "plain",
    "quote \" backslash \\ slash / <b>&amp;</b>",
    "line\nreturn\rtab\tbell\u{7}back\u{8}feed\u{c}zero\u{0}delete\u{7f}",
    "ä 語 🎉 \u{2028}\u{2029} \\u2028 \u{fffd}",
    "{\"json\":[1,null]} '; DROP TABLE pass; --",
];

const WEIGHTS: [f64; 16] = [
    0.0,
    -0.0,
    0.1,
    -1.5,
    100.0,
    1e-5,
    0.00001234,
    1e-6,
    5e-324,
    2.2250738585072014e-308,
    999999999999999.0,
    1e15,
    1e16,
    -1.2345678901234568e17,
    1e22,
    f64::MAX,
];

struct Opened {
    passes: PassSqliteStore,
    lines: ChatLineSqliteStore,
    profiles: ProfileSqliteStore,
}

fn open(path: &str) -> Opened {
    let feed = Arc::new(PassChangeMemoryFeed::new(PassChangeMemoryFeedConfig { kept_events: "8MB".to_string() }).unwrap());
    let databases = SqliteDatabases::default();

    Opened {
        passes: PassSqliteStore::new(PassSqliteStoreConfig { path: path.to_string(), create_missing_tables: false }, &databases, feed).unwrap(),
        lines: ChatLineSqliteStore::new(ChatLineSqliteStoreConfig { path: path.to_string(), create_missing_tables: false }, &databases).unwrap(),
        profiles: ProfileSqliteStore::new(ProfileSqliteStoreConfig { path: path.to_string(), create_missing_tables: false }, &databases).unwrap(),
    }
}

fn pass(id: &str, secret: &str) -> Pass {
    Pass {
        id: id.to_string(),
        account_id: "account-1".to_string(),
        secret: secret.to_string(),
        invite_code: format!("invite of {id}"),
        expires_at: "2026-12-24T12:00:00.000Z".to_string(),
        revoked: false,
        note: None,
        label: None,
    }
}

fn line(id: &str, text: &str, edits: i64) -> ChatLine {
    ChatLine {
        id: id.to_string(),
        chat_id: "chat-1".to_string(),
        account_id: "account-1".to_string(),
        line: text.to_string(),
        posted_at: "2026-10-30T12:00:01.000Z".to_string(),
        edits,
        mood: Mood::VeryLoud,
        moods: [("ä", Mood::Calm), ("", Mood::VeryLoud), ("Z", Mood::Calm)]
            .map(|(name, mood)| (name.to_string(), mood))
            .into(),
        weights: WEIGHTS.to_vec(),
    }
}

fn profile(account_id: &str, tag: &str) -> Profile {
    Profile {
        account_id: account_id.to_string(),
        alias: "kay".to_string(),
        tag: tag.to_string(),
    }
}

fn shown_pass(row: Option<StoredPass>) -> String {
    let Some(row) = row else {
        return "none".to_string();
    };
    let label = match row.label {
        None => "absent".to_string(),
        Some(None) => "null".to_string(),
        Some(Some(text)) => format!("text {text}"),
    };
    let note = row.note.map_or("absent".to_string(), |text| format!("text {text}"));

    format!("{}|{}|{}|{}|{note}|{label}", row.id, row.account_id, row.expires_at, row.revoked)
}

fn shown_lines(rows: &[ChatLine]) -> String {
    rows.iter().map(|row| format!("[{}|{}|{}]", row.id, row.line, row.edits)).collect()
}

fn refusal(error: impl std::error::Error) -> String {
    let mut text = error.to_string();
    let mut cause = error.source();

    while let Some(next) = cause {
        write!(text, ": {next}").unwrap();
        cause = next.source();
    }

    text
}

fn write_rows(stores: &Opened) {
    for (at, text) in TEXTS.iter().enumerate() {
        stores.lines.put(line(&format!("line-{at}"), text, i64::MAX - at as i64)).unwrap();
    }
    stores.lines.put(line("line-6", "smallest", i64::MIN)).unwrap();

    let mut second = pass("pass-2", "second secret 語");
    second.note = Some(TEXTS[3].to_string());
    second.label = Some(None);

    stores.passes.put(pass("pass-1", "first secret")).unwrap();
    stores.passes.put(second).unwrap();

    let mut held = stores.passes.get_by_secret("first secret").unwrap().unwrap();
    held.revoked = true;
    held.label = Some(Some(TEXTS[4].to_string()));
    stores.passes.update(held).unwrap();

    stores.profiles.put(profile("account-1", "0001")).unwrap();
    stores.profiles.put(profile("account-2", "0002")).unwrap();
    stores.profiles.delete("account-1").unwrap();
}

fn go_on(stores: &Opened) -> String {
    let mut answers = Vec::new();

    for secret in ["first secret", "second secret 語", "another"] {
        answers.push(shown_pass(stores.passes.get_by_secret(secret).unwrap()));
    }
    answers.push(shown_pass(stores.passes.get_by_account_id_and_invite_code("account-1", "invite of pass-2").unwrap()));

    let first = stores.lines.page_by_chat_id("chat-1", None, Some(4)).unwrap();
    let after = ChatLineCursor::from(first.last().unwrap());
    answers.push(shown_lines(&first));
    answers.push(shown_lines(&stores.lines.page_by_chat_id("chat-1", Some(after), None).unwrap()));
    for text in TEXTS {
        answers.push(stores.lines.get_by_line(text).unwrap().map_or("none".to_string(), |row| row.id));
    }

    answers.push(refusal(stores.passes.put(pass("pass-3", "first secret")).unwrap_err()));
    answers.push(refusal(stores.profiles.put(profile("account-3", "0002")).unwrap_err()));
    answers.push(refusal(stores.profiles.delete("account-1").unwrap_err()));
    answers.push(refusal(stores.profiles.delete(TEXTS[4]).unwrap_err()));

    let mut held = stores.passes.get("pass-2").unwrap().unwrap();
    held.note = None;
    held.label = None;
    stores.passes.update(held).unwrap();
    stores.passes.put(pass("pass-1", "new secret")).unwrap();
    stores.passes.delete("pass-1").unwrap();
    stores.lines.put(line("line-1", "changed", 0)).unwrap();
    answers.push(shown_pass(stores.passes.get("pass-2").unwrap()));

    answers.join("\n")
}

#[test]
fn both_languages_use_one_file() {
    let file = std::env::var("EXCHANGED_FILE").unwrap();
    let stores = open(&file);

    match std::env::var("ANSWERS_FILE") {
        Err(_) => write_rows(&stores),
        Ok(answers) => std::fs::write(answers, go_on(&stores)).unwrap(),
    }
}

fn wait_for_every_writer(file: &str, own: &str, writers: &str) {
    let ready = |writer: &str| format!("{file}.{writer}");
    std::fs::write(ready(own), "").unwrap();

    let start = Instant::now();
    while !writers.split(',').all(|writer| std::path::Path::new(&ready(writer)).exists()) {
        assert!(start.elapsed() < Duration::from_secs(120), "the writers {writers} never started together");
        std::thread::sleep(Duration::from_millis(1));
    }
}

#[test]
fn a_writer_among_other_writers_loses_no_write() {
    let file = std::env::var("EXCHANGED_FILE").unwrap();
    let own = std::env::var("WRITER").unwrap();
    let profiles = open(&file).profiles;

    wait_for_every_writer(&file, &own, &std::env::var("WRITERS").unwrap());

    let mut longest = Duration::ZERO;
    let mut lost = Vec::new();

    for number in 0..500 {
        let row = Profile {
            account_id: format!("{own}-{number}"),
            alias: own.clone(),
            tag: number.to_string(),
        };
        let start = Instant::now();

        if let Err(error) = profiles.put(row) {
            lost.push(refusal(error));
        }

        longest = longest.max(start.elapsed());
    }

    println!("the longest write of {own} took {} ms", longest.as_millis());
    assert!(lost.is_empty(), "{own} lost {} of 500 writes, the first one with {}", lost.len(), lost[0]);
}
