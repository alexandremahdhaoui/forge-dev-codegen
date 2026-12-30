#![allow(clippy::disallowed_methods)]

use stores::adapter::fight_memory::{FightMemoryStore, FightMemoryStoreConfig};
use stores::adapter::fight_sqlite::{FightSqliteStore, FightSqliteStoreConfig};
use stores::adapter::member_memory::{MemberMemoryStore, MemberMemoryStoreConfig};
use stores::adapter::member_sqlite::{MemberSqliteStore, MemberSqliteStoreConfig};
use stores::port::fight_store::{FightCursor, FightStore, FightStoreError};
use stores::port::member_store::MemberStore;
use stores::types::fight::Fight;
use stores::types::member::Member;

fn sqlite_path(name: &str) -> std::path::PathBuf {
    let path = std::path::Path::new(env!("CARGO_TARGET_TMPDIR")).join(format!("{name}.db"));
    let _ = std::fs::remove_file(&path);

    path
}

fn fight_stores(name: &str) -> (FightSqliteStore, FightMemoryStore) {
    let sqlite = FightSqliteStore::new(FightSqliteStoreConfig {
        path: sqlite_path(name).display().to_string(),
        create_missing_tables: false,
    }, &Default::default())
    .unwrap();
    let memory = FightMemoryStore::new(FightMemoryStoreConfig { capacity: 64 }, &Default::default()).unwrap();

    (sqlite, memory)
}

fn member_stores(name: &str) -> (MemberSqliteStore, MemberMemoryStore) {
    let sqlite = MemberSqliteStore::new(MemberSqliteStoreConfig {
        path: sqlite_path(name).display().to_string(),
        create_missing_tables: false,
    }, &Default::default())
    .unwrap();
    let memory = MemberMemoryStore::new(MemberMemoryStoreConfig { capacity: 64 }, &Default::default()).unwrap();

    (sqlite, memory)
}

fn fight(id: &str, place: &str, started_at: &str) -> Fight {
    Fight {
        id: id.to_string(),
        place: place.to_string(),
        started_at: started_at.to_string(),
    }
}

fn member(id: &str, fight_id: &str) -> Member {
    Member {
        id: id.to_string(),
        fight_id: fight_id.to_string(),
    }
}

fn fight_ids(rows: &[Fight]) -> Vec<&str> {
    rows.iter().map(|row| row.id.as_str()).collect()
}

fn member_ids(rows: &[Member]) -> Vec<&str> {
    rows.iter().map(|row| row.id.as_str()).collect()
}

fn put_four_fights(store: &dyn FightStore) {
    store.put(fight("fight-c", "meadow", "2026-11-07T12:00:02.000Z")).unwrap();
    store.put(fight("fight-a", "forest", "2026-11-07T12:00:01.000Z")).unwrap();
    store.put(fight("fight-b", "meadow", "2026-11-07T12:00:01.000Z")).unwrap();
    store.put(fight("fight-d", "cave", "2026-11-07T12:00:00.000Z")).unwrap();
}

#[test]
fn both_stores_page_every_fight_in_start_order_and_then_key_order() {
    let (sqlite, memory) = fight_stores("every_fight");
    let stores: [&dyn FightStore; 2] = [&sqlite, &memory];

    for store in stores {
        put_four_fights(store);

        let page = store.page_all(None, None).unwrap();

        assert_eq!(fight_ids(&page), vec!["fight-d", "fight-a", "fight-b", "fight-c"]);
    }
}

#[test]
fn both_stores_walk_every_fight_page_by_page_through_the_cursor() {
    let (sqlite, memory) = fight_stores("fight_pages");
    let stores: [&dyn FightStore; 2] = [&sqlite, &memory];

    for store in stores {
        put_four_fights(store);

        let first = store.page_all(None, Some(2)).unwrap();
        let second = store
            .page_all(Some(FightCursor::from(first.last().unwrap())), Some(2))
            .unwrap();
        let third = store
            .page_all(Some(FightCursor::from(second.last().unwrap())), Some(2))
            .unwrap();

        assert_eq!(fight_ids(&first), vec!["fight-d", "fight-a"]);
        assert_eq!(fight_ids(&second), vec!["fight-b", "fight-c"]);
        assert_eq!(third, Vec::<Fight>::new());
    }
}

#[test]
fn both_stores_page_every_member_in_key_order_whatever_its_fight() {
    let (sqlite, memory) = member_stores("every_member");
    let stores: [&dyn MemberStore; 2] = [&sqlite, &memory];

    for store in stores {
        store.put(member("member-c", "fight-1")).unwrap();
        store.put(member("member-a", "fight-2")).unwrap();
        store.put(member("member-b", "fight-1")).unwrap();

        let every = store.page_all(None, None).unwrap();
        let after_a = store.page_all(Some("member-a".to_string()), Some(1)).unwrap();
        let of_fight_one = store.page_by_fight_id("fight-1", None, None).unwrap();

        assert_eq!(member_ids(&every), vec!["member-a", "member-b", "member-c"]);
        assert_eq!(member_ids(&after_a), vec!["member-b"]);
        assert_eq!(member_ids(&of_fight_one), vec!["member-b", "member-c"]);
    }
}

#[test]
fn both_stores_answer_an_empty_page_when_they_hold_no_row() {
    let (fight_sqlite, fight_memory) = fight_stores("no_fight");
    let (member_sqlite, member_memory) = member_stores("no_member");
    let fights: [&dyn FightStore; 2] = [&fight_sqlite, &fight_memory];
    let members: [&dyn MemberStore; 2] = [&member_sqlite, &member_memory];

    for store in fights {
        assert_eq!(store.page_all(None, None).unwrap(), Vec::<Fight>::new());
    }

    for store in members {
        assert_eq!(store.page_all(None, None).unwrap(), Vec::<Member>::new());
    }
}

#[test]
fn the_sqlite_fight_table_carries_no_index_for_the_lookup_by_no_property() {
    let path = sqlite_path("fight_indexes");

    FightSqliteStore::new(FightSqliteStoreConfig {
        path: path.display().to_string(),
        create_missing_tables: false,
    }, &Default::default())
    .unwrap();

    let connection = rusqlite::Connection::open(&path).unwrap();
    let mut statement = connection
        .prepare("SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = 'fight' AND name NOT LIKE 'sqlite_autoindex_%'")
        .unwrap();
    let indexes = statement
        .query_map([], |row| row.get::<_, String>(0))
        .unwrap()
        .collect::<Result<Vec<String>, rusqlite::Error>>()
        .unwrap();

    assert_eq!(indexes, Vec::<String>::new());
}

fn error_chain(error: &dyn std::error::Error) -> String {
    let mut text = error.to_string();
    let mut cause = error.source();

    while let Some(next) = cause {
        text.push_str(": ");
        text.push_str(&next.to_string());
        cause = next.source();
    }

    text
}

#[test]
fn a_page_all_failure_reads_paging_every_fight_and_answers_fight_as_its_subject() {
    let refused = FightStoreError::PageAll {
        source: Box::new(std::io::Error::other("the disk is gone")),
    };

    assert_eq!(refused.to_string(), "paging every fight");
    assert_eq!(refused.subject(), "fight");
}

#[test]
fn a_failed_sqlite_page_of_every_fight_names_the_fight_store_in_every_error_of_its_chain() {
    let path = sqlite_path("fight_gone");
    let store = FightSqliteStore::new(FightSqliteStoreConfig {
        path: path.display().to_string(),
        create_missing_tables: false,
    }, &Default::default())
    .unwrap();

    rusqlite::Connection::open(&path)
        .unwrap()
        .execute_batch("DROP TABLE fight;")
        .unwrap();

    let refused = store.page_all(None, None).unwrap_err();
    let chain = error_chain(&refused);

    assert!(matches!(&refused, FightStoreError::PageAll { .. }));
    assert_eq!(refused.subject(), "fight");
    assert!(
        chain.starts_with("paging every fight: running sql for fight \"fight\": "),
        "{chain}"
    );
    assert!(chain.contains("no such table: fight"), "{chain}");
}
