#![allow(clippy::disallowed_methods)]

use std::os::unix::fs::PermissionsExt;
use std::path::{Path, PathBuf};

use stores::adapter::profile_sqlite::{ProfileSqliteError, ProfileSqliteStore, ProfileSqliteStoreConfig};
use stores::port::profile_store::ProfileStore;
use stores::types::profile::Profile;

const SUFFIXES: [&str; 4] = ["", "-journal", "-wal", "-shm"];

fn beside(path: &Path, suffix: &str) -> PathBuf {
    PathBuf::from(format!("{}{suffix}", path.display()))
}

fn free_path(name: &str) -> PathBuf {
    let path = Path::new(env!("CARGO_TARGET_TMPDIR")).join(format!("private_{name}.db"));

    for suffix in SUFFIXES {
        let _ = std::fs::remove_file(beside(&path, suffix));
    }

    path
}

fn open(path: &str) -> Result<ProfileSqliteStore, ProfileSqliteError> {
    let config = ProfileSqliteStoreConfig { path: path.to_string(), create_missing_tables: false };

    ProfileSqliteStore::new(config, &Default::default())
}

fn store_at(path: &Path) -> ProfileSqliteStore {
    open(path.to_str().unwrap()).unwrap()
}

fn mode_of(path: &Path) -> u32 {
    std::fs::metadata(path).unwrap().permissions().mode() & 0o777
}

fn show_to_everyone(path: &Path) {
    std::fs::set_permissions(path, std::fs::Permissions::from_mode(0o644)).unwrap();
}

fn profile(account_id: &str) -> Profile {
    Profile {
        account_id: account_id.to_string(),
        alias: account_id.to_string(),
        tag: "0001".to_string(),
    }
}

#[test]
fn a_new_sqlite_file_is_readable_only_by_its_owner() {
    let path = free_path("new");
    let store = store_at(&path);

    store.put(profile("one")).unwrap();

    assert_eq!(mode_of(&path), 0o600);
}

#[test]
fn an_old_sqlite_file_and_its_journal_files_become_private_and_keep_every_row() {
    for (name, mode, suffixes) in [
        ("wal", "wal", &["", "-wal", "-shm"][..]),
        ("journal", "persist", &["", "-journal"][..]),
    ] {
        let path = free_path(name);
        store_at(&path).put(profile("one")).unwrap();

        let other_program = rusqlite::Connection::open(&path).unwrap();
        other_program
            .query_row(&format!("PRAGMA journal_mode = {mode}"), [], |_| Ok(()))
            .unwrap();
        other_program
            .execute("INSERT INTO audit VALUES ('now', 'other', 'other', 'put', NULL, NULL)", [])
            .unwrap();

        for suffix in suffixes {
            show_to_everyone(&beside(&path, suffix));
        }

        let store = store_at(&path);

        for suffix in suffixes {
            assert_eq!(mode_of(&beside(&path, suffix)), 0o600, "{name}{suffix}");
        }

        assert_eq!(store.get("one").unwrap(), Some(profile("one")));
    }
}

#[test]
fn a_store_in_memory_writes_no_file() {
    open(":memory:").unwrap().put(profile("one")).unwrap();

    assert!(!Path::new(":memory:").exists());
}

#[test]
fn a_place_that_holds_no_sqlite_database_keeps_its_mode_and_is_refused_by_name() {
    let directory = beside(&free_path("directory"), "-directory");
    std::fs::create_dir_all(&directory).unwrap();

    let short = free_path("short");
    std::fs::write(&short, "SQLite").unwrap();

    let script = free_path("script");
    std::fs::write(&script, "#!/bin/sh\necho a script of the user\n").unwrap();

    let beside_a_directory = free_path("beside_a_directory");
    let journal = beside(&beside_a_directory, "-journal");
    std::fs::create_dir_all(&journal).unwrap();

    for (path, place, cause) in [
        (&directory, &directory, "it is no regular file"),
        (&short, &short, "it is no SQLite database"),
        (&script, &script, "it is no SQLite database"),
        (&beside_a_directory, &journal, "it is no regular file"),
    ] {
        std::fs::set_permissions(place, std::fs::Permissions::from_mode(0o755)).unwrap();

        let error = open(path.to_str().unwrap()).err().unwrap();
        let source = std::error::Error::source(&error).unwrap();

        assert_eq!(source.to_string(), format!("{place:?} keeps its mode, because {cause}"));
        assert_eq!(mode_of(place), 0o755, "{place:?}");
    }
}

#[test]
fn a_path_that_no_private_file_can_have_is_refused_by_name() {
    let missing = format!("{}/no-directory/profile.db", env!("CARGO_TARGET_TMPDIR"));

    for (path, cause) in [
        ("file:profile.db?mode=memory", "the path is a URI, write the plain path of the file"),
        (missing.as_str(), "No such file or directory (os error 2)"),
    ] {
        let error = open(path).err().unwrap();

        assert_eq!(error.to_string(), format!("keeping the sqlite file {path:?} private to its owner"));
        assert_eq!(std::error::Error::source(&error).unwrap().to_string(), cause);
    }
}
