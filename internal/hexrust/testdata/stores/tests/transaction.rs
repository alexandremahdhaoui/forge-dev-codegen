#![allow(clippy::disallowed_methods)]

use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Barrier};
use std::time::Duration;

use stores::adapter::guest_memory::{GuestMemoryStore, GuestMemoryStoreConfig};
use stores::adapter::guest_sqlite::{GuestSqliteStore, GuestSqliteStoreConfig};
use stores::adapter::memory::MemoryDatabase;
use stores::adapter::sqlite::{SqliteDatabases, DOMAIN_HOTEL};
use stores::adapter::stay_memory::{StayMemoryStore, StayMemoryStoreConfig};
use stores::adapter::stay_memory_feed::{StayMemoryFeed, StayMemoryFeedConfig};
use stores::adapter::stay_sqlite::{StaySqliteStore, StaySqliteStoreConfig};
use stores::controller::{
    ControllerError, FrontDeskController, FrontDeskControllerPorts, FrontDeskControllerWithPorts,
};
use stores::port::guest_store::GuestStore;
use stores::port::stay_store::StayStore;
use stores::port::stay_subscribe::{StaySubscribe, StaySubscribeError};
use stores::port::transaction::{Busy, Transaction, TransactionError, Transactional};
use stores::adapter::profile_sqlite::{ProfileSqliteStore, ProfileSqliteStoreConfig};
use stores::port::profile_store::ProfileStore;
use stores::types::booking::Booking;
use stores::types::event_stream::{Events, NoEvent};
use stores::types::guest::Guest;
use stores::types::profile::Profile;
use stores::types::stay::Stay;

struct Hotel {
    front_desk: FrontDeskControllerWithPorts,
    guests: Arc<dyn GuestStore>,
    stays: Arc<dyn StayStore>,
    stays_in_transaction: Arc<dyn Transactional<dyn StayStore>>,
    feed: Arc<FeedWithPauses>,
}

struct FeedWithPauses {
    feed: StayMemoryFeed,
    published: AtomicUsize,
}

impl StaySubscribe for FeedWithPauses {
    fn subscribe(&self, key: &str) -> Result<Events<Stay>, StaySubscribeError> {
        self.feed.subscribe(key)
    }

    fn publish(&self, key: &str, event: Stay) -> Result<(), StaySubscribeError> {
        if self.published.fetch_add(1, Ordering::SeqCst).is_multiple_of(47) {
            std::thread::sleep(Duration::from_millis(40));
        }

        self.feed.publish(key, event)
    }
}

fn new_feed() -> Arc<FeedWithPauses> {
    Arc::new(FeedWithPauses {
        feed: StayMemoryFeed::new(StayMemoryFeedConfig { kept_events: "8MB".to_string() }).unwrap(),
        published: AtomicUsize::new(0),
    })
}

fn free_path(name: &str) -> PathBuf {
    let path = Path::new(env!("CARGO_TARGET_TMPDIR")).join(format!("transaction_{name}.db"));
    let _ = std::fs::remove_file(&path);

    path
}

fn hotel<Guests, Stays>(guests: Arc<Guests>, stays: Arc<Stays>, feed: Arc<FeedWithPauses>) -> Hotel
where
    Guests: GuestStore + Transactional<dyn GuestStore> + 'static,
    Stays: StayStore + Transactional<dyn StayStore> + 'static,
{
    let front_desk = FrontDeskControllerWithPorts::new(FrontDeskControllerPorts {
        guest_store: guests.clone(),
        stay_store: stays.clone(),
        stay_subscribe: feed.clone(),
    });

    Hotel {
        front_desk,
        guests,
        stays: stays.clone(),
        stays_in_transaction: stays,
        feed,
    }
}

fn hotel_in_sqlite(path: &Path) -> Hotel {
    let path = path.display().to_string();
    let databases = SqliteDatabases::default();
    let feed = new_feed();
    let config = GuestSqliteStoreConfig { path: path.clone(), create_missing_tables: false };
    let guests = GuestSqliteStore::new(config, &databases).unwrap();
    let config = StaySqliteStoreConfig { path, create_missing_tables: false };
    let stays = StaySqliteStore::new(config, &databases, feed.clone()).unwrap();

    hotel(Arc::new(guests), Arc::new(stays), feed)
}

fn hotel_in_memory() -> Hotel {
    let database = MemoryDatabase::default();
    let feed = new_feed();
    let guests = GuestMemoryStore::new(GuestMemoryStoreConfig { capacity: 1000 }, &database).unwrap();
    let stays = StayMemoryStore::new(StayMemoryStoreConfig { capacity: 1000 }, &database, feed.clone()).unwrap();

    hotel(Arc::new(guests), Arc::new(stays), feed)
}

fn booking(guest: &str, room: &str) -> Booking {
    Booking {
        guest_id: guest.to_string(),
        guest_name: format!("guest {guest}"),
        room: room.to_string(),
        stay_id: format!("{guest} in {room}"),
    }
}

fn stay(guest: &str, room: &str) -> Stay {
    Stay {
        guest_id: guest.to_string(),
        id: format!("{guest} in {room}"),
        room: room.to_string(),
    }
}

fn stays_in(hotel: &Hotel, room: &str) -> Vec<Stay> {
    hotel.stays.page_by_room(room, None, None).unwrap()
}

#[test]
fn an_error_after_two_writes_leaves_both_stores_unchanged_and_sends_no_event() {
    for hotel in [hotel_in_sqlite(&free_path("error")), hotel_in_memory()] {
        let ada = hotel.front_desk.book(booking("ada", "101")).unwrap();
        let mut events = hotel.feed.subscribe("101").unwrap();

        let refused = hotel.front_desk.book(booking("bob", "101")).unwrap_err();

        assert_eq!(refused.to_string(), "the room \"101\" is taken");
        assert_eq!(hotel.guests.get("bob").unwrap(), None);
        assert_eq!(stays_in(&hotel, "101"), vec![ada]);
        assert_eq!(events.try_next().unwrap_err(), NoEvent::NotYet);
    }
}

#[test]
fn a_preview_reads_its_own_row_and_saves_nothing_and_sends_no_event() {
    for hotel in [hotel_in_sqlite(&free_path("preview")), hotel_in_memory()] {
        let mut events = hotel.feed.subscribe("101").unwrap();
        let ada = stay("ada", "101");

        let transaction = Arc::new(Transaction::preview());
        let stays = hotel.stays_in_transaction.in_transaction(&transaction);
        stays.put(ada.clone()).unwrap();
        let seen = stays.page_by_room("101", None, None).unwrap();
        transaction.end::<_, TransactionError>(Ok(())).unwrap();

        assert_eq!(seen, vec![ada]);
        assert_eq!(stays_in(&hotel, "101"), vec![]);
        assert_eq!(events.try_next().unwrap_err(), NoEvent::NotYet);
        hotel.front_desk.book(booking("bob", "101")).unwrap();
    }
}

#[test]
fn a_method_that_succeeds_saves_both_rows_and_then_sends_its_event() {
    for hotel in [hotel_in_sqlite(&free_path("success")), hotel_in_memory()] {
        let mut events = hotel.feed.subscribe("101").unwrap();

        let ada = hotel.front_desk.book(booking("ada", "101")).unwrap();

        assert_eq!(hotel.guests.get("ada").unwrap().unwrap().name, "guest ada");
        assert_eq!(stays_in(&hotel, "101"), vec![ada.clone()]);
        assert_eq!(events.try_next().unwrap(), ada);
        assert_eq!(events.try_next().unwrap_err(), NoEvent::NotYet);
    }
}

fn same_stay_of(guest: usize) -> Stay {
    Stay {
        guest_id: guest.to_string(),
        id: "stay".to_string(),
        room: "101".to_string(),
    }
}

fn waiting(events: &mut Events<Stay>) -> Vec<Stay> {
    std::iter::from_fn(|| events.try_next().ok()).collect()
}

fn is_locked(error: &(dyn std::error::Error + 'static)) -> bool {
    error.is::<Busy>() || error.source().is_some_and(is_locked)
}

fn put_again_while_locked(stays: &dyn StayStore, stay: &Stay) {
    const TRIES: usize = 20;

    for _ in 1..TRIES {
        match stays.put(stay.clone()) {
            Err(error) if is_locked(&error) => {}
            answer => return answer.unwrap(),
        }
    }

    stays.put(stay.clone()).unwrap();
}

#[test]
fn the_last_event_is_the_saved_row_when_many_methods_write_the_row_at_once() {
    const WRITERS: usize = 8;

    for hotel in [hotel_in_memory(), hotel_in_sqlite(&free_path("event_order"))] {
        let mut events = hotel.feed.subscribe("101").unwrap();

        for round in 0..300 {
            std::thread::scope(|scope| {
                for writer in 0..WRITERS {
                    let stays = &hotel.stays;
                    scope.spawn(move || put_again_while_locked(&**stays, &same_stay_of(writer)));
                }
            });

            let last = waiting(&mut events).last().cloned().unwrap();

            assert_eq!(stays_in(&hotel, "101"), vec![last], "round {round}");
        }
    }
}

#[test]
fn a_listener_that_never_reads_stops_no_write_and_no_other_listener() {
    for hotel in [hotel_in_sqlite(&free_path("silent_listener")), hotel_in_memory()] {
        let _silent = hotel.feed.subscribe("101").unwrap();
        let mut events = hotel.feed.subscribe("101").unwrap();
        let (finished, written) = std::sync::mpsc::channel();
        let stays = hotel.stays.clone();

        std::thread::spawn(move || {
            for count in 0..500 {
                stays.put(same_stay_of(count)).unwrap();
                finished.send(count).unwrap();
            }
        });

        for count in 0..500 {
            assert_eq!(written.recv_timeout(Duration::from_secs(60)), Ok(count), "the write waits for the listener");
        }

        let expected: Vec<Stay> = (0..500).map(same_stay_of).collect();
        assert_eq!(waiting(&mut events), expected);
    }
}

#[test]
fn a_method_that_panics_changes_nothing_and_the_next_method_can_write() {
    for hotel in [hotel_in_sqlite(&free_path("panic")), hotel_in_memory()] {
        let panicked = std::panic::catch_unwind(std::panic::AssertUnwindSafe(|| {
            let transaction = Arc::new(Transaction::default());
            let stays = hotel.stays_in_transaction.in_transaction(&transaction);
            stays.put(stay("ada", "101")).unwrap();

            panic!("the method panics after a write");
        }));

        assert!(panicked.is_err());
        assert_eq!(stays_in(&hotel, "101"), vec![]);

        let bob = hotel.front_desk.book(booking("bob", "101")).unwrap();

        assert_eq!(stays_in(&hotel, "101"), vec![bob]);
    }
}

#[test]
fn a_refused_write_that_the_method_ignores_leaves_no_trace_beside_the_saved_write() {
    let path = free_path("ignored");
    let profiles = ProfileSqliteStore::new(
        ProfileSqliteStoreConfig {
            path: path.display().to_string(),
            create_missing_tables: false,
        },
        &SqliteDatabases::default(),
    )
    .unwrap();
    let profile = |account_id: &str| Profile {
        account_id: account_id.to_string(),
        alias: "kay".to_string(),
        tag: "0001".to_string(),
    };

    let transaction = Arc::new(Transaction::default());
    let open = profiles.in_transaction(&transaction);
    open.put(profile("ada")).unwrap();
    open.put(profile("bob")).unwrap_err();
    transaction.end::<_, TransactionError>(Ok(())).unwrap();

    let waiting: i64 = rusqlite::Connection::open(&path)
        .unwrap()
        .query_row("SELECT count(*) FROM outbox", [], |row| row.get(0))
        .unwrap();

    assert_eq!(profiles.get("ada").unwrap(), Some(profile("ada")));
    assert_eq!(profiles.get("bob").unwrap(), None);
    assert_eq!(waiting, 1);
}

fn guests_in_a_full_file(name: &str) -> GuestSqliteStore {
    let path = free_path(name).display().to_string();
    let databases = SqliteDatabases::default();
    let config = GuestSqliteStoreConfig { path: path.clone(), create_missing_tables: false };
    let guests = GuestSqliteStore::new(config, &databases).unwrap();
    databases.open(&path, &DOMAIN_HOTEL, false).unwrap().create("PRAGMA max_page_count = 1").unwrap();

    guests
}

fn guest(id: &str, name: String) -> Guest {
    Guest {
        id: id.to_string(),
        name,
    }
}

fn long_name() -> String {
    "b".repeat(1 << 20)
}

#[test]
fn a_method_that_ignores_a_full_disk_saves_nothing_that_it_writes_before_or_after() {
    let guests = guests_in_a_full_file("full_disk");
    let transaction = Arc::new(Transaction::default());
    let open = guests.in_transaction(&transaction);

    open.put(guest("ada", "Ada".to_string())).unwrap();
    open.put(guest("bob", long_name())).unwrap_err();
    open.put(guest("cy", "Cy".to_string())).unwrap_err();
    open.get("ada").unwrap_err();
    transaction.end::<_, TransactionError>(Ok(())).unwrap_err();

    for id in ["ada", "bob", "cy"] {
        assert_eq!(guests.get(id).unwrap(), None);
    }

    guests.put(guest("dee", "Dee".to_string())).unwrap();
    assert!(guests.get("dee").unwrap().is_some());
}

#[test]
fn a_failed_commit_in_sqlite_undoes_the_writes_in_memory_too() {
    let in_sqlite = guests_in_a_full_file("failed_commit");
    let in_memory = GuestMemoryStore::new(GuestMemoryStoreConfig { capacity: 1000 }, &MemoryDatabase::default()).unwrap();
    let transaction = Arc::new(Transaction::default());

    in_memory.in_transaction(&transaction).put(guest("ada", "Ada".to_string())).unwrap();
    in_sqlite.in_transaction(&transaction).put(guest("bob", long_name())).unwrap_err();
    transaction.end::<_, TransactionError>(Ok(())).unwrap_err();

    assert_eq!(in_memory.get("ada").unwrap(), None);
}

fn assert_busy_and_unchanged(hotel: &Hotel) {
    let refused = hotel.front_desk.book(booking("ada", "101")).unwrap_err();

    assert_eq!(refused.error_type(), "serviceUnavailable");
    assert_eq!(refused.to_string(), "the database is busy, try again");
    assert!(std::error::Error::source(&refused).is_some());
}

#[test]
fn a_method_ends_with_a_busy_database_while_another_program_writes_for_a_long_time() {
    let path = free_path("busy");
    let hotel = hotel_in_sqlite(&path);
    let other = rusqlite::Connection::open(&path).unwrap();
    other.execute_batch("BEGIN IMMEDIATE").unwrap();

    assert_busy_and_unchanged(&hotel);
    other.execute_batch("ROLLBACK").unwrap();

    assert_eq!(hotel.guests.get("ada").unwrap(), None);
    hotel.front_desk.book(booking("ada", "101")).unwrap();
}

#[test]
fn a_method_that_only_reads_never_waits_for_another_program_that_writes() {
    let path = free_path("reader");
    let hotel = hotel_in_sqlite(&path);
    let ada = hotel.front_desk.book(booking("ada", "101")).unwrap();
    let other = rusqlite::Connection::open(&path).unwrap();
    other.execute_batch("BEGIN IMMEDIATE; DELETE FROM stay;").unwrap();

    let transaction = Arc::new(Transaction::read_only());
    let stays = hotel.stays_in_transaction.in_transaction(&transaction).page_by_room("101", None, None).unwrap();
    transaction.end::<_, TransactionError>(Ok(())).unwrap();

    assert_eq!(stays, vec![ada]);
}

#[test]
fn a_method_that_only_reads_ends_with_a_busy_database_during_a_long_commit_of_another_program() {
    let path = free_path("busy_reader");
    let hotel = hotel_in_sqlite(&path);
    let other = rusqlite::Connection::open(&path).unwrap();
    other.execute_batch("BEGIN EXCLUSIVE").unwrap();

    let transaction = Arc::new(Transaction::read_only());
    let refused = hotel.stays_in_transaction.in_transaction(&transaction).page_by_room("101", None, None).unwrap_err();

    assert_eq!(ControllerError::from(refused).error_type(), "serviceUnavailable");
}

#[test]
fn a_commit_ends_with_a_busy_database_while_another_program_reads_for_a_long_time() {
    let path = free_path("busy_commit");
    let hotel = hotel_in_sqlite(&path);
    let other = rusqlite::Connection::open(&path).unwrap();
    other.execute_batch("BEGIN; SELECT count(*) FROM guest;").unwrap();

    assert_busy_and_unchanged(&hotel);
    other.execute_batch("ROLLBACK").unwrap();

    assert_eq!(hotel.guests.get("ada").unwrap(), None);
}

#[test]
fn a_method_ends_with_a_busy_database_while_another_method_works_for_a_long_time() {
    let hotel = hotel_in_memory();
    let transaction = Arc::new(Transaction::default());
    hotel.stays_in_transaction.in_transaction(&transaction).put(stay("bob", "102")).unwrap();

    assert_busy_and_unchanged(&hotel);
    drop(transaction);

    assert_eq!(hotel.guests.get("ada").unwrap(), None);
}

fn two_people_want_the_last_room(first: &Hotel, second: &Hotel) {
    for round in 0..200 {
        let room = round.to_string();
        let start = Barrier::new(2);
        let book = |hotel: &Hotel, guest: &str| -> Result<Stay, ControllerError> {
            start.wait();
            hotel.front_desk.book(booking(guest, &room))
        };

        let answers = std::thread::scope(|scope| {
            let ada = scope.spawn(|| book(first, "ada"));
            let bob = scope.spawn(|| book(second, "bob"));

            [ada.join().unwrap(), bob.join().unwrap()]
        });

        let booked: Vec<Stay> = answers.into_iter().flatten().collect();

        assert_eq!(booked.len(), 1, "round {round}");
        assert_eq!(stays_in(first, &room), booked, "round {round}");
    }
}

#[test]
fn two_requests_of_one_program_never_both_get_the_last_room() {
    for hotel in [hotel_in_sqlite(&free_path("one_program")), hotel_in_memory()] {
        two_people_want_the_last_room(&hotel, &hotel);
    }
}

#[test]
fn two_programs_with_one_sqlite_file_never_both_give_away_the_last_room() {
    let path = free_path("two_programs");

    two_people_want_the_last_room(&hotel_in_sqlite(&path), &hotel_in_sqlite(&path));
}

#[test]
fn the_hotel_works_after_a_person_deleted_the_rows_of_every_guest() {
    let path = free_path("without_guests");
    let before = hotel_in_sqlite(&path);
    before.front_desk.book(booking("ada", "101")).unwrap();
    before.front_desk.book(booking("bob", "102")).unwrap();
    drop(before);

    let person = rusqlite::Connection::open(&path).unwrap();
    person
        .execute_batch("PRAGMA secure_delete = ON; DELETE FROM guest; VACUUM;")
        .unwrap();
    drop(person);

    let bytes = std::fs::read(&path).unwrap();
    for name in ["guest ada", "guest bob"] {
        assert!(!bytes.windows(name.len()).any(|part| part == name.as_bytes()), "the file still holds {name:?}");
    }

    let hotel = hotel_in_sqlite(&path);
    assert_eq!(hotel.guests.get("ada").unwrap(), None);
    assert_eq!(stays_in(&hotel, "101"), [stay("ada", "101")]);
    assert_eq!(
        hotel.front_desk.book(booking("eve", "101")).unwrap_err().to_string(),
        r#"the room "101" is taken"#
    );
    assert_eq!(hotel.front_desk.book(booking("ada", "103")).unwrap(), stay("ada", "103"));
    assert_eq!(hotel.guests.get("ada").unwrap(), Some(guest("ada", "guest ada".to_string())));
}

#[test]
fn the_position_of_an_event_gives_the_order_and_no_position_comes_twice() {
    let path = free_path("positions");
    let hotel = hotel_in_sqlite(&path);
    let other = rusqlite::Connection::open(&path).unwrap();
    let positions = || -> String {
        other
            .query_row(
                "SELECT group_concat(position || ' ' || (event ->> 'change'), ', ' ORDER BY position) FROM outbox",
                [],
                |row| row.get(0),
            )
            .unwrap()
    };

    let transaction = Arc::new(Transaction::default());
    let stays = hotel.stays_in_transaction.in_transaction(&transaction);
    stays.put(stay("ada", "101")).unwrap();
    stays.delete("ada in 101").unwrap();
    stays.put(stay("ada", "101")).unwrap();
    transaction.end::<_, TransactionError>(Ok(())).unwrap();
    assert_eq!(positions(), "1 created, 2 deleted, 3 created");

    other.execute_batch("DELETE FROM outbox WHERE position > 1; VACUUM;").unwrap();
    hotel.stays.delete("ada in 101").unwrap();
    assert_eq!(positions(), "1 created, 4 deleted");
}

#[test]
fn an_event_in_the_outbox_names_the_method_and_the_user_of_the_change() {
    let path = free_path("origin");
    let hotel = hotel_in_sqlite(&path);
    hotel.front_desk.book(booking("ada", "101")).unwrap();

    let transaction = Arc::new(Transaction::default().by("FrontDesk.move", Some("user-7")));
    let stays = hotel.stays_in_transaction.in_transaction(&transaction);
    stays.put(stay("bob", "102")).unwrap();
    stays.delete("ada in 101").unwrap();
    transaction.end::<_, TransactionError>(Ok(())).unwrap();

    hotel.stays.put(stay("eve", "103")).unwrap();

    let connection = rusqlite::Connection::open(&path).unwrap();
    let mut events = connection
        .prepare("SELECT json_remove(event, '$.time', '$.changedFields') FROM outbox ORDER BY position")
        .unwrap();
    let events: Vec<String> = events.query_map([], |row| row.get(0)).unwrap().map(Result::unwrap).collect();

    assert_eq!(
        events,
        [
            r#"{"object":"Guest","objectId":"ada","change":"created","action":"FrontDesk.book"}"#,
            r#"{"object":"Stay","objectId":"ada in 101","change":"created","action":"FrontDesk.book"}"#,
            r#"{"object":"Stay","objectId":"bob in 102","change":"created","action":"FrontDesk.move","userId":"user-7"}"#,
            r#"{"object":"Stay","objectId":"ada in 101","change":"deleted","action":"FrontDesk.move","userId":"user-7"}"#,
            r#"{"object":"Stay","objectId":"eve in 103","change":"created"}"#,
        ]
    );
}
