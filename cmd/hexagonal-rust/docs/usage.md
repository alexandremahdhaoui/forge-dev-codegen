# hexagonal-rust

A forge-dev generator that stands one rust service crate up around the
cells that fill it. It reads no OpenAPI document and no proto file. It
reads the cell list, the wiring document and the manifest every cell
writes, and it answers the crate root, the root layer modules, the
config module, the config schema and main.

```yaml
name: songe-hello
kind: hexagonal
language: rust
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/hexagonal-rust
configGenerator:
  engine: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/configgen-gen
  outputDir: src/config
layout:
  cells: [rest, grpc, udp]
wiring:
  specPath: ./wiring.yaml
```

`layout.cells` lists the module directories under `src`. Each one owns
its own `forge-dev.yaml` and its own generator. `wiring.specPath` names
the document that says which adapter answers which port and which driver
starts.

## A declared helper module holds functions every controller shares

```yaml
layout:
  cells: [rest, grpc, udp]
  helpers: [presence]
```

`layout.helpers` lists module names. hexagonal-rust writes
`pub mod <name>;` into the root `src/controller/mod.rs` for each one.
The user writes free functions in `src/controller/<name>.rs`, and each
function returns one port error. A controller of any cell calls a helper
from `crate::controller::<name>` with `?`, and the From conversion of
its port arm carries the error into the controller error. A listed
helper with no file is a compile error naming the file.

The engine refuses four helper lists by name. A value that is not a
list of names is refused. A name Rust cannot spell as a module is
refused. A name listed twice is refused. A name that starts with
`zz_generated` is refused, because that prefix belongs to generated
files.

## The wiring document

```yaml
binary: songe-hello-node
ports:
  GreetingStore:
    default: sqlite
drivers:
  rest: { enabled: true }
  grpc: { enabled: true }
  udp:  { enabled: true }
```

`binary` names the binary main lands in, at
`src/bin/zz_generated_<binary>.rs`.

A candidate is the name of an adapter that a cell manifest or the crate
root provides. A generator writes every adapter, and the wiring refuses a
key that would name an adapter written by hand.

A field carries a type among string, integer, boolean and duration, plus
`required`, `secret`, `default` and `description`. A required driver field
lands in the Spec schema's `required` list and carries no default, so the
loader configgen-gen writes refuses to start the node by name while the key
is unset. A required adapter field stays out of the `required` list and
carries `x-required-when` with `key` set to its port choice key and `equals`
set to its adapter name. The loader resolves every choice first and refuses
to start the node naming the field and the choice only while the choice
names that adapter. A node that picks another adapter starts with the field
unset. A field marked `secret` carries `x-secret: true` in the Spec schema,
so chart-gen reads its value from a Kubernetes Secret and never from values.
hexagonal-rust refuses by name a field marked `secret` that is no string, that
is not `required` or that carries a default.

The crate root secret adapter declares its `secret` field and the field it
answers, `id` for a TicketVerifier, as required fields, so both fields wait
on the `ticket_verifier` choice. The crate root secret adapter marks its
`secret` field and never the field it answers.
The crate root secret adapter is named `<port>_secret`, the rule every
adapter of a port kind follows, so a TicketVerifier reads
`ticket_verifier_secret_secret` and `ticket_verifier_secret_id` and two
secret ports never share a key.

The crate root secret adapter compares the offered token and the secret in
constant time with the crate `aws-lc-rs`. A crate that lists the adapter
declares `aws-lc-rs` in `Cargo.toml` as an optional dependency and lists
`dep:aws-lc-rs` below the feature `layer-adapter`. The time of the
comparison can still show the length of the secret, so use a long and
random secret. The program refuses a secret below 8 characters at the start.

## What it refuses

Every refusal names the thing that broke.

- a listed cell with no `src/<cell>/forge-dev.yaml`
- a listed cell with no `src/<cell>/zz_generated_cell.yaml`
- a port a controller consumes and the wiring names no candidate for
- a candidate that no manifest provides
- a driver in a manifest that carries the key `ports`
- a driver the wiring names and no manifest provides
- a driver a manifest provides and the wiring never names
- a driver that requires a controller trait no manifest provides
- a key the wiring schema does not know
- two rest cells that both use `x-auth`, because one crate holds one
  `AuthenticationController`
- two owners, a driver, a port or an adapter, that spell one config key
- a line `configFile` without `default`, and the line in the wiring document of
  a program that has a cell of cli-rust-clap
- a `Cargo.toml` without `serde` or without `serde-saphyr`

## What it emits

| Emitted | Holds |
|---|---|
| `src/lib.rs` | one `pub mod` per root layer, the config module and every cell |
| `src/<layer>/mod.rs` | the root layer. A controller, a port and a type open with the clippy forbid, an adapter and a driver with the clippy allow |
| `src/config/mod.rs` | mounts the loader the config generator writes |
| `zz_generated_clippy.toml` | the functions of input and output that a controller, a port and a type may not call |
| `zz_generated_config_spec.yaml` | the Spec schema the config generator reads |
| `src/bin/zz_generated_<binary>.rs` | main |
| `zz_generated_build.rs` | the crate root build script, when a cell manifest declares `buildScript` |

## The build script

A cell that compiles something before the crate, a grpc cell with its
proto, declares `buildScript` in its manifest. That file holds one
function named after the cell, `pub fn build_<cell>()`, and no
`fn main`. The crate root `zz_generated_build.rs` includes every cell
build script and writes the one `fn main`, calling each build function
in cell name order and failing on the first error with the cell named.
Any number of cells may declare one. No cell declaring one means no
crate root build script.

## The layers in Cargo.toml

`src/lib.rs` mounts each layer behind a Cargo feature, so `Cargo.toml`
declares the seven features `layer-port`, `layer-controller-port`,
`layer-controller`, `layer-adapter`, `layer-driver`, `layer-main` and
`default`. The feature `layer-controller-port` mounts the directory
`controller`, and the feature `layer-controller` mounts the
implementations and the helpers inside it. A crate
that only one layer may use is optional, and the feature of this layer
lists the crate. The document of the engine layer-check shows the block.

`clippy.toml` is a symbolic link to `zz_generated_clippy.toml`:

```sh
ln -s zz_generated_clippy.toml clippy.toml
```

## The config keys

The schema holds one property per decision.

| Key | Type | From |
|---|---|---|
| `<port>` | string | the port choice, defaulting to the wiring default |
| `<candidate><Field>` | the field type | one candidate config field |
| `driver<Name>` | boolean | whether that driver starts |
| `<driver><Field>` | the field type | one driver config field |

An adapter field and a driver field follow one rule. The key is the
owner's name and the field, with no port in front. Adapter names are
unique across the crate, so the key stays unique. Two owners that still
spell one key are refused, naming both.

The schema declares the port choice as a string. Main matches it and
answers an error naming the port and every candidate it knows.

### Config file

Every program reads a config file, also a server without commands. The
default path is `{homeDir}/.config/NAME/config.yaml`, and NAME is the value of
`binary`. The user chooses another file with `--config-file` or with the
variable `NAME_CONFIG_FILE`. A missing file at the default path is accepted,
and a program without a home directory starts without the file. A missing file
that the user names is refused.

The wiring document of a server chooses another default path with one line.

```yaml
binary: songe-hello-node
configFile: { default: "{homeDir}/.hello.yaml" }
```

A program with a cell of cli-rust-clap writes this line in `cli.yaml`, and the
same line in the wiring document is refused.

`Cargo.toml` needs `serde` with the feature `derive` and `serde-saphyr` 3.1.
hexagonal-rust refuses a crate that misses one of them.

## Main

Main loads the config, matches each port choice into one boxed adapter,
builds each controller from its `<Trait>Ports` struct filled by field
name, one field per port named after the port in snake case, and starts
each driver its flag enables. A driver is built with its config and the
controllers it requires, bound, announced and spawned. Main refuses to
run with every driver disabled.

The exit code tells whether the program worked. Main returns exit code 0
after every started driver ended without an error. Main prints the error
and returns exit code 1 when the config, an adapter or the start of a
driver fails. The first driver that fails or panics while the program runs
stops the whole program with exit code 1. A supervisor such as Kubernetes
restarts the program instead of keeping a program with a missing server.

An adapter a manifest lists with `ports` consumes those ports. Main
builds them first and hands them to `new` after the config struct, so a
generated REST client receives its `TokenSource`. A port only such an
adapter consumes still needs a candidate in the wiring. Two adapters
whose ports form a cycle are refused by name.

### A tool with commands

A cell of cli-rust-clap declares the commands of the program in its manifest.
Main then holds one function for each command and picks the function by the
first argument, so one program holds the commands and the servers. At most one
cell declares commands, and `name` in its `forge-dev.yaml` equals `binary`.

```yaml
binary: memo
drivers:
  rest: { enabled: true }
```

| Call | Meaning |
|---|---|
| `memo write` | runs one command of `cli.yaml` |
| `memo show friday` | gives the command `show` the argument `friday` |
| `memo serve` | starts the servers, and exists only when the wiring names a driver |
| `memo --help` | lists the commands |

Each command loads only its own keys. The config schema carries `x-commands`,
and configgen-gen writes one loader for each command. A missing key of the
server therefore never stops a command. A command that lists a port of another
cell gets the adapter that the wiring picks.

Main prints the name of the program in front of an error. A tool without a
driver and without a port of another cell needs no `tokio`.

### Errors

Main holds its own function `error_chain`. The function prints an error
and every cause below the error on one line. Main needs the public crate
`anyhow` and no crate of a workspace. Main needs the public crate `tokio`
only when the wiring names a driver. The main of a crate with no driver
loads the config and ends.

## One path to every port

The root `src/port/mod.rs` re-exports every port any cell provides,
under the snake case of the trait name. `GreetingStore`, provided by the
rest cell at `rest::port::greeting_store`, is also
`crate::port::greeting_store`.

So a cell reaching a port another cell provides imports it from
`crate::port::<snake>` and never names the cell that owns it. That is
what lets the grpc cell's controller hold the store the rest document
declares. A cell keeps using its own path for a port it writes itself.

## The crate root ports

`TicketVerifier` and `TokenSource` are ports every rest cell needs and
none declares. When a cell manifest requires one and no cell provides
it, hexagonal-rust writes it once at the crate root, in
`src/port/zz_generated_ticket_verifier.rs` and
`src/port/zz_generated_token_source.rs`, mounted by the root
`src/port/mod.rs` as `ticket_verifier` and `token_source`. A ticket
verifier brings `Subject` with it, in
`src/types/zz_generated_subject.rs`, mounted as `subject`. The wiring
names one ticket verifier adapter and one token source adapter per
crate, so three client cells share one token source.

`TicketVerifier` is a port of the kind `verifyToken`, and its subject is
the schema `Subject` with the one property `id`. The port and its adapter
`secret` come from `internal/portkinds/verifyToken`, the same directory
that serves a `verifyToken` port of a rest document. The trait has the
method `verify`, and its error has the members `Refused` and `Call`.

## The client ticket verifier

`layout.ports` lists the crate root ports and the adapters the crate
root emits for each. An entry carries `name`, `adapters` and, when
`adapters` names `client`, a `spec` that holds the `client` block. Any
other key is refused by name. An adapter kind is `secret` or `client`,
and wiring.yaml picks one per node.

```yaml
layout:
  ports:
    - name: TicketVerifier
      adapters: [secret, client]
      spec:
        client:
          port: IdentityClient
          rpc: VerifyTicket
          request: { secret: token }
          reply: { id: account_id }
```

The client adapter calls the declared rpc on a client port another cell
provides. It reads the rpc, its request and its reply from that cell's
manifest. `request` maps every request field to its source, and the one
source is `token`. `reply` maps every `Subject` field to a reply field.
The adapter lands in `src/adapter/zz_generated_ticket_verifier_client.rs`
as `TicketVerifierClient`, named `ticket_verifier_client`, and lists the
client port under its `ports`, so main builds the client first. A
detailed member of the client error answers `Refused` with the status
message. `Runtime` answers `Call`.

Every refusal starts with `declaring the client adapter of TicketVerifier:`
and names a missing client block, a client block that `adapters` never
names, a port no cell provides, an rpc the port never serves, a request
field the request never declares, a request field left unmapped, a source
that is not `token`, a request field whose type is not the type of its
source, a `Subject` field left unmapped, a reply field the reply never
declares, a `Subject` field `Subject` never declares, a reply field whose
type is not the type of its `Subject` field and a key the client block
does not know.
