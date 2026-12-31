#![allow(clippy::disallowed_methods)]

use std::path::Path;
use std::sync::{Arc, Mutex};
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use stores::adapter::guest_sqlite::{GuestSqliteStore, GuestSqliteStoreConfig};
use stores::adapter::order_sqlite::{OrderSqliteStore, OrderSqliteStoreConfig};
use stores::adapter::outbox_sqlite::OutboxInSqlite;
use stores::adapter::sample_sqlite::{SampleSqliteStore, SampleSqliteStoreConfig};
use stores::adapter::sqlite::SqliteDatabases;
use stores::controller::{OutboxController, OutboxControllerImpl, OutboxControllerPorts};
use stores::port::guest_store::GuestStore;
use stores::port::observability::{Observability, ObservabilityError};
use stores::port::outbox::Outbox;
use stores::types::guest::Guest;
use stores::types::observability::{Event, Instrument, Measurement, Span};
use stores::types::outbox::Line;

const SHORT_PAUSE: Duration = Duration::from_secs(5);
const HOUR: Duration = Duration::from_secs(3_600);

type Answer = Box<dyn FnMut(&[Event]) -> Result<(), ObservabilityError> + Send>;

struct Collector {
    received: Mutex<Vec<String>>,
    calls: Mutex<Vec<usize>>,
    counted: Mutex<Vec<f64>>,
    answer: Mutex<Answer>,
}

impl Observability for Collector {
    fn measure(&self, measurement: &Measurement) -> Result<(), ObservabilityError> {
        assert_eq!(
            (measurement.name, measurement.unit, measurement.instrument),
            ("outbox.events", "{event}", Instrument::UpDownCounter)
        );
        self.counted.lock().unwrap().push(measurement.value);

        Ok(())
    }

    fn trace(&self, _: &Span) -> Result<(), ObservabilityError> {
        Ok(())
    }

    fn send_events(&self, events: &[Event]) -> Result<(), ObservabilityError> {
        self.calls.lock().unwrap().push(events.len());
        (self.answer.lock().unwrap())(events)?;
        self.received.lock().unwrap().extend(events.iter().map(object_of));

        Ok(())
    }

    fn close(&self) -> Result<(), ObservabilityError> {
        Ok(())
    }
}

fn object_of(event: &Event) -> String {
    let held: serde_json::Value = serde_json::from_str(&event.text).unwrap();

    held["objectId"].as_str().unwrap_or_default().to_string()
}

fn unsent(is_refused: bool, retry_after: Duration, cause: &str) -> ObservabilityError {
    ObservabilityError::Events {
        is_refused,
        retry_after,
        source: cause.into(),
    }
}

fn accepts() -> Answer {
    Box::new(|_| Ok(()))
}

fn fails(retry_after: Duration) -> Answer {
    Box::new(move |_| Err(unsent(false, retry_after, "status 503")))
}

fn refuses(objects: &[String]) -> Answer {
    let objects = objects.to_vec();

    Box::new(move |events| match events.iter().any(|event| objects.contains(&object_of(event))) {
        true => Err(unsent(true, Duration::ZERO, "status 400")),
        false => Ok(()),
    })
}

struct Program {
    file: String,
    guests: GuestSqliteStore,
    other: rusqlite::Connection,
    collector: Arc<Collector>,
    controller: OutboxControllerImpl,
}

fn free_path(name: &str) -> String {
    let path = Path::new(env!("CARGO_TARGET_TMPDIR")).join(format!("outbox_{name}.db"));
    let _ = std::fs::remove_file(&path);

    path.display().to_string()
}

fn guests_at(path: &str, databases: &SqliteDatabases) -> GuestSqliteStore {
    let config = GuestSqliteStoreConfig {
        path: path.to_string(),
        create_missing_tables: false,
    };

    GuestSqliteStore::new(config, databases).unwrap()
}

fn start_program(name: &str) -> Program {
    let path = free_path(name);
    let databases = SqliteDatabases::default();
    let guests = guests_at(&path, &databases);
    let mut outboxes = OutboxInSqlite::all_of(&databases).unwrap();
    assert_eq!(outboxes.len(), 1);

    let outbox = outboxes.remove(0);
    let collector = Arc::new(Collector {
        received: Mutex::default(),
        calls: Mutex::default(),
        counted: Mutex::default(),
        answer: Mutex::new(accepts()),
    });

    Program {
        file: outbox.file(),
        guests,
        other: rusqlite::Connection::open(&path).unwrap(),
        controller: OutboxControllerImpl::new(OutboxControllerPorts {
            observability: collector.clone(),
            outbox: Arc::new(outbox),
        }),
        collector,
    }
}

impl Program {
    fn add(&self, names: &[&str]) {
        for name in names {
            self.guests
                .put(Guest {
                    id: name.to_string(),
                    name: name.to_string(),
                })
                .unwrap();
        }
    }

    fn add_at_once(&self, names: &[String]) {
        self.other
            .execute(
                "INSERT INTO outbox (id, event) SELECT value, json_object('time', '2026-12-31T11:00:00.000Z', 'objectId', value) FROM json_each(?1)",
                [serde_json::Value::from(names).to_string()],
            )
            .unwrap();
    }

    fn run(&self, statement: &str) {
        self.other.execute_batch(statement).unwrap();
    }

    fn count(&self, condition: &str) -> i64 {
        let statement = format!("SELECT count(*) FROM outbox WHERE {condition}");

        self.other.query_row(&statement, [], |row| row.get(0)).unwrap()
    }

    fn oldest(&self) -> String {
        self.other
            .query_row(
                "SELECT event ->> 'time' FROM outbox WHERE confirmedAt IS NULL ORDER BY position",
                [],
                |row| row.get(0),
            )
            .unwrap()
    }

    fn answers(&self, answer: Answer) {
        *self.collector.answer.lock().unwrap() = answer;
    }

    fn received(&self) -> Vec<String> {
        self.collector.received.lock().unwrap().clone()
    }

    fn calls(&self) -> Vec<usize> {
        self.collector.calls.lock().unwrap().clone()
    }

    #[track_caller]
    fn sends(&self, after: Duration, pause: Duration, lines: &[Line]) {
        let round = self.controller.send(start() + after);

        assert_eq!(round.pause, pause);
        assert_eq!(round.lines, lines);
    }

    fn failure(&self, waiting: usize, oldest: &str) -> Line {
        Line {
            is_error: true,
            text: format!(
                "the events of {:?} wait, because this failed: sending the events: status 503. {waiting} events wait, and the oldest one is from {oldest}. The program tries again and deletes no event before a confirmation",
                self.file
            ),
        }
    }

    fn refusal(&self, count: usize, object: &str) -> Line {
        let id: String = self
            .other
            .query_row("SELECT id FROM outbox WHERE event ->> 'objectId' = ?1", [object], |row| row.get(0))
            .unwrap();

        Line {
            is_error: true,
            text: format!(
                "{count} events of {:?} got refused, and the first one has the id {id:?}: sending the events: status 400. They stay in the table outbox, and the program sends them again within one hour and after each start",
                self.file
            ),
        }
    }

    fn works_again(&self, rest: &str) -> Line {
        Line {
            is_error: false,
            text: format!("sending the events of {:?} works again. {rest}", self.file),
        }
    }
}

fn start() -> SystemTime {
    UNIX_EPOCH + Duration::from_secs(1_798_718_400)
}

fn names(count: usize) -> Vec<String> {
    (0..count).map(|number| format!("guest-{number:04}")).collect()
}

#[test]
fn every_event_is_sent_once_in_its_order_and_stays_one_day() {
    let (program, wanted) = (start_program("order"), names(600));
    program.add_at_once(&wanted);

    program.sends(Duration::ZERO, Duration::ZERO, &[]);
    program.sends(Duration::ZERO, SHORT_PAUSE, &[]);
    program.sends(SHORT_PAUSE, SHORT_PAUSE, &[]);

    assert_eq!(program.received(), wanted);
    assert_eq!(program.calls(), [512, 88]);
    assert_eq!(program.count("confirmedAt IS NOT NULL"), 600);

    program.run("UPDATE outbox SET confirmedAt = strftime('%Y-%m-%dT%H:%M:%fZ', 'now', '-23 hours') WHERE position <= 300");
    program.run("UPDATE outbox SET confirmedAt = strftime('%Y-%m-%dT%H:%M:%fZ', 'now', '-25 hours') WHERE position <= 200");
    program.sends(2 * SHORT_PAUSE, SHORT_PAUSE, &[]);
    assert_eq!(program.count("true"), 400);
    assert_eq!(program.count("position <= 200"), 0);
}

#[test]
fn the_pauses_grow_during_a_failure_and_no_event_is_lost() {
    let program = start_program("pauses");
    program.add(&["ada", "bob"]);
    program.answers(fails(Duration::ZERO));
    let oldest = program.oldest();

    program.sends(Duration::ZERO, SHORT_PAUSE, &[program.failure(2, &oldest)]);

    for seconds in [10, 20, 40, 60, 60] {
        program.sends(Duration::ZERO, Duration::from_secs(seconds), &[]);
    }

    program.add(&["eve"]);
    let minute = Duration::from_secs(60);
    program.sends(HOUR, minute, &[program.failure(3, &oldest)]);
    program.sends(HOUR + minute, minute, &[]);
    assert!(program.received().is_empty());

    program.answers(accepts());
    program.sends(2 * HOUR, SHORT_PAUSE, &[program.works_again("No event waits.")]);
    program.sends(2 * HOUR, SHORT_PAUSE, &[]);
    assert_eq!(program.received(), ["ada", "bob", "eve"]);
    assert_eq!(*program.collector.counted.lock().unwrap(), [2.0, 1.0, -3.0]);

    program.add(&["kim"]);
    program.answers(fails(Duration::ZERO));
    program.sends(2 * HOUR, SHORT_PAUSE, &[program.failure(1, &program.oldest())]);
}

#[test]
fn the_program_waits_as_long_as_the_collector_wants_and_at_most_one_hour() {
    let long = Duration::from_secs(90);

    for (name, wanted, pause) in [
        ("short", Duration::from_secs(1), SHORT_PAUSE),
        ("long", long, long),
        ("too_long", 5 * HOUR, HOUR),
    ] {
        let program = start_program(name);
        program.add(&["ada"]);
        program.answers(fails(wanted));
        program.sends(Duration::ZERO, pause, &[program.failure(1, &program.oldest())]);
    }
}

#[test]
fn one_refused_event_stops_no_other_event() {
    let program = start_program("refused");
    program.add(&["ada", "bob", "eve"]);
    program.answers(refuses(&["bob".to_string()]));

    let refused = program.refusal(1, "bob");
    program.sends(Duration::ZERO, SHORT_PAUSE, std::slice::from_ref(&refused));
    assert_eq!(program.received(), ["ada", "eve"]);
    assert_eq!(program.calls(), [3, 1, 1, 1]);
    assert_eq!(program.count("confirmedAt IS NULL"), 1);

    program.add(&["kim"]);
    program.sends(HOUR - Duration::from_secs(1), SHORT_PAUSE, &[]);
    assert_eq!(program.received(), ["ada", "eve", "kim"]);

    program.sends(HOUR, SHORT_PAUSE, &[refused]);

    program.answers(accepts());
    program.sends(2 * HOUR, SHORT_PAUSE, &[]);
    assert_eq!(program.received(), ["ada", "eve", "kim", "bob"]);
    assert_eq!(program.count("confirmedAt IS NULL"), 0);
}

#[test]
fn a_later_refusal_postpones_no_earlier_one() {
    let minute = Duration::from_secs(60);
    let program = start_program("later");
    program.add(&["bob"]);
    program.answers(refuses(&["bob".to_string(), "eve".to_string()]));
    program.sends(Duration::ZERO, SHORT_PAUSE, &[program.refusal(1, "bob")]);

    program.add(&["eve"]);
    program.sends(50 * minute, SHORT_PAUSE, &[program.refusal(1, "eve")]);
    program.sends(59 * minute, SHORT_PAUSE, &[]);

    program.answers(accepts());
    program.sends(HOUR, SHORT_PAUSE, &[]);
    assert_eq!(program.received(), ["bob", "eve"]);
}

#[test]
fn a_collector_that_refuses_everything_gets_no_flood_of_calls() {
    let (program, everyone) = (start_program("flood"), names(600));
    program.add_at_once(&everyone);
    program.answers(refuses(&everyone));

    program.sends(Duration::ZERO, SHORT_PAUSE, &[program.refusal(512, &everyone[0])]);
    program.sends(SHORT_PAUSE, SHORT_PAUSE, &[program.refusal(88, &everyone[512])]);
    program.sends(2 * SHORT_PAUSE, SHORT_PAUSE, &[]);
    assert_eq!(program.calls().len(), 1 + 512 + 1 + 88);
    assert_eq!(program.count("confirmedAt IS NULL"), 600);
}

#[test]
fn a_failure_in_the_middle_of_single_events_keeps_the_confirmed_ones() {
    let program = start_program("middle");
    program.add_at_once(&["ada", "bob", "eve", "kim"].map(String::from));

    let (mut failing, mut refusing) = (fails(Duration::ZERO), refuses(&["bob".to_string()]));
    program.answers(Box::new(move |events| match events {
        [event] if object_of(event) == "eve" => failing(events),
        _ => refusing(events),
    }));

    let oldest = program.oldest();
    program.sends(
        Duration::ZERO,
        SHORT_PAUSE,
        &[program.refusal(1, "bob"), program.failure(3, &oldest)],
    );
    assert_eq!(program.received(), ["ada"]);

    program.answers(accepts());
    let rest = format!("1 events wait, and the oldest one is from {oldest}.");
    program.sends(SHORT_PAUSE, SHORT_PAUSE, &[program.works_again(&rest)]);
    assert_eq!(program.received(), ["ada", "eve", "kim"]);
}

#[test]
fn a_person_can_send_confirmed_events_a_second_time() {
    let program = start_program("again");
    program.add(&["ada", "bob"]);
    program.sends(Duration::ZERO, SHORT_PAUSE, &[]);
    program.run("UPDATE outbox SET confirmedAt = NULL WHERE event ->> 'objectId' = 'ada'");
    program.sends(SHORT_PAUSE, SHORT_PAUSE, &[]);
    assert_eq!(program.received(), ["ada", "bob", "ada"]);
}

#[test]
fn the_metric_of_a_program_without_events_is_zero() {
    let program = start_program("zero");
    program.sends(Duration::ZERO, SHORT_PAUSE, &[]);
    program.sends(SHORT_PAUSE, SHORT_PAUSE, &[]);
    assert_eq!(*program.collector.counted.lock().unwrap(), [0.0]);
}

#[test]
fn the_stop_names_the_number_of_events_that_wait() {
    let program = start_program("stop");
    assert!(program.controller.rest().is_empty());

    program.add(&["ada", "bob"]);
    let text = format!(
        "the program stops before it sent all events of {:?}. 2 events wait, and the oldest one is from {}. The next start sends them",
        program.file,
        program.oldest()
    );
    assert_eq!(program.controller.rest(), [Line { is_error: false, text }]);
}

#[test]
fn a_row_that_is_no_json_reaches_the_collector_as_a_text() {
    let program = start_program("broken");
    program.run("INSERT INTO outbox (id, event) VALUES ('broken', 'no \"json\"'), ('empty', '{ }')");

    let sent = Arc::new(Mutex::new(Vec::new()));
    let kept = sent.clone();
    program.answers(Box::new(move |events| {
        kept.lock().unwrap().extend(
            events
                .iter()
                .map(|event| (format!("{} {}", event.id, event.text), event.time)),
        );

        Ok(())
    }));
    program.sends(Duration::ZERO, SHORT_PAUSE, &[]);

    let wanted = [r#"broken "no \"json\"""#, "empty {}"].map(|text| (text.to_string(), UNIX_EPOCH));
    assert_eq!(*sent.lock().unwrap(), wanted);
}

#[test]
fn each_file_has_one_outbox_and_a_table_of_an_older_version_is_refused() {
    let (hotel, records) = (free_path("hotel"), free_path("records"));
    let databases = SqliteDatabases::default();
    guests_at(&hotel, &databases);
    guests_at(&hotel, &databases);
    OrderSqliteStore::new(
        OrderSqliteStoreConfig {
            path: records.clone(),
            create_missing_tables: false,
        },
        &databases,
    )
    .unwrap();
    SampleSqliteStore::new(
        SampleSqliteStoreConfig {
            path: records,
            create_missing_tables: false,
        },
        &databases,
    )
    .unwrap();
    assert_eq!(OutboxInSqlite::all_of(&databases).unwrap().len(), 2);

    rusqlite::Connection::open(&hotel)
        .unwrap()
        .execute_batch("DROP TABLE outbox; CREATE TABLE outbox (position INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL UNIQUE, event TEXT NOT NULL)")
        .unwrap();

    let refused = OutboxInSqlite::all_of(&databases).err().unwrap();
    let cause = std::error::Error::source(&refused).unwrap().to_string();
    assert!(refused.to_string().starts_with("preparing the table outbox of the sqlite file "), "{refused}");
    assert!(cause.contains("confirmedAt"), "{cause}");
}
