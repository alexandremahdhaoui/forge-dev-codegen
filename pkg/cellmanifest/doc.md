# Cell manifest

The cell manifest is the contract between a transport engine and hexagonal-rust.
One schema serves every writer and every reader, in any language.

A transport engine generates a cell inside a service crate. It knows what that
cell holds. hexagonal-rust generates `lib.rs`, the root layer modules and main.
It knows nothing about a cell until the cell says so. The manifest is how a cell
says so.

## The file

Every transport engine writes `zz_generated_cell.yaml` beside the code it
generates. The first line names the generator and forbids hand edits.

Every manifest carries `version: "1"`. A reader refuses any other value.

The manifest lists what the cell provides and what it needs.

- `provides.drivers` a driver, its config fields, under `calls` every method
  of controllers.yaml that the driver calls, such as `Friend.openChat`, and
  under `protocol` the transport it listens on, `TCP` or `UDP`.
  A driver that listens on nothing carries no protocol. hexagonal-rust hands
  each controller of these methods to `new` once, sorted by the name of the
  trait. A method with `subject: true` adds the AuthenticationController. A
  driver never sees an adapter
  port, so the key `ports` is refused there. chart-gen emits one container
  port and one service port per driver with a protocol
- `provides.adapters` an adapter, the port it implements, whether its `new` is
  fallible, the port traits it consumes under `ports`, its config fields.
  hexagonal-rust builds a consumed port before the adapter and hands it to
  `new` after the config, in manifest order. An adapter never consumes the
  port it implements. An adapter that calls one rpc of a client port names
  that rpc under `rpc` and lists that client port as its one entry under
  `ports`
- `provides.controllers` a controller trait, its impl struct, its ports
- `provides.ports` a port trait the cell declares. `infallible` marks a port
  whose functions never fail and that has no error type, and hexagonal-rust
  refuses a command that lists such a port. A client port lists under
  `rpcs` every rpc it serves. Each rpc carries its `name`, a `request` and a
  `reply`. Each message carries its Rust `type`, the `module` path that holds
  it and its `fields`. Each field carries its `name`, its proto `number`, its
  `kind` among `scalar` and `message`, `repeated`, and the `scalar` type or
  the `message` name it holds. A field with `optional` can be absent, and a
  field with `nullable` can be null. An rpc with `stream` answers a channel of
  replies. `messages` lists every other message that a
  field of these messages holds. hexagonal-rust writes the port into
  `src/port` and the messages into `src/types`
- `provides.tool` the commands of a command line program. `name` is the name
  of the program. `parameters` holds one property of the config spec for each
  parameter. A property with the format `directory` or `program` is a path in
  Rust, and hexagonal-rust writes the property into the config spec without
  the format. `general` lists the parameters that belong to the whole tool, so
  their flags stand before or after the command and every command accepts
  them. Each entry of `commands` carries its `name`, its `description`,
  every parameter whose value the command uses under `parameters`, the parameters
  that a user types without a flag under `arguments` in the order of the words,
  the parameters of its input struct under `input`, the parameters of its
  settings struct under `settings` in the order of the struct, and the ports of
  other cells under `ports`. `reads` and `changes` say which functions the ports of the command
  hold. `preview` names the command whose changes the command only prints.
  hexagonal-rust derives the types from the name of the command, such as
  `WriteController` and `WriteDriver`. One crate holds one tool
- `requires.ports` a port trait the cell needs somebody else to declare
- `buildScript` the cargo build script the cell emits, as a path relative to
  the cell. Optional. The name starts with `zz_generated`. hexagonal-rust
  includes every declared script from the crate root build script.

A config field carries a type among string, integer, boolean and duration, plus
`required`, `secret`, `default` and `description`. A field marked
`secret: true` holds a secret value, and hexagonal-rust writes the mark into
the config spec as `x-secret`. Validation refuses by name a field marked
`secret: true` that carries a default, because git holds no secret.
Validation refuses by name a field marked `secret: true` that is not
`required`, because no value can stand in for a missing secret.
hexagonal-rust writes a required adapter field into the config spec as
`x-required-when`, naming the port choice key and the adapter name, so the
field is required only while the choice names its adapter. Validation
refuses by name a required adapter field that is not a string, because
the config loader has no rule yet for a waiting key of another type. Names
are snake case. Types and traits are Rust idents. Modules are `::` paths and
every driver, adapter, controller and port names one.

An integer default above 2 to the 53 travels as a string, because JSON numbers
lose precision past that point.

## Who writes and who reads

| Role | Who |
|---|---|
| writer | rest-rust, grpc-rust-tonic, udp-rust, tui-rust, cli-rust-clap |
| reader | hexagonal-rust, udp-rust for a client gate, vectors-rust for the grant of a client gate |

`Read`, `Parse` and `Write` move the file. `ReadAll` reads the manifest of
every cell directory under one directory and passes over a directory that
holds none. `Validate` refuses a manifest the
reader cannot use. `Merge` gathers the cells of one service. It refuses two
manifests that name one cell. It refuses two cells that provide one driver name,
one adapter name or one controller trait. It refuses two cells that provide one
port trait from different modules and accepts a repeat that matches. `Schema`
returns the JSON Schema so a writer in another language checks its own output.
