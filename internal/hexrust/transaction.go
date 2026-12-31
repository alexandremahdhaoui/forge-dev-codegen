// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package hexrust

import (
	"slices"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/storeddl"
)

const transactionModule = "transaction"

var databaseTypes = map[string]string{
	controllers.AdapterMemory: "MemoryDatabase",
	controllers.AdapterSqlite: "SqliteDatabases",
}

type databasePlan struct {
	Kind string
	Type string
}

func databasesOf(ports []portPlan) []databasePlan {
	databases := []databasePlan{}

	for _, kind := range sortedKeys(databaseTypes) {
		if slices.ContainsFunc(ports, func(port portPlan) bool {
			return slices.ContainsFunc(port.Candidates, func(c candidatePlan) bool { return c.Database == kind })
		}) {
			databases = append(databases, databasePlan{Kind: kind, Type: databaseTypes[kind]})
		}
	}

	return databases
}

func (p plan) Databases() []databasePlan { return databasesOf(p.Ports) }

func (c commandPlan) Databases() []databasePlan { return databasesOf(c.Ports) }

func (w *writer) isStore(port string) bool {
	return slices.ContainsFunc(w.spec.Stores, func(s controllers.Store) bool { return s.Name == port })
}

func (w *writer) addTransaction() error {
	if len(w.spec.Stores) == 0 {
		return nil
	}

	withEvents := w.domainsWithEvents()
	data := map[string]any{"Header": header, "Databases": viewsOf(storeddl.DatabasesOf(w.spec, withEvents)), "KeepsEvents": len(withEvents) > 0}

	if err := w.render(transactionTemplates, rustlayers.Port, transactionModule, transactionModule, data); err != nil {
		return err
	}

	for _, kind := range sortedKeys(databaseTypes) {
		if !slices.ContainsFunc(w.spec.Stores, func(s controllers.Store) bool { return slices.Contains(s.Adapters, kind) }) {
			continue
		}

		if err := w.render(transactionTemplates, rustlayers.Adapter, kind, kind, data); err != nil {
			return err
		}
	}

	return nil
}

var transactionTemplates = template.Must(template.New("transaction").Parse(`
{{- define "transaction" -}}
{{ .Header }}

use std::any::Any;
use std::sync::{Arc, Condvar, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

pub const LONGEST_WAIT: Duration = Duration::from_secs(5);

pub type Cause = Box<dyn std::error::Error + Send + Sync>;

type Event = Box<dyn FnOnce() -> Result<(), Cause> + Send>;

#[derive(Debug, thiserror::Error)]
#[error("database is locked")]
pub struct Busy;

#[derive(Debug, thiserror::Error)]
pub enum TransactionError {
    #[error("starting the transaction")]
    Begin(#[source] Cause),
    #[error("sqlite undid the whole transaction after an earlier error")]
    Ended,
    #[error("committing the transaction")]
    Commit(#[source] Cause),
    #[error("sending an event after the commit")]
    Event(#[source] Cause),
}

pub trait Transactional<Store: ?Sized>: Send + Sync {
    fn in_transaction(&self, transaction: &Arc<Transaction>) -> Arc<Store>;
}

pub trait Part: Any + Send {
    fn commit(&mut self) -> Result<(), Cause>;

    fn commit_can_fail(&self) -> bool {
        true
    }
}

#[derive(Default)]
pub struct Transaction {
    parts: Mutex<Vec<(usize, Box<dyn Part>)>>,
    events: Mutex<Vec<Event>>,
    only_reads: bool,
    is_preview: bool,
    action: Option<&'static str>,
    user_id: Option<String>,
}

impl Transaction {
    pub fn preview() -> Self {
        Self {
            is_preview: true,
            ..Self::default()
        }
    }

    pub fn by(self, action: &'static str, user_id: Option<&str>) -> Self {
        Self {
            action: Some(action),
            user_id: user_id.map(str::to_string),
            ..self
        }
    }

    pub fn action(&self) -> Option<&'static str> {
        self.action
    }

    pub fn user_id(&self) -> Option<&str> {
        self.user_id.as_deref()
    }

    pub fn read_only() -> Self {
        Self {
            only_reads: true,
            ..Self::default()
        }
    }

    pub fn only_reads(&self) -> bool {
        self.only_reads
    }

    pub fn run<T, E: From<TransactionError>>(
        open: Option<&Transaction>,
        work: impl FnOnce(&Transaction) -> Result<T, E>,
    ) -> Result<T, E> {
        if let Some(open) = open {
            return work(open);
        }

        let own = Transaction::default();
        let answer = work(&own);

        own.end(answer)
    }

    pub fn with<P: Part, T, E: From<TransactionError>>(
        &self,
        database: usize,
        begin: impl FnOnce() -> Result<P, Cause>,
        work: impl FnOnce(&mut P) -> Result<T, E>,
    ) -> Result<T, E> {
        let mut parts = locked(&self.parts);

        let begun = parts
            .iter_mut()
            .filter(|(of, _)| *of == database)
            .find_map(|(_, part)| (&mut **part as &mut dyn Any).downcast_mut::<P>());

        if let Some(part) = begun {
            return work(part);
        }

        let mut part = begin().map_err(TransactionError::Begin)?;
        let answer = work(&mut part);
        parts.push((database, Box::new(part)));

        answer
    }

    pub fn after_commit(&self, event: impl FnOnce() -> Result<(), Cause> + Send + 'static) {
        locked(&self.events).push(Box::new(event));
    }

    pub fn end<T, E: From<TransactionError>>(&self, answer: Result<T, E>) -> Result<T, E> {
        let mut parts = std::mem::take(&mut *locked(&self.parts));
        let events = std::mem::take(&mut *locked(&self.events));
        let answer = answer?;

        if self.is_preview {
            return Ok(answer);
        }

        parts.sort_by_key(|(_, part)| !part.commit_can_fail());

        for (_, part) in &mut parts {
            part.commit().map_err(TransactionError::Commit)?;
        }

        let failed: Vec<Cause> = events.into_iter().filter_map(|event| event().err()).collect();
        drop(parts);

        match failed.into_iter().next() {
            Some(cause) => Err(TransactionError::Event(cause).into()),
            None => Ok(answer),
        }
    }
}

#[derive(Default)]
pub struct Lock {
    is_held: Mutex<bool>,
    released: Condvar,
}

pub struct Held(Arc<Lock>);

impl Lock {
    pub fn hold(self: &Arc<Self>) -> Result<Held, Cause> {
        let (mut is_held, _) = self
            .released
            .wait_timeout_while(locked(&self.is_held), LONGEST_WAIT, |is_held| *is_held)
            .unwrap_or_else(PoisonError::into_inner);

        if *is_held {
            return Err(Busy.into());
        }

        *is_held = true;

        Ok(Held(self.clone()))
    }
}

impl Drop for Held {
    fn drop(&mut self) {
        *locked(&self.0.is_held) = false;
        self.0.released.notify_one();
    }
}

pub fn locked<T>(value: &Mutex<T>) -> MutexGuard<'_, T> {
    value.lock().unwrap_or_else(PoisonError::into_inner)
}
{{ end -}}

{{- define "memory" -}}
{{ .Header }}

use std::sync::Arc;

use crate::port::transaction::{Cause, Held, Lock, Part, Transaction, TransactionError};

#[derive(Clone, Default)]
pub struct MemoryDatabase(Arc<Lock>);

pub struct MemoryChanges {
    undo: Vec<Box<dyn FnOnce() + Send>>,
    _held: Held,
}

impl MemoryDatabase {
    pub fn run<T, E: From<TransactionError>>(
        &self,
        open: Option<&Transaction>,
        work: impl FnOnce(&Transaction, &mut MemoryChanges) -> Result<T, E>,
    ) -> Result<T, E> {
        let begin = || {
            Ok(MemoryChanges {
                undo: Vec::new(),
                _held: self.0.hold()?,
            })
        };

        Transaction::run(open, |transaction| {
            transaction.with(Arc::as_ptr(&self.0) as usize, begin, |changes| work(transaction, changes))
        })
    }
}

impl MemoryChanges {
    pub fn undo_with(&mut self, undo: impl FnOnce() + Send + 'static) {
        self.undo.push(Box::new(undo));
    }
}

impl Part for MemoryChanges {
    fn commit(&mut self) -> Result<(), Cause> {
        self.undo.clear();

        Ok(())
    }

    fn commit_can_fail(&self) -> bool {
        false
    }
}

impl Drop for MemoryChanges {
    fn drop(&mut self) {
        for undo in self.undo.drain(..).rev() {
            undo();
        }
    }
}
{{ end -}}

{{- define "sqlite" -}}
{{ .Header }}

use std::collections::HashMap;
use std::io::Read;
use std::path::PathBuf;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use rusqlite::{Connection, OpenFlags};

use crate::port::transaction::{locked, Busy, Cause, Held, Lock, Part, Transaction, TransactionError, LONGEST_WAIT};

const IN_MEMORY: &str = ":memory:";
const TIME_BETWEEN_TRIES: Duration = Duration::from_millis(1);
const TIME_FOR_OTHERS: Duration = TIME_BETWEEN_TRIES.saturating_mul(2);
const START_OF_A_DATABASE: &[u8] = b"SQLite format 3\0";
const START_READING: &str = "BEGIN; SELECT 1 FROM sqlite_schema;";
const START_WRITING: &str = "BEGIN IMMEDIATE";
const KIND_OF_A_NAME: &str =
    "SELECT coalesce((SELECT type FROM sqlite_schema WHERE type IN ('table', 'view') AND name = ?1 COLLATE NOCASE), '')";

pub struct Domain {
    tables: &'static [&'static str],
    schema: &'static str,
    flag_that_creates_the_tables: &'static str,
}
{{ range .Databases }}
pub const {{ .Constant }}: Domain = Domain {
    tables: &[{{ range .Tables }}"{{ . }}", {{ end }}],
    schema: r#"{{ .Schema }}"#,
    flag_that_creates_the_tables: "{{ .FlagThatCreatesTheTables }}",
};
{{ end }}
#[derive(Debug, thiserror::Error)]
pub enum SqliteDatabaseError {
    #[error("opening sqlite {path:?}")]
    Open {
        path: String,
        #[source]
        source: rusqlite::Error,
    },
    #[error("keeping the sqlite file {path:?} private to its owner")]
    Mode {
        path: String,
        #[source]
        source: std::io::Error,
    },
    #[error(
        "the sqlite file {path:?} is not empty and lacks these tables of the program: {tables}. \
         Check the path of the file. If the file is the right one, \
         start the program once with {flag}, and the program creates the tables without rows"
    )]
    MissingTables {
        path: String,
        tables: String,
        flag: &'static str,
    },
    #[error(
        "the sqlite file {path:?} holds a view in place of these tables of the program: {tables}. \
         Check the path of the file, or remove the view"
    )]
    Views { path: String, tables: String },
}

#[derive(Default)]
pub struct SqliteDatabases(Mutex<HashMap<PathBuf, SqliteDatabase>>);

#[derive(Clone)]
pub struct SqliteDatabase(Arc<Shared>);

struct Shared {
    lock: Arc<Lock>,
    connection: Mutex<Connection>,
    is_new: bool,
    last_commit: Mutex<Instant>,
}

struct Contents {
    is_new: bool,
    missing_tables: Vec<&'static str>,
    views: Vec<&'static str>,
}

struct Begun {
    shared: Arc<Shared>,
    _held: Held,
}

impl SqliteDatabases {
    pub fn open(
        &self,
        path: &str,
        domain: &Domain,
        creates_missing_tables: bool,
    ) -> Result<SqliteDatabase, SqliteDatabaseError> {
        let opening = |source| SqliteDatabaseError::Open {
            path: path.to_string(),
            source,
        };
        let mut databases = locked(&self.0);
        let known = place_of(path).ok().and_then(|file| databases.get(&file).cloned());

        let contents = match &known {
            Some(database) => database.contents(domain),
            None => contents_before_the_start(path, domain),
        }
        .map_err(opening)?;

        if !contents.views.is_empty() {
            return Err(SqliteDatabaseError::Views {
                path: path.to_string(),
                tables: quoted(&contents.views),
            });
        }

        if !contents.is_new && !contents.missing_tables.is_empty() && !creates_missing_tables {
            return Err(SqliteDatabaseError::MissingTables {
                path: path.to_string(),
                tables: quoted(&contents.missing_tables),
                flag: domain.flag_that_creates_the_tables,
            });
        }

        let database = match known {
            Some(database) => database,
            None => {
                let file = private_file(path).map_err(|source| SqliteDatabaseError::Mode {
                    path: path.to_string(),
                    source,
                })?;
                let database = SqliteDatabase(Arc::new(Shared {
                    lock: Arc::default(),
                    connection: Mutex::new(overwriting_connection(path).map_err(opening)?),
                    is_new: contents.is_new,
                    last_commit: Mutex::new(Instant::now()),
                }));
                databases.insert(file, database.clone());

                database
            }
        };

        if !contents.missing_tables.is_empty() {
            locked(&database.0.connection)
                .execute_batch(&format!("{START_WRITING};\n{}\nCOMMIT;", domain.schema))
                .map_err(opening)?;
        }

        if !contents.is_new {
            for table in contents.missing_tables {
                eprintln!("{}", crate::types::logs::info(format_args!("created the table {table:?} in the sqlite file {path:?}, because the file existed without this table")));
            }
        }

        Ok(database)
    }
{{- if .KeepsEvents }}

    pub fn files(&self) -> Vec<(String, SqliteDatabase)> {
        let mut files: Vec<_> = locked(&self.0)
            .iter()
            .map(|(file, database)| (file.display().to_string(), database.clone()))
            .collect();
        files.sort_by(|one, other| one.0.cmp(&other.0));

        files
    }
{{- end }}
}

fn quoted(tables: &[&str]) -> String {
    tables
        .iter()
        .map(|table| format!("{table:?}"))
        .collect::<Vec<_>>()
        .join(", ")
}

fn contents_before_the_start(path: &str, domain: &Domain) -> rusqlite::Result<Contents> {
    let is_a_file = path != IN_MEMORY && std::fs::metadata(path).is_ok_and(|held| held.is_file());

    if !is_a_file || !holds_a_database(path).unwrap_or(false) {
        return Ok(Contents {
            is_new: true,
            missing_tables: domain.tables.to_vec(),
            views: Vec::new(),
        });
    }

    let look = |flags| contents_of(&waiting(Connection::open_with_flags(path, flags)?)?, domain);

    look(OpenFlags::SQLITE_OPEN_READ_ONLY).or_else(|_| look(OpenFlags::SQLITE_OPEN_READ_WRITE))
}

fn contents_of(connection: &Connection, domain: &Domain) -> rusqlite::Result<Contents> {
    let is_new = connection.query_row("SELECT NOT EXISTS (SELECT 1 FROM sqlite_schema)", [], |row| row.get(0))?;
    let mut statement = connection.prepare(KIND_OF_A_NAME)?;
    let mut missing_tables = Vec::new();
    let mut views = Vec::new();

    for table in domain.tables {
        match statement.query_row([table], |row| row.get::<_, String>(0))?.as_str() {
            "table" => {}
            "view" => views.push(*table),
            _ => missing_tables.push(*table),
        }
    }

    Ok(Contents {
        is_new,
        missing_tables,
        views,
    })
}

fn holds_a_database(path: &str) -> std::io::Result<bool> {
    let mut start = Vec::new();
    std::fs::File::open(path)?
        .take(START_OF_A_DATABASE.len() as u64)
        .read_to_end(&mut start)?;

    Ok(start == START_OF_A_DATABASE)
}

fn waiting(mut connection: Connection) -> rusqlite::Result<Connection> {
    let mut start = Instant::now();

    connection.busy_handler(Some(move |tries| {
        if tries == 0 {
            start = Instant::now();
        }

        std::thread::sleep(TIME_BETWEEN_TRIES);

        start.elapsed() < LONGEST_WAIT
    }))?;

    Ok(connection)
}

fn overwriting_connection(path: &str) -> rusqlite::Result<Connection> {
    let connection = waiting(Connection::open(path)?)?;
    connection.execute_batch("PRAGMA secure_delete = ON; PRAGMA synchronous = EXTRA")?;

    let journal_mode = |statement| connection.query_row(statement, [], |row| row.get::<_, String>(0));

    if journal_mode("PRAGMA journal_mode")? == "wal" {
        match journal_mode("PRAGMA journal_mode = DELETE") {
            Ok(_) => eprintln!("{}", crate::types::logs::info(format_args!("switched the sqlite file {path:?} from the journal mode WAL to DELETE, because WAL keeps deleted text in the file {:?}", format!("{path}-wal")))),
            Err(error) if error.sqlite_error_code() == Some(rusqlite::ErrorCode::DatabaseBusy) => eprintln!("{}", crate::types::logs::warn(format_args!("the sqlite file {path:?} stays in the journal mode WAL, because another program has it open. Deleted text can stay in the file {:?}", format!("{path}-wal")))),
            Err(error) => return Err(error),
        }
    }

    Ok(connection)
}

impl SqliteDatabase {
    fn contents(&self, domain: &Domain) -> rusqlite::Result<Contents> {
        let contents = contents_of(&locked(&self.0.connection), domain)?;

        Ok(Contents {
            is_new: self.0.is_new,
            ..contents
        })
    }

    pub fn create(&self, schema: &str) -> Result<(), Cause> {
        let _held = self.0.lock.hold()?;

        Ok(locked(&self.0.connection).execute_batch(schema)?)
    }

    pub fn run<T, E: From<TransactionError>>(
        &self,
        open: Option<&Transaction>,
        work: impl FnOnce(&Transaction, &mut Connection) -> Result<T, E>,
    ) -> Result<T, E> {
        Transaction::run(open, |transaction| {
            let begin = || {
                let begun = Begun {
                    shared: self.0.clone(),
                    _held: self.0.lock.hold()?,
                };
                let start = if transaction.only_reads() {
                    START_READING
                } else {
                    std::thread::sleep(TIME_FOR_OTHERS.saturating_sub(locked(&self.0.last_commit).elapsed()));

                    START_WRITING
                };
                locked(&self.0.connection).execute_batch(start).map_err(cause_of)?;

                Ok(begun)
            };

            transaction.with(Arc::as_ptr(&self.0) as usize, begin, |begun: &mut Begun| {
                let mut connection = locked(&begun.shared.connection);

                if connection.is_autocommit() {
                    return Err(TransactionError::Ended.into());
                }

                work(transaction, &mut connection)
            })
        })
    }
}

impl Part for Begun {
    fn commit(&mut self) -> Result<(), Cause> {
        let answer = locked(&self.shared.connection).execute_batch("COMMIT").map_err(cause_of);
        *locked(&self.shared.last_commit) = Instant::now();

        answer
    }
}

fn cause_of(error: rusqlite::Error) -> Cause {
    match error.sqlite_error_code() {
        Some(rusqlite::ErrorCode::DatabaseBusy) => Busy.into(),
        _ => error.into(),
    }
}

impl Drop for Begun {
    fn drop(&mut self) {
        let connection = locked(&self.shared.connection);

        if !connection.is_autocommit() {
            let _ = connection.execute_batch("ROLLBACK");
        }
    }
}

fn place_of(path: &str) -> std::io::Result<PathBuf> {
    match path {
        IN_MEMORY => Ok(PathBuf::from(path)),
        _ => std::fs::canonicalize(path),
    }
}

fn private_file(path: &str) -> std::io::Result<PathBuf> {
    if path == IN_MEMORY {
        return place_of(path);
    }

    if path.starts_with("file:") {
        return Err(std::io::Error::new(
            std::io::ErrorKind::InvalidInput,
            "the path is a URI, write the plain path of the file",
        ));
    }

    let mut new_file = std::fs::OpenOptions::new();
    new_file.write(true).create_new(true);

    #[cfg(unix)]
    {
        std::os::unix::fs::OpenOptionsExt::mode(&mut new_file, 0o600);
    }

    if let Err(error) = new_file.open(path) {
        if error.kind() != std::io::ErrorKind::AlreadyExists {
            return Err(error);
        }
    }

    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;

        const PRIVATE: u32 = 0o600;

        for suffix in ["", "-journal", "-wal", "-shm"] {
            let place = format!("{path}{suffix}");
            let refusal = |cause: &str| {
                let message = format!("{place:?} keeps its mode, because {cause}");

                Err(std::io::Error::new(std::io::ErrorKind::InvalidInput, message))
            };

            let corrected = std::fs::metadata(&place).and_then(|held| {
                if !held.is_file() {
                    return refusal("it is no regular file");
                }

                if held.permissions().mode() & 0o777 == PRIVATE {
                    return Ok(());
                }

                if suffix.is_empty() && held.len() > 0 && !holds_a_database(&place)? {
                    return refusal("it is no SQLite database");
                }

                std::fs::set_permissions(&place, std::fs::Permissions::from_mode(PRIVATE))
            });

            match corrected {
                Err(error) if suffix.is_empty() || error.kind() != std::io::ErrorKind::NotFound => return Err(error),
                _ => {}
            }
        }
    }

    place_of(path)
}
{{ end -}}
`))
