# udp-rust

A forge-dev generator that turns one proto3 file into the rust skeleton
of every UDP datagram service it declares. It fills one cell, a module
directory under `src`. The cell holds the prost message types, the codec,
the client port trait, the controller trait with its struct and `new`,
the listening driver and the client adapter. With a hello rpc named it
also holds a session gate port, a broadcast port, a push enum, the peer
table adapter, a session controller and a tick driver.

The proto service block is the handler mapping, the same shape gRPC
uses. One rpc is one datagram kind. An rpc whose reply type is named
`Nothing` gets no reply on the wire.

The parser is the one grpc-rust-tonic uses. It reads `package`,
`message` with scalar and message fields, and `service` with unary
rpcs. It refuses imports, options, enums, extend, streaming, nested
messages, oneofs, maps and qualified type references, with a clear
error naming what broke.

The shared parser accepts a repeated field and udp-rust refuses it by
its own rule, `RefuseRepeatedFields`, which runs before any file is
emitted. The message names the field and the message it sits in, `field
"payload" of message "Echo" is repeated, udp-rust does not support
repeated fields`. The 508 byte budget and the fixed slots make a list on
the datagram wire a shape nobody has designed.

This file sits inside the cell, at `src/udp/forge-dev.yaml`. The build
step that runs it points `src` at the cell.

```yaml
name: songe-hello
kind: udp
language: rust
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/udp-rust
proto:
  specPath: ../../.forge/spec-cache/udp/hello.v1.proto
layout:
  cell: udp
  hello: Hello
  push: [Counter]
  ports:
    - name: TickCounter
      kind: countUp
      adapters: [memory]
```

The path is cell relative, so it climbs to the repo root and reads
`.forge/spec-cache/udp/hello.v1.proto`. The resolver copies a spec under
its own basename, and a repo resolves a REST spec, a gRPC proto and a
UDP proto at once. The udp directory keeps the UDP proto from landing on
the gRPC one when both are named `hello.v1.proto`.

The `generate` tool takes the normalized forge-dev model. `name` is the
service and names the crate. `protoSpec` is the proto3 document.
`layout.cell` names the module directory and defaults to `udp`.
`layout.hello` names the rpc a session opens with. `layout.push` lists
the rpcs the server sends to a client. A name in either list that is
not an rpc of the proto ends the generation with an error naming it. A
push with no hello is refused, because a push reaches the peers a hello
admitted.

`layout.ports` lists the ports the controller holds beyond the ones the
transport gives it, the way a store port serves a rest controller. An
entry is a Pascal case trait name, or an object that carries `name`,
`kind`, `adapters` and `spec`. `spec` holds the settings that only this
kind understands. A kind without settings has no `spec`.

An entry with a `kind` is a port this cell writes, so the engine emits
`port/zz_generated_<snake>.rs` holding the trait under mockall automock
and every adapter the `adapters` list names. The manifest provides it,
and the controller imports it from this cell. A udp cell holds no
OpenAPI schemas, so its kinds are the ones that have no settings. `countUp`
has the method `next`, which answers the next number. `createUuid` has the
method `create`, which answers a new uuid of version 4.

An entry with no kind names a port **another cell provides**. This cell
writes none of it. The manifest lists it under `requires.ports` only,
and the controller imports it from `crate::port::<snake>`, the one path
the crate root re-exports every port to.

Either way the controller struct gains one boxed field after the
broadcast port. `new` takes one `<Service>ControllerPorts` struct holding
the same fields under the same names, and wiring.yaml names its adapter.
A controller holding no port takes an empty ports struct. State
a controller keeps across calls lives behind such a port, never in a
static.

`<Service>ControllerError` gains one arm per held port that answers an
error, `<Port> { id, source }`, where `source` is a `Box<dyn
std::error::Error + Send + Sync>`, so the driver never sees the type of a
port error. The `_impl` file writes
`impl From<<Port>Error> for <Service>ControllerError`. The conversion
fills `id` from the `subject()` every port error answers. A body reaches
a port with `?` and writes no `map_err`. A controller that must answer a
refusal matches it before the question mark. A counter port answers no
error, so it gets no arm. `<Service>ClientError::subject()` answers the
full method name of its rpc.

The udp driver answers every controller error the same way, a port arm
included. It logs the error chain and drops the datagram, because the
wire carries no refusal.

Every emitted path is relative to the cell directory. The engine never
writes above it.

## What the proto decides

For every `service` in the file:

| Emitted, under the cell | Holds |
|---|---|
| `types/zz_generated_<service>_messages.rs` | one prost message per message reachable from the service's rpcs |
| `types/zz_generated_context.rs` | `Context`, the session id and the peer address a handler receives |
| `types/zz_generated_<service>_codec.rs` | the frame, the schema version, the function hash of every rpc and the prost encode and decode |
| `controller/zz_generated_<service>_controller.rs` | trait `<Service>Controller` and its error enum |
| `controller/zz_generated_<service>_controller_impl.rs` | the struct `<Service>ControllerImpl` with its ports and `new` |
| `port/zz_generated_<service>_client.rs` | trait `<Service>Client`, one async method per inbound rpc, and its error enum |
| `driver/zz_generated_<service>_udp_driver.rs` | `<Service>UdpDriver`, a socket loop forwarding each datagram to the controller it was built with |
| `adapter/zz_generated_<service>_udp_client.rs` | `<Service>UdpClient`, one datagram out and one reply in, behind the port trait |

The user writes `src/<cell>/controller/<service>_controller.rs` holding
`impl <Service>Controller for <Service>ControllerImpl`. A missing file
is a compile error naming it.

Each layer directory carries a `mod.rs` that mounts its generated file
and aliases it under the logical name. The cell's own `mod.rs` lists
the layers.

## What a hello adds

Naming `layout.hello` turns the session on. The cell then emits these
too.

| Emitted, under the cell | Holds |
|---|---|
| `types/zz_generated_admission.rs` | `Admission`, `Admitted` or `Refused { reason }`, and `Admitted { grant }` under a client gate |
| `types/zz_generated_<service>_push.rs` | `<Service>Push`, one variant per push rpc carrying its request message, and `kind()` |
| `port/zz_generated_<service>_session_gate.rs` | trait `<Service>SessionGate` with `admit(session_id, &hello, peer)` answering an `Admission`, under mockall automock |
| `types/zz_generated_<service>_sender.rs` | `<Service>Sender`, a boxed function that sends bytes to an address |
| `controller/zz_generated_<service>_session_controller.rs` | trait `<Service>SessionController` the drivers take, with `check_admission`, `open_session`, `follow_session`, `attach_sender` and `sender_attached`, and its error enum |
| `controller/zz_generated_<service>_session_controller_impl.rs` | `<Service>SessionControllerImpl` holding the session gate port and the peer table port. The engine writes the whole controller |
| `port/zz_generated_<service>_peer_table.rs` | trait `<Service>PeerTable` the session controller takes, with `attach`, `attached`, `admit_peer`, `follow_peer`, `peer_of`, `peers` and `deliver` |
| `port/zz_generated_<service>_broadcast.rs` | trait `<Service>Broadcast` the controller takes, with `send_to(session_id, push)` and `send_all(push)` |
| `adapter/zz_generated_<service>_udp_peer_table.rs` | `<Service>UdpPeerTable`, the peer table and the socket slot, implementing the peer table port |
| `adapter/zz_generated_<service>_udp_broadcast.rs` | `<Service>UdpBroadcast`, encodes a push and delivers it through the peer table port it is built with, implementing the broadcast port |
| `driver/zz_generated_<service>_tick_driver.rs` | `<Service>TickDriver`, calls `on_tick` on the controller every `interval_ms` |

The controller trait gains `on_tick(&self)`. The struct gains one
field, the broadcast port, and `new` takes it. The error enum gains the
port arm `<Service>Broadcast { id, source }` like every other held
port. `<Service>BroadcastError::subject()` answers the session id
rendered with `{:?}`. A push rpc gets no inbound method on the
controller and no method on the client port. The codec still names its
method and hash and emits `encode_push` and `decode_push`.

The manifest lists the gate and the peer table under `ports` on the
session controller, the broadcast under `ports` on the controller, and
two adapters under `provides.adapters`. The udp driver and the tick
driver list both controllers under `requires`. `udp_peer_table`
implements the peer table port with `max_sessions`. `udp_broadcast`
implements the broadcast port and names the peer table under its own
`ports`, so hexagonal-rust builds the table first and hands it to the
broadcast adapter's `new`. The tick driver sits under `provides.drivers` as `tick` with `interval_ms`.
The wiring names an adapter for the gate. It stays silent on the peer
table and the broadcast, because the cell provides their only adapter.

## The gate adapters

`layout.gate` declares the adapter the cell emits for its gate. A gate
carries `adapters` and `spec`. An adapter kind is `secret` or `client`.
`spec` holds one block for each adapter, below the name of the adapter.
The engine refuses any other key by name.

```yaml
layout:
  hello: Hello
  gate:
    adapters: [secret]
    spec:
      secret:
        field: secret
```

The secret adapter compares the hello field that `field` names to one
configured secret. A `secret` block without `secret` in `adapters` is
refused by name. Under a secret gate `Admission::Admitted` carries
nothing and the controller `hello` takes the request and the context.

The secret adapter compares with
`aws_lc_rs::constant_time::verify_slices_are_equal`. The time of the
comparison does not show how many bytes of an offered secret are right.
The time can still show the length of the secret, so use a long and random
secret. The loader that configgen-gen writes refuses an empty secret at
the start of the program. A crate with a secret gate declares `aws-lc-rs`
in `Cargo.toml` as an optional dependency and lists `dep:aws-lc-rs` below
the feature `layer-adapter`. udp-rust refuses the gate by name while
`Cargo.toml` does not declare the crate.

The client adapter calls a declared rpc on a client port another cell of
the crate provides. udp-rust reads the manifest of every sibling cell
under `src` to find that port, its rpc and the rpc's request fields.

```yaml
layout:
  hello: Hello
  gate:
    adapters: [client]
    spec:
      client:
        port: WorldClient
        rpc: VerifyAdmission
        request: { secret: secret, character_id: character_id }
```

`request` maps every request field to a hello field of the same type.
The adapter lands in `adapter/zz_generated_<service>_session_gate_client.rs`
as `<Service>SessionGateClient`. Its manifest entry lists the client port
under `ports` and names the rpc under `rpc`, and the cell lists the
client port under `requires.ports`, so hexagonal-rust builds the client
first. The reply is the grant. `Admission::Admitted { grant }` carries
it, the driver hands it to the controller and `hello` takes
`grant: &<Reply>` as its third argument. A detailed member of the client
error answers `Refused` with the status message. `Runtime` answers the
gate error. `admit` is synchronous, so the datagram loop waits one round
trip per hello.

A gate that names `secret` and `client` together is refused by name,
because the secret adapter answers no grant and the controller `hello`
takes one signature. Every client refusal starts with
`declaring the client adapter of <Service>SessionGate:` and names a
missing client block, a client block `adapters` never names, a port no
sibling cell provides, an rpc the port never serves, a request field the
request never declares, a request field left unmapped, a source the
hello never declares, a source of another type, a reply mapping and a key
the client block does not know.

## The session flow

The driver decodes a datagram, then looks at its rpc. The driver reaches
the gate and the peer table through the session controller only. The
session controller holds no state and no lock, so the lock inside the
peer table stays the only one.

On the hello rpc the gate receives the session id, the decoded hello
and the peer. `Admitted` calls the controller. When the controller
answers, the session enters the peer table with that peer and the reply
goes out. When the controller fails, nothing enters the table. `Refused`
drops the datagram and logs the reason once per peer. A full table
refuses a session it does not hold and logs once per peer.
`max_sessions` sizes it, 64 by default.

On any other inbound rpc a session the table does not hold is dropped
and logged once per peer. A session it holds moves to the sender's
address before the controller runs. The server always uses the latest
address for a session.

The same hello again from a new address goes through the gate again
and, when admitted, replaces the peer. That is a reconnect.

A push reaches a peer through the broadcast port. The controller sends
`<Service>Push` to one session or to every session. The broadcast
adapter encodes it with the codec, the method hash of the push rpc and
the same frame as a reply, and the peer table delivers it through the
socket the udp driver attached at bind. Before bind every send fails
naming the unbound driver. A send to every session skips a peer the
socket refuses and answers how many it reached.

The tick driver takes `interval_ms`, refuses a value below 1 at bind,
prints `TICKING <ms>` on announce, and calls `on_tick` on every tick.
The controller pushes state from there and keeps any count behind a
port from `layout.ports`. Before its loop `serve` waits up to ten
intervals for the peer table to hold a socket, because main spawns the
tick driver before it binds the udp driver. When none arrives it ends
with an error naming `driver_udp`, so a tick driver enabled beside a
disabled udp driver stops instead of failing forever. An `on_tick`
error is logged with its chain and the next tick runs.

## The wire layout

A datagram is the udplb frame.

| Bytes | Field |
|---|---|
| 0-3 | magic `0x55554944` big endian |
| 4-19 | session id, 16 bytes |
| 20 | schema version |
| 21 | function hash |
| 22-N | payload, one prost message |

A datagram carries at most 508 bytes, the magic counted, so a payload
holds at most 486. A reply repeats the session id, the version and the
function hash of the request it answers. A push carries the session id
of the peer it reaches and the function hash of its push rpc.

The schema version is the number in the version segment of the proto
package. `songe.hello.udp.v1` gives 1.

The function hash is FNV-1a 32 over the full method name in the form
`package.Service/Method`, folded to 8 bits by the xor of its four
bytes. The engine computes every hash at generate time and emits
`<RPC>_METHOD` and `<RPC>_HASH` in the codec. Two methods that fold to
the same byte end the generation with an error naming both.

The codec refuses a datagram with no magic, one shorter than a header,
one over 508 bytes, one that speaks another schema version, one whose
function hash names no rpc, and one whose function hash names a push
rpc arriving inbound. A client reading a reply also refuses a datagram
framed with a session id it never opened.

## The driver

Adapter ports go into controllers. Controller ports go into drivers.
Everyone can use the types. A driver never sees an adapter port, and a
controller never sees a driver.

`new` takes the config, one `<Service>Controller` behind `Arc<dyn>`,
and with a hello the `<Service>SessionController` after it. `bind` opens
the socket and hands a `<Service>Sender` to `attach_sender`. A
`<Service>Sender` is a function that sends bytes to an address, so the
session controller knows no protocol. `announce` prints
`LISTENING_UDP <port>` when a caller asks for it.

A datagram whose session id is 16 zero bytes is the udplb health probe.
The driver answers it verbatim before it decodes anything.

A datagram that speaks another schema version is dropped and logged
once per peer. A datagram whose function hash names no rpc is dropped
and logged.

A recv error pauses 50 milliseconds. A hundred in a row ends `serve`
with the address and the count.

## What the crate needs

The crate needs `prost`, `thiserror` and `tokio` with `net` and `time`,
plus `mockall` under dev. It needs no build script and no `protoc`,
because the message types carry their own prost derives.

The consumer's own `lib.rs` mounts the cell with one plain line, which
hexagonal-rust writes from `layout.cells`:

```rust
pub mod udp;
```
