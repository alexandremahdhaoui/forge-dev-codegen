# udp-rust

udp-rust is a forge-dev generator that turns one proto3 document into a driver
or into a client of a Rust program. A driver is a UDP server that calls the
controllers of the program and sends their events to each open session. A client
is an adapter that calls another program.

The directory of the cell decides what the generator writes. A cell in
`src/driver/<name>` becomes a driver. A cell in `src/adapter/<name>_client`
becomes a client. The engine refuses a cell in any other directory.

The proto document defines the outside model, and the program has its own types
in `controllers.yaml`. The generated code converts between the two models. No
controller sees a network address or a datagram.

## Proto documents

One rpc is one kind of datagram. The parser follows the rules in the guide of
grpc-rust-tonic. udp-rust also refuses by name:

- a field with `repeated`, because a datagram holds at most 508 bytes
- a field `session_id`, because every datagram carries the session id
- a package without a version, such as `v1` in `sample.arena.v1`
- two rpcs with the same function hash

An rpc whose reply message has no field gets no answer.

## Driver

The file `src/driver/udp/forge-dev.yaml` stands inside the cell, and the build
step points `src` at the directory `src/driver/udp`.

```yaml
name: arena
kind: udp
language: rust
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/udp-rust
proto:
  specPath: ../../../.forge/spec-cache/arena.v1.proto
layout:
  hello: Hello
  calls:
    Hello: { method: Session.open }
    Move: { method: Game.move, request: { sender: sessionId } }
    Count: { method: Game.count }
```

`calls` names the controller method behind each rpc. The keys `method`,
`request` and `reply` and the conversion of each type are the same as in the
guide of grpc-rust-tonic.

A method receives the session id when its input type has the field `sessionId`
with the type `bytes`. The key `request` gives the field another name, such as
`sender` in the example.

The driver refuses a method with `subject: true`, because a datagram carries no
ticket. The driver also refuses a method with `changes: true`.

### Sessions

`hello` names the rpc that opens a session. The controller method of this rpc
decides who may enter. A session opens when the method succeeds. A session does
not open when the method answers an error.

The port kind `verifyToken` compares the secret of the hello. The adapter
`secret` reads one fixed secret from the configuration and compares in constant
time. The controller never compares a secret itself.

```yaml
types:
  Entry: { sessionId: bytes, secret: string }
  Guest: { greeting: string }
  Welcome: { greeting: string }
controllers:
  Session:
    ports:
      - { kind: verifyToken, name: EntryVerifier, adapters: [secret], spec: { subject: Guest } }
    methods:
      open: { input: Entry, answer: Welcome }
errors:
  secretIsWrong: { kind: authentication, message: the secret is wrong }
```

```rust
let guest = self
    .entry_verifier
    .verify(&input.secret)
    .map_err(|error| match error {
        EntryVerifierError::Refused { .. } => ControllerError::secret_is_wrong(),
        broken => broken.into(),
    })?;
```

`Guest` holds what the program knows about the owner of the secret, and each
field is a required key of the configuration, here
`entry_verifier_secret_greeting`. The secret has the key
`entry_verifier_secret_secret`.

A driver with `hello` drops every other datagram until the session is open. A
driver without `hello` knows no sessions and answers every datagram.

The driver keeps the network address of each session. A datagram from a new
address moves the session to this address. The configuration key `max_sessions`
limits the number of sessions and is 64 by default. A session stays open until
the program ends.

### Events

An event is a message that the server sends without a request. The method of an
event has the key `stream` in `controllers.yaml`.

```yaml
controllers:
  Game:
    methods:
      count: { input: Listener, stream: Count }
```

The driver calls the method once after each successful hello. The driver sends
each event of the receiver as the request message of the rpc. The events end
when the receiver ends or when the same session sends a second hello. A second
hello calls the method again.

The generator refuses an event without the key `hello` and an event whose reply
message has a field.

### Dropped datagrams

The driver sends nothing in these cases:

- The datagram has no valid frame, and the driver writes no log.
- The datagram has another version or an unknown function hash.
- The session is not open, or `max_sessions` allows no other session.
- The type of the program cannot hold a value of the message.
- The controller answers an error.

The driver writes each cause to stderr once for each network address. The whole
chain of a controller error stands in this log.

`UdpDriver` has the same functions as the driver of rest-rust, and `announce`
prints `LISTENING_UDP <port>`. A pause of 50 milliseconds follows a failure of
the socket, and `serve` ends after 100 failures in a row.

## Client

The file `src/adapter/arena_client/forge-dev.yaml` makes a client for the
program whose proto document it names. The cell has no key `calls` and no key
`hello`.

The directory `arena_client` gives the port `ArenaClient`, the adapter
`ArenaUdpClient` and the messages in `src/types/arena_messages`.

| Configuration key | Meaning |
|---|---|
| `address` | the host and the port of the other program, required |
| `session_id` | the session id with exactly 16 bytes, required |
| `timeout_ms` | the time that a method waits for an answer, 2000 by default |

A method returns at once when its reply message has no field. Every failure is
the variant `Runtime` of `ArenaClientError`, because UDP carries no kind of an
error. A client cannot receive events.

A method of a client blocks its thread inside the tokio runtime with many
threads, so a controller stays a plain function. The generated main starts this
runtime.

## Datagrams

| Bytes | Field |
|---|---|
| 0 to 3 | magic `0x55554944` in big endian |
| 4 to 19 | session id |
| 20 | version |
| 21 | function hash |
| 22 to the end | one protobuf message with at most 486 bytes |

An answer repeats the session id and the function hash of its request. An event
carries the session id of its receiver and the function hash of its rpc.

The version is the number at the end of the proto package. The function hash is
the FNV-1a hash with 32 bits of `package.Service/Method`. The exclusive or of
its four bytes gives the one byte on the wire.

A datagram whose session id has 16 zero bytes is a health probe. The driver
sends the same bytes back.

## Files

| File | Holds |
|---|---|
| `mod.rs` | the driver or the client |
| `zz_generated_wire.rs` | the frame, the function hashes, the proto messages and the conversions |
| `zz_generated_cell.yaml` | the cell manifest that hexagonal-rust reads |

## Crates in Cargo.toml

A cell needs `prost`, `thiserror` and `tokio`. The generator refuses a missing
crate by name. A cell needs no build script.
