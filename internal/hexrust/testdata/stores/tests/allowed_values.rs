#![allow(clippy::disallowed_methods)]

use std::cell::RefCell;
use std::ffi::{c_char, c_int, c_uint, c_void, CStr};

use rusqlite::ffi;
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
    let config = RoomSqliteStoreConfig { path: path.display().to_string(), create_missing_tables: false };

    RoomSqliteStore::new(config, &Default::default()).unwrap()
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

thread_local! {
    static STATEMENTS: RefCell<Vec<String>> = const { RefCell::new(Vec::new()) };
}

unsafe extern "C" fn keep_statement(_: c_uint, _: *mut c_void, _: *mut c_void, text: *mut c_void) -> c_int {
    let statement = unsafe { CStr::from_ptr(text.cast()) }.to_string_lossy().into_owned();
    STATEMENTS.with_borrow_mut(|statements| statements.push(statement));

    0
}

unsafe extern "C" fn keep_every_statement(database: *mut ffi::sqlite3, _: *mut *mut c_char, _: *const ffi::sqlite3_api_routines) -> c_int {
    unsafe { ffi::sqlite3_trace_v2(database, ffi::SQLITE_TRACE_STMT, Some(keep_statement), std::ptr::null_mut()) }
}

fn plan_of(path: &std::path::Path, statement: &str) -> String {
    let connection = rusqlite::Connection::open(path).unwrap();
    let mut explained = connection.prepare(&format!("EXPLAIN QUERY PLAN {statement}")).unwrap();
    let mut rows = explained.raw_query();

    rows.next().unwrap().unwrap().get(3).unwrap()
}

#[test]
fn the_statement_of_the_store_finds_the_rows_with_a_value_through_an_index() {
    assert_eq!(unsafe { ffi::sqlite3_auto_extension(Some(keep_every_statement)) }, ffi::SQLITE_OK);

    let path = sqlite_path("allowed_values_index");
    let store = sqlite_store(&path);

    for after in [None, Some("1".to_string())] {
        STATEMENTS.take();
        store.page_by_state(RoomState::Free, after, None).unwrap();

        let asked = STATEMENTS.take().into_iter().find(|statement| statement.starts_with("SELECT body")).unwrap();
        let plan = plan_of(&path, &asked);

        assert!(plan.starts_with("SEARCH room USING INDEX room_page_by_state"), "{asked} gives {plan}");
    }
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
