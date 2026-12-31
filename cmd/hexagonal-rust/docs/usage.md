# hexagonal-rust

hexagonal-rust is a forge-dev generator for the root of one Rust program. A
program has controllers, and a controller is the business logic that a person
writes. The generator reads `controllers.yaml`, the list of cells and the wiring
document. A cell is one directory that one generator fills.

```yaml
name: hello
kind: hexagonal
language: rust
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/hexagonal-rust
configGenerator:
  engine: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/configgen-gen
  outputDir: src/config
layout:
  cells:
    - driver/rest
    - driver/grpc
    - adapter/identity_client
wiring:
  specPath: ./wiring.yaml
```

`layout.cells` lists directories below `src`. A driver is a cell in
`src/driver`, and a client of another program is a cell in `src/adapter`. Each
cell has its own `forge-dev.yaml` and its own generator. A driver written by hand
is a directory in `src/driver` with a `mod.rs` and without a `forge-dev.yaml`.

## Directories of a program

| Path | Holds | Written by |
|---|---|---|
| `controllers.yaml` | types, stores, controllers, errors and the login | a person |
| `src/controller/<name>_controller.rs` | the methods of one controller | a person |
| `src/util/<name>.rs` | functions without input and output | a person |
| `src/types` | one file for each type | hexagonal-rust |
| `src/port` | one trait for each port | hexagonal-rust |
| `src/adapter` | the stores, the ports of a kind and the login | hexagonal-rust |
| `src/controller/zz_generated_*` | the trait, the struct and the ports of each controller | hexagonal-rust |
| `src/adapter/<name>` | one client | the generator of the client |
| `src/adapter/<port>_<adapter>` | one adapter with concrete functions | hexagonal-rust writes `mod.rs`, a person writes the struct and one file for each function |
| `src/driver/<name>` | one server or the command line | the generator of the driver |
| `src/driver/health` | the health checks of a program that listens on an address | hexagonal-rust |

An adapter port goes into a controller. A controller goes into a driver. Every
layer may use the types. A file in `src/util` uses no layer.

## Declarations in controllers.yaml

No key of `controllers.yaml` names a protocol. A program with REST, gRPC and a
command line has one `controllers.yaml`, and each driver converts its own
messages into the types of this file.

```yaml
settings:
  noteDir:
    type: string
    format: directory
    default: "{homeDir}/notes"
    description: Directory of the notes
types:
  AcceptRequest:
    id: string
  Chat:
    id: string
    reference: string
    openedAt:
      type: string
      format: date-time
    mood: Mood
    topic:
      optional: string
    labels:
      map:
        list: string
  ChatEvent:
    id: string
  Mood:
    enum:
      - calm
      - loud
  Note:
    title: string
    text: string
stores:
  ChatStore:
    storage: friends
    row: Chat
    key: id
    lookups:
      - by:
          - reference
        answers: one
      - by: []
        answers: page
    order: openedAt
    publishes:
      event: ChatEvent
      key: id
      adapters:
        - memory
    adapters:
      - sqlite
      - memory
controllers:
  Friend:
    ports:
      - ChatStore
      - ChatEventSubscribe
      - IdentityClient
    methods:
      accept:
        subject: true
        input: AcceptRequest
        answer: Chat
      list:
        answer:
          list: Chat
      watch:
        input: AcceptRequest
        stream: ChatEvent
  Note:
    ports:
      - kind: writeFile
        spec:
          directory: noteDir
    methods:
      write:
        input: Note
        changes: true
errors:
  chatIsUnknown:
    httpStatus: 404
    message: no chat has the reference "{reference}"
login:
  adapters:
    - client
    - secret
  spec:
    client:
      port: IdentityClient
      rpc: VerifyTicket
      request:
        token: token
      reply:
        id: account_id
```

### Settings and types

A setting is a value that the user of the program chooses. The configuration
holds one key for each setting, and a port of a kind names the setting that it
reads. A setting that nothing uses is refused.

Every program reads a config file, also a server without commands. The default
path is `{homeDir}/.config/NAME/config.yaml`, and NAME is the value of `binary`.
The user chooses another file with `--config-file` or with the variable
`NAME_CONFIG_FILE`, and `envPrefix` in the wiring replaces `NAME` in the variable.
A missing file at the default path is accepted. A missing file that the user
names is refused. One line below `settings` chooses another default
path, and the line has no other key than `default`:

```yaml
settings:
  configFile:
    default: "{homeDir}/.social.yaml"
```

The generator adds the setting `homeDir` when a default names `{homeDir}`, and
refuses a line that declares the same setting again. `Cargo.toml` needs `serde` with the feature `derive`
and `serde-saphyr`, and a crate that misses one of them is refused.

A field is `string`, `integer`, `number`, `boolean`, `bytes` or the name of a
type. The keys `list`, `map` and `optional` wrap a field. A field that can be
absent and can be null has `optional` twice. A secret of a store has the two keys
`type: string` and `x-secret: true`. The field for the order of a store has the
two keys `type: string` and `format: date-time`. A field with data about a person
has the two keys `type` and `personalData: true`. A type with `enum` is a list of
values.

### Stores

A store keeps rows of one type under a key. `lookups` lists the other fields
that a controller reads by, and a lookup answers `one` row or a `page` of rows. A
lookup by no field is a page over every row. `order` sorts a page by one field.
A store never keeps a field with `x-secret`. The store keeps the SHA-256 digest
of the field, which needs the crate `aws-lc-rs`.

`storage` names the domain of the store. A domain is a group of stores that live
in one database, and the section Storage of a domain describes it.

`publishes` sends an event for each `put` to every subscriber of the key. The
port of the subscriber is the name of the event and the word `Subscribe`. The feed
keeps every event in memory until the subscriber reads it, without a limit.

The adapter carries the name of the store. The store `ChatStore` has the
adapters `chat_sqlite` and `chat_memory`.

The port has these methods:

| Method | Answer |
|---|---|
| `put` | writes a row under its key, or replaces the row with the same key |
| `get` | the row with the key, or nothing |
| `delete` | removes the row, and `Missing` when no row has the key |
| `get_by_reference` | one method for each lookup that answers `one` |
| `page_by_reference` | one method for each lookup that answers `page` |
| `page_all` | the method of the lookup by no field |

A lookup by two fields such as `[alias, tag]` gives `get_by_alias_and_tag` with
one argument for each field. A lookup that answers `one` allows one row for its
values. A `put` with the values of another row answers `Duplicate`, and a `put`
with the same key replaces its own row.

A field in `by` is a required string or a field whose type has `enum`:

```yaml
types:
  Stay:
    id: string
    state: StayState
  StayState:
    enum:
      - booked
      - ended
stores:
  StayStore:
    storage: hotel
    row: Stay
    key: id
    lookups:
      - by:
          - state
        answers: page
    adapters:
      - sqlite
      - memory
```

The method then takes the type and no string, such as
`page_by_state(StayState::Booked, None, None)`. The sqlite adapter reads such a
lookup through an index.

A page starts after a cursor. Without `order` the page is sorted by the key and
the cursor is the last key that the caller read. With `order` the cursor is a
`ChatCursor` with the value of the order and the key, and
`ChatCursor::from(&row)` builds the cursor. The key sorts two rows with the same
value. The field of `order` is a required string. With `format: date-time` both
adapters accept only `YYYY-MM-DDTHH:MM:SS.mmmZ` in UTC, because this form sorts
by time.

### Storage of a domain

The user of the program chooses the storage once for each domain, and the choice
counts for every store of the domain. All stores of a domain therefore have the same
`adapters`. `wiring.yaml` names the default for each domain whose stores have two
adapters:

```yaml
binary: hotel
storage:
  hotel:
    default: sqlite
```

The program has four settings for the domain `hotel`:

| Setting | Default | Effect |
|---|---|---|
| `--hotel-storage` | the default in `wiring.yaml` | `sqlite` or `memory` for every store of the domain |
| `--hotel-storage-sqlite-path` | none | the file with all tables of the domain |
| `--hotel-storage-sqlite-create-missing-tables` | false | allows this start to create the tables that a file with other tables lacks |
| `--hotel-storage-memory-capacity` | 100 | the most rows of each table in memory. A new row above this number answers `Full` |

```sh
hotel serve --hotel-storage sqlite --hotel-storage-sqlite-path hotel.db
hotel serve --hotel-storage memory
```

The storage `sqlite` without a path stops the start with an error that names the
setting. The storage `memory` loses every row when the program ends.

The program creates the tables and the indexes of the domain in a new file and in a file
without any table. The program refuses to start with a file that holds other
tables and lacks a table of the domain:

```text
the sqlite file "hotel.db" is not empty and lacks these tables of the program: "stay", "outbox". Check the path of the file. If the file is the right one, start the program once with --hotel-storage-sqlite-create-missing-tables, and the program creates the tables without rows
```

The missing rows can be in another file, and a hotel without its stays would show a
guest a bill of 0. The refused start changes no table and no row of the file. The right
file lacks a table for one of three usual reasons:

- A new version of your program has a new table.
- Two domains of your program share the file. A start creates only the tables of the
  domains that its command uses.
- A second program shares the file.

In each of these cases, start the program once with the setting:

```sh
hotel serve --hotel-storage-sqlite-path hotel.db --hotel-storage-sqlite-create-missing-tables
```

The program then creates the missing tables without rows and writes one line to stderr
for each new table:

```text
created the table "stay" in the sqlite file "hotel.db", because the file existed without this table
```

A file with a view in place of a table of the domain is always refused, because SQLite
does not create a table when a view has the same name. The message names each such
table.

A file that already holds two rows with the values of one `one` lookup is refused at
the start, and the message names the store and the index. The generated program changes
no row on its own. A test starts with rows through testenv-sqlite.

Give each domain its own file. Several domains and several programs can write to the
same sqlite file, but then the first start of the second one needs the setting.

A domain has the table `outbox` exactly when a server of the same program uses the
domain, because only a server sends events. Each `put`, `update` and `delete` of the
sqlite adapter then adds one event to this table in the same transaction, also when a
command makes the change. The changes of every other domain give no event. The event
says which fields changed and never holds a value of a field, except the key of the
row:

```json
{"time":"2026-12-25T18:00:00.101Z","object":"Ticket","objectId":"ticket-1","change":"updated","changedFields":["accountId"],"action":"Ticket.move","userId":"0c6d2f4e-1f43-4a57-9a43-5d4f0a1b2c3d"}
```

`action` is the method of the controller that made the change. `userId` is the `id`
of the `Subject`, and only a method with `subject: true` has one. An event has no
`action` when code outside of a controller method calls the store.

`objectId` is the key of the row in plain text. Use a UUID as the key when a row
belongs to a person, and never a name or an email address. The generator refuses a
key with `personalData: true`. A key without this mark is not checked.

`change` is `created`, `updated` or `deleted`. A write that changes no field adds
no event.

The table `outbox` has the columns `position`, `id`, `event` and `confirmedAt`.
`position` is a number that grows with each event of the file, and no number comes a
second time after an event was deleted. Two events of one method can have the same
`time`, so `position` gives their order. `confirmedAt` is empty until the server sent
the event and got a confirmation.

#### How the server sends the events

A program with a server sends each event of its sqlite files through the port
`Observability`. A person writes no code and no setting for this:

| Adapter of `Observability` | Where the events go | What confirms an event |
|---|---|---|
| `observability_directory` | one JSON line for each event in the file `events.jsonl`, next to `metrics.jsonl` | the line is on the disk |
| `observability_collector` | log records of OpenTelemetry in JSON to the path `/v1/logs` of the collector | the collector answers with the status 200, the content type `application/json` and a JSON object that names no refused event |

One line of `events.jsonl`:

```json
{"id":"0b9f2d0e-6a55-4c0e-9f59-6f3c1d1f7a10","position":7,"service":"hotel","version":"1.4.0","kind":"audit","event":{"time":"2026-12-31T09:15:02.114Z","object":"Stay","objectId":"0f8fad5b-d9cb-469f-a165-70867728950e","change":"updated","changedFields":["room"],"action":"Stay.move"}}
```

A log record has the `eventName` `audit`, the JSON text of the event as its `body`, and
the attributes `log.record.uid` with the id and `position` with the number.

The server looks for new events every 5 seconds and sends at most 512 events in one
call. The server sends the last events when it stops, and waits at most 5 seconds for
them.

| What happens | What the server does |
|---|---|
| the collector is down, slow or answers with another status | the events wait in the table. The pauses grow from 5 seconds to one minute, and a `Retry-After` of the collector counts up to one hour |
| the address belongs to another server | the events wait, because the answer is not the one of a collector |
| the collector refuses the events with the status 400, 413 or 422, or names refused events in its answer | the server sends the events of this call one by one. The refused events stay in the table, and the server sends them again within one hour and after each start |
| the server or the collector dies | the next start sends every event without a confirmation |

Count each `id` once when you read the events. The same event can stand several times in
`events.jsonl` and in the files of the collector, because the server sends an event again
when the answer got lost. The `id` stays the same each time.

The log has one line when the sending fails, one line for each hour of the failure and
one line when the sending works again. The metric `outbox.events` is the number of
events that wait in all files of the server. The last value of a server that stops can be
older than the real number, because the last metrics leave together with the last events.

The server deletes an event 24 hours after its confirmation, and never deletes an event
without a confirmation. Send all events of the last hours again when the collector lost
its data within these 24 hours:

```sh
sqlite3 hotel.db "UPDATE outbox SET confirmedAt = NULL WHERE confirmedAt > '2026-12-31T06:00:00.000Z'"
```

Check once that the events arrive after you change the address of the collector. The
server cannot recognize a wrong server that answers each call with a JSON object.

The collector can lose events after its confirmation, so write its settings yourself.
These settings start the program `otelcol-contrib` 0.167.0 and keep the events. The
server then needs the address `http://127.0.0.1:4318`:

```yaml
extensions:
  file_storage:
    directory: /var/lib/observability/queue
    create_directory: true
    fsync: true
receivers:
  otlp:
    protocols:
      http:
        endpoint: 127.0.0.1:4318
exporters:
  file/lake:
    path: /var/lib/observability/events/events.jsonl
    create_directory: true
    rotation:
      max_megabytes: 100
      max_backups: 1000
  otlp_http/fast-store:
    endpoint: http://fast-store.observability:4000/v1/otlp
    sending_queue:
      storage: file_storage
    retry_on_failure:
      max_elapsed_time: 0s
service:
  extensions:
    - file_storage
  pipelines:
    logs:
      receivers:
        - otlp
      exporters:
        - file/lake
        - otlp_http/fast-store
    metrics:
      receivers:
        - otlp
      exporters:
        - otlp_http/fast-store
    traces:
      receivers:
        - otlp
      exporters:
        - otlp_http/fast-store
```

The server sends its metrics and traces to the same address. The collector answers them
with the status 404 without the last two pipelines, and the server then logs lost data.

| Setting of the collector | What happens without it |
|---|---|
| `rotation` | the exporter `file` empties its file at each start |
| `max_backups` | the exporter `file` keeps 100 old files and deletes the others. Move the old files away before their number reaches the limit |
| `storage` with `fsync: true` | the queue lives in memory, so its events are gone when the collector dies |
| `max_elapsed_time: 0s` | the collector drops the events of a server that is down for more than 5 minutes |
| `file_storage` below `service.extensions` | the collector does not start |
| no processor `batch` in the pipeline of the logs | the processor `batch` confirms events that it only holds in memory |

The queue of the second store holds 1000 calls by default, and the key `queue_size` of
`sending_queue` changes the number. The collector answers 503 when the queue is full, for
example while the second store is down for a long time. No event gets lost, but the server
sends the same events again and again, so the table `outbox` and the files of
`file/lake` grow until the second store is back.

A file of an older version has no table `outbox`, so the first start needs the setting
`create-missing-tables`. The file keeps its table `audit` with the complete old rows.
An operator deletes that table once by hand. Stop every program that uses the file
before, also a program of the older version:

```sh
sqlite3 hotel.db "PRAGMA secure_delete = ON; DROP TABLE audit; VACUUM;"
```

Delete the old table `audit` before a new version of the program gets a store with the
name `AuditStore`. The program would otherwise use the old table for this store, and
every write would fail.

Only the user who runs the program can read a sqlite file. The adapter creates
the file with the mode 0600. The adapter also gives this mode to an existing file
and to the files with the endings `-journal`, `-wal` and `-shm` at each start. A
file that belongs to another user and has another mode stops the start with a
message that names the file. A directory and a file that is no SQLite database
keep their mode, and the adapter refuses them by name. On Windows the adapter
changes no permission, and the directory decides who can read the file. The path is
a plain path or `:memory:`, and a URI that starts with `file:` is refused.

An older program had one path for each store, such as `--stay-sqlite-path`. When all
stores of a domain already use the same file, give this file as the path of the
domain. When each store has its own file, start the new program once with the path of
a new file, stop the program, and copy the rows of each old file:

```sh
sqlite3 hotel.db "ATTACH 'stay.db' AS old; INSERT INTO main.stay SELECT * FROM old.stay;"
```

A power cut costs no change that the server confirmed to a client, as long as the disk
keeps its promise to store what it confirmed. The adapter sets `PRAGMA synchronous =
EXTRA` for this, so each commit waits for the disk.

A changed or deleted row gets overwritten with zeros in the file, because the
adapter sets `PRAGMA secure_delete = ON`. A deletion therefore writes more bytes.
Copies of deleted text can still stay in five cases:

| Place | Reason | What removes the text |
|---|---|---|
| the table `audit` of an older version | an older version of the program wrote the old row and the new row of each change into this table | an operator deletes the table and runs `VACUUM` afterwards |
| a database file from before this setting | a program without this setting deleted the text and did not overwrite it, for example an older version of your program or another program. The adapter never overwrites this old text later | run `VACUUM` once, for example `sqlite3 hotel.db VACUUM` while the program does not run |
| every database file | SQLite moves rows between pages when a table grows or shrinks, and leaves old copies in the unused part of a page. A measurement found 1 of 840 changed or deleted texts in tables with 60 rows, and 30 of 8400 in tables with 600 rows | `VACUUM`, which writes the whole file again |
| the file with the ending `-wal` | another program switched the file to the journal mode WAL. At the start, the adapter switches the file back and writes one line to stderr. When another program has the file open, the file stays in WAL, and the line says so | the next start of the program while no other program has the file open |
| the blocks of the disk | SQLite deletes its journal after each transaction, and the operating system does not overwrite the blocks | an encrypted disk protects them, and no program can overwrite them reliably |

### Transactions

Each method of a controller runs in one transaction. All stores of a domain share
one connection and one transaction. The transaction starts when the method calls a
store for the first time. A method that never calls a store starts no transaction.

A transaction cannot span two databases, so a method can change the tables of only
one domain. The generator, the linter and the editor refuse each method of a
controller whose `ports` list stores of two domains. The message names the method,
both domains and their stores. Such a method can be a sign that the tables belong to
one domain. In this case give their stores the same `storage`. When the tables
belong to separate domains, split the controller. A method that a command calls with `readOnly: true`
can read from several domains, because this method gets no function that writes. The
reads of each domain then have their own transaction.

| End of the method | Result |
|---|---|
| `Ok` | every write is saved, and then the events go out |
| `Err` or a panic | no write is saved, and no event goes out |

Methods that use the same file run one after the other from their first store call.
The first store call waits up to 5 seconds for another method of the program, and
then up to 5 seconds for a write of another program. The commit waits up to 5
seconds for a read of another program. After this time the method fails with
`the database is busy, try again` and nothing has changed. The error has the type
`serviceUnavailable`, so a REST server answers 503 and a gRPC server `Unavailable`.

A program that waits for another program tries again every millisecond. A program that
writes without a pause starts its next write at least 2 milliseconds after its last
commit, so a waiting program finds a free moment after each write. In a measurement,
four programs wrote 2000 rows to one file without a pause, and no write failed. The
write-ahead log stays off, because this log keeps deleted text.

Read a file, call a server or compute a long result before the first store call,
because other methods wait during the transaction.

A `put`, `update` or `delete` that fails changes nothing, also when the method
continues after the error. After some errors, such as a full disk, sqlite undoes
the whole transaction. Each later store call and the method itself then fail, and
no write is saved.

All memory stores of a program share one transaction in the same way.

The events of a database arrive in the order in which its rows were saved. The
next method therefore waits until the events of the method before it are in the
queue of each subscriber. Sending an event never waits for a subscriber to read.

An event that cannot be sent makes the method return an error, but the rows are
saved. A store that a test calls outside of a controller uses one transaction for
each call.

### Handwritten methods

The author implements the trait `StayMethods` for `StayControllerImpl`. Each method
gets the ports as its first argument after `&self`. The ports end with the method,
so a store call after the end of the transaction does not compile.

This is a controller before the transactions existed:

```rust
use crate::controller::{ControllerError, StayController, StayControllerImpl};

impl StayController for StayControllerImpl {
    fn book(&self, input: Booking) -> Result<Stay, ControllerError> {
        let stay = Stay::from(input);
        self.stay_store.put(stay.clone())?;

        Ok(stay)
    }
}
```

This is the same controller now:

```rust
use crate::controller::{ControllerError, StayControllerImpl, StayMethods, StayPorts};

impl StayMethods for StayControllerImpl {
    fn book(&self, ports: &StayPorts, input: Booking) -> Result<Stay, ControllerError> {
        let stay = Stay::from(input);
        ports.stay_store.put(stay.clone())?;

        Ok(stay)
    }
}
```

| Before | Now |
|---|---|
| `impl StayController for StayControllerImpl` | `impl StayMethods for StayControllerImpl` |
| `fn book(&self, input: Booking)` | `fn book(&self, ports: &StayPorts, input: Booking)` |
| `self.stay_store` | `ports.stay_store` |
| `self.find(input)` | `self.find(ports, input)` |
| `StayControllerImpl::new(StayControllerPorts { ... })` in a test | `StayControllerWithPorts::new(StayControllerPorts { ... })` |
| `StaySqliteStore::new(config)` in a test | `StaySqliteStore::new(config, &SqliteDatabases::default())` |

A controller without ports gets no `ports` argument and changes only the name of
the trait. A test with mocks can also call the method directly with
`StayControllerImpl.book(&StayPorts { stay_store: &mock }, input)`.

### Methods that only read

A command with `readOnly: true` below `mcp` in `cli.yaml` calls a method that gets
`StayReadOnlyPorts` instead of `StayPorts`:

```yaml
commands:
  find:
    description: Print one stay
    arguments:
      - id
    calls: Stay.find
    mcp:
      enabled: false
      readOnly: true
```

```rust
fn find(&self, ports: &StayReadOnlyPorts, input: Key) -> Result<Stay, ControllerError>
```

A write in this method does not compile:

```text
error[E0599]: no method named `put` found for struct `StayStoreReadOnly<'a>`
```

| Port | Functions that a method with `readOnly: true` can call |
|---|---|
| store | `get`, `get_by_...` and `page...` |
| feed of a store | `subscribe` |
| REST client | each `GET` |
| gRPC client | each rpc with `idempotency_level = NO_SIDE_EFFECTS` |
| `ports.reads` | each function, except the functions of `editFile`, `gitFetch`, `callEngineTool` and `readProgramOutput` |
| `runConcreteFunctions`, `callTool` and `callInParallel` | none |

A function of another program or of an adapter that a person writes can change
something, and the generator cannot look into this code. A call of such a function
does not compile either:

```text
error[E0277]: nobody can prove that this function of Clipboard only reads
```

A store, a feed or a client without a function that reads is missing in
`StayReadOnlyPorts`.

The transaction of such a method reads the saved rows while another program writes.
The first store call waits up to 5 seconds when the other program commits at this
moment. Methods of the same program still run one after the other.

A method with `StayPorts` calls a reading method with
`self.find(&ports.read_only(), input)`. A test with mocks writes
`StayReadOnlyPorts { stay_store: StayStoreReadOnly::new(&mock) }`, and
`StayStoreReadOnly` comes from `crate::port::stay_store_read_only`.

### Secret in a store

A ticket or a refresh token opens an account, so a stolen database must not hold
the text itself. `x-secret: true` on a field of a row makes every adapter hold
only the SHA-256 digest of the text, written as `sha256:` and 64 hex characters.

```yaml
types:
  Ticket:
    id: string
    accountId: string
    secret:
      type: string
      x-secret: true
stores:
  TicketStore:
    storage: tickets
    row: Ticket
    key: id
    lookups:
      - by:
          - secret
        answers: one
    adapters:
      - sqlite
      - memory
controllers:
  Ticket:
    ports:
      - TicketStore
    methods:
      find:
        input: Ticket
```

Use `x-secret` only for a random text with at least 128 bits, such as a uuid of
version 4. Never use `x-secret` for a password. SHA-256 is fast, so a thief can
try every common password. A password needs a slow function such as argon2.

The controller works with the plain text and never computes a digest. `put` takes
a `Ticket`, `get_by_secret` takes the plain text, and the adapter computes the
digest. A read answers a `StoredTicket`, which is a `Ticket` without the secret,
so no controller can send a digest to a client. `update` takes a `StoredTicket`,
replaces every other field and keeps the digest. `Ticket` prints `secret: hidden`
in its `Debug` text, and an error of the store never shows the text.

A row whose secret is not a digest is never found, so an old database opens and
every old ticket is unknown. The old rows and their plain texts stay in the file
and in the old table `audit` until an operator deletes them. An old row still holds
its other values in a unique index, so a `put` with the same values and another
key answers `Duplicate`. An operator stops the program and then deletes the old
rows, or deletes the file and the files with the endings `-wal` and `-shm`.

The generator refuses `x-secret` by name where no store holds the digest, and on
a field that no lookup reads.

### Personal data

Personal data is information about a person, such as a name, an email address or a
street. `personalData: true` marks a field with personal data. The generated code
then leaves the value of the field out of the errors of a store, which a server
writes into its log.

```yaml
types:
  Guest:
    id: string
    email:
      type: string
      personalData: true
    address: Address
```

| Place | What the program writes |
|---|---|
| the `Debug` text of the type | `email: hidden` |
| the `Debug` text of a message that a gRPC or UDP server gets or sends | `email: hidden`, when the field of the message fills the marked field or takes its value. `x-secret: true` hides the field in the same way |
| the `Debug` text of a message of a client | the value, because the API document has no mark for personal data. Never print such a message |
| an error of a lookup, of a duplicate or of a wrong `order` | `hidden` in place of the value |
| an error for a saved row that does not fit its type | no part of the row |
| the table `outbox` | the name of the changed field and never its value |
| the answer of a command | the value, because the person at the terminal asked for the answer |

The store itself still keeps the value, and a controller, a client and a subscriber
of an event still read the value.

A field of an event needs `personalData: true` when the field of the row has the mark.

Keep the personal data of a guest in its own store, for example `GuestDetailsStore`,
and write only the UUID of the guest into every other row. An operator can then delete
the names of all guests without a loss of any other row. Delete the rows and not the
table, while the program does not run:

```sh
sqlite3 hotel.db "PRAGMA secure_delete = ON; DELETE FROM guest_details; VACUUM;"
```

The program starts and works without these rows. A read of a deleted guest answers
`None` in Rust and `nil` in Go. A program refuses to start when the whole table
`guest_details` is missing, and the same rule counts for every table. In this case,
start the program once with `--hotel-storage-sqlite-create-missing-tables`.

Never put personal data into the `message` of an entry below `errors`. A UDP server
prints the message to stderr, and a program that calls the server can write the
message into its own log. A message such as `no guest has the email "{email}"`
shows the value there.

The generator refuses a store whose `key` is personal data, because each event in the
table `outbox` holds the key as plain text. Use a UUID as the key, and add a lookup by
the field.
The key of `publishes` and the answer of a tool of the kind `callTool` cannot be
personal data either, because their errors show the value.

### Controllers and errors

`ports` lists the ports of a controller. A port is a store, the subscriber of an
event, a port of a client cell or a port of a kind. A port of a kind reads a
file, starts a program or reads the clock, and its adapter is generated.

A method has the keys `input`, `answer`, `stream`, `subject` and `changes`. A
method with `subject: true` gets the person who logged in as the argument before its input.
An answer is a name below `types`, a list of one or `boolean`. Only the event
`match` of lsp-rust calls a method with the answer `boolean`.
A method with `changes: true` returns a list of changes, and only a command can
show this list and ask before anything changes. Every method needs a driver that
calls the method.

A controller explains a dangerous change with `changes.announce(TEXT)`. The
command prints the text as an own line before the list, also with `--force` and in
a preview. The text is no change, so a list with only such texts prints
`Nothing to do`.

A controller calls `changes.fail_after(TEXT)` when a part of the work is not
possible and the rest is still useful. The command performs every change and then
ends with the exit code 1 and the text. A preview ends in the same way after its
list.

The key `failAfter: true` gives the same function to a method that only reads:

```yaml
methods:
  list:
    input: Selection
    answer:
      list: Resource
    failAfter: true
```

The method gets the last argument `failures: &mut Failures` from
`crate::types::failures` and calls `failures.fail_after(TEXT)`. The command prints
the answer and then ends with the exit code 1 and the text. A command with
`selectedBy` prints only the text when one value selects one item and the answer
holds no item. When the method ends with an error, the command prints only this
error, without the answer and without a text of `fail_after`. Only a command can
call a method with `failAfter: true`, and the generator refuses the key together
with `changes: true`, `subject: true` or `stream`.

Every method returns `ControllerError`. The key `errors` declares the errors that
a controller gives, and the generator writes one function for each error, such as
`ControllerError::chat_is_unknown(reference)`. `message` is the text for a person.
The text may have more than one line, for example to show a command on its own line.
A line break inside a value such as `{reference}` is always printed as `\n`, so a value
never adds a line. The generator does not quote a value for a shell. So a command in the
text may only contain values without special letters, for example a hash, because a title
such as `a; rm file` would start a second command when a person copies the line.
Each value of `message`, such as `{reference}`, also stands in its own field of the
error answer. `httpStatus` is the status that a REST server answers, and a gRPC
server turns the status into its code. `retryAfter` is optional and tells a client
when it can try again. A program without such a server has neither `httpStatus` nor
`retryAfter`. The function `error_type` gives the name of the entry, here
`chatIsUnknown`. The operator `?` turns the error of a port into a `ControllerError`
with the type `internalServerError`, and the error keeps every cause. The guide of
rest-rust describes the error answers and lists the names that no entry can have.

### Ports of a kind

A port kind is the ready definition of a port, and the generator writes its trait
and its adapters. A declaration has the keys `kind`, `name`, `adapters` and
`spec`, and `spec` holds the settings of the kind. The directory
`internal/portkinds` holds every kind. The kinds of a server are these five.

| Kind | Port | Adapters |
|---|---|---|
| `countUp` | returns the next number, starts at one and never fails. In a program with `--mcp`, each call of a tool starts at one again | `memory` |
| `createUuid` | `create` returns a new uuid of version 4 as a text and never fails | `system` returns random uuids and needs the crate `uuid` with the feature `v4`, `memory` returns `00000000-0000-4000-8000-000000000001` first and counts up |
| `readClock` | `now` returns the current instant, and `elapsed` returns the time since an instant | `system` reads the clock of the machine, `memory` starts at a configured moment and moves one step for each call |
| `readConfig` | `get` returns the value of one entry of the block `settings` and never fails | `setting` |
| `verifyToken` | takes an offered text and returns a subject or a refusal | `secret`, `jwks` |

```yaml
types:
  GoogleIdentity:
    sub: string
    email: string
  Instant:
    epochMillis: integer
  Span:
    millis: integer
controllers:
  Account:
    ports:
      - kind: readClock
        name: AccountClock
        adapters:
          - memory
          - system
        spec:
          instant: Instant
          span: Span
      - kind: verifyToken
        name: GoogleVerifier
        adapters:
          - jwks
          - secret
        spec:
          subject: GoogleIdentity
          jwks:
            url: https://www.googleapis.com/oauth2/v3/certs
            issuers:
              - https://accounts.google.com
              - accounts.google.com
    methods:
      show:
        answer: GoogleIdentity
```

The types in `spec` give the names of the fields. `instant` and `span` are types
with one required integer. `subject` of `verifyToken` is a type whose fields are
required strings.

A controller reads a value that an operator can change through `readConfig`. The
key `setting` names the entry of `settings`, and this entry holds the type, the
default and the description.

```yaml
settings:
  renewalGraceMs:
    type: integer
    default: 10000
    description: Milliseconds in which the last refresh token works again
controllers:
  Session:
    ports:
      - name: RenewalGrace
        kind: readConfig
        adapters:
          - setting
        spec:
          setting: renewalGraceMs
    methods:
      renew: {}
```

The controller calls `ports.renewal_grace.get()`. The operator changes the value
through the key `renewalGraceMs`, and the port adds no other key. A string and an
`enum` arrive as `String`, an integer as `i64` and a boolean as `bool`. A string
with `format: duration` arrives as `i64` in milliseconds. A list, a map and the
path of a directory or of a program are refused by name.

The adapter `secret` accepts one configured text and returns a subject from the
configuration, with one key for each field. The adapter `jwks` verifies a signed
token against the public keys that an issuer publishes. The adapter accepts a
token when the signature, the expiry, the issuer and the audience are right, the
token carries every field of the subject, and `email_verified` is true. The
adapter refuses a symmetric key, because everybody can read a published key. The
adapter keeps the keys for the `max-age` of the response, at least 60 seconds and
at most 365 days. Without a `max-age`, the adapter keeps the keys for 60 seconds.
The adapter loads the keys only once in this time, also when a token has an
unknown key id. A token that is signed with a new key is therefore refused until the
next load, and the program logs one line with the time until this load. After a
failed load, the adapter waits 60 seconds before the next one. Until a load works
again, each login fails with the text
`the login server is not available, try again` and the type `serviceUnavailable`. A
REST server answers 503 and never 401, because 401 tells a client that its token is
wrong. The program prints the cause and the name of the setting to stderr. The
address itself is never printed, because it can contain a password.

The adapter `jwks` needs `defaultOperation` with a `timeLimit` in its `adapterPolicy` in
`wiring.yaml`. `timeLimit` is the longest time of one load of the keys:

```yaml
binary: notes
ports:
  GoogleVerifier:
    default: google_verifier_jwks
    adapters:
      google_verifier_jwks:
        adapterPolicy:
          defaultOperation:
            timeLimit: 10s
```

The adapter `secret` waits for no answer, so `google_verifier_secret` has no entry below
`adapters`. The adapter `jwks` needs `timeLimit` also when `default` names
`google_verifier_secret`, because an operator can change the choice.

`timeLimit` has no default. An operator changes the value with
`--google-verifier-jwks-default-operation-time-limit`. When a load takes longer, the program logs one
line with the name of the port and the limit.

A key of the configuration is required only while the wiring picks its adapter.
An adapter may need crates, and the generator refuses a missing crate by name.

### Typed documents

The kind `readTypedDocuments` gives a controller the content of YAML files as Rust
structs. The kind reads every file below a directory whose name ends with `.yaml`
or `.yml`, checks each file against one schema and refuses all wrong files before
the controller gets a value. A schema is the description of one kind of file in an
OpenAPI document. `openapi.specPath` in the `forge-dev.yaml` of the root names the
document.

```yaml
openapi:
  specPath: ./api/menu.v1.yaml
```

```yaml
settings:
  archiveDir:
    type: string
    format: directory
    description: Directory that holds the menus of earlier months
types:
  ServedDish:
    menu: string
    name: string
controllers:
  Archive:
    ports:
      - kind: readTypedDocuments
        spec:
          directory: archiveDir
          schema: Menu
    methods:
      listDishes:
        answer:
          list: ServedDish
```

The controller calls
`ports.reads.read_typed_documents_in_archive_dir(ReadTypedDocuments { path })` and
gets a list of `TypedDocument<Menu>`. The `path` of the request is a directory below
`archiveDir`. An empty `path` reads all files below `archiveDir`.

A `TypedDocument` has three fields:

| Field | Content |
|---|---|
| `path` | the path of the file below `archiveDir` |
| `text` | the complete text of the file |
| `document` | the struct |

The list has the order of the paths. A file with several YAML documents gives one entry for each
document. A directory without a YAML file gives an empty list. A missing
`archiveDir` also gives an empty list, because a new program has no files yet. The
adapter refuses a `path` that does not exist and prints the missing directory.

`ports.reads.read_typed_documents_of(files)` checks files that are not on the disk,
for example the files of a git commit. Each file is a `NamedFile` with a `path` and a
`content`. The answer equals the answer for a directory with the same files, so the
function skips a name without the ending `.yaml` or `.yml`. An error names the path
that the controller passed. The function exists when the ports of the controller name
exactly one schema.

The command `lint` of a language server calls the controller once for each file. The
adapter of this command keeps each answer until the command ends, for every port that
reads with a request. A second call with the same request gets the same answer, so
`lint` reads a file or starts a program only once. Every other command and the language
server read again at each call.

The generator writes one file below `src/types` for each object that the schema
reaches.

| Schema | Rust |
|---|---|
| `type: string`, also with `enum` and `pattern` | `String` |
| `type: integer`, `type: number`, `type: boolean` | `i64`, `f64`, `bool` |
| `type: array` with `items` | `Vec` |
| `type: object` with a schema in `additionalProperties` | `BTreeMap` with `String` keys |
| an object with `properties`, also joined with `allOf` | a struct |
| `oneOf` with `discriminator` | an enum with one variant for each choice |
| a property that `required` does not name, or a value with `nullable: true` | `Option` |

An object and a `oneOf` need a name, so each one is a schema below
`components.schemas`. The generator refuses every part of a schema that gives no
Rust type or no check, for example `default` and `format`. The words `x-defines`
and `x-refers` work across all files of the directory, so a name that no file
defines is refused. The generator also checks every other schema of the document,
because the program holds the complete document.

A method can answer the schema that a port of its controller reads. A command can
then print the content of the files, and nobody describes the fields a second
time below `types`.

```yaml
controllers:
  Archive:
    ports:
      - kind: readTypedDocuments
        spec:
          directory: archiveDir
          schema: Menu
    methods:
      listMenus:
        answer:
          list: Menu
```

The generator refuses every other schema of the OpenAPI document by name, because
a program has its own types and shares no type of an API. The input of a method
and a field of a type below `types` never name a schema. A command with a
`oneOf` as its answer needs `formatting`, and each place in `columns` must exist
in every choice.

The crate `rust-lsp-common` checks the files. The language server of `lsp-rust`
uses the same crate, so an editor and the program show the same message for the
same content. The two programs differ before the content check. The language
server follows a symlink and replaces letters that are not written in UTF-8, and
the port kind refuses both. Only the layer `adapter` depends on this crate. A
controller sees the trait of the port and the structs, and none of them names the
crate.

```text
menu: invalid menu files:
/home/ada/menus/june.yaml:3:5: unknown key "minuts", did you mean "minutes"?
/home/ada/menus/june.yaml:5:13: expected a string but found 8080, add quotes: "8080"
```

The kind also refuses a file that is not written in UTF-8, a file that disappears
during the read, and a symlink that stands in the place of a YAML file or leads to
a directory. Only the `path` of the request may lead through a symlink, so a user
can link a directory from another place into `archiveDir`.

### Concrete functions of an adapter

Some adapters call a library or a function of Windows that no port kind covers.
The kind `runConcreteFunctions` generates such an adapter around the functions
of a person. A concrete function is the Rust code that does the work of one
declared method.

```yaml
types:
  Typed:
    text: string
  Held:
    isHeld: boolean
controllers:
  Paste:
    ports:
      - kind: runConcreteFunctions
        name: Clipboard
        adapters:
          - system
        spec:
          methods:
            - name: read
              answers:
                optional: string
            - name: write
              takes:
                - name: text
                  type: string
    methods:
      holds:
        input: Typed
        answer: Held
```

The adapter `system` of the port `Clipboard` stands in the directory
`src/adapter/clipboard_system`.

| File | Written by | Holds |
|---|---|---|
| `mod.rs` | hexagonal-rust | the config, the errors and the implementation of the port |
| `adapter.rs` | a person | `pub struct ClipboardSystem`, and each field starts with `pub(super)` |
| `open.rs` | a person | `open`, which takes the config and returns the struct once at the start |
| `read.rs` and `write.rs` | a person | one declared method each |
| any other name | a person | a helper function that only this directory uses |

```rust
pub fn write(adapter: &ClipboardSystem, text: &str) -> Result<(), Cause> {
    locked(adapter)?
        .set_text(text)
        .map_err(|error| Cause::of("writing the clipboard", error))
}
```

`Cause` from `crate::port::failure` holds one text for the action that failed.
The generated `ClipboardError` adds the name of the method. A value that may be
absent is an answer with the key `optional` and no error.

`type` and `answers` use the words of the block `types`. The name of a type, such
as `Place`, works too.

| Type | Taken as | Answered as |
|---|---|---|
| `boolean` | `bool` | `bool` |
| `bytes` | `&[u8]` | `Vec<u8>` |
| `integer` | `i64` | `i64` |
| `number` | `f64` | `f64` |
| `string` | `&str` | `String` |
| `Place`, a type with fields | `&Place` | `Place` |
| `Mood`, a type with `enum` | `Mood` | `Mood` |
| the key `list` with the value `string` | `&[String]` | `Vec<String>` |
| the key `map` with the value `string` | `&BTreeMap<String, String>` | `BTreeMap<String, String>` |
| the key `optional` with the value `string` | `Option<String>` | `Option<String>` |

A block below `spec` with the name of the adapter holds its settings.

```yaml
spec:
  methods:
    - name: canonical
      takes:
        - name: path
          type: string
      answers: string
  linux:
    target: linux
    config:
      root:
        type: string
        description: Directory that holds every path
```

- `target` is `linux`, `macos` or `windows`. The adapter exists only on this
  system. A program for another system still compiles, and refuses the adapter by
  name at its start.
- `config` holds the values that `open` receives. The value `root` of the adapter
  `directory_facts_linux` has the flag `--directory-facts-linux-root`. A value
  uses the words of the block `settings`: `type`, `format`, `default`,
  `description` and `x-secret`. The type is `string`, `integer` or `boolean`. A
  value without a `default` is required, and only a `string` can be required.
- `directory` names a parameter with `format: directory`, such as
  `directory: dataDir`. `open` then receives the path in `config.directory`. The
  adapter gets no flag, no variable and no key of the config file for this path.
  Use `directory` when the program knows the directory already, and `config` for a
  value that only the adapter needs.
- `format` is `directory` or `program`, and `open` then receives a `PathBuf`. An
  empty value is refused, and a relative directory becomes an absolute path. A
  default can name a setting, such as `{homeDir}/notes`.

The generator checks the files before it writes anything. One message lists every
missing file and every wrong signature together with the expected code.

```
runConcreteFunctions port "Clipboard": src/adapter/clipboard_system/write.rs is missing, create the file with pub fn write(adapter: &ClipboardSystem, text: &str) -> Result<(), Cause>
```

- `Cargo.toml` is the only file that names a library. The library is optional and
  stands in the feature `layer-adapter`.
- A concrete function may contain `unsafe` code and may call Windows. The layer
  check refuses the work of a port kind there, such as `std::fs::read`, and names
  the kind.
- A concrete function changes no file, because the list of changes that a command
  prints would miss the change. The layer check refuses functions such as
  `std::fs::remove_dir_all` and `std::os::unix::fs::symlink`. Listing a directory
  with `std::fs::read_dir` stays allowed.
- The engine goldenpath-lint refuses `asm!`, a `static`, a macro and an `extern`
  block in a concrete function.
- No check sees a file that a library changes, for example `tokio` below a name
  that the list does not hold, or a system call of the crate `libc`. A reviewer
  reads each library that a concrete function calls.
- Other code sees only the port. A function that nobody calls does not compile.
- `forge build` notices a new helper file and mounts the file in `mod.rs`. A name
  that starts with `zz_generated` is refused.
- A program tests its adapter through the port in `tests`, and a controller uses
  the generated mock, such as `MockClipboard`.

### Tools of another program

The kind `callTool` calls the tools of a program that speaks MCP, the Model
Context Protocol, over its input and output. The generator writes the port and
the adapter, and a person writes no code for either.

```yaml
types:
  File:
    path: string
  Finding:
    line: integer
    message: string
  LintAnswer:
    findings:
      list: Finding
controllers:
  Files:
    ports:
      - kind: callTool
        name: ForgeProgram
        adapters:
          - system
        spec:
          methods:
            - name: lint
              takes:
                - name: path
                  type: string
                - name: text
                  type:
                    optional: string
              answers: LintAnswer
          system:
            program: forge
            config:
              forge:
                type: string
                format: program
                default: forge
                description: Program forge that answers the questions
    methods:
      mistakes:
        input: File
        answer: LintAnswer
```

- `methods` lists the tools. A name such as `create-test-env` becomes the
  function `create_test_env`, and the program receives the name as written.
- `takes` lists the input of the tool with the types of the table above. An
  absent value of an `optional` input is not sent. The function takes one struct with a
  field for each value, for example
  `ports.forge_program.lint(LintInput { path, text: None })`. The struct has the name of
  the tool with the ending `Input` and stands in `crate::port::forge_program`. The fields
  own their values, so their types stand in the column `Answered as`. A tool without
  `takes` has no struct.
- `answers` is a type with fields or `string`. A type with fields comes from the
  structured content of the answer, or from its text when the text is a JSON
  object. `string` is the text of the answer. A tool without `answers` only
  succeeds or fails.
- `program` names the one entry of `config` that holds the program. The flag of
  this example is `--forge-program-system-forge`.
- A key that the answer holds and the type does not declare is ignored, so a
  newer program keeps working.

`timeLimit` in `wiring.yaml` is the longest time that a call waits for its answer. The
key is required and has no default, because only you know how long the tools need:

```yaml
binary: files
ports:
  ForgeProgram:
    adapters:
      forge_program_system:
        adapterPolicy:
          defaultOperation:
            timeLimit: 20s
```

An operator changes the value with `--forge-program-system-default-operation-time-limit`. When the time is
over, the adapter ends the program, and the call fails with `TooSlow`. The adapter also
logs one line, such as
`calling the tool lint of /usr/bin/forge: no answer came within the timeLimit of 20s`.

Each call starts the program with the argument `--mcp` in the current directory,
asks one question and ends the program. The adapter closes the input first and
waits 2 seconds. After this time the adapter kills the program. The adapter also
kills every process that is still in the process group of the program, so a
normal child never stays. The adapter does not reach a child that moved into its
own process group, so such a child must end by itself.

The generated `ForgeProgramError` has one variant for each kind of failure, so a
controller can treat each one in its own way.

| Variant | Meaning |
|---|---|
| `NotStarted` | the program is missing, did not start or ended before its first answer |
| `NoTool` | the program runs and does not have the tool, so the program is too old |
| `Refused` | the tool answered with an error, and the error holds the first 2,000 letters of the text |
| `TooSlow` | no answer came within `timeLimit` |
| `Ended` | the program ended before the answer, and the error holds its exit status and the last 2,000 bytes of its error output |
| `WrongAnswer` | the output holds a line that is no message of MCP, is larger than 10,000,000 bytes or does not fit the declared type |

The crates `rustix` with the feature `process`, `serde` with the feature
`derive`, `serde_json` and `thiserror` stand in `Cargo.toml`. A controller tests
its decisions with the generated mock, such as `MockForgeProgram`.

### Calls at the same time

The kind `callInParallel` calls one method of another controller for each entry of a
list. The calls run at the same time, and each call has its own thread and its own
transaction. A controller starts no thread by itself.

```yaml
types:
  Booking:
    guest: string
    room: string
  Party:
    names:
      list: string
  Room:
    guest: string
    id: string
    state: RoomState
  RoomState:
    enum:
      - free
      - taken
  Visit:
    guest: string
stores:
  RoomStore:
    storage: inn
    row: Room
    key: id
    lookups:
      - by:
          - state
        answers: page
    adapters:
      - memory
      - sqlite
controllers:
  Guest:
    ports:
      - RoomStore
    methods:
      visit:
        input: Visit
        answer: Booking
  Reception:
    ports:
      - kind: callInParallel
        name: Guests
        adapters:
          - threads
        spec:
          calls: Guest.visit
    methods:
      simulate:
        input: Party
        answer:
          list: Booking
```

`maxConcurrentCalls` in `wiring.yaml` is required and has no default. The key stands in
the `adapterPolicy` of the adapter `guests_threads`:

```yaml
ports:
  Guests:
    adapters:
      guests_threads:
        adapterPolicy:
          maxConcurrentCalls: 50
```

The port gets one function:

```rust
fn call_in_parallel(&self, inputs: Vec<Visit>) -> Vec<Result<Booking, GuestsError>>;
```

- The function answers when all calls have ended. The list of results has the order of
  the list of inputs.
- `maxConcurrentCalls` is the largest number of calls of this port that run at the same
  time. In a server, all requests share this number. The other entries wait, and no
  entry gets lost. The flag of this example is `--guests-threads-max-concurrent-calls`.
- All other calls go on after one call fails. `GuestsError` keeps the error of the
  method, so `?` and `ControllerError::from` give back the same `error_type()`.
- A call that crashes undoes its rows and gives the type `internalServerError`. All
  other calls go on, and the place of the crash stands on stderr. A program with
  `panic = "abort"` in `Cargo.toml` ends at the first crash, so keep the default
  `panic = "unwind"`.
- Two calls that change the same store run one after the other from their first use of
  the store. Two guests never get the same last room.

The generator refuses a method without `input` and a method with `subject`, `stream`
or `changes`. The generator also refuses controllers that call each other in a circle.
A controller that lists `callInParallel` lists no store and has no method with
`changes: true`. The open transaction of the caller would block the database for every
call.

The crates `thiserror` and `tokio` stand in `Cargo.toml`. A controller tests its
decisions with the generated mock, such as `MockGuests`.

### Login

`login` belongs to a program with a method that has `subject: true`. The adapter
`secret` accepts one secret text from the configuration. The adapter `client`
asks another program through a client cell. `request` maps each field of the
request to `token`, and `reply` maps the field `id` of the type `Subject` to a
field of the reply. A refused ticket is an error with the type `unauthorized`.

The `id` of the `Subject` must be a UUID, because an event of the table `outbox` names a
user only by UUID. The generator refuses a REST document without `format: uuid` at this
field. A program with another value in `ticketVerifierSecretId` ends at its start, and a
login with another id fails with `internalServerError`. A document for gRPC has no word for
a UUID, so only the login itself finds a wrong id there.

The adapter `client` refuses the ticket when the other program answers with one of
its declared errors, with `requestNotValid` or with a standard error of the status
400, 401 or 403. The answer `serviceUnavailable` of the other program gives the type
`serviceUnavailable`. Every other standard error of the other program, such as
`notFound` for a wrong address, gives the type `internalServerError`, because the
ticket is not the cause.

The adapter `secret` compares both values in constant time with the crate
`aws-lc-rs`. The time of the comparison can still show the length of the secret,
so use a long and random secret. The program refuses a secret below 8 characters
at the start.

## The wiring document

```yaml
binary: hello
storage:
  friends:
    default: sqlite
ports:
  IdentityClient:
    adapters:
      identity_client:
        adapterPolicy:
          defaultOperation:
            timeLimit: 5s
          maxConcurrentCalls: 20
  Observability:
    default: observability_directory
    adapters:
      observability_collector:
        adapterPolicy:
          defaultOperation:
            timeLimit: 5s
  TicketVerifier:
    default: ticket_verifier_client
drivers:
  rest:
    enabled: true
    limits:
      openRequests: 256
      requestTimeLimit: 30s
  grpc:
    enabled: false
    limits:
      openRequests: 256
      requestTimeLimit: 30s
```

`binary` is the name of the program, and main is
`src/bin/zz_generated_<binary>.rs`. `storage` picks the storage of each domain whose
stores have more than one adapter. `ports` picks the adapter of each port that
has more than one adapter. A store has no entry in `ports`. The generator refuses an
entry for a port that no controller uses and a `default` for a port with one adapter. `drivers` names every
driver and tells whether the driver starts. The configuration can change each
choice.

`adapters` below a port holds one entry for each adapter with an `adapterPolicy`. An
`adapterPolicy` holds the rules for the calls of one adapter. The key of the entry is the
name of the adapter. The client in the directory `identity_client` has the name
`identity_client`. Every other adapter has the name of its port and its kind, such as
`guests_threads` for the port `Guests` with the adapter `threads`. An adapter without
rules has no entry.

An `adapterPolicy` has two keys. `defaultOperation` holds the numbers that count for each
single operation of the adapter, and its only key is `timeLimit`. An operation is one
function of the other program, for example `findBill` of a payment server.
`maxConcurrentCalls` counts for all operations of the adapter together:

| Adapter | `defaultOperation` | `maxConcurrentCalls` |
|---|---|---|
| client for REST or gRPC | required | optional |
| client for UDP with a method that waits for an answer | required | optional |
| `jwks` of a port of the kind `verifyToken` | required | refused |
| `system` of a port of the kind `callTool` | required | refused |
| `observability_collector` of a program with a server | required | refused |
| `threads` of a port of the kind `callInParallel` | refused | required |
| every other adapter | refused | refused |

`timeLimit` is the longest time of one call together with all repeated calls. The value
is one number with a unit, such as `500ms`, `5s` or `2m`. There is no default, so the
generator, the linter and the editor report a missing `timeLimit` with its line. A call
that takes longer fails, and the program logs one line with the call and the limit. The
adapter `threads` refuses `defaultOperation`, because nothing can stop a call that already runs.
The clients of the called method have their own `timeLimit`.

`maxConcurrentCalls` is the largest number of calls that run at the same time. In a
server, all requests share this number. The next call waits until another call ends. For a
client, the waiting time counts as a part of `timeLimit`. A call that waits too long
fails, and its log line tells the operator how long the call waited:
`calling getPlace: no answer came within the timeLimit of 5s. The call waited 4.9s of this time for a free place, because maxConcurrentCalls is 20`.
A waiting time below 0.1 seconds does not appear in the line. The caller of the program
never sees this text. A client without the key makes every call at once. An open event
stream occupies no place, because the call ends when the server accepts the stream. A
method of a UDP client without an answer occupies no place either.

Every number in `wiring.yaml` is the default of a setting. An operator changes the two
numbers of the example with `--identity-client-default-operation-time-limit` and
`--identity-client-max-concurrent-calls`. A key that is not in `wiring.yaml` has no flag.

The generator writes the final numbers of each operation into
`zz_generated.adapter_policies.yaml` beside `wiring.yaml`. Commit the file, and a review
shows each changed number. A program of your own can read the file too. A part of the file
for the example:

```yaml
formatVersion: 1
ports:
  IdentityClient:
    adapters:
      identity_client:
        maxConcurrentCalls: 20
        operations:
          VerifyTicket:
            mayBeRepeated: true
            retries:
              exponentialBackoff:
                initialDelay: 100ms
                largestDelays:
                - 100ms
                - 200ms
              maxRetries: 2
            timeLimit: 5s
program: hello
```

`formatVersion` is the version of the form of the file. `mayBeRepeated` is `true` when the
client repeats a failed call of the operation. A client for REST repeats a `GET` with one
answer, a client for gRPC repeats an rpc with `idempotency_level = NO_SIDE_EFFECTS`, and
no other adapter repeats a call. `maxRetries` is the largest number of repeated calls after
the first call, and `largestDelays` lists the pause before each repeated call. No setting
changes `maxRetries` and the pauses. A method of a UDP client without an answer is not in
the file, because such a method never waits. The file does not know the values that an
operator sets on a running machine.

On Linux, no other limit of a library ends a call earlier. The operating system has
one limit of its own: when a server cannot be reached, Linux gives up opening the
connection after about two minutes. On other systems, a Rust client also gives up
when a connected server is unreachable for about one minute.

`openRequests` below `limits` is required for each driver that answers HTTP or gRPC
requests. It is the largest number of requests that the driver works on at the same
time, and the driver answers 503 to the others. The guide of rest-rust describes
which requests count.

`requestTimeLimit` below `limits` is required for the same drivers. It is the longest
time until a request has arrived completely, for example `30s`. A REST server answers a
slower request with 408, and a gRPC server answers with the code `DeadlineExceeded`.

A driver for UDP and a driver of your own have neither of the two keys, so they have no
`limits`. The generator refuses `limits` without a value.

`envPrefix` is optional and starts the name of each environment variable of the
program. Without the key, `binary` in capital letters starts each name. Two
programs with the same prefix read the same variables:

```yaml
binary: memo
envPrefix: NOTES
drivers:
  rest:
    enabled: true
    limits:
      openRequests: 256
      requestTimeLimit: 30s
```

| Name | Without `envPrefix` | With `envPrefix: NOTES` |
|---|---|---|
| variable of the address | `MEMO_REST_ADDR` | `NOTES_REST_ADDR` |
| flag of the address | `--rest-addr` | `--rest-addr` |
| program | `memo` | `memo` |
| config file | `{homeDir}/.config/memo/config.yaml` | `{homeDir}/.config/memo/config.yaml` |

A prefix holds capital letters, digits and underscores, and the first character
is no digit. The generator adds the underscore between the prefix and the
setting. A setting with `x-env` keeps the name in `x-env`.

## Metrics and traces

A program with a server of `rest-rust`, `rest-go`, `grpc-rust-tonic` or `udp-rust`
records metrics and traces of its requests. A trace is the path of one request through
several programs. A span is the part of a trace in one program. No key switches the
recording off.

The generator adds the port `Observability` to such a program, and `wiring.yaml`
picks its adapter:

```yaml
ports:
  Observability:
    default: observability_directory
    adapters:
      observability_collector:
        adapterPolicy:
          defaultOperation:
            timeLimit: 5s
```

| Adapter | Writes to | Setting |
|---|---|---|
| `observability_directory` | the files `metrics.jsonl` and `traces.jsonl`, and `events.jsonl` with the events of the sqlite files | `observability_directory_path`, the directory of the files. The default is `observability` |
| `observability_collector` | the OpenTelemetry collector over OTLP and HTTP | `observability_collector_url`, such as `http://collector:4318`. The setting is required and has no default |

With `default: observability_directory` a server starts without any setting for
metrics. The server creates the directory `observability` below the directory where
the server starts. The start fails with an error when the server cannot create this
directory, for example when a service starts in `/`. On Unix only the user of the
server can read a directory and files that the server created.

Both files grow with each request, and no part of the program deletes or shortens
them:

| File | One request to a REST server adds |
|---|---|
| `observability/metrics.jsonl` | three lines with about 820 bytes in total |
| `observability/traces.jsonl` | one line with about 330 bytes |

One million requests therefore need about 1.2 GB. Stop the server before you delete
the files, because a running server keeps writing into a deleted file and the space
stays in use. A server with many requests needs a collector. These variables send
everything to the collector and write no file:

```sh
HELLO_OBSERVABILITY=observability_collector
HELLO_OBSERVABILITY_COLLECTOR_URL=http://collector:4318
```

The generated `values.yaml` of `chart-gen` names `observability_collector`, because
the files of a container are lost with the container. Helm refuses a release without
`observability_collector_url`.

| Metric | Type | Attributes |
|---|---|---|
| `http.server.request.duration` | histogram in seconds | `operation`, `http.request.method`, `url.scheme`, `http.route`, `http.response.status_code`, `error.type` |
| `http.server.active_requests` | counter that goes up and down | `operation`, `http.request.method`, `url.scheme` |
| `rpc.server.call.duration` | histogram in seconds | `operation`, `rpc.system.name`, `rpc.method`, `rpc.status_code`, `error.type` |
| `udp.server.message.duration` | histogram in seconds | `operation`, `error.type` |
| `udp.server.sessions` | counter that goes up and down | none |
| `outbox.events` | counter that goes up and down | none |

`operation` is the `operationId` of the OpenAPI document or the name of the rpc in the
proto document. A request without an operation has the operation `unknown` and no
`http.route`. The span of a request has the attributes of its histogram. No attribute
contains a path, a query, a header or a body of a request.

The generator also writes `zz_generated.measurements.yaml`, the list of all metrics
that the program sends. The list has the format of
[weaver](https://github.com/open-telemetry/weaver), a tool of OpenTelemetry. weaver
compares the data of a running program with the list, and names each metric and each
attribute that the list does not contain. A part of the list for a UDP server:

```yaml
groups:
  - id: metric.udp.server.message.duration
    type: metric
    metric_name: udp.server.message.duration
    instrument: histogram
    unit: s
    stability: development
    brief: The time that the server needs for one UDP message
    attributes:
      - ref: operation
        requirement_level: required
      - ref: error.type
        requirement_level:
          conditionally_required: the server cannot read the message, or its method fails
```

`error.type` exists for these requests:

| Server | Requests with `error.type` |
|---|---|
| REST | a status from 500, and a request that ended without an answer |
| gRPC | the codes `UNKNOWN`, `DEADLINE_EXCEEDED`, `UNIMPLEMENTED`, `INTERNAL`, `UNAVAILABLE` and `DATA_LOSS`, and a call that ended without an answer |
| UDP | a message that the driver cannot read, and a message whose method fails |

A UDP server records a span only for the message that opens a session, because players
can send thousands of messages in a second. A client that runs inside of another message
still sends `traceparent`, so the trace of the next server names a parent span that
nobody recorded.

The duration of a request ends when its answer begins. An event stream stays in
`http.server.active_requests` until the stream ends.

A collector that does not answer never delays a request and never makes a request
fail. The program prints a log line for all metrics and spans that it loses. A
program that stops waits at most `timeLimit` for the collector, and at most 5 seconds
of this time for its last metrics.

A Rust program needs these crates in `Cargo.toml`, and the generator refuses a
missing crate by name:

```toml
[features]
layer-adapter = [
  "dep:opentelemetry",
  "dep:opentelemetry-proto",
  "dep:opentelemetry_sdk",
  "dep:prost",
  "dep:reqwest",
]
```

The crate `reqwest` needs the feature `blocking`. The guide of hexagonal-go lists the
libraries of a Go program.

## Log lines

A program with a REST, gRPC or UDP server writes each log line as one JSON object to
stderr. A command writes plain text for the person at the terminal. The generated Go
program works in the same way.

The server writes this line when a client sends a text that is too long. The line is
shown here on several lines:

```json
{
  "time": "2026-12-30T13:20:00.123Z",
  "service": "hello",
  "version": "0.1.0",
  "severityText": "WARN",
  "body": "refusing saveGreeting: the text is longer than the limit of 2097152 bytes",
  "traceId": "4bf92f3577b34da6a3ce929d0e0e4736",
  "spanId": "00f067aa0ba902b7",
  "attributes": {
    "operation": "saveGreeting",
    "request.id": "f04dcf40d0894f61"
  }
}
```

| Key | Value |
|---|---|
| `time`, `service`, `version` | the same as in `metrics.jsonl` and `traces.jsonl` |
| `severityText` | `INFO` for a fact, `WARN` when the server refuses or drops something of a caller, `ERROR` when the server itself fails or loses data |
| `body` | the text for the operator |
| `traceId`, `spanId` | the ids of the request in `traces.jsonl` and in the collector |
| `operation` | the `operationId` of the OpenAPI document or the name of the rpc |
| `request.id` | the value of the header `x-request-id` in the answer of a REST or gRPC server |

The names `severityText`, `body`, `traceId` and `spanId` come from the log format of
[OpenTelemetry](https://opentelemetry.io/docs/specs/otel/logs/data-model/). A line that
belongs to no request has no `traceId`, no `spanId` and no `attributes`, for example a
line about the start of the program.

A REST or gRPC server also writes one line at the end of each request. An event stream
gives its line when the stream ends. The line has the attributes of the span in
`traces.jsonl`, and `durationMs` is the time from the start of the request to its end:

```json
{
  "time": "2026-12-30T13:20:00.135Z",
  "service": "hello",
  "version": "0.1.0",
  "severityText": "INFO",
  "body": "request ended",
  "traceId": "4bf92f3577b34da6a3ce929d0e0e4736",
  "spanId": "00f067aa0ba902b7",
  "durationMs": 12.4,
  "attributes": {
    "http.request.method": "POST",
    "http.response.status_code": 201,
    "http.route": "/greetings",
    "operation": "saveGreeting",
    "request.id": "f04dcf40d0894f61",
    "url.scheme": "http",
    "user.id": "0193f0a2-6f0e-7c55-9a3b-1f2e3d4c5b6a"
  }
}
```

`user.id` is the field `id` of the type `Subject`. The attribute exists only after a
login, and only when the id is a UUID, because another id can be a name. The UUID of a
user stands in the log, and the author of a service sets how long logs are kept. The line never
contains a value of a parameter, a query, a header or a body. A health check gives no
line.

A UDP server writes `session started` and `session ended`, and no line for a single
message. The line about the end has `durationMs` and the attribute `messages`, the number
of messages that the client sent without its heartbeats. Both lines have the ids and the
operation of the message that opened the session. A session that ends because the client
is silent has the body `session ended: no valid datagram for 60000 ms`.

This command shows every line of one request:

```sh
jq 'select(.attributes["request.id"] == "f04dcf40d0894f61")' server.log
```

These lines stay plain text:

- the answer to a wrong flag or a wrong command, because the program has not started a
  server yet
- the crash of a goroutine in Go that your own code started, because the Go runtime
  prints the text and ends the program

A crash while a server answers a request gives one line with `ERROR`, the ids of the
request and the text of the crash, in Rust and in Go. The program keeps running.

A line of the generated code has at most 16384 bytes, because the container programs of
Kubernetes split a longer line into parts. A longer `body` ends with a mark that names the
original length:

```text
calling the login server: ... cut, the whole text has 2097152 bytes
```

The line of a crash holds the text of the crash first and the list of the called functions
after it, so the end of a long list can be missing.

An adapter that you write yourself uses the same functions. In Rust, the module
`types::logs` forms the line and the adapter prints the line:

```rust
eprintln!("{}", crate::types::logs::warn(format_args!("skipping the file {path:?}")));
```

In Go, the package `internal/util/logs` prints the line and reads the ids from the
context:

```go
logs.Warnf(ctx, "skipping the file %q", path)
```

A line that your code or a library writes with `log/slog` has the same form, and its own
keys stand in `attributes`. When a line gives one key twice, the last value counts. Each text and
each error in such a line is cut in the same way, and a secret in them becomes the word
`hidden`. A secret inside of a value of another type, for example a struct, stays visible.

## Fixed numbers

You choose the numbers `timeLimit`, `maxConcurrentCalls`, `openRequests` and
`requestTimeLimit`.
The programs also contain numbers that no setting changes. The table names every fixed
number that a user or an operator can notice, for programs in Go and in Rust. A log
line goes to stderr.

| Number | Where | Effect | Log line |
|---|---|---|---|
| 1 MB | REST server and health checks in Go | a request with more bytes of headers gets status 431 | only the library knows this, no log line |
| 100 headers and 417792 bytes | REST server in Rust | a request with more headers gets status 431. A request also gets status 431 when the server has read 417792 bytes and the headers have not ended. One read can add many bytes, so a request with a few more bytes of headers can still pass | only the library knows this, no log line |
| 65534 bytes | REST server in Rust | a request with a longer address gets status 414 | only the library knows this, no log line |
| 2097152 bytes | REST server | a request with a longer text gets status 413 | one line |
| 500 milliseconds and 262144 bytes | REST server | the server answers before it has read the whole text, and it does not read the rest, for example because the client has no valid login. The guides of rest-go and rest-rust list all cases. The server then drops at most this number of bytes and ends the connection after this time | Rust: one line when the client keeps the connection open. Go: only the library knows this, no log line |
| 1 second | REST server in Rust and gRPC server | the server accepts no connection for this time when accepting fails, for example because the program has too many open files | one line for each pause |
| 5 milliseconds to 1 second | REST server and health checks in Go | the same pause. The library starts with 5 milliseconds and doubles the pause each time | one line for each pause |
| 65535 connections | REST server in Rust and gRPC server | more connections cannot wait until the server accepts them. The setting `net.core.somaxconn` of Linux can lower the number | only the operating system knows this, no log line |
| 15 seconds | event stream of a REST server | the server sends a comment frame after this time without an event. The server in Rust notices only then that a client went away | nothing is dropped, no log line |
| about 150 seconds | REST server in Go | the server ends the connection of a client whose machine does not answer any more. For the server in Rust, Linux decides, and this can take many minutes | only the library knows this, no log line |
| 4194304 bytes | gRPC server | a call with a longer message gets the code `OutOfRange` | one line |
| 2 times `openRequests` | gRPC server | more calls on one connection wait in the client | only the library knows this, no log line |
| 16384 bytes | gRPC server | a call with more bytes of headers is refused | only the library knows this, no log line |
| 16777216 bytes | tools for agents | the program ends with exit code 1 when one line of the agent has more bytes. The line does not reach a tool | the error of the program |
| 20 and 1024 | gRPC server | the server ends a connection when more than 20 canceled calls wait at the same time, or after 1024 calls that break the protocol | only the library knows this, no log line |
| 512 events | events of the table `outbox` | the server sends at most this number in one call | nothing is dropped, no log line |
| 5 seconds | events of the table `outbox` | the server looks for new events after this time, and counts the waiting ones for the metric `outbox.events` | nothing is dropped, no log line |
| 5 seconds to 1 minute | events of the table `outbox` | the pause after a failed call. The pause starts with 5 seconds and doubles each time. A `Retry-After` of the collector makes the pause longer, up to 1 hour | one line at the first failure, one for each hour and one when the sending works again |
| 1 hour | events of the table `outbox` | the server sends a refused event again within this time | one line for each call with refused events |
| 24 hours | events of the table `outbox` | the server deletes an event this time after its confirmation | no log line, because the collector has the event |
| 1024 events | events of the table `outbox` | the server deletes at most this number at once, so that other writers wait only a short time | nothing in the log, because the next look deletes the rest |
| 5 seconds | end of a program that sends events | the server stops sending after this time, or after the `timeLimit` of the collector when it is longer. The next start sends the events that wait | one line with the number of waiting events |
| 5 seconds | end of a program with a server | the program ends each request that still runs this time after the signal | one line for each request. When a gRPC client still receives an answer, only the library knows this, no log line |
| 500 milliseconds | end of a server in Go | the server waits this time after the 5 seconds until your code has ended the requests that still ran. Later metrics of such a request get lost | one line for each lost value |
| 16384 bytes | log line of a server | a longer `body` is cut. The cut `body` has at most 15360 bytes in JSON, so 1024 bytes stay free for the other keys and the mark | the line itself, because its end names the original length |
| 5 seconds | sqlite and memory databases | a method fails with the type `serviceUnavailable` when the database is busy for this time | the cause of the error |
| 1 millisecond | sqlite databases | a program that waits for another program pauses for this time between two attempts | nothing is dropped, no log line |
| 2 milliseconds | sqlite databases | the shortest time between a commit and the next write of the same program, so that other programs can write | nothing is dropped, no log line |
| 100 wrong values and 16384 bytes | REST server | the list `errors` in the answer to a wrong request ends before it exceeds one of these numbers | nothing in the log, because `detail` of the answer counts all wrong values |
| 64 letters | REST server and client | a longer name in the place of a wrong value ends with `...` after this number of letters | nothing in the log, because the mark `...` shows the cut |
| 1 second | health checks | a check that takes longer gets no answer | one line |
| 8192 bytes | health checks in Rust | a longer request gets no answer | one line |
| 100 milliseconds | health checks in Rust | the program accepts no check for this time when accepting fails | one line for each pause |
| 508 bytes | UDP server | the server drops a longer datagram | one line for each cause and network address |
| 256 | UDP server | the server remembers this number of causes that it logged, and then starts again | the same cause can appear again |
| 50 milliseconds and 100 failures | UDP server | the server pauses when receiving fails, and the program ends after 100 failures in a row | one line for each pause, and the error of the program |
| 60 seconds and 365 days | adapter `jwks` | the adapter keeps the public keys for at least 60 seconds and at most 365 days. It refuses a token with a key id that is not among them | one line with the time until the next load |
| 60 seconds | adapter `jwks` | a token is still valid for this time after its end, because two clocks can differ | nothing is dropped, no log line |
| 10 MB | adapter `jwks` in Go | the adapter refuses a larger set of keys | the cause of the error |
| 2048 and 8192 bits | adapter `jwks` in Go | the adapter refuses a token when the RSA key of its signature is shorter than 2048 bits or longer than 8192 bits | the caller gets an error that says that the signature does not match the key |
| 100 and 200 milliseconds | client for REST, and client for gRPC in Rust | the client repeats a call that only reads at most two times, after these pauses | the caller gets the error of the last call |
| about 30 seconds | event stream of a REST client | the client notices a server that does not answer any more after `timeLimit`, but not earlier than this time | one line |
| 60 seconds and 5 seconds | metrics and spans | the program sends metrics and spans to the collector after these times | nothing is dropped, no log line |
| 5 seconds | metrics at the end of a program | a program that stops waits at most this time for its last metrics, and then drops them. A shorter `timeLimit` of the collector ends the wait earlier | one line |
| 2048 spans | spans | the program drops more spans that wait for the collector | one line |
| 2000 combinations | metrics | the program counts a request without its attributes when its metric already has this number of different combinations of attributes | one line each time the program sends its metrics |
| 2 seconds | tools of another program | a program that does not end in this time after its answer or after `timeLimit` is killed. The call returns only then | nothing is dropped, no log line |
| 10,000,000 bytes | tools of another program and `readProgramOutput` | a larger answer or output is refused | the caller gets an error with this number |
| 10 seconds | `readProgramOutput` | the program is stopped after this time | the caller gets an error with this time |
| 10 seconds | `gitFetch` in Go | git is killed when it does not end in this time after Ctrl-C or SIGTERM | the caller gets an error with the signal |

## Errors on request

A test can make a port fail, so an end to end test sees what the program does
when its database is gone. The key `injectErrors` adds this ability to the
program:

```yaml
binary: hello
injectErrors:
  default: false
```

The generator writes one thin layer for each port that can fail: a store, the
events of a store, the client of another program, the source of a token, a port
of the kind `runConcreteFunctions`, and a port with a name and a kind such as
`verifyToken` or `readClock`. A port without a name, such as `kind: readFile`, has
no layer. A port of the kind `callTool` has no layer, because a test can give the
program another executable file in its configuration. A port of the kind
`callInParallel` has no layer, and the wish reaches the ports of each called method.
The generator refuses `default: true`. A program without the key gets no layer.

| Switch | What main does |
|---|---|
| off | main gives the real adapter to the controller and never reads a wish |
| on | main puts the layer around each adapter and prints one warning line on stderr |

The test environment switches the injection on with the variable
`HELLO_INJECT_ERRORS=true`. Never set the variable in production.

A *wish* tells the layer what goes wrong. The wish is a text in JSON. A request
over HTTP carries the wish in the header `forge-injection`, and a command reads
the wish from the variable `FORGE_INJECTION`.

```json
{
  "id": "bread.1",
  "rules": [
    {
      "port": "ChatStore.put",
      "error": "failure",
      "when": "beforeCall",
      "calls": "every"
    }
  ]
}
```

| Key | Meaning |
|---|---|
| `id` | the name of the test. The layer counts the calls of each `id` for itself |
| `port` | the name of the port and its method, such as `ChatStore.getByReference` |
| `error` | the error that the controller gets |
| `when` | `beforeCall` skips the real call. `afterCall` does the real call and loses its answer. Required beside `error` |
| `delay` | a pause before the call, such as `400ms` or `2s`. A rule can hold `delay` without `error` |
| `calls` | `"every"`, or `{"first": 2}` for the first two calls, or `{"rate": 0.5, "seed": 7}` for about half of the calls |

The same `seed` always hits the same calls. The first rule that fits a call
decides. A method that returns the injected error undoes every write of its
stores, also the write of the call with `afterCall`.

| Port | Names of `error` |
|---|---|
| each port in this section | `failure` |
| store | `missing` for `delete` and `update`, `duplicate` for `put` and `update` when a lookup answers `one` |
| client of another program | the name of every error that the other server gives, such as `memoIsUnknown` or `serviceUnavailable`. The program does not know the names of the other server, so a misspelled name is not refused |
| port with a name and a kind, such as `verifyToken` or `readClock` | `refused` |

The program refuses a wish with a mistake before the controller runs, and names
the calls or the errors that exist. A server answers 400 and repeats the wrong part
of the wish to its sender, and a command ends with exit code 1. The answer to a
correct wish never holds the `id`. The log of the server names the `id` for the
error `failure`, except for the source of a token.

A `delay` stops one thread of the server, as a slow database does. Other requests
on that thread wait too, and a server with one processor stands still during the
pause. A `delay` at the method `publish` of a feed also blocks the database of the
transaction. Another write to this database waits, and gets status 503 after 5
seconds.

A wish does not reach the program through gRPC, through UDP or
through a driver written by hand. The layer cannot follow a controller into a
thread that the controller starts.

The crate needs `serde`, `serde_json` and `thiserror` under `[dependencies]`.

## Build script

A cell can need a step before the compiler, such as a gRPC cell that reads its
proto file. The cell names its script in the manifest under `buildScript`. The
script has one function `build_<cell>(out_dir: &std::path::Path)` and no `main`.
The generated `zz_generated_build.rs` at the root calls the function of each cell
in the order of the names, and gives each cell its own directory below `OUT_DIR`.
Two cells with the same proto package therefore never replace the files of each
other. A program without such a cell has no build script.

## Layers in Cargo.toml

`src/lib.rs` mounts each layer behind a feature of Cargo, so `Cargo.toml` declares
the features `layer-types`, `layer-port`, `layer-controller-port`,
`layer-controller`, `layer-adapter`, `layer-driver`, `layer-main` and `default`.
A crate that only one layer may use is optional, and the feature of the layer
lists the crate. The guide of the engine layer-check shows the block.

The crate `serde_json` needs the feature `float_roundtrip`. Without this feature
serde_json reads some numbers with 16 or 17 digits wrongly and changes their last
digit. Every generator that writes code with
`serde_json` refuses a `Cargo.toml` without the feature:

```toml
serde_json = { version = "1", features = ["float_roundtrip"] }
```

A program that takes the version from its workspace writes the feature into its
own `Cargo.toml`, because the generators read only this file:

```toml
serde_json = { workspace = true, features = ["float_roundtrip"] }
```

`clippy.toml` is a symbolic link to `zz_generated_clippy.toml`:

```sh
ln -s zz_generated_clippy.toml clippy.toml
```

## Keys of the configuration

The generator writes `zz_generated_config_spec.yaml`, and the config generator
writes the loader from this file.

| Key | Holds |
|---|---|
| `<setting>` | one setting of `controllers.yaml` |
| `<domain>_storage` | the storage of all stores of this domain, `sqlite` or `memory` |
| `<domain>_storage_sqlite_path` | the sqlite file of this domain, required with the storage `sqlite` |
| `<domain>_storage_sqlite_create_missing_tables` | whether a start creates the tables that a sqlite file with other tables lacks, with the default `false` |
| `<domain>_storage_memory_capacity` | the most rows of each table of this domain in memory |
| `<port>` | the name of the adapter for this port |
| `<adapter>_<field>` | one field of an adapter |
| `<adapter>_default_operation_time_limit` | the time limit of each operation of an adapter that waits for an answer, `defaultOperation.timeLimit` in the `adapterPolicy` gives the default |
| `<adapter>_max_concurrent_calls` | the limit of calls at the same time, `maxConcurrentCalls` in the `adapterPolicy` gives the default. The key exists only when the wiring has the number |
| `driver_<driver>` | whether the driver starts |
| `<driver>_<field>` | one field of a driver |
| `<driver>_open_requests` | the largest number of open requests of a server, `openRequests` in the wiring gives the default |
| `<driver>_request_time_limit` | the longest time until a request to a server has arrived, `requestTimeLimit` in the wiring gives the default |
| `healthAddr` | address of the health checks, with the default `0.0.0.0:8081` |
| `inject_errors` | whether a test can make a port fail, exists only with `injectErrors` in the wiring |

Two owners that give the same key are refused by name. A required field of an
adapter is required only while the configuration picks this adapter. A field with
`secret` carries `x-secret: true`, and chart-gen reads such a value from a secret
of Kubernetes. The field `addr` of a driver that listens carries
`x-listen-protocol` with the value `TCP` or `UDP`, and chart-gen makes a port of
the address. `info` holds the name of the binary, and the version and the
description of `forge-dev.yaml`.

## Main

Main loads the configuration, builds the adapters, builds the controllers and
starts each enabled driver. A driver gets its configuration and the controllers
of the methods that its manifest lists under `calls`. The controllers are sorted
by the name of the trait. Main refuses to start when every driver is disabled.

Main returns exit code 0 after every driver ended without an error. Main prints
the error with every cause and returns exit code 1 when the configuration, an
adapter or a driver fails. The first driver that fails stops the whole program, so
a supervisor such as Kubernetes starts the program again.

A program with an `x-secret` setting prints the word `hidden` in place of the
value in every error of main and of a controller. The rule also covers the log of a
server, the crash of a command or of a request, and an error that an adapter written
by hand gives. The text of a crash still names the file and the line of the mistake.

Some secrets stay visible, so do not print them:

- a secret in the crash of a goroutine that your own Go code starts, because no
  generated code can catch this crash
- a secret inside of a struct that your Go code gives to `log/slog`
- a secret in another encoding, such as base64 or the percent encoding of a URL
- a secret that arrives in a request
- a single line of a secret with several lines, when the line has fewer than 8 bytes

A client that sends the exact text of a secret can read `hidden` in a refusal
that repeats the text. A client can therefore test a guess, so use a long and
random secret.

Main stops after the signal SIGTERM or after Ctrl-C and returns exit code 0. A
driver of rest-rust or grpc-rust-tonic first answers its open requests, and a driver
of tui-rust restores the terminal. Main drops every other driver at its next await.
A driver written by hand gets the same message with `drains: true` in its cell
manifest and a function `stop_with`. The requests end at most 5 seconds after the signal,
also when a controller still works. Main then logs one line for each HTTP or gRPC request
and for each event stream that still runs. An HTTP request runs until its complete
answer is sent, so a client that reads a large answer slowly also gives a line. The
line contains the operation and the limit of 5 seconds. A server that fails while the program stops gives
exit code 1.

The complete stop has up to two parts, in Go and in Rust:

| Part of the stop | Longest time |
|---|---|
| the open requests | 5 seconds. A server in Go waits up to 500 milliseconds more until your code has noticed the end of its requests |
| the last events of the table `outbox`, together with the last metrics and traces | 5 seconds, or the `timeLimit` of the collector when it is longer |

A stop with a `timeLimit` of 5 seconds therefore takes at most 10.5 seconds. A sqlite file
that another program keeps locked can add up to 10 seconds. Give the process at least
this time before you kill it. Kubernetes waits 30 seconds by default, and the key is
`terminationGracePeriodSeconds`.

A crash outside of a request ends the whole server with the exit code 1, in Go and in
Rust. Such a crash can happen in a driver, in the health checks or in the part that sends
the events. The log gets the text of the crash first. A crash while the server answers a
request ends only this request.

A crash in code that you start beside the server follows the rules of the language. A
crash in a goroutine that your own Go code starts ends the program with the exit code 2. A
crash in a thread that your own Rust code starts ends only this thread.

Main builds each driver with one struct, also a driver written by hand. For the driver
`LineDriver` main calls `LineDriver::new(LineDriverParts { .. })`. The struct
`LineDriverParts` holds the configuration in `config` and one field for each
controller, such as `note_controller`. A driver with the key `metrics` in its cell
manifest also gets the fields `random_number` and `now`.

Main needs the public crate `anyhow`. Main needs the crate `tokio` when the wiring
names a driver, and when a command builds a store, a client or a port with a name.
The generator refuses a `Cargo.toml` that misses a crate of main.

## Health checks

A program whose driver declares `protocol` in its cell manifest answers two paths
over HTTP on the setting `healthAddr`. The drivers of rest-rust, grpc-rust-tonic
and udp-rust declare the key. A command line, a language server and a terminal
interface have no health checks.

| Moment | `/healthz` | `/readyz` |
|---|---|---|
| main builds the adapters and opens the ports | 200 `ok` | 500 `not ready` |
| every enabled driver listens | 200 `ok` | 200 `ok` |
| after SIGTERM or Ctrl-C, while open requests end | 200 `ok` | 500 `not ready` |

The health checks have their own thread, so a controller that blocks every thread
of the servers does not stop the answers. An answer never holds the cause of a no.
The program logs one line for each check that it ends without an answer.
The program ends with an error when another program uses the address. Two servers
on one machine therefore need two addresses, for example
`MEMO_HEALTH_ADDR=127.0.0.1:0` for a free port. The name `health` is not free for
an own driver.

## Tool with commands

The driver of cli-rust-clap in `src/driver/cli` declares the commands of the
program in its manifest. Main then holds one function for each command and picks
the function by the first argument, so one program holds the commands and the
servers. At most one cell declares commands, and `name` in its `forge-dev.yaml`
equals `binary`.

```yaml
binary: memo
drivers:
  rest:
    enabled: true
    limits:
      openRequests: 256
      requestTimeLimit: 30s
```

| Call | Meaning |
|---|---|
| `memo write` | runs one command of `cli.yaml` |
| `memo show friday` | gives the command `show` the argument `friday` |
| `memo serve` | starts the servers, and exists only when the wiring names a driver |
| `memo --help` | lists the commands |

The language server of lsp-rust in `src/driver/lsp` adds the command `lsp`,
such as `menu lsp`. An editor starts this command. `wiring.yaml` does not name the
driver, because the command starts the server. A program with a language server
needs a cell with commands.

Each command loads only its own keys. The config schema carries `x-commands`,
and configgen-gen writes one loader for each command. A missing key of the
server therefore never stops a command. The flag of a setting works before and
after each command.

A command builds the controller that it calls and the ports of this controller,
and nothing else. A program with a method that changes something also builds
`StateController` for each command. `StateController` warns after a run that
stopped, and the next command that changes something repairs the run.

A command with `formatting` hands its answer to `FormattingController`. The
controller chooses the port `Formatter` of the format that the user named, and
hexagonal-rust writes one adapter for each format. A program without `formatting`
gets none of these files.

Main prints the name of the program in front of an error. A tool without a
server needs no `tokio` when its controllers list no store, no client and no
port with a name.

