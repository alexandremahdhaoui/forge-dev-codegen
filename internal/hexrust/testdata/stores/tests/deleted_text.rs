#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

use std::path::{Path, PathBuf};
use std::process::{Command, Output};

use stores::adapter::visitor_sqlite::{VisitorSqliteStore, VisitorSqliteStoreConfig};
use stores::port::visitor_store::VisitorStore;
use stores::types::address::Address;
use stores::types::diet::Diet;
use stores::types::visitor::Visitor;

const FIRST_EMAIL: &str = "ada.lovelace.with.a.long.name@example.org";
const SHORT_EMAIL: &str = "ada@short.example";
const STREET: &str = "Rue Haute 7";
const STEP: &str = "STEP_OF_THE_CHILD";
const FILE: &str = "FILE_OF_THE_CHILD";

fn visitor(id: &str, email: &str, street: &str) -> Visitor {
    let address = Address {
        city: "Lyon".to_string(),
        street: street.to_string(),
    };

    Visitor {
        id: id.to_string(),
        address: address.clone(),
        arrived_at: "2026-12-26T02:12:00.000Z".to_string(),
        diet: Diet::Vegan,
        email: email.to_string(),
        earlier_addresses: vec![address],
        nights: 3,
    }
}

fn store_at(path: &Path) -> VisitorSqliteStore {
    let config = VisitorSqliteStoreConfig {
        path: path.display().to_string(),
        create_missing_tables: false,
    };

    VisitorSqliteStore::new(config, &Default::default()).unwrap()
}

fn free_path(name: &str) -> PathBuf {
    let path = Path::new(env!("CARGO_TARGET_TMPDIR")).join(format!("{name}.db"));
    for ending in ["", "-wal", "-shm", "-journal"] {
        let _ = std::fs::remove_file(format!("{}{ending}", path.display()));
    }

    path
}

fn files_with(path: &Path, text: &str) -> Vec<String> {
    let name = path.file_name().unwrap().to_str().unwrap();

    std::fs::read_dir(path.parent().unwrap())
        .unwrap()
        .map(|entry| entry.unwrap().path())
        .filter(|file| file.file_name().unwrap().to_str().unwrap().starts_with(name))
        .filter(|file| std::fs::read(file).unwrap().windows(text.len()).any(|part| part == text.as_bytes()))
        .map(|file| file.file_name().unwrap().to_str().unwrap().to_string())
        .collect()
}

fn put_the_neighbors(store: &VisitorSqliteStore) {
    for number in 0..5 {
        store
            .put(visitor(&format!("neighbor-{number}"), &format!("neighbor-{number}@example.org"), "Rue Basse"))
            .unwrap();
    }
}

fn delete_the_visitor(path: &Path) {
    store_at(path).delete("visitor-1").unwrap();
}

fn in_an_own_program(step: &str, path: &Path) -> Output {
    let ended = Command::new(std::env::current_exe().unwrap())
        .args(["--exact", "a_program_of_these_tests", "--nocapture"])
        .env(STEP, step)
        .env(FILE, path)
        .output()
        .unwrap();
    assert!(ended.status.success(), "{ended:?}");

    ended
}

#[test]
fn a_program_of_these_tests() {
    let Ok(step) = std::env::var(STEP) else { return };
    let path = PathBuf::from(std::env::var(FILE).unwrap());

    match step.as_str() {
        "put" => {
            let store = store_at(&path);
            store.put(visitor("visitor-1", FIRST_EMAIL, STREET)).unwrap();
            put_the_neighbors(&store);
        }
        "shorten" => store_at(&path).put(visitor("visitor-1", SHORT_EMAIL, "A")).unwrap(),
        _ => delete_the_visitor(&path),
    }
}

#[test]
fn a_changed_and_a_deleted_text_leave_the_files_of_a_small_database() {
    let path = free_path("deleted_text");

    in_an_own_program("put", &path);
    assert_eq!(files_with(&path, FIRST_EMAIL), ["deleted_text.db"]);
    assert_eq!(files_with(&path, STREET), ["deleted_text.db"]);

    in_an_own_program("shorten", &path);
    assert_eq!(files_with(&path, SHORT_EMAIL), ["deleted_text.db"]);
    assert!(files_with(&path, "ada.lovelace").is_empty() && files_with(&path, STREET).is_empty());

    in_an_own_program("delete", &path);
    assert!(files_with(&path, SHORT_EMAIL).is_empty());

    let other = rusqlite::Connection::open(&path).unwrap();
    let waiting: i64 = other
        .query_row("SELECT count(*) FROM outbox WHERE event ->> 'objectId' = 'visitor-1'", [], |row| row.get(0))
        .unwrap();
    assert_eq!(waiting, 3);
}

#[test]
fn a_file_in_wal_mode_goes_back_to_the_rollback_journal_when_no_other_program_has_it_open() {
    let (used, left) = (free_path("wal_in_use"), free_path("wal_left"));

    let store = store_at(&used);
    put_the_neighbors(&store);
    drop(store);

    let other = rusqlite::Connection::open(&used).unwrap();
    let mode: String = other.query_row("PRAGMA journal_mode = WAL", [], |row| row.get(0)).unwrap();
    assert_eq!(mode, "wal");
    other.query_row("SELECT count(*) FROM visitor", [], |_| Ok(())).unwrap();

    let said = String::from_utf8(in_an_own_program("put", &used).stderr).unwrap();
    assert_eq!(
        said,
        format!("the sqlite file {used:?} stays in the journal mode WAL, because another program has it open. Deleted text can stay in the file \"{}-wal\"\n", used.display())
    );

    for ending in ["", "-wal"] {
        std::fs::copy(format!("{}{ending}", used.display()), format!("{}{ending}", left.display())).unwrap();
    }
    assert_eq!(files_with(&left, FIRST_EMAIL), ["wal_left.db-wal"]);

    let said = String::from_utf8(in_an_own_program("delete", &left).stderr).unwrap();
    assert_eq!(
        said,
        format!("switched the sqlite file {left:?} from the journal mode WAL to DELETE, because WAL keeps deleted text in the file \"{}-wal\"\n", left.display())
    );
    assert!(files_with(&left, FIRST_EMAIL).is_empty());
    assert_eq!(files_with(&left, "neighbor-1"), ["wal_left.db"]);
    assert!(in_an_own_program("shorten", &left).stderr.is_empty());
}
