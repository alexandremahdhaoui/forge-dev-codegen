#![allow(clippy::disallowed_methods)]

use stores::adapter::room_memory::{RoomMemoryStore, RoomMemoryStoreConfig};
use stores::adapter::room_sqlite::{RoomSqliteStore, RoomSqliteStoreConfig};
use stores::port::room_store::{RoomStore, RoomStoreError};
use stores::types::room::Room;
use stores::types::room_state::RoomState;

fn room(id: &str, floor: &str, state: RoomState) -> Room {
    Room {
        id: id.to_string(),
        floor: floor.to_string(),
        state,
    }
}

fn sqlite_path(name: &str) -> std::path::PathBuf {
    let path = std::path::Path::new(env!("CARGO_TARGET_TMPDIR")).join(format!("{name}.db"));
    let _ = std::fs::remove_file(&path);

    path
}

fn sqlite_store(path: &std::path::Path) -> RoomSqliteStore {
    RoomSqliteStore::new(RoomSqliteStoreConfig { path: path.display().to_string() }, &Default::default()).unwrap()
}

fn in_both_stores(name: &str, play: impl Fn(&dyn RoomStore)) {
    play(&sqlite_store(&sqlite_path(name)));
    play(&RoomMemoryStore::new(RoomMemoryStoreConfig { capacity: 8 }, &Default::default()).unwrap());
}

#[test]
fn both_stores_answer_only_the_rows_with_the_asked_value() {
    in_both_stores("allowed_values", |store| {
        let (first, second, full) =
            (room("1", "a", RoomState::Free), room("2", "b", RoomState::Free), room("3", "a", RoomState::VeryFull));
        for row in [&full, &second, &first] {
            store.put(row.clone()).unwrap();
        }

        assert_eq!(store.page_by_state(RoomState::Free, None, None).unwrap(), [first, second.clone()]);
        assert_eq!(store.page_by_state(RoomState::Free, Some("1".to_string()), None).unwrap(), [second]);
        assert_eq!(store.get_by_floor_and_state("a", RoomState::VeryFull).unwrap(), Some(full));
        assert_eq!(store.get_by_floor_and_state("b", RoomState::VeryFull).unwrap(), None);
    });
}

#[test]
fn sqlite_finds_the_rows_with_a_value_through_an_index() {
    let path = sqlite_path("allowed_values_index");
    let _store = sqlite_store(&path);
    let connection = rusqlite::Connection::open(&path).unwrap();
    let plan: String = connection
        .query_row(
            "EXPLAIN QUERY PLAN SELECT body FROM room WHERE json_extract(body, '$.state') = 'free' ORDER BY id",
            [],
            |row| row.get(3),
        )
        .unwrap();

    assert!(plan.starts_with("SEARCH room USING INDEX room_page_by_state"), "{plan}");
}

#[test]
fn both_stores_refuse_a_second_row_with_the_value_of_a_lookup_that_answers_one() {
    in_both_stores("allowed_values_twice", |store| {
        store.put(room("1", "a", RoomState::VeryFull)).unwrap();
        let refused = store.put(room("2", "a", RoomState::VeryFull)).unwrap_err();

        assert!(
            matches!(&refused, RoomStoreError::Duplicate { lookup, values } if lookup == "floor, state" && values == "a, very-full"),
            "{refused:?}"
        );
    });
}
