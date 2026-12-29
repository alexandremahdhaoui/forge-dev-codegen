#![allow(clippy::disallowed_methods)]

use stores::adapter::visitor_memory::{VisitorMemoryStore, VisitorMemoryStoreConfig};
use stores::adapter::visitor_sqlite::{VisitorSqliteStore, VisitorSqliteStoreConfig};
use stores::port::visitor_store::{VisitorCursor, VisitorStore};
use stores::types::address::Address;
use stores::types::diet::Diet;
use stores::types::visitor::Visitor;

const EMAIL: &str = "ada@example.org";
const STREET: &str = "Rue Haute 7";
const ARRIVAL: &str = "2026-12-26T02:12:00.000Z";

fn visitor(id: &str) -> Visitor {
    let address = Address {
        city: "Lyon".to_string(),
        street: STREET.to_string(),
    };

    Visitor {
        id: id.to_string(),
        address: address.clone(),
        arrived_at: ARRIVAL.to_string(),
        diet: Diet::Vegan,
        email: EMAIL.to_string(),
        earlier_addresses: vec![address],
        nights: 3,
    }
}

fn sqlite_store(name: &str) -> (VisitorSqliteStore, rusqlite::Connection) {
    let path = std::path::Path::new(env!("CARGO_TARGET_TMPDIR")).join(format!("{name}.db"));
    let _ = std::fs::remove_file(&path);

    let config = VisitorSqliteStoreConfig {
        path: path.display().to_string(),
        create_missing_tables: false,
    };
    let store = VisitorSqliteStore::new(config, &Default::default()).unwrap();

    (store, rusqlite::Connection::open(&path).unwrap())
}

fn in_both_stores(name: &str, play: impl Fn(&dyn VisitorStore)) {
    play(&sqlite_store(name).0);
    play(&VisitorMemoryStore::new(VisitorMemoryStoreConfig { capacity: 8 }, &Default::default()).unwrap());
}

fn everything_said_by(error: &dyn std::error::Error) -> String {
    let mut text = format!("{error:?}\n{error}");
    let mut cause = error.source();

    while let Some(next) = cause {
        text.push_str(&format!(": {next}"));
        cause = next.source();
    }

    text
}

#[track_caller]
fn hides_personal_data(text: &str) {
    for hidden in [EMAIL, STREET, ARRIVAL] {
        assert!(!text.contains(hidden), "{text}");
    }
}

#[test]
fn a_store_keeps_personal_data_and_finds_a_row_by_it() {
    in_both_stores("personal_kept", |store| {
        store.put(visitor("visitor-1")).unwrap();

        assert_eq!(store.get_by_email(EMAIL).unwrap(), Some(visitor("visitor-1")));
        assert_eq!(store.page_all(None, None).unwrap(), [visitor("visitor-1")]);
        assert_eq!(store.page_by_diet(Diet::Vegan, None, None).unwrap(), [visitor("visitor-1")]);
    });
}

#[test]
fn a_second_row_with_the_same_email_is_refused_without_the_email() {
    in_both_stores("personal_duplicate", |store| {
        store.put(visitor("visitor-1")).unwrap();

        let refused = store.put(visitor("visitor-2")).unwrap_err();

        hides_personal_data(&everything_said_by(&refused));
        assert_eq!(
            refused.to_string(),
            r#"the visitor store already holds "hidden" for the lookup by email, and that lookup answers one"#
        );
    });
}

#[test]
fn an_instant_in_a_wrong_form_is_refused_without_the_instant() {
    in_both_stores("personal_stamp", |store| {
        let mut wrong = visitor("visitor-1");
        wrong.arrived_at = "born 1815".to_string();

        let said = everything_said_by(&store.put(wrong).unwrap_err());

        assert!(said.contains(r#"refuses arrivedAt "hidden""#) && !said.contains("1815"), "{said}");
    });
}

#[test]
fn the_printed_form_of_a_row_hides_its_personal_data() {
    let printed = format!("{:?}", visitor("visitor-1"));

    hides_personal_data(&printed);
    assert_eq!(
        printed,
        r#"Visitor { address: Address { city: "Lyon", street: hidden }, arrived_at: hidden, diet: hidden, earlier_addresses: [Address { city: "Lyon", street: hidden }], email: hidden, id: "visitor-1", nights: 3 }"#
    );
}

#[test]
fn the_printed_form_of_a_cursor_hides_the_order_value() {
    assert_eq!(
        format!("{:?}", VisitorCursor::from(&visitor("visitor-1"))),
        r#"VisitorCursor { order: hidden, key: "visitor-1" }"#
    );
}

#[test]
fn the_audit_table_holds_a_row_without_its_personal_data() {
    let (store, other) = sqlite_store("personal_audit");

    store.put(visitor("visitor-1")).unwrap();
    store.put(visitor("visitor-1")).unwrap();
    store.delete("visitor-1").unwrap();

    let mut statement = other.prepare("SELECT op, before, after FROM audit ORDER BY rowid").unwrap();
    let audited: Vec<(String, Option<String>, Option<String>)> = statement
        .query_map([], |row| Ok((row.get(0)?, row.get(1)?, row.get(2)?)))
        .unwrap()
        .collect::<Result<_, _>>()
        .unwrap();

    let kept = Some(r#"{"address":{"city":"Lyon"},"id":"visitor-1","nights":3}"#.to_string());

    assert_eq!(
        audited,
        [
            ("put".to_string(), None, kept.clone()),
            ("put".to_string(), kept.clone(), kept.clone()),
            ("delete".to_string(), kept, None),
        ]
    );
}

#[test]
fn a_saved_row_that_does_not_fit_its_type_is_refused_without_its_content() {
    let (store, other) = sqlite_store("personal_damaged");

    store.put(visitor("visitor-1")).unwrap();
    other
        .execute("UPDATE visitor SET body = json_set(body, '$.nights', ?1)", [EMAIL])
        .unwrap();

    for refused in [
        store.get("visitor-1").unwrap_err(),
        store.get_by_email(EMAIL).unwrap_err(),
        store.page_all(None, None).unwrap_err(),
    ] {
        let said = everything_said_by(&refused);

        hides_personal_data(&said);
        assert!(said.contains("the row holds personal data, so the cause is not shown"), "{said}");
    }
}
