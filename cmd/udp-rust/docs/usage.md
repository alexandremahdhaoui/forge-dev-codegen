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
- the option `idempotency_level`, because a client never repeats a call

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
    Hello:
      method: Session.open
    Move:
      method: Game.move
      request:
        sender: sessionId
    Count:
      method: Game.count
```

`calls` names the controller method behind each rpc. The keys `method`,
`request` and `reply` and the conversion of each type are the same as in the
guide of grpc-rust-tonic.

A method receives the session id when its input type has the field `sessionId`
with the type `bytes`. The key `request` gives the field another name, such as
`sender` in the example.

The driver refuses a method with `subject: true`, because a datagram carries no
ticket. The driver also refuses a method with `changes: true`.

The driver runs one method after another. While a slow method runs, all other
datagrams wait in the buffer of the operating system, and a full buffer drops
them.

### Sessions

`hello` names the rpc that opens a session. The controller method of this rpc
decides who may enter. A session opens when the method succeeds. A session does
not open when the method answers an error.

The port kind `verifyToken` compares the secret of the hello. The adapter
`secret` reads one fixed secret from the configuration and compares in constant
time. The controller never compares a secret itself.

```yaml
types:
  Entry:
    sessionId: bytes
    secret: string
  Guest:
    greeting: string
  Welcome:
    greeting: string
controllers:
  Session:
    ports:
      - kind: verifyToken
        name: EntryVerifier
        adapters:
          - secret
        spec:
          subject: Guest
    methods:
      open:
        input: Entry
        answer: Welcome
errors:
  secretIsWrong:
    message: the secret is wrong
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
address moves the session to this address, because the session id proves the
owner. Anybody who knows a session id can use, extend and close the session, so
a client keeps its session id secret and chooses the id at random.

| Configuration key | Meaning |
|---|---|
| `max_sessions` | the number of sessions, 64 by default. A full driver refuses a new session |
| `max_idle_ms` | the idle time, the time without a valid datagram after which a session ends, 60000 by default |

A datagram is valid when the driver can hand its message to a controller. A
valid datagram extends the session, even when the controller answers an error.
A hello extends the session only when its method succeeds. These datagrams never
extend a session: a hello with a wrong secret, a message that the driver cannot
read, an unknown function hash and a datagram with another session id.

The driver counts the seconds since the last valid datagram of each session and
rounds `max_idle_ms` up to whole seconds. A session ends one to two seconds
later, so a heartbeat of the last moment still arrives. The end of a session frees its place, ends its events and calls the
method of the goodbye. The driver writes one log line at the start and one at the end of
a session. The guide of hexagonal-rust describes both lines under `Log lines`.
`max_idle_ms` below 1 is refused at the start.

A load balancer in front of the servers also remembers sessions for a limited
time. Choose a `max_idle_ms` below the time of the load balancer. A load
balancer that forgets a session first can send the next datagram to another
server. The session is unknown to this server, so the server drops the datagram,
and the client must say hello again.

### Goodbye

`goodbye` names the rpc that closes a session. The key is optional.

```yaml
layout:
  hello: Hello
  goodbye: Goodbye
  calls:
    Goodbye:
      method: Game.end
```

```yaml
types:
  Listener:
    sessionId: bytes
controllers:
  Game:
    methods:
      end:
        input: Listener
```

The driver calls the method once for each ended session. The driver makes no
difference between a goodbye of the client and the end after the idle time, so
the controller deletes its state in one place. The session ends even when the
method answers an error.

A goodbye gets no answer. A lost goodbye changes nothing, because the idle time
ends the session. The driver ignores a second goodbye and a goodbye of an
unknown session.

A program without the key `goodbye` learns about the end of a session only from
its events: a send into the channel of an ended session fails.

The generator refuses a goodbye without a hello, a goodbye whose messages hold
fields, and a goodbye whose method does not read `sessionId`.

### Heartbeat

A heartbeat is a datagram that only extends its session. No controller gets
called, and the driver sends no answer. The proto document needs no line for the
heartbeat, because the generator adds the rpc `Heartbeat` with an empty message
to each service with sessions. A client in another language sends the usual
frame with the function hash of `package.Service/Heartbeat` and no message.

A client without heartbeats keeps working, because each valid datagram extends
the session. The generator refuses an rpc with the same function hash as the
heartbeat.

### Events

An event is a message that the server sends without a request. The method of an
event has the key `stream` in `controllers.yaml`.

```yaml
types:
  Listener:
    sessionId: bytes
  Count:
    total: integer
controllers:
  Game:
    methods:
      count:
        input: Listener
        stream: Count
```

The driver calls the method once after each successful hello. The driver sends
each event of the receiver as the request message of the rpc. The events end
when the receiver ends, when the session ends or when the same session sends a
second hello. A second hello calls the method again. The driver drops the
receiver as soon as the session ends, and `send` of the controller then answers
`false`. At most one old event for each event method can arrive after the answer
to the second hello, because the driver does not interrupt a running send. A
client that says hello several times in a short time can get one such event from
each of its old sessions, one after the other.

The events of a session need no thread. When the network takes the events of a store more
slowly than the program writes them, a session can fall too far behind. The list of events
with the size `keptEvents` then no longer holds the next event of this session. The driver
logs one line such as `the stream Count is 1200 events behind and continues with the next event`.
The client gets no message about the lost events, as for each datagram that the network loses.

The generator refuses an event without the key `hello` and an event whose reply
message has a field.

### Dropped datagrams

The driver sends nothing in these cases:

- The datagram has no valid frame, and the driver writes no log.
- The datagram is longer than 508 bytes.
- The datagram has another version or an unknown function hash.
- The session is not open, or `max_sessions` allows no other session.
- The type of the program cannot hold a value of the message.
- The controller answers an error.

The driver writes each cause to stderr once for each network address. The whole
chain of a controller error stands in this log.

`UdpDriver` has the same functions as the driver of rest-rust, and `announce`
prints `LISTENING_UDP <port>`. A pause of 50 milliseconds follows a failure of
the socket, and the driver logs one line for each pause. `serve` ends after 100
failures in a row. The guide of hexagonal-rust lists every fixed number in one table.

## Client

The file `src/adapter/arena_client/forge-dev.yaml` makes a client for the
program whose proto document it names. The cell has no key `calls`. The keys
`hello` and `goodbye` name the same rpcs as in the driver of the other program,
and a client without `hello` sends no heartbeat.

```yaml
name: arena
kind: udp
language: rust
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/udp-rust
proto:
  specPath: ../../../.forge/spec-cache/arena.v1.proto
layout:
  hello: Hello
  goodbye: Goodbye
```

The directory `arena_client` gives the port `ArenaClient`, the adapter
`ArenaUdpClient` and the messages in `src/types/arena_messages`.

| Configuration key | Meaning |
|---|---|
| `address` | the host and the port of the other program, required |
| `session_id` | the session id with exactly 16 bytes, required |
| `default_operation_time_limit` | the longest time of one call. `defaultOperation.timeLimit` in `wiring.yaml` gives the default |
| `max_concurrent_calls` | the largest number of calls that wait for an answer at the same time. `maxConcurrentCalls` in `wiring.yaml` gives the default, and the key exists only when `wiring.yaml` has the number |
| `max_idle_ms` | the value of `max_idle_ms` of the server, 60000 by default. Only a client with `hello` has this key |

The client sends heartbeats by itself after a successful hello. A heartbeat
leaves when the client sent nothing for a third of `max_idle_ms`, which is 20
seconds by default. A client that sends other messages in this time sends no
heartbeat. Two heartbeats can get lost, and the session still lives.

Change `max_idle_ms` of the server and of its clients together. A client with a
longer time than its server sends too few heartbeats and loses a silent session.
A client with a shorter time only sends more heartbeats than necessary.

The heartbeats end when the client says goodbye and when the program drops the
client. A silent client does not notice that its server started again. The next
method with an answer fails after the time limit, and the program says hello again.

The key `timeLimit` in `wiring.yaml` is required for each client with a method that
waits for an answer. A call without an answer in this time also logs one line with
the method and the time limit:

```yaml
binary: memo
ports:
  ArenaClient:
    adapters:
      arena_client:
        adapterPolicy:
          defaultOperation:
            timeLimit: 2s
          maxConcurrentCalls: 20
```

The key `maxConcurrentCalls` is optional and limits the methods with an answer that wait
at the same time. The next call waits until another call ends, and the waiting time counts
as a part of `timeLimit`. A method without an answer never waits and is not counted. A
client without the key makes every call at once.

A method returns at once when its reply message has no field. Every failure is
the variant `Runtime` of `ArenaClientError`, because UDP carries no type of an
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
