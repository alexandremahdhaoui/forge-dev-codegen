#![allow(clippy::disallowed_methods)]

use std::os::unix::fs::PermissionsExt;
use std::path::{Path, PathBuf};

use rusqlite::Connection;
use stores::adapter::sqlite::{SqliteDatabases, DOMAIN_HOTEL, DOMAIN_RECORDS};

const EVERY_TABLE: [&str; 4] = ["badge", "order", "outbox", "sample"];
const SUFFIXES: [&str; 4] = ["", "-journal", "-wal", "-shm"];
const ONE_BADGE: &str = r#"CREATE TABLE "badge" ("id" TEXT PRIMARY KEY, body TEXT NOT NULL); INSERT INTO "badge" VALUES ('ada', '{}');"#;
const NOTES: &str = "CREATE TABLE note (text TEXT); INSERT INTO note VALUES ('of another program');";

fn beside(path: &Path, suffix: &str) -> PathBuf {
    PathBuf::from(format!("{}{suffix}", path.display()))
}

fn free_path(name: &str) -> PathBuf {
    let path = Path::new(env!("CARGO_TARGET_TMPDIR")).join(format!("missing_tables_{name}.db"));

    for suffix in SUFFIXES {
        let _ = std::fs::remove_file(beside(&path, suffix));
    }

    path
}

fn file_with(name: &str, script: &str) -> PathBuf {
    let path = free_path(name);
    Connection::open(&path).unwrap().execute_batch(script).unwrap();

    path
}

fn open(path: &Path, creates_missing_tables: bool) -> Result<(), String> {
    SqliteDatabases::default()
        .open(path.to_str().unwrap(), &DOMAIN_RECORDS, creates_missing_tables)
        .map(drop)
        .map_err(|error| error.to_string())
}

fn refusal(path: &Path, tables: &str, domain: &str) -> String {
    format!(
        "the sqlite file {path:?} is not empty and lacks these tables of the program: {tables}. \
         Check the path of the file. If the file is the right one, \
         start the program once with --{domain}-storage-sqlite-create-missing-tables, and the program creates the tables without rows"
    )
}

fn texts_of(path: &Path, query: &str) -> Vec<String> {
    let connection = Connection::open(path).unwrap();
    let mut statement = connection.prepare(query).unwrap();
    let rows = statement.query_map([], |row| row.get(0)).unwrap();

    rows.collect::<Result<_, _>>().unwrap()
}

fn tables_of(path: &Path) -> Vec<String> {
    texts_of(path, "SELECT name FROM sqlite_schema WHERE type = 'table' AND name <> 'sqlite_sequence' ORDER BY name")
}

fn bytes_of(path: &Path) -> Vec<Option<Vec<u8>>> {
    ["", "-journal", "-wal"].iter().map(|suffix| std::fs::read(beside(path, suffix)).ok()).collect()
}

fn refused_without_a_change(path: &Path, tables: &str) {
    std::fs::set_permissions(path, std::fs::Permissions::from_mode(0o644)).unwrap();
    let before = bytes_of(path);

    assert_eq!(open(path, false), Err(refusal(path, tables, "records")));
    assert!(bytes_of(path) == before, "the refused start changed {path:?}");
    assert_eq!(std::fs::metadata(path).unwrap().permissions().mode() & 0o777, 0o644);
}

fn copy_of_a_file_in_use(from: &Path, name: &str) -> PathBuf {
    let copy = free_path(name);

    for suffix in ["", "-journal", "-wal"] {
        if beside(from, suffix).exists() {
            std::fs::copy(beside(from, suffix), beside(&copy, suffix)).unwrap();
        }
    }

    copy
}

#[test]
fn a_new_file_and_an_empty_file_get_every_table() {
    let no_bytes = free_path("no_bytes");
    std::fs::write(&no_bytes, "").unwrap();

    let no_tables = file_with("no_tables", "PRAGMA user_version = 7");
    assert!(std::fs::metadata(&no_tables).unwrap().len() > 0);

    for path in [free_path("new"), no_bytes, no_tables] {
        assert_eq!(open(&path, false), Ok(()));
        assert_eq!(tables_of(&path), EVERY_TABLE);
    }
}

#[test]
fn a_file_with_every_table_opens_and_keeps_every_byte() {
    let path = free_path("complete");
    open(&path, false).unwrap();

    let before = bytes_of(&path);

    for creates_missing_tables in [false, true] {
        assert_eq!(open(&path, creates_missing_tables), Ok(()));
        assert!(bytes_of(&path) == before);
    }
}

#[test]
fn a_file_with_some_tables_is_refused_until_the_user_allows_the_new_tables() {
    let path = file_with("some", ONE_BADGE);

    refused_without_a_change(&path, r#""order", "sample", "outbox""#);

    assert_eq!(open(&path, true), Ok(()));
    assert_eq!(tables_of(&path), EVERY_TABLE);
    assert_eq!(texts_of(&path, "SELECT id FROM badge"), ["ada"]);
    assert_eq!(open(&path, false), Ok(()));
}

#[test]
fn a_file_that_lacks_only_the_table_outbox_is_refused() {
    let path = free_path("outbox");
    open(&path, false).unwrap();
    Connection::open(&path).unwrap().execute_batch("DROP TABLE outbox").unwrap();

    refused_without_a_change(&path, r#""outbox""#);
}

#[test]
fn a_file_of_another_program_is_refused_until_the_user_allows_the_new_tables() {
    let path = file_with("another_program", NOTES);

    refused_without_a_change(&path, r#""badge", "order", "sample", "outbox""#);

    assert_eq!(open(&path, true), Ok(()));
    assert_eq!(texts_of(&path, "SELECT text FROM note"), ["of another program"]);
    assert_eq!(open(&path, false), Ok(()));
}

#[test]
fn a_view_in_place_of_a_table_is_refused_by_its_name_even_when_the_user_allows_new_tables() {
    let path = file_with("view", &format!("{ONE_BADGE} CREATE VIEW Outbox AS SELECT 1"));
    let before = bytes_of(&path);

    for creates_missing_tables in [false, true] {
        assert_eq!(
            open(&path, creates_missing_tables),
            Err(format!(
                "the sqlite file {path:?} holds a view in place of these tables of the program: \"outbox\". \
                 Check the path of the file, or remove the view"
            ))
        );
        assert!(bytes_of(&path) == before);
    }
}

#[test]
fn a_refused_start_leaves_the_write_ahead_log_of_another_program_alone() {
    let path = file_with("wal", ONE_BADGE);
    let other = Connection::open(&path).unwrap();
    other.query_row("PRAGMA journal_mode = wal", [], |_| Ok(())).unwrap();
    other.execute_batch("INSERT INTO badge VALUES ('bob', '{}')").unwrap();

    refused_without_a_change(&path, r#""order", "sample", "outbox""#);

    let left_after_a_crash = copy_of_a_file_in_use(&path, "wal_after_a_crash");
    assert!(std::fs::metadata(beside(&left_after_a_crash, "-wal")).unwrap().len() > 0);

    refused_without_a_change(&left_after_a_crash, r#""order", "sample", "outbox""#);
    assert_eq!(texts_of(&left_after_a_crash, "SELECT id FROM badge ORDER BY id"), ["ada", "bob"]);
}

#[test]
fn a_file_with_an_unfinished_transaction_of_a_crash_opens_without_its_changes() {
    let path = free_path("in_use");
    open(&path, false).unwrap();

    let other = Connection::open(&path).unwrap();
    other
        .execute_batch(
            "INSERT INTO badge VALUES ('ada', '{}'); PRAGMA cache_size = 1; BEGIN; \
             WITH RECURSIVE number(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM number WHERE n < 2000) \
             INSERT INTO badge SELECT n || hex(randomblob(200)), '{}' FROM number;",
        )
        .unwrap();

    let left_after_a_crash = copy_of_a_file_in_use(&path, "journal_after_a_crash");
    assert!(std::fs::metadata(beside(&left_after_a_crash, "-journal")).unwrap().len() > 0);

    assert_eq!(open(&left_after_a_crash, false), Ok(()));
    assert_eq!(texts_of(&left_after_a_crash, "SELECT id FROM badge"), ["ada"]);
}

#[test]
fn a_second_domain_in_an_older_file_needs_its_own_permission() {
    let path = free_path("second_domain");
    open(&path, false).unwrap();

    let place = path.to_str().unwrap();
    let databases = SqliteDatabases::default();
    databases.open(place, &DOMAIN_RECORDS, true).unwrap();

    let refused = databases.open(place, &DOMAIN_HOTEL, false).err().unwrap().to_string();
    assert!(refused.contains(r#""guest""#) && refused.contains("--hotel-storage-sqlite-create-missing-tables"), "{refused}");
    assert!(!refused.contains(r#""outbox""#), "{refused}");
    assert_eq!(tables_of(&path), EVERY_TABLE);

    databases.open(place, &DOMAIN_HOTEL, true).unwrap();
    assert!(tables_of(&path).contains(&"guest".to_string()));
}
