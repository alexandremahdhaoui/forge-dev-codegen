#![allow(clippy::disallowed_methods)]

use std::path::{Path, PathBuf};
use std::sync::Arc;

use stores::adapter::pass_change_memory_feed::{PassChangeMemoryFeed, PassChangeMemoryFeedConfig};
use stores::adapter::pass_memory::{PassMemoryStore, PassMemoryStoreConfig};
use stores::adapter::pass_sqlite::{PassSqliteStore, PassSqliteStoreConfig};
use stores::port::pass_change_subscribe::PassChangeSubscribe;
use stores::port::pass_store::{PassCursor, PassStore, PassStoreError};
use stores::adapter::badge_sqlite::{BadgeSqliteStore, BadgeSqliteStoreConfig};
use stores::port::badge_store::{BadgeStore, BadgeStoreError};
use stores::types::badge::Badge;
use stores::adapter::voucher_memory::{VoucherMemoryStore, VoucherMemoryStoreConfig};
use stores::adapter::voucher_sqlite::{VoucherSqliteStore, VoucherSqliteStoreConfig};
use stores::port::voucher_store::VoucherStore;
use stores::types::pass::{Pass, StoredPass};
use stores::types::voucher::{StoredVoucher, Voucher};

const SECRET: &str = "5f0c6c1e-6f0d-4c57-9a55-0a8f9f1c2d3e";
const SECRET_DIGEST: &str = "sha256:5a37ae15b1daa8dee37008a52a984b5b1e7cf100aae71209afaf8e7d7f10da50";
const INVITE: &str = "b7a1d1c2-3f5e-4d6a-8b9c-1d2e3f4a5b6c";
const INVITE_DIGEST: &str = "sha256:9cc9ffab7375df20738d90f7b9b83649235d4e050db11d7c77dd406a2ba30b9c";

fn pass(id: &str, secret: &str) -> Pass {
    Pass {
        id: id.to_string(),
        account_id: "account-1".to_string(),
        secret: secret.to_string(),
        invite_code: format!("{INVITE}{}", id.trim_start_matches("pass-1")),
        expires_at: "2026-12-24T12:00:00.000Z".to_string(),
        revoked: false,
        note: None,
        label: None,
    }
}

fn sqlite_path(name: &str) -> PathBuf {
    let path = Path::new(env!("CARGO_TARGET_TMPDIR")).join(format!("{name}.db"));
    for file in files_of(&path) {
        let _ = std::fs::remove_file(file);
    }

    path
}

fn files_of(path: &Path) -> Vec<PathBuf> {
    ["", "-wal", "-shm", "-journal"]
        .iter()
        .map(|ending| PathBuf::from(format!("{}{ending}", path.display())))
        .collect()
}

fn feed() -> Arc<PassChangeMemoryFeed> {
    Arc::new(PassChangeMemoryFeed::new(PassChangeMemoryFeedConfig { kept_events: "8MB".to_string() }).unwrap())
}

fn sqlite_store(path: &Path, feed: Arc<PassChangeMemoryFeed>) -> PassSqliteStore {
    PassSqliteStore::new(
        PassSqliteStoreConfig {
            path: path.display().to_string(),
            create_missing_tables: false,
        },
        &Default::default(),
        feed,
    )
    .unwrap()
}

fn in_both_adapters(name: &str, check: impl Fn(&dyn PassStore, &PassChangeMemoryFeed)) {
    let in_sqlite = feed();
    check(&sqlite_store(&sqlite_path(name), in_sqlite.clone()), &in_sqlite);

    let in_memory = feed();
    let store = PassMemoryStore::new(PassMemoryStoreConfig { capacity: 8 }, &Default::default(), in_memory.clone()).unwrap();
    check(&store, &in_memory);
}

fn everything_said_by(error: &dyn std::error::Error) -> String {
    let mut said = format!("{error} {error:?}");
    let mut source = error.source();
    while let Some(cause) = source {
        said.push_str(&format!(" {cause} {cause:?}"));
        source = cause.source();
    }

    said
}

fn says_no_secret(said: &str) {
    for hidden in [SECRET, SECRET_DIGEST, INVITE, INVITE_DIGEST] {
        assert!(!said.contains(hidden), "{said}");
    }
}

#[test]
fn the_plain_text_stands_nowhere_in_the_sqlite_file_nor_in_its_write_ahead_log() {
    let path = sqlite_path("nowhere");
    let other = rusqlite::Connection::open(&path).unwrap();
    let mode: String = other
        .query_row("PRAGMA journal_mode = WAL", [], |row| row.get(0))
        .unwrap();
    assert_eq!(mode, "wal");
    other
        .query_row("SELECT count(*) FROM sqlite_schema", [], |_| Ok(()))
        .unwrap();

    let store = sqlite_store(&path, feed());
    store.put(pass("pass-1", SECRET)).unwrap();
    store.put(pass("pass-1", SECRET)).unwrap();
    let held = store.get_by_secret(SECRET).unwrap().unwrap();
    store.update(StoredPass { revoked: true, ..held }).unwrap();
    store.get_by_account_id_and_invite_code("account-1", INVITE).unwrap().unwrap();
    store.put(pass("pass-2", SECRET)).unwrap_err();
    store.delete("pass-1").unwrap();

    let written: Vec<u8> = files_of(&path)
        .iter()
        .filter_map(|file| std::fs::read(file).ok())
        .flatten()
        .collect();
    let holds = |text: &str| written.windows(text.len()).any(|part| part == text.as_bytes());

    assert!(files_of(&path)[1].metadata().unwrap().len() > 0);
    assert!(holds(SECRET_DIGEST) && holds(INVITE_DIGEST));
    assert!(!holds(SECRET) && !holds(INVITE));
}

#[test]
fn a_pass_is_found_by_its_plain_text_and_never_by_its_digest() {
    in_both_adapters("found", |store, _| {
        store.put(pass("pass-1", SECRET)).unwrap();

        let held = store.get_by_secret(SECRET).unwrap().unwrap();
        assert_eq!(held, StoredPass::from(pass("pass-1", SECRET)));
        assert_eq!(store.get("pass-1").unwrap(), Some(held.clone()));
        assert_eq!(
            store.get_by_account_id_and_invite_code("account-1", INVITE).unwrap(),
            Some(held.clone())
        );
        assert_eq!(store.page_by_account_id("account-1", None, None).unwrap(), vec![held.clone()]);
        assert!(store
            .page_by_account_id("account-1", Some(PassCursor::from(&held)), None)
            .unwrap()
            .is_empty());

        for wrong in [SECRET_DIGEST, SECRET_DIGEST.trim_start_matches("sha256:"), "", INVITE] {
            assert_eq!(store.get_by_secret(wrong).unwrap(), None);
        }
    });
}

#[test]
fn an_update_changes_every_other_property_and_the_secret_still_opens_the_pass() {
    in_both_adapters("update", |store, feed| {
        store.put(pass("pass-1", SECRET)).unwrap();
        let mut changes = feed.subscribe("account-1").unwrap();

        let held = store.get_by_secret(SECRET).unwrap().unwrap();
        let revoked = StoredPass {
            revoked: true,
            note: Some("rotated".to_string()),
            ..held
        };
        store.update(revoked.clone()).unwrap();

        assert_eq!(store.get_by_secret(SECRET).unwrap(), Some(revoked.clone()));
        assert_eq!(
            store.get_by_account_id_and_invite_code("account-1", INVITE).unwrap(),
            Some(revoked.clone())
        );
        assert!(changes.try_next().unwrap().revoked);

        let missing = store.update(StoredPass { id: "pass-9".to_string(), ..revoked }).unwrap_err();
        assert!(matches!(missing, PassStoreError::Missing { key } if key == "pass-9"));
        assert_eq!(store.get("pass-9").unwrap(), None);
    });
}

#[test]
fn null_and_absent_and_a_value_stay_apart_after_a_put_and_after_an_update() {
    in_both_adapters("null", |store, _| {
        let labels = [None, Some(None), Some(Some("gold".to_string()))];

        for put in &labels {
            let mut labelled = pass("pass-1", SECRET);
            labelled.label = put.clone();
            store.put(labelled).unwrap();

            let held = store.get_by_secret(SECRET).unwrap().unwrap();
            assert_eq!(&held.label, put);

            for updated in &labels {
                store.update(StoredPass { label: updated.clone(), ..held.clone() }).unwrap();

                assert_eq!(&store.get("pass-1").unwrap().unwrap().label, updated);
            }
        }
    });
}

#[test]
fn an_old_row_that_nobody_finds_still_blocks_its_serial_for_another_key_and_not_for_its_own() {
    let path = sqlite_path("blocking");
    let store = BadgeSqliteStore::new(BadgeSqliteStoreConfig {
        path: path.display().to_string(),
        create_missing_tables: false,
    }, &Default::default())
    .unwrap();
    let badge = |id: &str| Badge {
        id: id.to_string(),
        secret: SECRET.to_string(),
        serial: "serial-1".to_string(),
    };
    let older = serde_json::json!({ "id": "old", "secret": INVITE, "serial": "serial-1" });
    rusqlite::Connection::open(&path)
        .unwrap()
        .execute("INSERT INTO badge (id, body) VALUES ('old', ?1)", [older.to_string()])
        .unwrap();

    assert_eq!(store.get_by_serial("serial-1").unwrap(), None);
    assert!(matches!(
        store.put(badge("new")),
        Err(BadgeStoreError::Duplicate { lookup, values }) if lookup == "serial" && values == "serial-1"
    ));

    store.put(badge("old")).unwrap();
    assert_eq!(store.get_by_serial("serial-1").unwrap().unwrap().id, "old");
}

#[test]
fn a_second_pass_with_the_same_secret_is_refused_and_the_refusal_names_no_secret() {
    in_both_adapters("duplicate", |store, _| {
        store.put(pass("pass-1", SECRET)).unwrap();

        let by_secret = store.put(pass("pass-2", SECRET)).unwrap_err();
        assert!(matches!(&by_secret, PassStoreError::Duplicate { lookup, values } if lookup == "secret" && values == "hidden"));
        says_no_secret(&everything_said_by(&by_secret));

        let mut same_invite = pass("pass-3", "another");
        same_invite.invite_code = INVITE.to_string();
        let by_invite = store.put(same_invite).unwrap_err();
        assert_eq!(by_invite.subject(), "account-1, hidden");
        says_no_secret(&everything_said_by(&by_invite));
    });
}

#[test]
fn a_store_whose_only_lookup_is_the_secret_finds_and_refuses_like_every_other_store() {
    let sqlite = VoucherSqliteStore::new(VoucherSqliteStoreConfig {
        path: sqlite_path("voucher").display().to_string(),
        create_missing_tables: false,
    }, &Default::default())
    .unwrap();
    let memory = VoucherMemoryStore::new(VoucherMemoryStoreConfig { capacity: 8 }, &Default::default()).unwrap();
    let voucher = |id: &str| Voucher {
        id: id.to_string(),
        secret: SECRET.to_string(),
    };

    for store in [&sqlite as &dyn VoucherStore, &memory] {
        store.put(voucher("voucher-1")).unwrap();
        store.update(StoredVoucher { id: "voucher-1".to_string() }).unwrap();

        assert_eq!(store.get_by_secret(SECRET).unwrap(), Some(StoredVoucher::from(voucher("voucher-1"))));
        assert_eq!(store.get_by_secret(SECRET_DIGEST).unwrap(), None);
        says_no_secret(&everything_said_by(&store.put(voucher("voucher-2")).unwrap_err()));
    }
}

#[test]
fn a_failing_statement_names_neither_the_plain_text_nor_the_digest() {
    let path = sqlite_path("failing");
    let store = sqlite_store(&path, feed());
    store.put(pass("pass-1", SECRET)).unwrap();
    let held = store.get("pass-1").unwrap().unwrap();
    rusqlite::Connection::open(&path)
        .unwrap()
        .execute_batch("DROP TABLE pass")
        .unwrap();

    for error in [
        store.get_by_secret(SECRET).unwrap_err(),
        store.get_by_account_id_and_invite_code("account-1", INVITE).unwrap_err(),
        store.put(pass("pass-1", SECRET)).unwrap_err(),
        store.update(held).unwrap_err(),
        store.delete("pass-1").unwrap_err(),
    ] {
        says_no_secret(&everything_said_by(&error));
        says_no_secret(&error.subject());
    }
}

#[test]
fn the_debug_text_of_a_pass_hides_every_secret_and_names_every_property() {
    let shown = format!("{:?}", pass("pass-1", SECRET));

    says_no_secret(&shown);
    for property in ["secret: hidden", "invite_code: hidden", "id: \"pass-1\"", "revoked: false", "note: None"] {
        assert!(shown.contains(property), "{shown}");
    }
}

#[test]
fn a_row_that_an_older_program_wrote_with_its_plain_text_is_never_found() {
    let path = sqlite_path("older");
    let store = sqlite_store(&path, feed());
    let other = rusqlite::Connection::open(&path).unwrap();
    let older = [
        ("half", serde_json::json!({ "secret": "another-uuid", "inviteCode": INVITE_DIGEST })),
        ("plain", serde_json::json!({ "secret": SECRET, "inviteCode": INVITE })),
        ("hex", serde_json::json!({ "secret": SECRET_DIGEST.trim_start_matches("sha256:"), "inviteCode": INVITE_DIGEST })),
        ("upper", serde_json::json!({ "secret": SECRET_DIGEST.replace('a', "A"), "inviteCode": INVITE_DIGEST })),
        ("short", serde_json::json!({ "secret": &SECRET_DIGEST[..70], "inviteCode": INVITE_DIGEST })),
        ("other", serde_json::json!({ "secret": SECRET_DIGEST.replace("sha256:", "sha512:"), "inviteCode": INVITE_DIGEST })),
        ("number", serde_json::json!({ "secret": 7, "inviteCode": INVITE_DIGEST })),
        ("none", serde_json::json!({ "inviteCode": INVITE_DIGEST })),
    ];

    for (id, body) in older {
        let mut body = body;
        body["id"] = id.into();
        body["accountId"] = id.into();
        body["expiresAt"] = "2026-12-24T12:00:00.000Z".into();
        body["revoked"] = false.into();
        other
            .execute("INSERT INTO pass (id, body) VALUES (?1, ?2)", (id, body.to_string()))
            .unwrap();

        assert_eq!(store.get(id).unwrap(), None, "{id}");
        assert_eq!(store.get_by_account_id_and_invite_code(id, INVITE).unwrap(), None, "{id}");
        assert!(store.page_by_account_id(id, None, None).unwrap().is_empty(), "{id}");
        assert!(matches!(store.delete(id), Err(PassStoreError::Missing { .. })), "{id}");
        assert!(matches!(
            store.update(StoredPass { id: id.to_string(), ..StoredPass::from(pass(id, SECRET)) }),
            Err(PassStoreError::Missing { .. })
        ));
    }
    assert_eq!(store.get_by_secret(SECRET).unwrap(), None);
    assert_eq!(store.get_by_secret(SECRET_DIGEST).unwrap(), None);

    store.put(pass("plain", SECRET)).unwrap();
    assert_eq!(store.get_by_secret(SECRET).unwrap().unwrap().id, "plain");
}
