# Upgrade a Rust program to controllers.yaml

A Rust program needs a new file and new directories before the current generators accept the program. The old layout described the program inside the API document, and each cell held its own controllers. The new layout describes the program once in `controllers.yaml`, and the generators contain no code for the old layout. Follow the steps below for each program.

## Steps

1. Write `controllers.yaml` beside `Cargo.toml`. The guide of `hexagonal-rust` explains each key.
2. Remove the `x-` keys of the program from the API document.
3. Move each cell to its new directory and change its `forge-dev.yaml`.
4. Move the code of each controller to `src/controller` and use the types of `controllers.yaml`.
5. Add the features of the layers to `Cargo.toml`. The guide of `layer-check` shows the block.
6. Change the steps and the stages in `forge.yaml`.
7. Delete the old directories and run `forge build` and `forge test-all`.

## Directories

| Old place | New place |
|---|---|
| `src/rest`, `src/grpc`, `src/udp`, `src/tui` and `src/cli` | the same name below `src/driver` |
| a cell for a client, such as `src/identity_client` | `src/adapter/identity_client` |
| the client half of a cell with `side: both` | a second cell, such as `src/adapter/greeter_client` |
| `src/rest/controller/note_controller.rs` | `src/controller/note_controller.rs` |
| a file that `layout.helpers` listed | `src/util` for a pure function, or a controller for a product rule |
| `vectors/forge-dev.yaml` | `tests/forge-dev.yaml` |

`goldenpath-lint` refuses every old place and names the new place.

## Keys that moved

| Old key | New key |
|---|---|
| `x-controller` in the API document | `layout.calls` in the `forge-dev.yaml` of the driver |
| `x-ports` in the API document | `ports` of the controller |
| `x-store` in the API document | an entry of `stores` |
| `x-stream` in the API document | `stream` of the method |
| `x-secret` in the API document | `x-secret: true` on the field of a type |
| `layout.cells` with the entry `rest` | the entry `driver/rest` |
| `layout.side` | the directory decides, `src/driver` is a server and `src/adapter` is a client |
| `layout.helpers` | the generator reads the files of `src/util` |
| `layout.ports.TicketVerifier` | the block `login` |
| `layout.gate` of a UDP cell | a port of the kind `verifyToken` |
| `layout.push` of a UDP cell | `stream` of the method |
| `openapi`, `proto` and `layout` of the vectors | the generator reads the drivers |

`x-auth` stays in the API document, and the method carries `subject: true`.

A path in `specPath` starts one directory deeper than before.

## Code of a controller

A controller receives and answers the types of `controllers.yaml`. The driver converts between these types and the messages of the API document. The generator refuses a difference that no mapping in `layout.calls` explains.

The program has one error type with the name `ControllerError`. The generator writes one function for each entry of `errors`, for example `ControllerError::note_is_unknown()`.

A UDP controller never sees a network address. The controller answers a type or gives a stream, and the driver sends the messages.

## Behavior that changed

- An error answer of a REST server has the form of RFC 9457 with the content type `application/problem+json`. `type` holds `/errors/` and the name of the entry, `detail` replaces `message`, and `title` and `status` stand beside them. Each value of the message has its own field. The guide of `rest-rust` shows the three kinds of answers.
- A REST driver never repeats a sent value in its answer. The answer to a wrong request has the type `/errors/requestNotValid`, and the list `errors` names every wrong value.
- A standard error has no name of its own any more. `loginMissing` and `loginRefused` are the standard error 401, `pathNotFound` is 404, `methodNotAllowed` is 405, `bodyTooLarge` is 413, `contentTypeNotJson` is 415, `internalError` is 500 and `unavailable` is 503. A program that compares `error_type` uses `unauthorized`, `notFound`, `internalServerError` or `serviceUnavailable`.
- An entry of `errors` has the keys `httpStatus`, `message` and `retryAfter`, and the key `kind` is gone. A wrong request always gets the status 400. A value of a message has a name with at least three letters, such as `{memoTitle}`, and `{title}`, `{type}`, `{status}` and `{detail}` are refused.
- `ControllerError` has the function `answer` in place of `http_status`. `answer` returns the status, the title and the values of the error.
- A SQLite file of a store and its journal files have the mode 0600 on Unix. The program changes the mode of an existing file at the start. The start fails when the file belongs to another user and has another mode. A directory and a file that is no SQLite database keep their mode, and the program refuses them.
- The path of a SQLite file is a plain path or `:memory:`. The program refuses a URI.
- The program overwrites a deleted row in a SQLite file. Run `VACUUM` once on each existing file after the update, for example `sqlite3 hotel.db VACUUM`, because the program never overwrites text that an older version deleted. The program switches a file in the journal mode WAL back to the rollback journal at the start, because WAL keeps deleted text in a second file. The guide of `hexagonal-rust` lists the places where a copy can stay.
- The program creates an index for each page lookup of a store at the next start.
- Each store has the key `storage` with the name of its domain, and all stores of a domain live in one database. `storage` in `wiring.yaml` names the default storage of each domain, and an entry of `ports` for a store is refused. The settings of a table, such as `--stay-store` and `--stay-sqlite-path`, are gone. The user sets `--hotel-storage` and `--hotel-storage-sqlite-path` for the domain `hotel`, and the path has no default. The guide of `hexagonal-rust` describes how to move the rows of an older file.
- The program refuses to start with a SQLite file that holds other tables and lacks a table of the domain. The message names the file and each missing table. The right file can lack a table when a new version of your program has a new table, when two domains share the file or when a second program shares the file. Start the program once with `--hotel-storage-sqlite-create-missing-tables` for the domain `hotel` in each of these cases. The program always refuses a file with a view in place of a table. A handwritten test that builds the configuration of a sqlite store in Rust adds the line `create_missing_tables: false`. An e2e case with a SQLite file needs a file with every table of the domain.
- A program with a REST, gRPC or UDP server records metrics and traces. `wiring.yaml` needs the entry `Observability` below `ports` with `default: observability_directory` and a `timeLimit` below `adapters.observability_collector.adapterPolicy.defaultOperation`, for example `timeLimit: 5s`. `Cargo.toml` or `go.mod` needs the libraries of OpenTelemetry, and the generator names each missing library. The server then writes the files `metrics.jsonl` and `traces.jsonl` into the directory `observability` below the directory where the server starts. The files grow with each request, and nothing deletes them. The guide of `hexagonal-rust` describes both under `Metrics and traces`.
- A program with a server sends the events of the table `outbox` through the port `Observability` and deletes them 24 hours after the confirmation. The adapter `observability_directory` writes them into the file `events.jsonl`, and a script moves this file away before the disk is full. A sqlite file whose table `outbox` has no column `confirmedAt` stops the start. Change such a file once while no program uses it, for example with `sqlite3 hotel.db "ALTER TABLE outbox ADD COLUMN confirmedAt TEXT; CREATE INDEX outbox_confirmed_at ON outbox (confirmedAt);"`. The name `Outbox` of a controller is reserved. The guide of `hexagonal-rust` describes the settings of a collector that loses no event.
- `new` of a driver takes one struct in place of one argument for each controller. For example, `HttpDriver::new` takes `HttpDriverParts` with the fields `config`, `random_number`, `now`, one field for each controller and `observability_controller`. The structs of the other drivers are `GrpcDriverParts`, `UdpDriverParts`, `TuiDriverParts` and `LspDriverParts`. A driver written by hand needs such a struct too, for example `LineDriverParts` for `LineDriver`.
- Each answer of a REST or gRPC server has the request id in `x-request-id`. An answer of a REST server does not contain `traceparent` any more.
- A program with a REST, gRPC or UDP server writes each log line as one JSON object to stderr, with the keys `time`, `service`, `version`, `severityText`, `body`, `traceId`, `spanId` and `attributes`. A script that searches the lines reads the text from `body`. A command still writes plain text. The guide of `hexagonal-rust` describes the keys under `Log lines`. A Rust adapter written by hand prints with `types::logs`, and a Go adapter with `internal/util/logs`.
- A REST or gRPC server writes one log line at the end of each request, with the operation, the status, the duration and the UUID of a user who logged in. A UDP server writes one line at the start and one at the end of each session. The log grows with each request.
- A method can change the tables of only one domain, because a transaction cannot span two databases.
- `testenv-sqlite` reads the domains from `controllers.yaml`, creates one file for each domain in its list `storage` and exports a variable such as `STORAGE_HOTEL_PATH`.
- A program with a secret never prints a wrong command, a wrong argument or a wrong name of an adapter. An address that the program cannot read stays hidden in every program.
- A driver may not call a function that reads or changes files, that starts a program or that creates a random value. A controller does this work through a port, for example a port of the kind `createUuid`.
- An entry of `ports` in `wiring.yaml` has the keys `default` and `adapters`. `default` chooses between several adapters, and `adapters` holds the `adapterPolicy` of an adapter. The generator refuses `default` for a port with only one adapter and an entry for a port that no controller uses.
- `timeLimit` in `wiring.yaml` stands below `defaultOperation` in the `adapterPolicy` of the adapter, because the number counts for each operation of the adapter. The generator refuses every old place, for example with `write timeLimit below ports.HotelClient.adapters.hotel_client.adapterPolicy.defaultOperation`. The flag `--hotel-client-time-limit` is now `--hotel-client-default-operation-time-limit`, and the variable `HOTEL_HOTEL_CLIENT_TIME_LIMIT` is now `HOTEL_HOTEL_CLIENT_DEFAULT_OPERATION_TIME_LIMIT`.
- The generator writes `zz_generated.adapter_policies.yaml` beside `wiring.yaml`. The file lists the final numbers of each operation of another program. Commit the file, and a review shows each changed number.
- `timeLimit` is required for the adapter `system` of a port of the kind `callTool`. A call ended after 25 seconds before, so `timeLimit: 25s` keeps the old behavior. The new setting has a flag, such as `--other-desk-system-default-operation-time-limit`.
- A function of a port of the kind `callTool` takes one struct in Rust and no longer one argument for each value. For example, `lint(&path, None)` becomes `lint(LintInput { path, text: None })`, and the struct stands in the module of the port. The number of values of a tool has no effect on `clippy` any more.
- A client accepts the optional key `maxConcurrentCalls` in its `adapterPolicy`. Without the key, a client makes every call at once, as before. A handwritten test that builds the configuration of a Rust client adds the line `max_concurrent_calls: None`.
- A program names all missing and all wrong settings in one message, with one line for each setting. `ConfigError` of Rust has the new variant `Several` for more than one mistake. The guide of `configgen-gen` describes the mistakes that stop the program alone.
- A second YAML document after `---` in one file is refused.
- The generator adds the setting `homeDir` when a default names `{homeDir}`, and refuses a line in `settings` that repeats this setting.
- The generated main needs the crate `anyhow`. A program with a driver or with a command that uses a port needs the crate `tokio` too. The generator refuses a `Cargo.toml` without these crates and names the missing crate.
- Some configuration keys have a new name, because an adapter takes the name of its store or its port. Compare `zz_generated_config_spec.yaml` before and after the upgrade.

## Checks

`forge-lint` refuses a Rust crate without a stage for `goldenpath-lint` and a stage for `layer-check`. Each cell needs its own step with `forge://forge-dev`, and the step of the root comes after the steps of the cells.
