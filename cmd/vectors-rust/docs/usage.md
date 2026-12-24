# vectors-rust

A forge-dev generator that turns declared behavior into rust tests. The
generator has two forms.

| Form | Declared in | Written |
|---|---|---|
| cases of a tool | the file `cases.yaml` that `wiring.specPath` names | `zz_generated_cases.rs`, one program that runs each case with the real binary |
| vectors of a service | the transports of the service and a vectors document | `app/tests/zz_generated_vectors.rs`, one async tokio test per vector case |

A `forge-dev.yaml` that holds both is refused by name.

## Cases of a tool

A tool is a program with a command cell of `cli-rust-clap`. The cell of the
cases is the directory `cases` beside `src`.

```yaml
name: memo
kind: vectors
language: rust
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/vectors-rust
wiring:
  specPath: ./cases.yaml
```

`layout.cell` names the module of the command cell and defaults to `cli`. The
crate builds the program of the cases as a cargo example. The generator
refuses a crate without these lines in `Cargo.toml`.

```toml
[[example]]
name = "cases"
path = "cases/zz_generated_cases.rs"
```

### cases.yaml

`cases.yaml` maps the name of a case to the case.

```yaml
write_replaces_the_memo:
  files: { memoDir/today.txt: "buy milk\n" }
  run: [write, "--text=buy bread"]
  stdin: "y\n"
  expect:
    stdout: "change {memoDir}/today.txt\n  - buy milk\n  + buy bread\nPerform this change? [y/N] Done\n"
    files: { memoDir/today.txt: "buy bread\n" }
    modes: { memoDir/today.txt: "600" }
write_refuses_an_empty_text:
  after: write_replaces_the_memo
  run: [write, --text=]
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

A path starts with a parameter that has `format: directory`, such as
`memoDir/today.txt`. A parameter with `format: program` is a path of its own,
and its text is the script that answers in place of the program. `{memoDir}`
in `run` and in an expected text stands for the directory of the case.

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

### The stage

The stage builds the program and starts the cases in one bubblewrap sandbox.
The sandbox holds no home directory of the user, no network and no Windows
program, and a run can write only to `/tmp`. The program of the cases checks
the sandbox and starts no case when one of these doors is open. The stage
fails when `bwrap` is missing.

```yaml
test:
  - name: cases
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

`forge-lint` accepts only this stage. The build directory `target` can have
another path in both places. `forge-lint` also reports each command,
parameter, enum value, declared error and change without a case.

## Vectors of a service

The generator reads the transports that a service declares and a vectors
document.

## A service declares the transports it carries

Three surfaces, each optional and each read only when the cell declares it.

| Surface | Declared by | Case prefix |
|---|---|---|
| REST | `openapi.specPath` | the `operationId` |
| UDP | `proto.specPath` | `udp_` |
| gRPC | `layout.grpcProto` | `grpc_` |

An absent OpenAPI document means the service carries no REST, and the
emitted file holds no axum import. The same holds for an absent datagram
proto and an absent grpc proto. A cell declaring none of the three is
refused by name, because a vectors cell with nothing to drive is a
mistake.

forge-dev never writes outside the engine directory. So the app crate holds
its own cell at its root.

```yaml
name: songe-hello
kind: vectors
language: rust
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/vectors-rust
openapi:
  specPath: ./.forge/spec-cache/hello.v1.yaml
layout:
  appDir: .
  vectors: ./.forge/spec-cache/cases.json
```

The `generate` tool takes the normalized forge-dev model. `name` is the
service, it names the `<name>-core` and `<name>-app` crates the generated
tests import. `openapiSpec` is the OpenAPI document, the same one
`hexagonal-rust` reads to emit the driver and the controller trait this
engine tests against. `vectors` is a JSON document holding one `cases` array.
`appDir` is the app crate root relative to the engine directory and defaults
to `app`. It may sit at the top level of the model or under `layout`.

## The vectors document

```json
{
  "cases": [
    {
      "case": "create_valid_name",
      "operation": "createGreeting",
      "input": { "name": "Songe" },
      "controllerReply": { "id": "...", "name": "Songe", "count": 0 },
      "expectedStatus": 201,
      "expectedBody": { "id": "...", "name": "Songe", "count": 0 }
    },
    {
      "case": "create_empty_name_refused",
      "operation": "createGreeting",
      "input": { "name": "" },
      "expectedStatus": 422,
      "expectedErrorSubstring": "name"
    }
  ]
}
```

| Field | Meaning |
|---|---|
| `case` | Names the generated test. Must be a name Rust can spell for a function. |
| `operation` | The `operationId` the vector exercises. Refused if the spec does not declare it. |
| `input` | The JSON sent on the wire. A path parameter comes from the key matching its name. A body operation sends the whole object as the JSON request body. |
| `controllerReply` | Present on a success case. The controller mock returns it, decoded into the operation's core response type. |
| `expectedStatus` | The HTTP status the driver must answer. |
| `expectedBody` | Present on a success case. Compared to the response body as JSON, so field order never matters. |
| `expectedError` | Names the taxonomy member the controller answers, or `Unauthenticated` for the driver's own bearer refusal. Required where `expectedStatus` alone is ambiguous, optional elsewhere, and checked against `expectedStatus` when both are present. |
| `expectedErrorSubstring` | Present on an error case. The controller mock is armed to fail, and the response body's `message` field must contain this text. |

A case needs `controllerReply` or `expectedErrorSubstring`, never neither. A
case carrying `controllerReply` and `expectedError` is refused.

## Guarded cases

An operation marked `x-auth: bearer` takes two more fields.

| Field | Meaning |
|---|---|
| `bearer` | The token sent as `Authorization: Bearer <bearer>`. Absent means no header, and the driver answers 401 before the `AuthenticationController` runs. |
| `subject` | The subject id the mocked `AuthenticationController` answers for `bearer`. Absent with a `bearer` means the `AuthenticationController` refuses it. |

A success case on a guarded operation needs both. The mocked controller
then expects `Subject { id: subject }` as its first argument. Both fields
are refused on an operation without `x-auth`.

A 401 on a guarded operation has two meanings, so the case says which in
`expectedError`.

| `expectedError` | What the test drives |
|---|---|
| `Unauthenticated` | The mocked `AuthenticationController` refuses the bearer. Its refusal embeds `expectedErrorSubstring`. The controller of the operation is armed `never`. |
| `Authentication` | The mocked `AuthenticationController` answers `subject` and the mocked controller of the operation answers `Authentication`. |

A 401 on a guarded operation without `expectedError` is refused and names
both choices. `Unauthenticated` on an operation without `x-auth` is refused
too.

```json
{
  "case": "count_with_a_valid_ticket_adds_one",
  "operation": "countGreeting",
  "input": { "id": "g1" },
  "bearer": "open",
  "subject": "friend",
  "controllerReply": { "id": "g1", "name": "Songe", "count": 1 },
  "expectedStatus": 200,
  "expectedBody": { "id": "g1", "name": "Songe", "count": 1 }
}
```

## Stream cases

An operation marked `x-stream` answers `text/event-stream`. Its
`x-stream` object names `from`, `key` and `adapters`, as rest-rust reads
them.

```yaml
x-stream:
  from: Greeting
  key: id
  adapters: [memory]
```

`controllerReply` is one event. The mocked controller answers a receiver
holding that one event and closes it. The test asserts the status, the
content type, and matches `expectedBody` against the first `data:` frame
of the body as JSON. The test runs on a multi thread runtime because the
driver bridges the receiver on a blocking thread.

## Datagram cases

A cell that also declares `proto:` reads the datagram service block. A case
whose `operation` is `udp_<rpc>` becomes a test that binds the generated
`<Service>UdpDriver` on `127.0.0.1:0` over a mocked `<Service>Controller`
and round trips one datagram with the generated `<Service>UdpClient`.

```yaml
openapi:
  specPath: ./.forge/spec-cache/hello.v1.yaml
proto:
  specPath: ./.forge/spec-cache/udp/hello.v1.proto
layout:
  appDir: .
  cell: udp
  vectors: ./.forge/spec-cache/cases.json
```

```json
{
  "case": "udp_echo_returns_the_payload",
  "operation": "udp_echo",
  "input": { "sessionId": "0123456789abcdef", "payload": "songe" },
  "controllerReply": { "payload": "songe" },
  "expectedBody": { "sessionId": "0123456789abcdef", "payload": "songe" }
}
```

`input` carries the request message fields plus a `sessionId` of exactly 16
bytes, the one the client stamps on every datagram. `controllerReply` is
what the mocked controller answers. `expectedBody` is what the client reads
back.

A case spells a field the way the proto spells it. `character_id`, never
`characterId`. A key no message declares is refused by name, and the
refusal lists the fields the message does declare. `sessionId` is the one
exception, because the frame carries it in both directions and no message
holds it.

A field holding a message reads a nested object. It becomes `Some(...)`.
An absent one becomes `None`, which is what prost emits for an unset
message field. A field holding `bytes` is refused by name. The proto
parser refuses a message that reaches itself before any vector reads it.

The engine folds every method name the way udp-rust does and refuses two
rpcs that fold to one byte.

An operation the engine cannot map is refused by name, and the refusal
lists the surfaces the cell declares. There is no skip.

An error case names its taxonomy member in `expectedError`, or lets
`expectedStatus` name it where the status is unambiguous.

| `expectedStatus` | Taxonomy member | Field carrying the substring |
|---|---|---|
| 401 on an `x-auth` operation | ambiguous, name `Unauthenticated` or `Authentication` | the refusal, or `subject` |
| 401 on any other operation | `Authentication` | `subject` |
| 403 | `Authorization` | `subject` |
| 404 | `NotFound` | `id` |
| the declared invalid status, 422 or 400 | `Invalid` | `field` |
| 409 | `Semantic` | `resource` |
| 429 | `RateLimited` | `subject` |
| 501 | `NotImplemented` | `operation` |

The table is not written here. It is read from `internal/taxonomy`, the one
package that owns the members, the wire type string, the REST status, the
gRPC status and the rule that a runtime failure answers a generic message.
rest-rust, grpc-rust-tonic and vectors-rust all read it, so a ninth member
is one edit.

Anything else is refused by name. Because the engine has no business
knowledge beyond the spec, it embeds `expectedErrorSubstring` itself into
the chosen member's first field, so the constructed message is guaranteed
to contain it wherever the driver's rejection text includes that field. It
cannot cover the `500` reply, whose body is a fixed "internal error" text
set by the driver, not by the controller error's message.

## Query parameters

A query parameter of the operation reads its value from `input` by name.
The test sends it on the uri, percent encoded, and the mocked controller
asserts it in declaration order after the path parameters. A required
parameter is asserted as `&str` or `i64`. An optional one is asserted as
`Some(...)` when `input` names it and `None` when it does not.

Leaving a required query parameter out of `input` is how a case pins the
driver's own refusal. The controller is armed `never`, the uri carries no
value for it, and `expectedStatus` must be the operation's invalid status.
A success case that leaves one out is refused, and so is an error case
naming any other status.

## Session cases

When the udp cell names `layout.hello`, the vectors cell names the same
`hello` and `push` under its own `layout`. Every datagram test then
stands the generated driver up over a mocked controller, a mocked
`<Service>SessionGate` and the real `<Service>UdpPeerTable`. A push case
also builds the real `<Service>UdpBroadcast` over that table for the
mocked controller's `on_tick`.

```yaml
layout:
  cell: udp
  hello: Hello
  push: [Counter]
```

A datagram case gains these fields. Every one is optional.

| Field | Meaning |
|---|---|
| `gate` | `admit` or `refuse`. What the mocked gate answers. Defaults to `admit`. |
| `grant` | Under a client gate, the reply the gate hands the controller. Every admitting case names one. |
| `session` | `registered` or `unknown`. Whether the harness sends a hello for the case's `sessionId` before the operation. Defaults to `registered`. A hello case never needs one. |
| `hello` | The hello request the harness registers with. Missing fields default. |
| `reconnect` | On the hello rpc only. The hello is sent twice from two sockets. The reply of the second must match `expectedBody` and the peer table must point at the second socket. |
| `expectDropped` | The client must get no reply within a short timeout. Drop `controllerReply` and `expectedBody`. Pair it with `gate: refuse` for a refused hello or `session: unknown` for a datagram the peer table never admitted. |
| `expectPush` | The case sends no request. The tick driver runs and the server pushes. It names the push `rpc`, the registered `sessionIds` the push must reach and a `payload` the received push must equal. |

```json
{
  "case": "udp_counter_reaches_two_sessions_on_a_tick",
  "operation": "udp_counter",
  "input": null,
  "hello": { "secret": "open" },
  "expectPush": {
    "rpc": "Counter",
    "sessionIds": ["0123456789abcdef", "fedcba9876543210"],
    "payload": { "tick": 3 }
  }
}
```

A push case registers every session id with a hello first, binds a
`<Service>TickDriver` at a 10 millisecond interval over the mocked
controller, and asserts each peer receives the decoded push. The mocked
controller's `on_tick` sends the push through the real peer table. An
operation naming a push rpc carries `expectPush` and no `input`. Every
other datagram case carries `input` and a 16 byte `sessionId`.

## Client gate cases

When `layout.crateDir` and `layout.cell` are set, vectors-rust reads the
udp cell manifest. A gate client adapter there names its client port and
its rpc. vectors-rust follows that rpc into the cell manifest that
carries the port, and reads the reply type and its fields there, so the
reply type is written once. A rpc no manifest carries is refused by name
with the rpcs the manifests carry.

Under a client gate every admitting case names `grant`, the reply the
mocked gate hands the controller, registrations included. The grant is
read like any message literal. The mocked gate answers
`Admission::Admitted { grant }`, the controller mock takes `hello` with
the grant as its third argument, and a hello case asserts the controller
received the grant.

```json
{
  "case": "udp_a_hello_the_world_admits_is_welcomed_at_the_granted_place",
  "operation": "udp_hello",
  "input": { "sessionId": "0123456789abcdef", "secret": "open", "character_id": "hero" },
  "grant": { "world_instance": "w1", "place": "glade", "account_id": "a1" },
  "controllerReply": { "place": "glade" },
  "expectedBody": { "sessionId": "0123456789abcdef", "place": "glade" }
}
```

An admitting case under a client gate that names no grant is refused by
name. A grant on a case whose gate is `refuse` is refused, because a
refused hello reaches no controller. A grant on a cell whose gate
declares no client adapter is refused.

## Request driven push cases

A push may answer a request instead of a tick. Name the inbound rpc as
`operation`, carry its `input`, and name the server to client kind under
`expectPush.rpc`.

```json
{
  "case": "udp_an_echo_answers_the_caller_and_pushes_the_counter",
  "operation": "udp_echo",
  "input": { "sessionId": "0123456789abcdef", "payload": "songe" },
  "hello": { "secret": "open" },
  "controllerReply": { "payload": "songe" },
  "expectPush": {
    "rpc": "Counter",
    "sessionIds": ["0123456789abcdef", "fedcba9876543210"],
    "payload": { "tick": 9 }
  }
}
```

`controllerReply` is what the mocked controller answers the caller.
`expectPush` is what the same mock sends through the real
`<Service>Broadcast` while it answers. The test registers every session in
`sessionIds` with a hello, sends the inbound datagram from the asking
session's own socket, then reads the push on every socket and the reply on
the asking one. The asking `sessionId` may sit in `sessionIds` or not. An
rpc answering `Nothing` carries no `controllerReply` and the test asserts
the driver sent no reply. The hello rpc is refused here because it opens
the session.

## Seeded cases

A push case may carry `seed`, the number a mocked port answers, so the
test expects a fixed number. The engine reads the ports of the cell in
its own `forge-dev.yaml` and mocks the port whose kind takes a seed. A
kind takes a seed when its only method takes nothing, never fails and
answers a `uint64`. Today that is `countUp`.

```yaml
layout:
  cell: udp
  hello: Hello
  push: [Counter]
  ports:
    - name: TickCounter
      kind: countUp
      adapters: [memory]
```

```json
{
  "case": "udp_a_tick_pushes_the_count_the_seeded_rng_port_answers",
  "operation": "udp_counter",
  "input": null,
  "hello": { "secret": "open" },
  "seed": 7,
  "expectPush": {
    "rpc": "Counter",
    "sessionIds": ["0123456789abcdef"],
    "payload": { "tick": "<seed>" }
  }
}
```

The engine emits a `mockall::mock!` for the port and a
`seeded_<trait>(seed)` builder armed to answer the seed. The mocked
controller draws from it while it answers and puts the draw where the
payload reads `<seed>`. The assertion pins the received push to the seed
value, so the draw has to reach the wire.

A seed in a cell with no such port, a seed on a case that never pushes, a seed no
payload field reads, and a `<seed>` with no seed are each refused by name.

## gRPC cases

A cell that names a `grpcProto` reads the grpc service block. A case whose
`operation` is `grpc_<Rpc>` becomes a test that binds the generated
`<Service>GrpcDriver` on a free port over a mocked `<Service>Controller`
and calls it through the generated `<Service>GrpcClient`.

```yaml
layout:
  crateDir: .
  grpcCell: grpc
  grpcProto: ../.forge/spec-cache/hello.v1.proto
```

```json
{
  "case": "grpc_ping_answers_the_count_raised_by_one",
  "operation": "grpc_Ping",
  "input": { "message": "songe", "count": 7 },
  "controllerReply": { "message": "songe", "count": 8 }
}
```

`operation` spells the rpc as the proto does, after `grpc_`.
`controllerReply` is what the mocked controller answers and what the client
must read back.

A refusal case carries `expectedError` instead, naming the taxonomy member
the controller answers. The mock answers that member and the test asserts
with `matches!` that the generated client returns the `<Service>ClientError`
arm of that same member. A client that decodes the code into another arm
fails the test. The taxonomy table test pins the code each member owns.

```json
{
  "case": "grpc_ping_with_an_empty_message_is_refused",
  "operation": "grpc_Ping",
  "input": { "message": "", "count": 0 },
  "expectedError": "Invalid",
  "expectedErrorSubstring": "message"
}
```

| `expectedError` | Asserted code |
|---|---|
| `Authentication` | `Unauthenticated` |
| `Authorization` | `PermissionDenied` |
| `NotFound` | `NotFound` |
| `Invalid` | `InvalidArgument` |
| `Semantic` | `FailedPrecondition` |
| `RateLimited` | `ResourceExhausted` |
| `NotImplemented` | `Unimplemented` |

`expectedErrorSubstring` stays optional beside it and pins the text the
status carries. `Runtime` is refused, because the driver hides a runtime
failure behind a generic message and no substring can pin it. A member the
taxonomy does not declare is refused with the list. A grpc case carries no
`expectedStatus` and no `expectedBody`, both are refused. The test runs on a
multi thread runtime because the generated client blocks inside tokio.

## Lists

A `repeated` field renders `vec![...]`, one item per array entry, scalars
and messages alike. A missing key, `null` and `[]` all render
`Vec::new()`, so an absent list and an empty one have one spelling.

```json
{
  "case": "grpc_list_answers_two_rows",
  "operation": "grpc_List",
  "input": { "ids": ["a", "b"] },
  "controllerReply": { "entries": [{ "id": "a", "seen": 3 }, { "id": "b" }] }
}
```

That renders `ids: vec!["a".to_string(), "b".to_string()]` and
`entries: vec![roster_grpc_messages::Entry { id: "a".to_string(), seen: 3
}, roster_grpc_messages::Entry { id: "b".to_string(), seen: 0 }]`. A
message item carries the module prefix the cell gives it. A field a
message leaves out still gets its
zero, which is what proto3 puts on the wire.

Five shapes are refused by name.

| The case writes | The refusal |
|---|---|
| a scalar or an object where the proto declares a list | `field "ids" is repeated and must be a JSON array` |
| an item of the wrong type | `reading item 0 of field "ids": field "ids" must be a JSON string` |
| `null` as an item | `reading item 1 of field "ids": the item is null, a list carries values and proto3 JSON declares no null item` |
| `<seed>` as the whole list | `field "ids" is repeated and reads <seed>, a seed fills one value and no rule places it in a list` |
| `<seed>` inside the list, at any depth | `reading item 0 of field "ids": the item reads <seed>, a seed fills one value and no rule places it in a list` |

A `<seed>` inside a message inside a list names the list rule too,
`field "seen" reads <seed> and a seed fills one value and no rule places
it in a list`, never the missing seed rule, because the case may well
carry a seed and the list is what forbids it.

Lists are a gRPC shape only. udp-rust refuses a repeated field on the
datagram wire before any vector renders, so a datagram case never reaches
these rules.

## How the mock is built

`hexagonal-rust` marks the controller trait `#[cfg_attr(test, mockall::automock)]`.
That mock only exists when the core crate itself is compiled under test,
never when the app crate depends on core as an ordinary dependency, and a
downstream crate cannot switch on an upstream crate's `cfg(test)`. Emitting
a second file into core was the other option, but this engine's input only
ever answers the app crate, so it cannot place a file there.

vectors-rust instead calls `mockall::mock!` directly inside the emitted app
test file, one block per controller referenced by any vector, and
implements the trait through the trait's full path
(`songe_hello_core::controller::greeting_controller::GreetingController`)
rather than importing it by name. This is why: the mock struct itself is
named after the trait, `GreetingController`, so that `mockall::mock!`
answers `MockGreetingController` matching `hexagonal-rust`'s own naming.
Importing the trait under its own name into the same file would collide
with that struct. This choice compiles standalone, with no change to core
required, and was verified by a `cargo test --workspace` run against the
real `hexagonal-rust` output.

A driver taking several controllers needs a mock for each, since
`HttpDriver::new` takes one argument per controller regardless of which one
a given test exercises. Every generated test builds the whole driver,
arming the controller under test and leaving the others as fresh, unarmed
mocks.

## What the crate needs

`app`'s `[dev-dependencies]` need `mockall`, `tower` and `http-body-util`
in addition to what `hexagonal-rust` already put under `[dependencies]`
(`axum`, `serde_json`, `tokio` with the `macros` and `rt` features already
included by its `full` feature).

```toml
[dev-dependencies]
mockall = "0.15"
tower = "0.5"
http-body-util = "0.1"
```

`tower` supplies `ServiceExt::oneshot`, `http-body-util` supplies
`BodyExt::collect` to read the response body out of `axum::body::Body`.
Neither is in the workspace's root `Cargo.toml` dependency table today,
only `mockall` is. The factory needs to add `tower` and `http-body-util`
there before a real workspace can build these tests.

## Files and names

The one file this engine emits is named `zz_generated_vectors.rs` and
starts with the generated header. It is always answered in full, never
`WriteOnce`, since a test file has no hand-written half to protect.
