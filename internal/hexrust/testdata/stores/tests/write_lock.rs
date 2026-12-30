#![allow(clippy::disallowed_methods)]

use std::path::{Path, PathBuf};
use std::time::Duration;

use stores::adapter::profile_sqlite::{ProfileSqliteStore, ProfileSqliteStoreConfig};
use stores::adapter::voucher_sqlite::{VoucherSqliteStore, VoucherSqliteStoreConfig};
use stores::port::profile_store::ProfileStore;
use stores::port::voucher_store::VoucherStore;
use stores::types::profile::Profile;
use stores::types::voucher::{StoredVoucher, Voucher};

fn free_path(name: &str) -> PathBuf {
    let path = Path::new(env!("CARGO_TARGET_TMPDIR")).join(format!("write_lock_{name}.db"));
    let _ = std::fs::remove_file(&path);

    path
}

fn profiles_at(path: &Path) -> ProfileSqliteStore {
    ProfileSqliteStore::new(ProfileSqliteStoreConfig {
        path: path.display().to_string(),
        create_missing_tables: false,
    }, &Default::default())
    .unwrap()
}

fn vouchers_at(path: &Path) -> VoucherSqliteStore {
    VoucherSqliteStore::new(VoucherSqliteStoreConfig {
        path: path.display().to_string(),
        create_missing_tables: false,
    }, &Default::default())
    .unwrap()
}

fn profile() -> Profile {
    Profile {
        account_id: "account-1".to_string(),
        alias: "kay".to_string(),
        tag: "0001".to_string(),
    }
}

fn voucher() -> Voucher {
    Voucher {
        id: "voucher-1".to_string(),
        secret: "secret-1".to_string(),
    }
}

fn while_another_connection_writes(path: &Path, write: impl FnOnce()) {
    let other = rusqlite::Connection::open(path).unwrap();
    other
        .execute_batch("BEGIN IMMEDIATE; INSERT INTO audit VALUES ('now', 'other', 'other', 'put', NULL, NULL)")
        .unwrap();

    std::thread::scope(|scope| {
        scope.spawn(move || {
            std::thread::sleep(Duration::from_millis(300));
            other.execute_batch("COMMIT").unwrap();
        });

        write();
    });
}

#[test]
fn a_put_waits_until_another_connection_has_saved_its_write() {
    let path = free_path("put");
    let store = profiles_at(&path);

    while_another_connection_writes(&path, || store.put(profile()).unwrap());

    assert_eq!(store.get("account-1").unwrap(), Some(profile()));
}

#[test]
fn a_delete_waits_until_another_connection_has_saved_its_write() {
    let path = free_path("delete");
    let store = profiles_at(&path);
    store.put(profile()).unwrap();

    while_another_connection_writes(&path, || store.delete("account-1").unwrap());

    assert_eq!(store.get("account-1").unwrap(), None);
}

#[test]
fn a_put_and_an_update_of_a_row_with_a_secret_wait_for_another_connection() {
    let path = free_path("secret");
    let store = vouchers_at(&path);
    let stored = StoredVoucher {
        id: "voucher-1".to_string(),
    };

    while_another_connection_writes(&path, || store.put(voucher()).unwrap());
    while_another_connection_writes(&path, || store.update(stored.clone()).unwrap());

    assert_eq!(store.get_by_secret("secret-1").unwrap(), Some(stored));
}
