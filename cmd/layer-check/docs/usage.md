# layer-check

Fail a Rust crate when one layer uses a layer that it must not know.

## Why

A service is one crate with one directory for each layer. The Rust compiler lets every module of a crate use every other module. A controller that uses an adapter directly can no longer run against a mock in a unit test.

## Direction

- Adapter ports go into controllers. An adapter port is a trait that an adapter implements, such as `AccountStore`.
- Controller ports go into drivers. A controller port is the trait of a controller, such as `AccountController`.
- Everyone except util can use the types.
- Everyone can use util, which holds pure functions for several places. Util uses no other layer.
- A driver never sees an adapter port, and a controller never sees a driver. No exception exists.

## Use

```yaml
test:
  - name: layers
    runner: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/layer-check
    spec: {}
```

## How the check works

The generators write one Cargo feature in front of each layer. The feature `layer-adapter` stands in front of `pub mod adapter;`, for example. The directory `src/util` carries no feature, so every layer can use it.

The engine compiles five parts of the crate with `cargo check`. The engine compiles each part two times. The first time includes the test code. The second time leaves the test code out, so a test module cannot hide a use in the normal code.

| Feature | Compiled layers |
|---|---|
| no feature | util |
| `layer-types` | util, types |
| `layer-controller` | util, types, adapter ports, controller ports, controllers |
| `layer-adapter` | util, types, adapter ports, adapters |
| `layer-driver` | util, types, controller ports, drivers |

The directory `controller` holds the trait and the error of a controller in one generated file. The implementation sits in other files behind the feature `layer-controller`, so the driver run does not contain it. A controller error holds the cause as `Box<dyn std::error::Error + Send + Sync>`, so the driver run needs no adapter port.

A forbidden use does not compile, because the layer that it names is absent. The compiler reads the code, so an alias, a macro or a relative path cannot hide a forbidden use.

## Calls that reach outside

A port kind such as `readFile` owns the functions that read a file, for example `std::fs::read`. A driver changes no file, starts no program, reads no clock and creates no random value. Such a call goes through a port of a controller, so a command can show every change before it asks the user. A sixth run uses clippy and refuses these functions in three places.

| Place | Refused |
|---|---|
| `src/driver` | every function that a port kind owns, and every other function that reads or changes files, such as `std::fs::remove_dir_all` |
| a hand written file in `src/adapter` | every function that a port kind owns |
| `src/util` | every function of the list in `zz_generated_clippy.toml` |

The message names the port kind to declare in `controllers.yaml`. An `allow` line in the code does not hide the call. The compiler flag `--cap-lints=allow` would hide every call, so the check refuses this flag by name in a variable such as `RUSTFLAGS` and in each `.cargo/config.toml` that cargo reads. A loaded file outside of `src` follows the strict rule of `src/util`. A call that comes out of a macro of a dependency follows the rule of the layer that uses the macro. A driver may still use sockets, the terminal and a pause such as `tokio::time::sleep`. Test code may call every function. A crate with an adapter for Windows gets the same run for the target `x86_64-pc-windows-gnu`, because the normal run leaves the code of this adapter out.

## Files that the compiler loads

The compiler writes a list of every file that a run loads, for example through `include!`, `#[path]` or a macro with another name. The check reads this list after each run. The engine goldenpath-lint already reads every `.rs` file below `src`, so the check reads every other loaded file. A file with a `cfg` attribute and a file with a path that starts with `crate::` or `super::` are refused by name, and another name for the crate such as `use crate as root` too, because such a file hides code of a layer. The check asks `rustc` whether a file is Rust code, so a help text, an SQL file or a picture stays allowed. The compiler reads only the first value of a file that stands in the place of a value. The check refuses a file with a rest after this value by name, and neither an `allow` line nor `Cargo.toml` hides the rest.

## Limits

The check stops mistakes. The check does not stop a person who changes the check itself. The engine goldenpath-lint refuses the known ways around the check, such as a `cfg` attribute other than `cfg(test)`, a library that starts in another file than `src/lib.rs` and a changed layer feature. Four gaps stay.

- The engine goldenpath-lint reads the text of a layer and does not find a macro that builds a `cfg` attribute from three or more separate pieces.
- A build script made by hand can print `cargo:rustc-cfg=feature="layer-port"` and turn a layer on in every part of the crate. No engine reads a build script made by hand.
- A macro made by hand can receive the word `impl` as a parameter, for example `hand!(@ impl; Store for HandStore)` with the arm `(@ $word:tt; $($head:tt)*) => { $word $($head)* {} }`. The engine goldenpath-lint reads the text and finds no `impl` before the port, so no engine reports this adapter.
- A file made by hand counts as generated when its name starts with `zz_generated` and a comment before its first code line copies the header of a generator. Cargo builds such a file in `src/bin`, for example `src/bin/zz_generated_hand.rs`, without a `mod` line, so no engine reports an adapter in this file.

A test inside a layer follows the same rule. The test of a controller uses mocks of the ports and never a driver, an adapter or `tokio`.

Apart from the refused functions of the sixth run, a lint such as `dead_code` or `unused_imports` never fails the check, also when the crate denies the lint. A part of a crate leaves code unused that the complete crate uses, so a lint has no meaning there. The clippy stage of the repo reports these lints for the complete crate.

## Speed

All runs compile at the same time. Cargo locks its target directory during a build, so each run has its own directory. The path of this directory is `layer-check`, then the path of the crate, then the name of the feature, all below the target directory of cargo. Two crates that share one target directory do not disturb each other. The first check compiles the dependencies for each part, and later checks compile only the crate.

## Features in Cargo.toml

`Cargo.toml` declares the features. A crate that only one layer may use is optional, and the feature of this layer lists it.

```toml
[features]
default = ["layer-main"]
layer-types = []
layer-port = ["layer-types"]
layer-controller-port = ["layer-types"]
layer-controller = ["layer-port", "layer-controller-port"]
layer-adapter = ["layer-port", "dep:rusqlite"]
layer-driver = ["layer-controller-port", "dep:axum", "dep:tokio"]
layer-main = ["layer-adapter", "layer-controller", "layer-driver", "dep:tokio"]
```

The engine goldenpath-lint refuses every other feature that names a layer, and every dependency that no layer owns.

## Output

A passing crate reports six passed tests, one for each run. A failing crate reports the compiler message of every failed run. When cargo fails without a compiler message, the report holds the text of cargo and the exit code or the signal.

## Next

- [schema.md](schema.md)
