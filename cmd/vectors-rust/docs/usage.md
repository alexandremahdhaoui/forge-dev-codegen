# vectors-rust

A forge-dev generator that turns declared behavior into Rust tests. The file
that `wiring.specPath` names decides between two forms.

| Form | The file holds | Written |
|---|---|---|
| cases of a tool | a map from the name of a case to the case | `e2e/zz_generated_cases.rs`, one program that runs each case with the real binary |
| vectors of a service | the list `cases` | `tests/zz_generated_vectors.rs`, one test for each vector |

The generator takes no `openapi`, no `proto` and no `layout`. The drivers in
`src/driver` name their documents, and `controllers.yaml` holds the
controllers.

## Cases of a tool

A tool is a program with the driver `src/driver/cli` of `cli-rust-clap`. The
cell of the cases is the directory `e2e` beside `src`.

```yaml
name: memo
kind: vectors
language: rust
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/vectors-rust
wiring:
  specPath: ./cases.yaml
```

The crate builds the program of the cases as a cargo example. The generator
refuses a crate without these lines in `Cargo.toml`.

```toml
[[example]]
name = "cases"
path = "e2e/zz_generated_cases.rs"
```

### cases.yaml

`cases.yaml` maps the name of a case to the case. `vectors-rust` refuses a case
with `steps`, because only the runner `e2e-test-runner` plays stories.

```yaml
write_replaces_the_memo:
  files:
    memoDir/today.txt: "buy milk\n"
  run:
    - write
    - --text=buy bread
  stdin: "y\n"
  expect:
    stdout: "change {memoDir}/today.txt\n  - buy milk\n  + buy bread\nPerform this change? [y/N] Done\n"
    files:
      memoDir/today.txt: "buy bread\n"
    modes:
      memoDir/today.txt: "600"
write_refuses_an_empty_text:
  after: write_replaces_the_memo
  run:
    - write
    - --text=
  expect:
    exit: 1
    stderr: "memo: Nothing changed: the memo \"today\" has no text\n"
```

| Key | Meaning |
|---|---|
| `after` | the name of a case that runs first in the same directory |
| `files` | the files before the run, a map from a path to a text |
| `run` | the command and its words |
| `stdin` | the text that the user types |
| `expect.stdout` and `expect.stderr` | the complete output, a missing key means no output |
| `expect.exit` | the exit code, a missing key means 0 |
| `expect.files` | each file that the run creates or changes with its new text, and `null` for a file that the run removes |
| `expect.modes` | the mode of a changed file, a missing entry means `"644"` for a file in `expect.files`. A file that appears only here keeps its text and changes its mode |
| `editor` | the steps of a person in an editor, only for the command `lsp` that starts the language server |

A path starts with a parameter that has `format: directory`, such as
`memoDir/today.txt`. A parameter with `format: program` is a path of its own,
and its text is the script that answers in place of the program. `{memoDir}`
in `run` and in an expected text stands for the directory of the case.

A port can also declare a program or a directory in its own `config`. The name of
such a place is the name of the entry in `zz_generated_config_spec.yaml`, such as
`forge_program_system_forge` for the entry `forge` of the port `ForgeProgram`
with the adapter `system`.

`run` takes the arguments of the command as words without a flag, such as
`run: [show, friday]`. `run` also takes each flag of the command and the flags
that `wiring.yaml` adds, such as `--memo-store` and `--sqlite-path`. A file of
the case can hold the database of the server, for example
`run: [show, "--sqlite-path={homeDir}/server.db"]`. A run with `--help` or
`-h` proves nothing to `forge-lint`.

Each case gets its own directory. Every parameter with `format: directory` or
`format: program` points into this directory through its environment variable.
Before the run only the directory of `HOME` and the directories of the
declared files exist, as in the home directory of a new user. The run also
sees `PATH`, and it sees `USER` and `LOGNAME` with a marked value when the
tool does not declare them. Each of these events fails the case.

- A file changes its text or its mode, and the case does not list the file.
- A new directory has another mode than 755, or an old directory changes its
  mode.
- The run creates a file outside of the directory of the case.
- `stateDir` holds a file that the generated code never writes, or the list
  `stateDir/written.json` does not agree with the files on the disk.
- `stateDir` has another mode than 700, or a file in `stateDir` has another
  mode than 600.
- The run does not end within 60 seconds.
- The run leaves a process behind.

Every text of `cases.yaml` is UTF-8. A binary file stands in `files` or in
`expect.files` as `!!binary` with its bytes in base64.

### Steps in the editor

A program with a cell of `lsp-rust` has the command `lsp`, which starts its
language server. A case for this command lists the steps of a person in the key
`editor`. The case plays the steps against the real server, as an editor does.

```yaml
a_week_knows_the_dishes:
  files:
    menuDir/menu.yaml: |
      dishes:
        soup: {}
    menuDir/weeks/one.yaml: |
      monday: stew
  run:
    - lsp
  editor:
    - open: menuDir/weeks/one.yaml
      findings:
        - '1:9-13 unknown-name: the dish "stew" is unknown, the dishes are soup'
    - complete: '1:9'
      offers:
        - '1:9-13 "soup"'
    - change: |
        monday: soup
      findings: []
    - save: true
      findings: []
    - jump: '1:9'
      targets:
        - menuDir/menu.yaml:2:3-7
```

A step has one action and the expected answer.

| Action | What the person does | Answer |
|---|---|---|
| `open: FILE` | opens a file of the case, or returns to a file that is already open | `findings` and `otherFindings` |
| `change: TEXT` | replaces the whole text of the file without saving | `findings` and `otherFindings` |
| `save: true` | saves the file | `findings` and `otherFindings` |
| `complete: 'LINE:COLUMN'` | asks for suggestions at a place | `offers` |
| `jump: 'LINE:COLUMN'` | jumps to the definition of the name at a place | `targets` |
| `act: NAME` | chooses an action of `lsp.yaml` in the menu of the editor | `opens` or `message` |

Every action except `open` works in the file of the last `open`. A line and a
column start at 1, and a column counts characters. The second column of a range
is the first column after the range.

| Answer | Form of an entry |
|---|---|
| `findings` | `LINE:COLUMN-COLUMN RULE: MESSAGE`, all findings of the file after the step |
| `otherFindings` | a map from another open file to its findings, only for a file whose findings change in this step |
| `offers` | `LINE:COLUMN-COLUMN "TEXT" DESCRIPTION`, the range that the suggestion replaces and the new text |
| `targets` | `FILE:LINE:COLUMN-COLUMN` |
| `opens` | the place that the editor shows after the action, in the form of a target |
| `message` | the text that the editor shows after the action |

`findings: []` means that the server checks the file and finds nothing. A step
without `findings` means that the server sends no report for the file, which is
the right answer for a file that does not belong to the server.

A step ends when the server is finished, so a slow check on save cannot add a
finding after its step. The server reports each check with the message
`$/progress` of the language server protocol, and the step waits for the end of
this progress. A step fails when the server still checks after 10 seconds.

The editor opens each directory parameter that holds a file of the steps as a
project. The editor writes the text to the disk when the person saves, and the
case does not list this file in `expect.files`. At the end the editor stops the
server, and the server must end with the exit code 0. A case with `editor` takes
no `stdin`, no `expect.stdout` and no `expect.exit`. The whole key `expect` can
be missing. `Cargo.toml` needs the crate `serde_json`.

### The stage

The stage builds the program and starts the cases in one bubblewrap sandbox.
The sandbox holds no home directory of the user, no network and no Windows
program, and a run can write only to `/tmp`. The program of the cases checks
the sandbox and starts no case when one of these doors is open. The stage
fails when `bwrap` is missing.

```yaml
test:
  - name: e2e
    runner: forge://generic-test-runner
    spec:
      command: sh
      args:
        - -c
        - >-
          umask 022 && cargo build --target-dir target --bins --example cases &&
          exec bwrap --unshare-all --die-with-parent --new-session --clearenv
          --ro-bind / / --dev /dev --proc /proc
          --tmpfs /home --tmpfs /root --tmpfs /mnt --tmpfs /run --tmpfs /tmp
          --ro-bind target/debug /tmp/target
          --remount-ro /home --remount-ro /root --remount-ro /mnt --remount-ro /run --remount-ro /dev
          --chdir /tmp /tmp/target/examples/cases
```

`forge-lint` accepts this stage and the stage of `e2e-test-runner`, an engine
that plays the same `cases.yaml` without generated code. The build directory
`target` can have another path in both places. `forge-lint` also reports each
command, parameter, enum value, declared error and change without a case.

## Vectors of a service

A vector is one request to a driver and the answer that the driver must give.
The test builds the generated driver, puts a mock in the place of each
controller, sends the request and compares the answer. The mock also compares
the input that the driver hands to the controller.

The cell of the vectors is the directory `tests` beside `src`, because cargo
builds the tests of this directory.

```yaml
name: greeter
kind: vectors
language: rust
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/vectors-rust
wiring:
  specPath: ../.forge/spec-cache/cases.json
```

`name` is the name of the crate. The document is YAML or JSON.

```yaml
cases:
  - case: a_greeting_is_created
    operation: createGreeting
    input:
      name: Ada
      mood: calm
      tags: []
    controllerReply:
      greetingId: g1
      name: Ada
    expectedStatus: 201
    expectedBody:
      greetingId: g1
      name: Ada
  - case: a_taken_name_is_a_conflict
    operation: createGreeting
    input:
      name: Ada
      mood: calm
      tags: []
    expectedStatus: 409
    expectedErrorSubstring: Ada
```

| Key | Meaning |
|---|---|
| `case` | the name of the test, a name that Rust accepts for a function |
| `operation` | an `operationId` of a cell of `rest-rust`, `grpc_` with the name of an rpc of a cell of `grpc-rust-tonic`, or `udp_` with the name of an rpc of a cell of `udp-rust` in snake case |
| `input` | the request, with the names of the API document or of the proto document. The generator puts each value into the path, the query or the body |
| `controllerReply` | the answer of the mock, with the names of the document. `{}` stands for an answer without a field |
| `expectedStatus` | the status of HTTP that the driver answers |
| `expectedBody` | the properties that the body must hold, other properties are allowed. `<uuid>` accepts each UUID |
| `expectedError` | the kind of the error that the controller answers |
| `expectedErrorSubstring` | a part of the message that the client reads |
| `bearer` | the ticket in the header `authorization` |
| `subject` | the id of the person that the ticket names |
| `hello` | the fields of the hello that opens a session of UDP before the test |
| `session` | `unknown` for a datagram of a session of UDP that is not open |

A vector has `controllerReply` or a refusal, never both. An unknown key, an
unknown field and a missing field are refused by name.

### Fields that the document does not carry

`layout.calls` of the driver connects the document with a method of
`controllers.yaml`. A field of the answer type that the document does not
carry gets an empty value in the mock, such as `0` or an empty text. The
client never reads this field.

### Refusals of the driver

A driver refuses a request before the controller runs in three cases.

- A required query parameter is missing.
- A value breaks a bound of the document, such as `minLength`.
- The type in `controllers.yaml` cannot hold the value, for example a text
  that is not in the enum.

The mock then expects no call. A vector for REST names the status of the
refusal and leaves `expectedError` out. A vector for gRPC or for UDP names
`expectedError: Invalid`.

### Refusals of the controller

`expectedStatus` names the kind of the error when only one kind has this
status. `expectedError` names the kind in every other case.

| `expectedError` | Status of HTTP | Code of gRPC |
|---|---|---|
| `Authentication` | 401 | `Unauthenticated` |
| `Authorization` | 403 | `PermissionDenied` |
| `NotFound` | 404 | `NotFound` |
| `Invalid` | the invalid status of the operation, 422 or 400 | `InvalidArgument` |
| `Semantic` | 409 | `FailedPrecondition` |
| `RateLimited` | 429 | `ResourceExhausted` |
| `Unavailable` | 503 | `Unavailable` |
| `NotImplemented` | 501 | `Unimplemented` |

The mock answers with an error of `controllers.yaml` that has this kind and
whose message can hold `expectedErrorSubstring`. A text in a value, such as
`{id}`, is possible too. The generator refuses the vector when no error fits.

### Tickets

An operation with `x-auth: bearer` reads a ticket. The test uses the real
`AuthenticationController` with a port that knows only the ticket of the
vector.

| Vector | Meaning |
|---|---|
| `bearer` and `subject` | the ticket is valid, and the controller receives the subject |
| `bearer` and `expectedError: Unauthenticated` | the port refuses the ticket, and the controller never runs |
| `expectedError: Unauthenticated` without `bearer` | the request has no ticket |
| `bearer`, `subject` and `expectedError: Authentication` | the ticket is valid, and the controller refuses the person |

A 401 of such an operation needs `expectedError`, because it has two possible
reasons.

### Streams

An operation that answers `text/event-stream` takes one event as
`controllerReply`. The test compares the first event of the stream with
`expectedBody`.

### gRPC

```yaml
cases:
  - case: grpc_a_meeting_opens
    operation: grpc_Open
    input:
      host:
        name: Ada
      mood: calm
    controllerReply:
      host:
        name: Ada
  - case: grpc_an_unknown_meeting_is_refused
    operation: grpc_Open
    input:
      host:
        name: Ada
      mood: calm
    expectedError: NotFound
    expectedErrorSubstring: g1
```

The test starts the driver on a free port, sends the message and compares the
reply with `controllerReply`. A missing field has the default value of proto3.
A field of the type `bytes` holds a text in base64. A vector for gRPC has no
`expectedStatus`, no `expectedBody` and no ticket.

### UDP

```yaml
cases:
  - case: a_hello_opens_a_session
    operation: udp_hello
    input:
      sessionId: 0123456789abcdef
      secret: open
    controllerReply:
      greeting: welcome
  - case: a_wrong_secret_opens_no_session
    operation: udp_hello
    input:
      sessionId: 0123456789abcdef
      secret: wrong
    expectedError: Authentication
  - case: a_move_has_no_answer
    operation: udp_move
    hello:
      secret: open
    input:
      sessionId: 0123456789abcdef
      x: 1
    controllerReply: {}
  - case: a_move_of_an_unknown_session_is_dropped
    operation: udp_move
    session: unknown
    input:
      sessionId: 0123456789abcdef
      x: 1
  - case: a_count_reaches_its_session
    operation: udp_count
    hello:
      secret: open
    input:
      sessionId: 0123456789abcdef
    controllerReply:
      total: 7
```

`sessionId` holds the session id of the datagram, a text with 16 characters of
ASCII. The other fields of `input` are the fields of the message.

A driver whose layout names a hello knows sessions. A vector for such a driver
carries `hello` and opens the session with these fields, or it carries
`session: unknown`. The operation of the hello itself has neither key.

An operation whose controller method gives a stream is an event. The input of
an event holds only `sessionId`, and `controllerReply` holds the event that the
server sends.

| Vector | The driver sends |
|---|---|
| `controllerReply` | one datagram with this message to this session |
| `controllerReply: {}` for a reply message without a field | nothing |
| `expectedError` | nothing |
| `session: unknown` | nothing |

A vector for the rpc in `layout.goodbye` sends the goodbye twice. The controller
must run once, so the vector proves that the first goodbye ended the session.

```yaml
cases:
  - case: a_goodbye_ends_the_session_once
    operation: udp_goodbye
    hello:
      secret: open
    input:
      sessionId: 0123456789abcdef
    controllerReply: {}
```

After the datagrams of the vector the test sends a health probe. The driver
answers the datagrams in their order, so the answer to the probe proves that
the driver sent nothing before it.

## What the crate needs

```toml
[dev-dependencies]
mockall = "0.15"
tower = "0.5"
```

Only a vector for REST needs `tower`. The other crates of the tests are the
dependencies of the drivers.
