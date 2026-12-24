package restrust_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restrust"
)

const passSpec = `
openapi: 3.1.0
info:
  title: Passes API
  version: 1.0.0
paths:
  /accounts/{accountId}/passes/events:
    get:
      operationId: streamPassChanges
      x-controller: pass
      x-stream:
        from: Pass
        key: accountId
        adapters: [memory]
      parameters:
        - name: accountId
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: Every change of a pass
          content:
            text/event-stream:
              schema:
                $ref: "#/components/schemas/PassChange"
components:
  schemas:
    Pass:
      type: object
      x-store:
        key: id
        lookups:
          - { by: [secret], answers: one }
          - { by: [accountId, inviteCode], answers: one }
          - { by: [accountId], answers: page }
        order: expiresAt
        adapters: [sqlite, memory]
      required: [id, accountId, secret, inviteCode, expiresAt, revoked]
      properties:
        id:
          type: string
        accountId:
          type: string
        secret:
          type: string
          x-secret: true
        inviteCode:
          type: string
          x-secret: true
        expiresAt:
          type: string
          format: date-time
        revoked:
          type: boolean
        note:
          type: string
        label:
          type: [string, "null"]
    PassChange:
      type: object
      required: [accountId, revoked]
      properties:
        accountId:
          type: string
        revoked:
          type: boolean
    Voucher:
      type: object
      x-store:
        key: id
        lookups:
          - { by: [secret], answers: one }
        adapters: [sqlite, memory]
      required: [id, secret]
      properties:
        id:
          type: string
        secret:
          type: string
          x-secret: true
    Badge:
      type: object
      x-store:
        key: id
        lookups:
          - { by: [secret], answers: one }
          - { by: [serial], answers: one }
        adapters: [sqlite]
      required: [id, secret, serial]
      properties:
        id:
          type: string
        secret:
          type: string
          x-secret: true
        serial:
          type: string
`

const passCrateManifest = `[workspace]

[package]
name = "songe-passes"
version = "0.1.0"
edition = "2021"

[dependencies]
aws-lc-rs = "1"
axum = "0.8.9"
http-body-util = { version = "0.1.5", features = ["channel"] }
rusqlite = { version = "0.40.2", features = ["bundled"] }
serde = { version = "1.0.229", features = ["derive"] }
serde_json = "1.0.151"
thiserror = "2.0.20"
tokio = { version = "1.53.1", features = ["full"] }

[dev-dependencies]
mockall = "0.15.0"
`

const passControllerImpl = `use std::sync::mpsc::Receiver;

use crate::rest::controller::{PassController, PassControllerError, PassControllerImpl};
use crate::rest::types::pass_change::PassChange;

impl PassController for PassControllerImpl {
    fn stream_pass_changes(&self, account_id: &str) -> Result<Receiver<PassChange>, PassControllerError> {
        self.pass_change_subscribe
            .subscribe(account_id)
            .map_err(|source| PassControllerError::PassChangeSubscribe {
                id: account_id.to_string(),
                source: Box::new(source),
            })
    }
}
`

const passStoreTest = `use std::path::{Path, PathBuf};
use std::sync::Arc;

use songe_passes::rest::adapter::pass_change_memory_feed::{PassChangeMemoryFeed, PassChangeMemoryFeedConfig};
use songe_passes::rest::adapter::pass_memory::{PassMemoryStore, PassMemoryStoreConfig};
use songe_passes::rest::adapter::pass_sqlite::{PassSqliteStore, PassSqliteStoreConfig};
use songe_passes::rest::port::pass_change_subscribe::PassChangeSubscribe;
use songe_passes::rest::port::pass_store::{PassCursor, PassStore, PassStoreError};
use songe_passes::rest::adapter::badge_sqlite::{BadgeSqliteStore, BadgeSqliteStoreConfig};
use songe_passes::rest::port::badge_store::{BadgeStore, BadgeStoreError};
use songe_passes::rest::types::badge::Badge;
use songe_passes::rest::adapter::voucher_memory::{VoucherMemoryStore, VoucherMemoryStoreConfig};
use songe_passes::rest::adapter::voucher_sqlite::{VoucherSqliteStore, VoucherSqliteStoreConfig};
use songe_passes::rest::port::voucher_store::VoucherStore;
use songe_passes::rest::types::pass::{Pass, StoredPass};
use songe_passes::rest::types::voucher::{StoredVoucher, Voucher};

const SECRET: &str = "5f0c6c1e-6f0d-4c57-9a55-0a8f9f1c2d3e";
const SECRET_DIGEST: &str = "@SECRET_DIGEST@";
const INVITE: &str = "b7a1d1c2-3f5e-4d6a-8b9c-1d2e3f4a5b6c";
const INVITE_DIGEST: &str = "@INVITE_DIGEST@";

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
    Arc::new(PassChangeMemoryFeed::new(PassChangeMemoryFeedConfig::default()))
}

fn sqlite_store(path: &Path, feed: Arc<PassChangeMemoryFeed>) -> PassSqliteStore {
    PassSqliteStore::new(
        PassSqliteStoreConfig {
            path: path.display().to_string(),
        },
        feed,
    )
    .unwrap()
}

fn in_both_adapters(name: &str, check: impl Fn(&dyn PassStore, &PassChangeMemoryFeed)) {
    let in_sqlite = feed();
    check(&sqlite_store(&sqlite_path(name), in_sqlite.clone()), &in_sqlite);

    let in_memory = feed();
    let store = PassMemoryStore::new(PassMemoryStoreConfig { capacity: 8 }, in_memory.clone()).unwrap();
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
        let changes = feed.subscribe("account-1").unwrap();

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
        assert!(changes.try_recv().unwrap().revoked);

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
    })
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
    })
    .unwrap();
    let memory = VoucherMemoryStore::new(VoucherMemoryStoreConfig { capacity: 8 }).unwrap();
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
`

func TestAStoreHoldsTheDigestOfASecretAndNeverTheSecretInSqliteAndInMemory(t *testing.T) {
	t.Parallel()

	cargo, err := exec.LookPath("cargo")
	if err != nil {
		t.Fatalf("finding cargo, which this contract runs through and never skips: %v", err)
	}

	root := crateWithManifest(t, passCrateManifest+layerFeatures)

	files, err := restrust.Generate([]byte(passSpec), restrust.Options{Service: "songe-passes", SrcDir: root})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	content := map[string]string{
		"src/lib.rs":                             "pub mod rest;\n",
		"src/rest/controller/pass_controller.rs": passControllerImpl,
		"tests/secret_store.rs": strings.NewReplacer(
			"@SECRET_DIGEST@", "sha256:5a37ae15b1daa8dee37008a52a984b5b1e7cf100aae71209afaf8e7d7f10da50",
			"@INVITE_DIGEST@", "sha256:9cc9ffab7375df20738d90f7b9b83649235d4e050db11d7c77dd406a2ba30b9c",
		).Replace(passStoreTest),
	}

	for _, f := range files {
		if strings.HasSuffix(f.Path, ".rs") {
			content[filepath.Join("src", "rest", f.Path)] = f.Content
		}
	}

	for rel, text := range content {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("making %s: %v", filepath.Dir(p), err)
		}

		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatalf("writing %s: %v", p, err)
		}
	}

	mustCargo(t, cargo, root, "clippy", "--all-targets", "--", "-D", "warnings")

	if out := mustCargo(t, cargo, root, "test", "--test", "secret_store"); !strings.Contains(out, "10 passed") {
		t.Fatalf("the secret store contract did not run its 10 tests:\n%s", out)
	}
}

func TestAWireTypeWithASecretHidesTheSecretInItsDebugText(t *testing.T) {
	files, err := restrust.Generate([]byte(passSpec), restrust.Options{Service: "songe-passes", SrcDir: crateWithManifest(t, passCrateManifest)})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	for _, f := range files {
		if strings.Contains(f.Content, "pub struct PassWire {") && !strings.Contains(f.Content, "impl std::fmt::Debug for PassWire {") {
			t.Errorf("%s derives Debug for PassWire and would print the secret", f.Path)
		}
	}
}

func TestASecretWithALengthThatHolds128BitsIsAccepted(t *testing.T) {
	long := strings.Replace(passSpec, "          x-secret: true\n", "          x-secret: true\n          format: uuid\n          maxLength: 32\n", 1)

	if _, err := restrust.Parse([]byte(long)); err != nil {
		t.Fatalf("parsing: %v", err)
	}
}

func TestAStoredSecretIsRefusedNamingTheCrateThatCargoTomlDoesNotDeclare(t *testing.T) {
	root := crateWithManifest(t, "[dependencies]\naxum = \"0.8\"\n")

	_, err := restrust.Generate([]byte(passSpec), restrust.Options{Service: "songe-passes", SrcDir: root})
	if want := "emitting the rest cell: the digest of a stored secret needs the crates aws-lc-rs, and " + filepath.Join(root, "Cargo.toml") + " names no aws-lc-rs under [dependencies]"; err == nil || err.Error() != want {
		t.Fatalf("wanted the refusal\n%s\ngot\n%v", want, err)
	}
}

func TestXSecretIsRefusedByNameWhereNoStoreWouldHoldTheDigest(t *testing.T) {
	const (
		secret = "        secret:\n          type: string\n          x-secret: true\n"
		change = "        accountId:\n          type: string\n        revoked:\n          type: boolean\n"
	)

	for _, tc := range []struct{ name, find, replace, want string }{
		{
			"a value that is not true", secret,
			"        secret:\n          type: string\n          x-secret: false\n",
			`reading components.schemas.Pass.properties.secret: x-secret is false, the only value is true, remove the key when the property holds no secret`,
		},
		{
			"an integer", secret,
			"        secret:\n          type: integer\n          x-secret: true\n",
			`reading property "secret" of schema "Pass": x-secret is declared on a property of type integer, a stored secret is a required property of type string`,
		},
		{
			"a property that allows null", secret,
			"        secret:\n          type: [string, \"null\"]\n          x-secret: true\n",
			`reading property "secret" of schema "Pass": x-secret is declared on a property that allows null, a stored secret is a required property of type string`,
		},
		{
			"an optional property", "        note:\n          type: string\n",
			"        note:\n          type: string\n          x-secret: true\n",
			`reading property "note" of schema "Pass": x-secret is declared on an optional property, a stored secret is a required property of type string`,
		},
		{
			"a password", secret,
			"        secret:\n          type: string\n          format: password\n          x-secret: true\n",
			`reading property "secret" of schema "Pass": x-secret is declared beside format password, SHA-256 is too fast for a password, a password needs a slow function such as argon2`,
		},
		{
			"an enum", secret,
			"        secret:\n          type: string\n          enum: [open, closed]\n          x-secret: true\n",
			`reading property "secret" of schema "Pass": x-secret is declared beside enum, a stored secret is a random text and nobody can list its values`,
		},
		{
			"a length that cannot hold 128 bits", secret,
			"        secret:\n          type: string\n          maxLength: 31\n          x-secret: true\n",
			`reading property "secret" of schema "Pass": x-secret is declared beside maxLength 31, a stored secret holds at least 128 random bits and needs a maxLength of 32 or more`,
		},
		{
			"a property that no lookup reads", "          - { by: [accountId, inviteCode], answers: one }\n", "",
			`reading schema "Pass": x-secret is declared on property "inviteCode", which no x-store lookup reads, a store never answers a secret, so nothing could ever use it`,
		},
		{
			"the key", "        key: id\n        lookups:\n          - { by: [secret], answers: one }\n",
			"        key: secret\n        lookups:\n",
			`reading schema "Pass": x-secret is declared on property "secret", which is the x-store key, and every error of the store names the key`,
		},
		{
			"the order", "        order: expiresAt\n", "        order: secret\n",
			`reading schema "Pass": x-secret is declared on property "secret", which is the x-store order, and the order of digests means nothing`,
		},
		{
			"the key of a stream", "        key: accountId\n        adapters: [memory]\n", "        key: secret\n        adapters: [memory]\n",
			`reading GET /accounts/{accountId}/passes/events: the x-stream key names property "secret" of "Pass", which is a secret, and a stream publishes under the plain text`,
		},
		{
			"a schema without a store", change,
			"        accountId:\n          type: string\n          x-secret: true\n        revoked:\n          type: boolean\n",
			`reading components.schemas.PassChange.properties.accountId: x-secret generates nothing here, it belongs on a property of a schema with x-store`,
		},
		{
			"a parameter", "          schema:\n            type: string\n", "          schema:\n            type: string\n            x-secret: true\n",
			`reading paths./accounts/{accountId}/passes/events.get.parameters.0.schema: x-secret generates nothing here, it belongs on a property of a schema with x-store`,
		},
		{
			"the items of a list", "        note:\n          type: string\n",
			"        note:\n          type: array\n          items:\n            type: string\n            x-secret: true\n",
			`reading components.schemas.Pass.properties.note.items: x-secret generates nothing here, it belongs on a property of a schema with x-store`,
		},
		{
			"an event that carries the secret", change, change + "        secret:\n          type: string\n",
			`reading GET /accounts/{accountId}/passes/events: the stream carries "PassChange" whose property "secret" is a secret of "Pass", and every subscriber would read it`,
		},
		{
			"another store that holds the schema", "    PassChange:\n",
			"    Wallet:\n      type: object\n      x-store: { key: id, lookups: [], adapters: [memory] }\n      required: [id]\n      properties:\n        id:\n          type: string\n        passes:\n          type: array\n          items:\n            $ref: \"#/components/schemas/Pass\"\n    PassChange:\n",
			`reading schema "Wallet": property "passes" holds schema "Pass", which has a secret, and the store of "Wallet" would hold the plain text`,
		},
		{
			"another store that holds the schema in a choice", "    PassChange:\n",
			"    Wallet:\n      type: object\n      x-store: { key: id, lookups: [], adapters: [memory] }\n      required: [id]\n      properties:\n        id:\n          type: string\n        pass:\n          anyOf:\n            - $ref: \"#/components/schemas/Pass\"\n            - type: \"null\"\n    PassChange:\n",
			`reading schema "Wallet": property "pass" holds schema "Pass", which has a secret, and the store of "Wallet" would hold the plain text`,
		},
		{
			"a schema with the name of the type that a read answers", "    PassChange:\n",
			"    StoredPass:\n      type: object\n      properties:\n        id:\n          type: string\n    PassChange:\n",
			`reading schema "StoredPass": the engine writes the type StoredPass, which is "Pass" without its secrets, choose another name`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			broken := strings.Replace(passSpec, tc.find, tc.replace, 1)
			if broken == passSpec {
				t.Fatalf("%q was never found, the fixture moved", tc.find)
			}

			parseRefusal(t, broken, tc.want)
		})
	}
}
