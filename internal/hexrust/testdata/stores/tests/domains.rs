#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

use stores::adapter::guest_sqlite::{GuestSqliteStore, GuestSqliteStoreConfig};
use stores::adapter::order_sqlite::{OrderSqliteStore, OrderSqliteStoreConfig};
use stores::adapter::sqlite::SqliteDatabases;

const OF_THE_CHILD: &str = "PATH_OF_THE_SHARED_FILE";

fn open_both_domains(path: &str) {
    let databases = SqliteDatabases::default();
    let guests = GuestSqliteStoreConfig { path: path.to_string(), create_missing_tables: false };
    let orders = OrderSqliteStoreConfig { path: path.to_string(), create_missing_tables: false };

    GuestSqliteStore::new(guests, &databases).unwrap();
    OrderSqliteStore::new(orders, &databases).unwrap();
}

#[test]
fn two_domains_in_one_new_file_miss_no_table() {
    if let Ok(path) = std::env::var(OF_THE_CHILD) {
        return open_both_domains(&path);
    }

    let path = std::path::Path::new(env!("CARGO_TARGET_TMPDIR")).join("two_domains.db");
    let _ = std::fs::remove_file(&path);

    let child = std::process::Command::new(std::env::current_exe().unwrap())
        .args(["--exact", "two_domains_in_one_new_file_miss_no_table", "--nocapture"])
        .env(OF_THE_CHILD, &path)
        .output()
        .unwrap();

    assert!(child.status.success());
    assert_eq!(String::from_utf8(child.stderr).unwrap(), "");
    assert!(path.exists());
}
