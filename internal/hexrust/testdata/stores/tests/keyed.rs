#![allow(clippy::disallowed_methods)]

use stores::adapter::order_sqlite::{OrderSqliteStore, OrderSqliteStoreConfig};
use stores::adapter::profile_memory::{
    ProfileMemoryStore, ProfileMemoryStoreConfig,
};
use stores::adapter::profile_sqlite::{ProfileSqliteStore, ProfileSqliteStoreConfig};
use stores::adapter::sample_sqlite::{SampleSqliteStore, SampleSqliteStoreConfig};
use stores::port::order_store::OrderStore;
use stores::port::profile_store::{ProfileStore, ProfileStoreError};
use stores::port::sample_store::SampleStore;
use stores::types::order::Order;
use stores::types::profile::Profile;
use stores::types::sample::Sample;

fn profile(account_id: &str, alias: &str, tag: &str) -> Profile {
    Profile {
        account_id: account_id.to_string(),
        alias: alias.to_string(),
        tag: tag.to_string(),
    }
}

fn sqlite_path(name: &str) -> std::path::PathBuf {
    let path = std::path::Path::new(env!("CARGO_TARGET_TMPDIR")).join(format!("{name}.db"));
    let _ = std::fs::remove_file(&path);

    path
}

fn sqlite_store_at(path: &std::path::Path) -> ProfileSqliteStore {
    ProfileSqliteStore::new(ProfileSqliteStoreConfig {
        path: path.display().to_string(),
        create_missing_tables: false,
    }, &Default::default())
    .unwrap()
}

fn sqlite_store(name: &str) -> ProfileSqliteStore {
    sqlite_store_at(&sqlite_path(name))
}

fn memory_store() -> ProfileMemoryStore {
    ProfileMemoryStore::new(ProfileMemoryStoreConfig { capacity: 8 }, &Default::default()).unwrap()
}

fn error_chain(error: &dyn std::error::Error) -> String {
    let mut text = error.to_string();
    let mut cause = error.source();

    while let Some(next) = cause {
        text.push_str(": ");
        text.push_str(&next.to_string());
        cause = next.source();
    }

    text
}

fn waiting_events(path: &std::path::Path) -> Vec<String> {
    let connection = rusqlite::Connection::open(path).unwrap();
    let mut statement = connection
        .prepare("SELECT json_remove(event, '$.time') FROM outbox ORDER BY position")
        .unwrap();

    statement
        .query_map([], |row| row.get(0))
        .unwrap()
        .collect::<Result<Vec<_>, _>>()
        .unwrap()
}

#[test]
fn both_stores_delete_a_held_row_and_a_later_get_answers_none() {
    let sqlite = sqlite_store("delete_held");
    let memory = memory_store();
    let stores: [&dyn ProfileStore; 2] = [&sqlite, &memory];

    for store in stores {
        store.put(profile("account-1", "kay", "0001")).unwrap();
        store.delete("account-1").unwrap();

        assert_eq!(store.get("account-1").unwrap(), None);
    }
}

#[test]
fn the_sqlite_store_refuses_to_delete_a_key_that_holds_no_row_with_the_port_missing_arm() {
    let refused = sqlite_store("delete_missing").delete("account-9").unwrap_err();

    assert!(matches!(&refused, ProfileStoreError::Missing { key } if key == "account-9"));
    assert_eq!(
        error_chain(&refused),
        "the profile store holds no row under accountId \"account-9\""
    );
}

#[test]
fn the_memory_store_refuses_to_delete_a_key_that_holds_no_row_with_the_port_missing_arm() {
    let refused = memory_store().delete("account-9").unwrap_err();

    assert!(matches!(&refused, ProfileStoreError::Missing { key } if key == "account-9"));
    assert_eq!(
        error_chain(&refused),
        "the profile store holds no row under accountId \"account-9\""
    );
}

#[test]
fn each_change_waits_in_the_outbox_with_the_names_of_the_changed_fields() {
    let path = sqlite_path("outbox");
    let store = sqlite_store_at(&path);

    store.put(profile("account-1", "kay", "0001")).unwrap();
    store.put(profile("account-1", "kay", "0001")).unwrap();
    store.put(profile("account-1", "kay", "0002")).unwrap();
    store.delete("account-1").unwrap();

    assert_eq!(
        waiting_events(&path),
        [
            r#"{"object":"Profile","objectId":"account-1","change":"created","changedFields":["accountId","alias","tag"]}"#,
            r#"{"object":"Profile","objectId":"account-1","change":"updated","changedFields":["tag"]}"#,
            r#"{"object":"Profile","objectId":"account-1","change":"deleted","changedFields":["accountId","alias","tag"]}"#,
        ]
    );
}

#[test]
fn a_change_of_the_last_digit_of_a_number_is_an_event() {
    let path = sqlite_path("last_digit");
    let config = SampleSqliteStoreConfig {
        path: path.display().to_string(),
        create_missing_tables: false,
    };
    let store = SampleSqliteStore::new(config, &Default::default()).unwrap();
    let numbers = [
        (-9.537606526623301e156, -9.5376065266233e156),
        (-2.3738950689163862e-11, -2.373895068916386e-11),
        (1.75410082946472e-137, 1.7541008294647201e-137),
        (-7.7168672790033304e-177, -7.71686727900333e-177),
        (1.953134219866258e-220, 1.9531342198662582e-220),
        (-5.69381408450711e163, -5.6938140845071097e163),
    ];

    for (index, (before, after)) in numbers.into_iter().enumerate() {
        for value in [before, after] {
            store.put(Sample { id: index.to_string(), value }).unwrap();
        }
    }

    let updated = waiting_events(&path).into_iter().filter(|event| event.contains(r#""updated","changedFields":["value"]"#));
    assert_eq!(updated.count(), numbers.len());
}

#[test]
fn each_event_in_the_outbox_has_an_own_id_and_a_time_in_utc() {
    let path = sqlite_path("outbox_ids");
    let store = sqlite_store_at(&path);

    for number in 0..50 {
        store.put(profile(&format!("account-{number}"), "kay", &number.to_string())).unwrap();
    }

    let well_formed: i64 = rusqlite::Connection::open(&path)
        .unwrap()
        .query_row(
            "SELECT count(DISTINCT id) FROM outbox
             WHERE id NOT GLOB '*[^0-9a-f-]*' AND id GLOB '????????-????-4???-[89ab]???-????????????'
             AND event ->> 'time' GLOB '????-??-??T??:??:??.???Z'",
            [],
            |row| row.get(0),
        )
        .unwrap();

    assert_eq!(well_formed, 50);
}

#[test]
fn a_lookup_that_answers_one_no_longer_answers_a_deleted_row_in_either_store() {
    let sqlite = sqlite_store("delete_lookup");
    let memory = memory_store();
    let stores: [&dyn ProfileStore; 2] = [&sqlite, &memory];

    for store in stores {
        store.put(profile("account-1", "kay", "0001")).unwrap();
        store.delete("account-1").unwrap();

        assert_eq!(store.get_by_alias_and_tag("kay", "0001").unwrap(), None);
    }
}

#[test]
fn a_sqlite_store_keyed_on_a_property_other_than_id_reads_back_the_row_it_wrote() {
    let store = sqlite_store("keyed");

    store.put(profile("account-1", "kay", "0001")).unwrap();

    assert_eq!(
        store.get("account-1").unwrap(),
        Some(profile("account-1", "kay", "0001"))
    );
}

#[test]
fn a_sqlite_store_finds_a_row_by_every_field_of_a_composite_lookup() {
    let store = sqlite_store("composite");

    store.put(profile("account-1", "kay", "0001")).unwrap();
    store.put(profile("account-2", "kay", "0002")).unwrap();

    assert_eq!(
        store.get_by_alias_and_tag("kay", "0002").unwrap(),
        Some(profile("account-2", "kay", "0002"))
    );
    assert_eq!(store.get_by_alias_and_tag("kay", "0003").unwrap(), None);
}

#[test]
fn a_store_whose_name_key_and_lookup_are_words_of_sql_keeps_its_rows() {
    let store = OrderSqliteStore::new(OrderSqliteStoreConfig {
        path: sqlite_path("words_of_sql").display().to_string(),
        create_missing_tables: false,
    }, &Default::default())
    .unwrap();
    let order = |group: &str, table: &str| Order {
        group: group.to_string(),
        table: table.to_string(),
    };

    store.put(order("select", "from")).unwrap();
    store.put(order("select", "where")).unwrap();

    assert_eq!(store.get("select").unwrap(), Some(order("select", "where")));
    assert_eq!(store.get_by_table("where").unwrap(), Some(order("select", "where")));
    assert_eq!(store.get_by_table("from").unwrap(), None);

    store.delete("select").unwrap();

    assert_eq!(store.get("select").unwrap(), None);
}

fn assert_refused_as_duplicate(refused: ProfileStoreError) {
    assert!(matches!(
        &refused,
        ProfileStoreError::Duplicate { lookup, values } if lookup == "alias, tag" && values == "kay, 0001"
    ));
    assert_eq!(
        error_chain(&refused),
        "the profile store already holds \"kay, 0001\" for the lookup by alias, tag, and that lookup answers one"
    );
}

#[test]
fn the_sqlite_store_refuses_a_second_key_holding_the_values_of_a_lookup_that_answers_one_with_the_port_duplicate_arm() {
    let sqlite = sqlite_store("duplicate");

    sqlite.put(profile("account-1", "kay", "0001")).unwrap();

    assert_refused_as_duplicate(sqlite.put(profile("account-2", "kay", "0001")).unwrap_err());
}

#[test]
fn the_memory_store_refuses_a_second_key_holding_the_values_of_a_lookup_that_answers_one_with_the_port_duplicate_arm() {
    let memory = memory_store();

    memory.put(profile("account-1", "kay", "0001")).unwrap();

    assert_refused_as_duplicate(memory.put(profile("account-2", "kay", "0001")).unwrap_err());
}

#[test]
fn both_stores_accept_a_row_that_overwrites_itself_under_its_own_key() {
    let sqlite = sqlite_store("overwrite");

    sqlite.put(profile("account-1", "kay", "0001")).unwrap();
    sqlite.put(profile("account-1", "kay", "0001")).unwrap();

    let memory = ProfileMemoryStore::new(ProfileMemoryStoreConfig { capacity: 8 }, &Default::default()).unwrap();

    memory.put(profile("account-1", "kay", "0001")).unwrap();
    memory.put(profile("account-1", "kay", "0001")).unwrap();
}
