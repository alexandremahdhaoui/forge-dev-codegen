#![allow(clippy::disallowed_methods)]

use std::path::Path;

use stores::adapter::guest_sqlite::{GuestSqliteStore, GuestSqliteStoreConfig};
use stores::adapter::sqlite::SqliteDatabases;
use stores::port::transaction::Cause;

#[test]
fn a_running_store_forces_the_end_of_each_transaction_onto_the_disk() {
    const EXTRA: i64 = 3;

    let path = Path::new(env!("CARGO_TARGET_TMPDIR")).join("power_cut.db");
    let _ = std::fs::remove_file(&path);

    let config = GuestSqliteStoreConfig {
        path: path.display().to_string(),
        create_missing_tables: false,
    };
    let databases = SqliteDatabases::default();
    let _guests = GuestSqliteStore::new(config, &databases).unwrap();
    let (_, database) = databases.files().remove(0);

    let settings = database
        .run(None, |_, held| {
            let synchronous: i64 = held.query_row("PRAGMA synchronous", [], |row| row.get(0))?;
            let journal: String = held.query_row("PRAGMA journal_mode", [], |row| row.get(0))?;

            Ok::<_, Cause>((synchronous, journal))
        })
        .unwrap();

    assert_eq!(settings, (EXTRA, "delete".to_string()));
}
