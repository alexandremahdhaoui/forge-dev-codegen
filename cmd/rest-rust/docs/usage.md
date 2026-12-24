# rest-rust

rest-rust is a forge-dev generator that turns one OpenAPI document into
the rust rest cell of a service. A cell is a module directory under `src`
holding the five layers a service crate uses: types, port, controller,
adapter and driver.

The document decides everything. A schema becomes a type. A schema
marked `x-store` also becomes a store port and a sqlite adapter. An
operation names its controller with `x-controller` and the ports that
controller consumes with `x-ports`. An operation marked `x-auth: bearer`
is guarded by a ticket verifier. A GET operation marked `x-stream`
answers an event stream. A parameter declared
`in: path` or `in: query` becomes an argument of the controller method
and of the client method. The paths become the axum router.

The `forge-dev.yaml` below sits inside the cell, at
`src/rest/forge-dev.yaml`. The build step that runs rest-rust points `src`
at the cell.

```yaml
name: songe-hello
kind: rest
language: rust
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/rest-rust
openapi:
  specPath: ../../.forge/spec-cache/hello.v1.yaml
layout:
  cell: rest
  side: server
```

The `generate` tool takes the normalized forge-dev model. `name` is the
service. `openapiSpec` is the document. `layout.cell` names the module
directory and defaults to `rest`. `layout.side` is `server`, `client` or
`both` and defaults to `server`. The server side is the driver, the
controllers and the ports they consume. The client side is one client
port per controller and a reqwest adapter for each.

Every emitted path is relative to the cell directory. The engine never
writes above it.

## What the document decides

| Emitted, under the cell | Side | Holds |
|---|---|---|
| `types/zz_generated_<schema>.rs` | both | one serde struct per component schema |
| `port/zz_generated_<store>_store.rs` | server | trait `<Store>Store` with put, get and delete, plus its error enum. A delete of a key that holds no row answers the arm `Missing` naming the key |
| `port/zz_generated_<event>_subscribe.rs` | server, with `x-stream` | trait `<Event>Subscribe` with `subscribe`, answering a `std::sync::mpsc::Receiver<Event>` for a key |
| `adapter/zz_generated_<store>_sqlite.rs` | server | `<Store>SqliteStore`, `new` taking `<Store>SqliteStoreConfig`, the table and the audit table |
| `controller/zz_generated_<name>_controller.rs` | server | trait `<Name>Controller` and its error enum |
| `controller/zz_generated_<name>_controller_impl.rs` | server | `<Name>ControllerImpl` holding one boxed port per `x-ports` entry plus the subscribe port of each stream, its ports struct and `new` |
| `controller/zz_generated_authentication_controller.rs` | server, with `x-auth` | trait `AuthenticationController` with `authenticate`, and its error enum |
| `controller/zz_generated_authentication_controller_impl.rs` | server, with `x-auth` | `AuthenticationControllerImpl` holding the `TicketVerifier` port. The engine writes the whole controller |
| `port/zz_generated_<port>.rs` | server | one port per declaration entry of `x-ports`, its error enum and its trait under mockall |
| `driver/zz_generated_wire.rs` | server | one wire struct per schema, `RejectionWire`, and the mapping both ways |
| `driver/zz_generated_http_driver.rs` | server | `HttpDriver`, `HttpDriverConfig`, the router, and one handler per operation |
| `adapter/zz_generated_wire.rs` | client | the same wire structs, so the adapter never reaches into the driver |
| `port/zz_generated_<name>_client.rs` | client | trait `<Name>Client` with one method per operation of that controller, and `<Name>ClientError` in the wire taxonomy |
| `adapter/zz_generated_<name>_rest_client.rs` | client | `<Name>RestClient`, `new` taking `<Name>RestClientConfig` and, under `x-auth`, a boxed `TokenSource` |
| `zz_generated_cell.yaml` | both | the cell manifest hexagonal-rust reads |

A document with `paths: {}` generates when it declares at least one
`x-store` schema. That cell holds the types, the store ports and their
adapters. A cell with no controller writes no driver file, mounts no
driver and lists no driver in its manifest. A cell with no controller on
the client side writes and mounts no `adapter/zz_generated_wire.rs`. A
document with no paths and
no `x-store` schema is refused by name.

`Subject`, `TicketVerifier` and `TokenSource` belong to the crate root.
hexagonal-rust writes `src/types/zz_generated_subject.rs`,
`src/port/zz_generated_ticket_verifier.rs` and
`src/port/zz_generated_token_source.rs` once per crate whenever a cell
manifest requires them, and every rest cell references
`crate::types::subject::Subject`, `crate::port::ticket_verifier` and
`crate::port::token_source`. Three client cells in one crate share one
token source and one verifier.

## Auth

`x-auth: bearer` on an operation makes its handler read the ticket from
the `Authorization: Bearer <ticket>` header, call
`AuthenticationController::authenticate` with the ticket, and hand the
`Subject` it answers to the controller of the operation as the first
argument after `self`. A missing header answers 401 with the type
`authentication` and never calls the `AuthenticationController`. A
`Refused` answer is 401 with the refusal message. A `Verify` failure is
500 with a generic body. The controller of the operation never runs on a
refusal. An operation without `x-auth` changes nothing.

The engine writes the whole `AuthenticationController`. The controller
holds the `TicketVerifier` port and knows nothing about HTTP. The
manifest lists the port below this controller and under
`requires.ports`, so `wiring.yaml` names its adapter the way a store port
is named. The driver's `new` takes the `AuthenticationController` after
the other controllers. The word `authentication` is reserved for this
controller, so a document with `x-auth` cannot use it as the value of
`x-controller`.

One crate holds one `AuthenticationController`. Only one rest cell of a
crate can therefore use `x-auth` on its server side. hexagonal-rust
refuses a second cell and names both cells.

## Parameters

A parameter is a string or an integer. Anything else is refused by name.

`in: path` keeps the shape it always had. Every `{name}` of the path is
declared, the handler extracts it, and the controller takes it in path
order.

`in: query` follows the path parameters, in declaration order, on the
controller method and on the client method. `required: true` gives a
`&str` or an `i64`. Anything else gives an `Option<String>` or an
`Option<i64>`. A name declared in both places is refused, and a query
parameter declared twice is refused.

The handler reads the query as a map of strings, so the driver owns
every refusal instead of axum. A missing required parameter and an
integer that will not parse both answer the operation's invalid status,
422 first then 400, with the type `validation` and a message naming the
parameter. The controller never runs.

The client builds the query into the url itself, percent encoding every
name and value, and leaves out an optional parameter that is `None`. The
client needs no reqwest feature beyond `json`.

```yaml
parameters:
  - name: after
    in: query
    schema:
      type: string
```

The driver never changes a text that a client sends. The controller gets
every string of a request body, of the query and of the path as the client
sent the string, with every space, tab and newline at its ends. A service
that wants a text without those characters removes them in the controller.
The driver reads the bearer token of the `Authorization` header without
the spaces around the scheme and the token, as the HTTP standard says.

A string may declare the bounds `enum`, `minLength`, `maxLength` and
`pattern`. The handler checks the bounds of every path parameter, every
query parameter and every string of a request body before it calls the
controller. A string inside a named schema or inside an array is checked
too, and its name in a message is its place, such as `homes[].street`. A
bound applies to the text as sent, so `minLength: 1` accepts a text of
one space. A length counts characters, never bytes. An optional value is
checked only when the request carries it, and null is never checked.

A value outside a bound answers the operation's invalid status with the
type `validation`. The message names the property and the bound. The
message never repeats the value that the client sent.

A `pattern` is a regular expression of JavaScript, as JSON Schema says.
A pattern without `^` and `$` matches a part of the text. The driver runs
a pattern with the crate `regex`, compiles each pattern once, and needs
`regex` in `Cargo.toml` below the feature `layer-driver`. The engine
translates a pattern, because Rust reads some signs differently.

Declare `maxLength` beside every `pattern` of a request. The crate has no
backtracking, but the time of a check still grows with the length of the
text and with the size of the pattern. The driver checks the length
first, so a text above `maxLength` never reaches the pattern. The engine
accepts a `pattern` without `maxLength` and prints no warning.

| Pattern | Meaning in the driver |
|---|---|
| `\d` | the ASCII digits |
| `\w` | the ASCII letters, the ASCII digits and `_` |
| `\s` | the white space of JavaScript |
| `.` | every character except a line end of JavaScript |
| `$` | the end of the text, never the place before a last line break |

The engine refuses by name what the driver cannot check like JavaScript:

- a look ahead, a look behind, a back reference and a word boundary
- a group that is not `(`, `(?:` or `(?<name>`
- `\D`, `\W` and `\S` inside a character class
- an escape that names no character
- a count above 1000 and more than 50 nested groups, because the crate
  `regex` refuses a pattern that is nested too deeply
- a bound of a request inside an object without a name
- a bound of a request inside `allOf`, `anyOf`, `oneOf` or
  `additionalProperties`, also beside a type and also in a named schema
- a bound inside a schema of a request body that holds itself
- a bound on a property that is not a string
- an `enum` value that is not a string and an empty `enum`
- a negative length and a `minLength` above the `maxLength`

A bound on a schema that no request carries describes the text, and the
driver runs no check for it. The generated client checks no bound. A
driver whose requests declare no bound carries no bound helper.

A parameter in a header or in a cookie, a response header and
`parameters` directly below a path are refused by name, because the
engine generates none of them.

## Null and absent

A property allows null with `type: [string, "null"]` or with
`nullable: true`. The wire keeps null apart from an absent property.

| Property | Rust type | `None` on the wire | Absent in the JSON |
|---|---|---|---|
| required | `T` | | refused |
| required, allows null | `Option<T>` | `null` | refused |
| optional | `Option<T>` | absent | `None` |
| optional, allows null | `Option<Option<T>>` | absent, and `Some(None)` is `null` | `None` |
| required, no single `type` | `serde_json::Value` | | refused |
| optional, no single `type` | `Option<serde_json::Value>` | absent, and `Some(Value::Null)` is `null` | `None` |

A property has no single `type` when its schema is `{}` or `anyOf`. An
optional property with a `type` that does not allow null still reads a null as
`None`. The items of an array may allow null and become `Option<T>`. An
`enum` on a property that allows null lists null too. A bound is checked
only on a value and never on null.

A url cannot carry null. A path parameter and a required query parameter
that allow null are refused by name. An optional query parameter is an
`Option` with and without null.

## Shared components

A parameter, a request body and a response may be a `$ref` to
`#/components/parameters`, `#/components/requestBodies` and
`#/components/responses`. The engine generates the same files as for the
inline form. A target that does not exist is refused by name. A path that
is a `$ref` and a schema that is only a `$ref` are refused by name.

## Declared ports

`x-ports` takes a port name or a declaration. A name is the store port
of an `x-store` schema, the subscribe port of the operation's own
stream, a port some operation declares, or a port another cell
provides. A declaration is an object naming a `kind`. A port kind is the
ready definition of a port. The name of a kind is the action the port
performs. The kinds of a server are `countUp`, `createUuid`, `readClock`,
`readConfig` and `verifyToken`, and `internal/portkinds` holds one directory for each.

```yaml
x-ports:
  - GreetingStore
  - AuthzClient
  - kind: readClock
    name: GreetingClock
    adapters: [memory, system]
    spec: { instant: Instant, span: Span }
```

A bare name that is none of the store, subscribe or declared ports is
a port another cell provides, such as the `<Service>Client` port of a
grpc cell. The cell writes none of it. The controller imports it at
`crate::port::<snake>::<Name>`, where the crate root re-exports every
port a cell provides, and the manifest lists it under `requires.ports`.
`hexagonal-rust` refuses a required port no cell provides, naming the
cell, the port and the controller that asked. A name ending in
`Subscribe` that no `x-stream` declares is refused here.

The name is Pascal case and may not take the name of a store or
subscribe port. A kind says what the port is, so the engine writes both
its trait and every adapter its `adapters` list names. There is no kind
that carries raw Rust signatures and leaves the adapter to the user. A
port the engine cannot write is a port that belongs in its own spec.

A declaration carries `kind`, `name`, `adapters` and `spec`. The engine
refuses any other key by name. `spec` holds the settings that only this
kind understands. The settings of `readClock` are `instant` and `span`.
The setting of `readConfig` is `value`. The settings of `verifyToken` are
`subject` and `jwks`. A `countUp` port has no settings, so it has no
`spec`. The engine refuses an unknown setting, and the message names the
setting, the port, the kind and the settings the kind allows.

An adapter may need crates, and `Cargo.toml` declares them. The engine
refuses a declaration when the nearest `Cargo.toml` above the cell lacks
one of those crates under `[dependencies]`, and the refusal names the
crate and the file.

A `countUp` port answers the next number on every call and never fails,
so its method answers a bare `u64` and the controller error gets no arm
for it. The `memory` adapter starts at one.

A `createUuid` port answers a new uuid of version 4 on every call and never
fails. The trait carries one method, `fn create(&self) -> String`. The adapter
`system` answers random uuids and needs the crate `uuid` with the feature
`v4`. The adapter `memory` answers `00000000-0000-4000-8000-000000000001`
first and then counts up, so a vector reads the same ids on every run. A
`createUuid` port has no settings, so it has no `spec`.

```yaml
x-ports:
  - kind: createUuid
    name: GreetingIds
    adapters: [memory, system]
```

Clippy refuses `Uuid::new_v4` and every other source of random values in
types, ports and controllers, and layer-check refuses them in drivers. A
controller creates an id only through this port.

A `readClock` adapter is `memory` or `system`. The memory clock starts at the
moment its configuration names and steps one unit per call, so a vector
reads the same stamp on every run. The system clock reads the machine
through the standard library and takes no configuration. A service that
expires anything wires `system`.

A `readClock` port names two schemas and each carries one required integer
property. The engine takes the field names from those schemas, so the
declaration owns them and the engine invents nothing. A schema carrying
any other shape is refused by name.

A `readConfig` port answers one string the node reads from configuration.
The setting `value` names its schema, and that schema carries
exactly one required string property. The trait carries one method,
`fn get(&self) -> Result<<Value>, <Name>Error>`. The only `readConfig`
adapter is `setting`, named after what it talks to, a setting of the
node. The `setting` adapter holds one config key named after that
property. The key has no default and is not secret. The key is required
only while the port choice names the `setting` adapter, so a node that
picks it and leaves the key unset refuses to start by name. The `get`
method answers
a clone of the value the node read at start.

A `verifyToken` port takes an offered string and answers a subject or
refuses.

```yaml
x-ports:
  - kind: verifyToken
    name: GoogleVerifier
    adapters: [jwks, secret]
    spec:
      subject: GoogleIdentity
      jwks:
        url: https://www.googleapis.com/oauth2/v3/certs
        issuers: [https://accounts.google.com, accounts.google.com]
```

The trait carries one method,
`fn verify(&self, offered: &str) -> Result<<Subject>, <Name>Error>`.
`subject` names the schema the verifier answers, and every property of
that schema is a required string, because an adapter reads each one off
what it verified rather than deciding it. A `verifyToken` adapter is `jwks`
or `secret`. The `secret` adapter accepts one configured string and
answers a subject built from configuration, one key per property. Every one of those keys
has no default. Every one of those keys is required only while the port
choice names the `secret` adapter, so a node that picks it and leaves a
key unset refuses to start by name. The cell manifest marks the
adapter's `secret` key `secret: true` and leaves every subject key
unmarked, so chart-gen reads only the `secret` key from a Kubernetes
Secret. The adapter is named
`<port>_secret`, the rule every adapter of a port kind follows.

The `secret` adapter compares the two strings with
`aws_lc_rs::constant_time::verify_slices_are_equal`. The time of the
comparison does not show how many bytes of an offered string are right.
The time can still show the length of the secret, so use a long and random
secret. The loader that configgen-gen writes refuses an empty secret at
the start of the program. The crate declares `aws-lc-rs` in `Cargo.toml` as
an optional dependency, and only the feature `layer-adapter` lists it:

```toml
[features]
layer-adapter = ["layer-port", "dep:aws-lc-rs"]

[dependencies]
aws-lc-rs = { version = "1", optional = true }
```

The `jwks` adapter verifies a signed token against a JSON Web Key Set,
the public keys an issuer such as Google publishes. A port that lists
`jwks` carries a `jwks` block below `spec` with a `url` and a list of `issuers`, and
the engine refuses by name a block with no url, a block with no issuers,
and a block on a port whose adapters do not list `jwks`. The engine also
refuses by name a jwks port whose subject declares no `email` property,
because a jwks verifier accepts a token only when its email claim is
present. The adapter
holds two config keys. The `audience` key has no default and is required
only while the port choice names the `jwks` adapter. The `url` key
defaults to the declared url so a test can point it at a local key set.
The adapter reads the key id from the token header and takes the
algorithm from the matching key, and it refuses a symmetric key because
anyone can read a published key set. The adapter caches the keys for the
`max-age` of the response `Cache-Control` header and fetches the set
again on a miss or past that age, so a key the issuer rotated out stops
being trusted. A response with no `max-age` is cached for zero seconds.
A token passes only when its signature, expiry, issuer and audience
hold, every subject property is present as a claim of the same name,
and its `email_verified` claim is true. A failure to fetch or read the
key set answers the `Call` arm and never a refusal.

The subject is a schema of the document like any other, and a verifier
usually answers something no client ever sends. Declare it anyway and
say so in its description. The operation whose controller does the
verifying is the operation that declares the port.

The engine writes `port/zz_generated_<snake>.rs` holding
`<Name>Error` with a `Refused` and a `Call` arm and the trait under
`mockall::automock`, so the user never writes a port trait. The
controller struct gains one boxed field. `new` takes one
`<Controller>ControllerPorts` struct holding the same field under the
same name, and the controller error enum gains one arm wrapping
`<Name>Error`. The manifest declares the port and the adapters its kind
emits, so `wiring.yaml` picks one.

Declare a port once. Every other operation names it by its name. A
second declaration that disagrees is refused, and a name no operation
declares is refused.

A controller struct holding ports carries `#[allow(dead_code)]`, so a
body that has not reached one of its ports yet still builds. Generated
code is judged against its declaration, the way the generated adapter
and driver `mod.rs` already are. Nothing that matters is weakened, since
the compiler still refuses a missing method, a wrong signature or a type
that does not line up. A declared port no body ever reads is a real
fault, and finding it needs something that reads the declaration and the
bodies together, which rustc cannot do.

## Streams

`x-stream` on a GET operation makes its 2xx response a
`text/event-stream`. The object names three things. `from` is the
`x-store` schema whose saves feed the stream. `key` is a required string
property of that schema, and both store adapters publish each saved
record under the value of that property. `adapters` lists the feed
adapters the engine emits.

```yaml
x-stream:
  from: ChatLine
  key: chatId
  adapters: [memory]
```

A chat line stored under its `lineId` then reaches every subscriber of
its `chatId`. The engine refuses an `x-stream` with no key, a key the
`from` schema does not declare, and a key that is not a required string
property. The key is spelled as the property is spelled in the schema,
the same way an `x-store` key and lookup are spelled.

The response schema, declared under
`text/event-stream`, is the event type. The controller method answers
`std::sync::mpsc::Receiver<Event>`, the controller decides who may
subscribe, and the driver forwards every event as one `data:` frame
until the receiver ends or the client goes away. The controller consumes
the `<Event>Subscribe` port, added to its ports whether or not `x-ports`
names it. `x-ports` may name a subscribe port only on the stream that
owns it. A stream operation takes no request body.

The `<Event>Subscribe` port is listed under `requires.ports`, so
`wiring.yaml` names its adapter. The driver streams through an
`http-body-util` channel body, which needs that crate's `channel`
feature. The bridge waits fifteen seconds for an event, then writes an
SSE comment frame as a keep alive, so a client that went away is
noticed and the bridge thread ends.

## The client

Every operation of a controller becomes one method on `<Name>Client`,
taking the path parameters and the body as core types and answering the
core response, a `std::sync::mpsc::Receiver<Event>` for a stream, or
`<Name>ClientError`. The error carries the wire taxonomy. `Runtime`,
`Authentication`, `Authorization`, `Validation`, `Semantic` and
`RateLimiting`, each with the operation and the message the server sent.
A transport failure and an unknown error type are `Runtime`.

`<Name>RestClient` calls through reqwest. `<Name>RestClient` reads `base_url`
from its config. When one of its operations carries `x-auth` it consumes
the `TokenSource` port and sends the token it answers as a bearer on those
operations. A `TokenSource` failure is an `Authentication` error. Without
`x-auth` its `new` takes the config alone. The methods are synchronous and
block inside the tokio runtime, so a controller with plain methods can
call them. A stream method spawns a task that reads the `data:` frames
into the receiver it answers and logs a transport failure with its chain
before the receiver ends.

The manifest lists `<Name>Client` under `ports` and the adapter under
`adapters`, named `<cell>_<name>_client`, with `ports: [TokenSource]`
and `TokenSource` under `requires.ports` when it needs one, so
hexagonal-rust builds the token source first and hands it to `new`.

Each layer directory carries a `mod.rs` that mounts its generated files.
The controller layer also carries one `mod <name>_controller;` line per
controller, pointing at the file the user writes. The cell's own
`mod.rs` lists the layers.

## What the user writes

One file per controller, `controller/<name>_controller.rs`, holding
`impl <Name>Controller for <Name>ControllerImpl`. The struct, its fields
and `new` are generated. A missing file, a missing method or a wrong
signature is a compile error naming what broke.

## The driver

Adapter ports go into controllers. Controller ports go into drivers.
Everyone can use the types. A driver never sees an adapter port, and a
controller never sees a driver.

`new` takes `HttpDriverConfig` and one boxed controller per trait.
`bind` opens the listener on `config.addr`. `local_port` answers the
port it bound. `announce` prints `LISTENING <port>`. `serve` runs axum
until it stops.

The driver maps a controller error to a status. The taxonomy on the wire
is the one CLAUDE.md section 7 names. A player mistake carries its own
message. A runtime failure carries a generic one and the chain goes to
stderr.

| Controller error | Status | Type on the wire |
|---|---|---|
| a port error | 500 | `runtime`, body `internal error` |
| `Authentication` | 401 | `authentication` |
| `Authorization` | 403 | `authorization` |
| `NotFound` | 404 | `semantic` |
| `Invalid` | the declared invalid status, 422 first then 400 | `validation` |
| `Semantic` | 409 | `semantic` |
| `RateLimited` | 429 | `rateLimiting` |
| `NotImplemented` | 501 | `runtime` |

The table is not written in this engine. `internal/taxonomy` owns the
members, the variant fields, the display string, the wire type, the REST
status, the gRPC status and the rule that only a runtime failure hides its
message. rest-rust renders the controller enum, the driver mapping, the
client enum and the client's reverse mapping from it, grpc-rust-tonic
renders its enum and its status mapping from it, and vectors-rust arms its
mocks from it. A ninth member is one edit in one file.

## Every held port error converts into its controller error

Every port error answers `fn subject(&self) -> String`. The method
answers the identifier the error already carries. A store error answers
its id, its key, its lookup value or its duplicate values. A subscribe
error answers its key. A declared port error answers its method. A
client error answers its operation. A crate root port error carries no
identifier and answers its port name in snake case, such as
`ticket_verifier`.

The `_impl` file writes `impl From<<Port>Error> for
<Name>ControllerError` for every port the controller holds, and a port
of another cell counts too. The conversion fills the `id` of the port
arm from `subject()`. A body reaches a port with `?` and writes no
`map_err`. A controller that must answer a refusal matches it before the
question mark.

The port arm holds its `source` as `Box<dyn std::error::Error + Send +
Sync>`. The driver sees the controller error and never the type of the
port error. The attribute `#[source]` keeps the cause, so the error chain
of main prints every cause. A body that builds a port arm itself writes
`source: Box::new(source)`.

## The adapters

`<Store>SqliteStore::new` takes `<Store>SqliteStoreConfig`, whose only
field is `path`. `new` opens the file, creates the table and the audit
table, and answers the port trait. A single store schema names its
adapter `sqlite` in the manifest. Two or more name theirs
`<store>_sqlite`, so a merge across cells never collides.

`<Store>MemoryStore::new` takes a `capacity` and refuses a new row past
it with `Full`, naming the capacity and the key. The sqlite store has no
ceiling and never refuses that way.

The two adapters are meant to differ here. A capacity is a property of
one adapter, never of the port. The port permits the refusal and says
nothing about when it comes. Memory answers it because memory fills.
Sqlite never answers it because sqlite never fills. Neither adapter
ignores a promise the port makes, because the port promises no ceiling.

A lookup names a column through the generated `<Store>Column` enum, so
neither adapter can be asked for a column it cannot read and neither
answers a default when asked.

A lookup declares `by` as a list of properties, one entry or many. A
bare string is refused by name. A null `by` is refused as a lookup
naming no by, the same words an absent `by` gets. A null item inside the
list is refused naming its position. One field gives `get_by_secret`. Two
give `get_by_alias_and_tag`, one argument per field, in the order the
list spells them. Both adapters take the same list of column and value
pairs, so a one field lookup is a one element list and nothing branches
on how long the list is.

An empty `by` list reads every row of the store. It answers `page` and
gives `page_all(&self, after, limit)`, with the same cursor and order
as every page lookup. Sqlite writes no property clause for it, only the
cursor clause when a cursor is given, and the table gets no index for
it. Memory walks every row. A failed `page_all` answers the port arm
`PageAll`, which reads `paging every <store>` and answers the store as
its subject. An empty `by` list answering `one` is
refused by name. Two empty `by` lists on one store are refused as two
lookups over the same properties.

```yaml
x-store:
  key: id
  lookups:
    - { by: [], answers: page }
  adapters: [sqlite, memory]
```

```yaml
x-store:
  key: accountId
  lookups:
    - { by: [alias, tag], answers: one }
  adapters: [sqlite, memory]
```

`answers: one` means at most one row holds those values, so both
adapters refuse a second key that holds them. Sqlite refuses through a
unique index over the same properties, written beside the table, and
reads the index name out of the constraint failure. Memory refuses with
its own `Duplicate`, which also names the key already holding the
values. A row that overwrites itself under its own key is not a
duplicate.

The store port error carries two named refusals beside the arms that box
a fault. `Missing { key }` answers a delete of a key that holds no row.
`Duplicate { lookup, values }` answers a put that breaks a lookup that
answers one, and exists only when the store declares one. Both adapters
map their own refusal into the port arm and box every other failure
under `Put` or `Delete`. A controller matches the arm by pattern and
needs no prior read to tell a refusal from a fault.

`new` creates that index when it opens the file. A file that already
holds duplicates makes sqlite refuse, and `Schema` names the index and
the store so an operator knows what to repair. No repair runs on its
own.

The table name and the key column are quoted identifiers in the schema
and in every statement the adapter runs, so a key named after a SQL
keyword still reads and writes.

x-store holds four keys: `key`, `lookups`, `order` and `adapters`. A
lookup holds two: `by` and `answers`. The engine refuses any other key
by name, so a misspelled key never passes without a word.

A store with no `order` reads every page in key order. Its page method
takes `after: Option<String>`, and the cursor is the last key the
caller read.

A store that needs another order declares one property to order by.

```yaml
x-store:
  key: id
  lookups:
    - { by: [chatId], answers: page }
  order: postedAt
  adapters: [sqlite, memory]
```

Every page lookup of that store reads in ascending `postedAt` order. The
key breaks a tie. The port file gains `<Store>Cursor`, which holds the
order value and the key. `<Store>Cursor::from(&row)` builds the cursor
from the last row of a page. Every page method takes
`after: Option<<Store>Cursor>` by value and answers the rows strictly
after that pair, so a row deleted between two pages never moves the
next page.

Sqlite compares the pair `(order, key)` and writes the cursor clause
only when a cursor is given. Each page lookup gets one index named
`<store>_page_by_<joint>` over its `by` properties, the order and the
key. testenv-sqlite seeds the same indexes. Memory sorts the matching
rows by the order value and then the key.

The order property must be a required string. The engine refuses an
order that names the key, because a store with no order already reads
in key order. The engine refuses an order on a store with no page
lookup. The engine also refuses an order
that names a property of a page lookup's own `by` list, because every
row that lookup answers holds one value there. When the order property
declares `format: date-time`, both adapters refuse at put any value not
written as `YYYY-MM-DDTHH:MM:SS.mmmZ` in UTC. The refusal arrives as
`Put` and names the property and the value. One stamp form keeps the
byte order and the time order the same in every service.

The sqlite adapter writes no row, so a new sqlite file opens empty.
testenv-sqlite seeds every database a test runs against.

## A secret in a store

A ticket or a refresh token opens an account, so a stolen database must
not hold the text itself. `x-secret: true` on a property of a stored
schema makes every store adapter hold only the SHA-256 digest of the
text. The digest is written as `sha256:` with 64 lowercase hex characters
behind it. The adapter accepts no other form in a row.

```yaml
Ticket:
  type: object
  x-store:
    key: id
    lookups:
      - { by: [secret], answers: one }
    adapters: [sqlite, memory]
  required: [id, accountId, secret]
  properties:
    id: { type: string }
    accountId: { type: string }
    secret: { type: string, x-secret: true }
```

Use `x-secret` only for a random text with at least 128 bits, such as a
uuid of version 4. Never use `x-secret` for a password. SHA-256 is fast,
so a thief can try every common password against a digest. A password
needs a slow function such as argon2.

The controller always works with the plain text and never computes a
digest. `put` takes a `Ticket` with the plain text. `get_by_secret` takes
the plain text. The adapter computes the digest in both calls.

A read answers a `StoredTicket`, which is a `Ticket` without the property
`secret`. No controller can therefore send a digest to a client as a
ticket. `StoredTicket::from(ticket)` builds the same value in a test. The
port has one more method for a row that a controller read before.
`update` takes a `StoredTicket`, replaces every other property and keeps
the digest. `update` answers `Missing` when no row holds the key, and
publishes a stream event like `put`.

`Ticket` prints `secret: hidden` in its `Debug` text. An error of the
store names the lookup and writes `hidden` in place of the text and of
the digest.

A row whose secret is not a digest is never found. A database from the
time before `x-secret` therefore opens, and every old ticket is unknown.
The player logs in once more. The engine writes no migration and deletes
no old row. The old rows and their plain texts stay in the file until an
operator deletes the rows or the file.

An old row can block a new row, although no read finds the old row. The
sqlite adapter keeps a unique index for every lookup that answers `one`.
When such a lookup reads only properties without `x-secret`, an old row
still holds its value in the index. A `put` with the same value and
another key then answers `Duplicate` and names the lookup. A `put` with
the key of the old row replaces the old row. An operator solves the
`Duplicate` in one of two ways. Stop the service first in both ways,
because a deletion is final and a running service holds the file open.

- Delete the old rows, when the file also holds rows to keep. An old row
  is a row whose secret does not start with `sha256:`. The table `audit`
  still holds the plain texts that the older program wrote there. Such a
  plain text finds no row any more.
- Delete the file, when no row must stay. Delete the files with the
  endings `-wal` and `-shm` beside it too. The next start opens an empty
  file, and no plain text is left.

A stored secret follows other rules than a config secret. A config secret is a
value that a program reads at its start, and it has at least 8 characters. The
guide of configgen-gen holds the rules for a config secret.

The engine refuses `x-secret` by name in these places:

- on a property of a schema without `x-store`, on a parameter and inside
  a list
- on a property that is not a required string, or that allows null
- beside `format: password`, because SHA-256 is too fast for a password
- beside `enum`, because a listed value is not random
- beside a `maxLength` below 32, because 32 hex characters hold 128 bits
- on the `key` and on the `order` of the store
- on a property that no lookup reads, because nothing could ever use it
- when the `key` or the event of an `x-stream` carries the property
- when another stored schema holds the schema of the secret
- when a schema already has the name of the generated type, such as
  `StoredTicket`

## What the crate needs

`axum`, `rusqlite` with `bundled`, `serde`, `serde_json`, `thiserror`
and `tokio`, plus `mockall` under dev. A cell with a stream needs
`http-body-util` with the `channel` feature under `[dependencies]`. A
cell with a `pattern` in a request needs `regex`. A cell with `x-secret`
needs `aws-lc-rs` below the feature `layer-adapter`. A client side needs `reqwest` with `json`.

The crate's own `lib.rs` mounts the cell with one plain line, which
hexagonal-rust writes from `layout.cells`:

```rust
pub mod rest;
```
