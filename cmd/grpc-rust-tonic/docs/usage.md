# grpc-rust-tonic

grpc-rust-tonic is a forge-dev generator that turns one proto3 document into a
driver or into a client of a Rust program. A driver is a gRPC server that calls
the controllers of the program. A client is an adapter that calls another
program.

The directory of the cell decides what the generator writes. A cell in
`src/driver/<name>` becomes a driver. A cell in `src/adapter/<name>_client`
becomes a client. The engine refuses a cell in any other directory.

The proto document defines the outside model, and the program has its own types
in `controllers.yaml`. The generated driver converts between the two models.

## Proto documents

The parser reads `package`, `message` and one `service` with unary rpcs. A field
is a scalar or a message, and `repeated` is allowed. The engine refuses by name:

- every option except `idempotency_level = NO_SIDE_EFFECTS` of an rpc
- imports, enums, extend, nested messages, `oneof`, maps, `reserved` and
  types with a package name
- options of a field in square brackets, such as `[(validate.rules).int32.gt = 0]`,
  because the engine checks no rule of a field
- an rpc with `stream`
- a document with no service or with more than one service
- a message that holds itself through its fields
- two messages, two rpcs or two field numbers that are equal

## Driver

The file `src/driver/grpc/forge-dev.yaml` stands inside the cell, and the build
step points `src` at the directory `src/driver/grpc`.

```yaml
name: greeter
kind: grpc
language: rust
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/grpc-rust-tonic
proto:
  specPath: ../../../.forge/spec-cache/hello.v1.proto
layout:
  calls:
    CreateGreeting:
      method: Greeting.create
    FindGreeting:
      method: Greeting.find
      request:
        id: greeting_id
      reply:
        id: greeting_id
```

`calls` names the controller method that answers each rpc. The keys `method`,
`request` and `reply` and the refused differences are the same as in the guide of
rest-rust. The generator pairs two fields with the same name, and `greetingId`
and `greeting_id` are the same name. `request` and `reply` map only the direct
fields of a message.

| Proto type | Type in controllers.yaml | Refused while the program runs |
|---|---|---|
| `string` | `string` or a type with `enum` | a text that the type does not list |
| `bool` | `boolean` | nothing |
| `bytes` | `bytes` | nothing |
| `double`, `float` | `number` | nothing |
| `int32`, `int64`, `uint32`, `uint64` and the other integers | `integer` | a number outside of the type on the other side |
| a message | a type | the message is missing |
| a message that may be missing | `optional` with the name of the type below | nothing |
| `repeated` | `list` with the name of the type below | nothing |

A request with a refused value answers `InvalidArgument` with the type
`requestNotValid`. The message of the status has one line for each wrong field, such
as `owner: the field is missing`. Inside a nested message, only the first wrong field
gets a line. A value of an answer that the message cannot hold
answers `Internal` with the text `Internal Server Error`.

A gRPC request carries no ticket, so a method with `subject: true` is refused. A
method with `stream` and a method with `changes: true` are refused too.

`GrpcDriver` has the same functions as the driver of rest-rust, and `announce`
prints `LISTENING_GRPC <port>`.

Each call gets a new request id, and the metadata of the answer carries it under the
key `x-request-id`. The server reads the trace id from the metadata `traceparent`. The
server also records a metric and a span for each call. The guide of hexagonal-rust
describes them under `Metrics and traces`. A call of a service that the program does
not have gets the code `Unimplemented` and leaves no metric and no span.

The key `httpStatus` of an entry below `errors` in `controllers.yaml` decides the
gRPC code of the error:

| `httpStatus` | gRPC code |
|---|---|
| 400 and 422 | `InvalidArgument` |
| 401 | `Unauthenticated` |
| 403 | `PermissionDenied` |
| 404 | `NotFound` |
| 409 | `FailedPrecondition` |
| 429 | `ResourceExhausted` |
| 501 | `Unimplemented` |
| 503 | `Unavailable` |

The generator refuses any other `httpStatus` in a program with a gRPC server.

The status carries the message of the error. The metadata of the status carries more
facts about an error of your own:

| Metadata | Content |
|---|---|
| `type` | the name of the entry, for example `memoIsUnknown` |
| `memo-title-bin` | the value `{memoTitle}` of the message as UTF-8. gRPC allows any text only under a key that ends with `-bin` |
| `grpc-retry-pushback-ms` | `retryAfter` in milliseconds, for an entry with this key |

A standard error has only its code and its standard name as the text, and no `type`.
The failure of an adapter has the code `Internal` and the text
`Internal Server Error`. A busy database has the code `Unavailable` and the text
`Service Unavailable`. The driver prints the whole cause of both to stderr.

The key `openRequests` in `wiring.yaml` is required for each server. It is the
largest number of calls that this server works on at the same time:

```yaml
binary: memo
drivers:
  grpc:
    enabled: true
    limits:
      openRequests: 256
      requestTimeLimit: 30s
```

A call counts from the end of its headers until its method ends, so the arrival of
its message counts too. The server answers each call above the limit at once with the
code `Unavailable`. It also logs one line with the rpc and the limit. An operator changes the limit
with `--grpc-open-requests`. One connection can have twice as many open calls, and
its client holds back the others. The guide of rest-rust says how many threads the
program needs. The server also refuses a message above 4194304 bytes and logs one
line with the rpc and this limit. A test that
starts the driver needs `#[tokio::test(flavor = "multi_thread")]`, because the
driver runs each method with `tokio::task::block_in_place`.

The key `requestTimeLimit` in `wiring.yaml` is required too. It is the longest time
from the end of the headers of a call until its message has arrived. The server answers
a slower call with the code `DeadlineExceeded` and the text `Request Timeout`, and it
logs one line with the rpc and the limit. An operator changes the limit with
`--grpc-request-time-limit`. The limit ends no method, because the method starts after
its message has arrived.

A new connection has the same time for the first 24 bytes of HTTP/2. Each client sends these
bytes at once. The server ends a connection without them and logs one line. After these bytes
a client can keep its connection open without a call.

The server sends a ping of HTTP/2 to each client that was silent for 60 seconds. The library of
the client answers by itself, so the author of a client does nothing for the pings. When no
answer comes within 20 seconds, the server ends the connection and logs one line.

A ping waits behind an answer that a slow client still reads. The server therefore waits one more
second for each 8192 bytes that it sent before the ping, and at most 1280 seconds more. The wait
also starts again when the client sends something or takes a part of an answer. A machine that is
gone therefore holds its connection for about 80 seconds after small answers, and for at most
about 1360 seconds after large ones.

A client can answer every ping and still read nothing of its answers. When the server can send
no part of any answer for the `requestTimeLimit`, it ends the connection with all its calls and
logs one line. The time starts again after each part, so a slow client keeps its answers. One
answer that nobody reads ends nothing while other answers on the same connection move on.

A hostile client can answer every ping and hold many connections without a call. The server
has no limit for them. The operating system limits how many files a program can open, and each
connection counts as one file. A program at this limit accepts no new connection. For a server
that strangers can reach, limit the connections of each client in the load balancer.

When accepting a connection fails, for example because the program has too many open
files, the server pauses for 1 second and logs one line for each pause. The server of
rest-rust does the same. The guide of hexagonal-rust lists every fixed number in one
table.

A method that has started runs to its end, also when the client cancels the call or
closes the connection. The server may drop a canceled call before its method has
started.

## Client

The file `src/adapter/identity_client/forge-dev.yaml` makes a client for the
program whose proto document it names.

```yaml
name: greeter
kind: grpc
language: rust
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/grpc-rust-tonic
proto:
  specPath: ../../../.forge/spec-cache/identity.v1.proto
```

The name of the directory ends with `_client`, and this name gives the port. The
directory `identity_client` gives the port `IdentityClient`, the adapter
`IdentityGrpcClient` and the messages in `src/types/identity_messages`. A
controller lists the port under `ports` and never sees gRPC. A client has no key
`calls`, because a client calls no controller.

The configuration key `endpoint` holds the address of the other program and has
no default. The key is required only while the wiring picks this adapter.

A client that runs inside of a request sends the metadata `traceparent` with the trace
id of this request. A client of a command sends no `traceparent`.

`IdentityClientError` has two variants, and both hold the name of the rpc and the
message. `Refused` also holds the `error_type`, which the other server sends in the
metadata key `type`. A status without this key gives the standard name of its code,
such as `notFound` for `NotFound` or `serviceUnavailable` for `Unavailable`. A failure
of the network and every code outside the table above are `Runtime`.

The client repeats a failed rpc only when the proto document marks the rpc as
reading. `idempotency_level` is an official option of Protocol Buffers:

```proto
service Identity {
  rpc FindPlayer(FindPlayerRequest) returns (Player) {
    option idempotency_level = NO_SIDE_EFFECTS;
  }
}
```

The client makes at most three tries and waits 100 ms before the second try and
200 ms before the third try. The codes that can pass are `Unavailable`,
`DeadlineExceeded`, `ResourceExhausted`, `Internal` and `Unknown`. An rpc without
the option never runs twice.

The key `timeLimit` in `wiring.yaml` is required for each client. It is the
longest time of one call together with all repeated calls, and there is no default:

```yaml
binary: memo
ports:
  IdentityClient:
    adapters:
      identity_client:
        adapterPolicy:
          defaultOperation:
            timeLimit: 5s
          maxConcurrentCalls: 20
```

A call without an answer in this time is a `Runtime` error. The client also logs
one line with the rpc and the time limit. An operator changes the time with
`--identity-client-default-operation-time-limit`.

The key `maxConcurrentCalls` is optional and limits the calls of the client that run at
the same time. The next call waits until another call ends, and the waiting time counts as
a part of `timeLimit`. An operator changes the number with
`--identity-client-max-concurrent-calls`. A client without the key makes every call at
once.

A method of a client blocks its thread inside the tokio runtime with many
threads, so a controller stays a plain function. The generated main starts this
runtime.

## Files

| File | Holds |
|---|---|
| `mod.rs` | the driver or the client |
| `zz_generated_wire.rs` | the conversions between the proto messages and the types |
| `zz_generated_connection.rs` | the connection of a client, only for a driver |
| `zz_generated_<service>.proto` | a copy of the proto document |
| `zz_generated_build.rs` | the function `build_<cell>` that compiles the proto document |
| `zz_generated_cell.yaml` | the cell manifest that hexagonal-rust reads |

hexagonal-rust writes the build script of the program and calls `build_<cell>` of
each cell. Each cell has its own output directory, so a driver and a client can
use the same proto document. The crate `protox` reads the document, so no program
`protoc` is needed.

## Crates in Cargo.toml

A cell needs `prost`, `thiserror`, `tokio`, `tonic` and `tonic-prost`. The
program needs `protox` and `tonic-prost-build` below `[build-dependencies]` and
the line `build = "zz_generated_build.rs"` below `[package]`. The generator refuses a
missing crate below `[dependencies]` by name.
