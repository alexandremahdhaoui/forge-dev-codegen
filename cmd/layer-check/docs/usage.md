# layer-check

Fail a Rust crate when one layer uses a layer that it must not know.

## Why

A service is one crate with one directory for each layer. The Rust compiler lets every module of a crate use every other module. A controller that uses an adapter directly can no longer run against a mock in a unit test.

## Direction

- Adapter ports go into controllers. An adapter port is a trait that an adapter implements, such as `AccountStore`.
- Controller ports go into drivers. A controller port is the trait of a controller, such as `AccountController`.
- Everyone can use the types.
- A driver never sees an adapter port, and a controller never sees a driver. No exception exists.

## Use

```yaml
test:
  - name: layers
    runner: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/layer-check
    spec: {}
```

## How the check works

The generators write one Cargo feature in front of each layer. The feature `layer-adapter` stands in front of `pub mod adapter;`, for example. The types carry no feature, so every layer can use them.

The engine compiles four parts of the crate with `cargo check`. The engine compiles each part two times. The first time includes the test code. The second time leaves the test code out, so a test module cannot hide a use in the normal code.

| Feature | Compiled layers |
|---|---|
| no feature | types |
| `layer-controller` | types, adapter ports, controller ports, controllers |
| `layer-adapter` | types, adapter ports, adapters |
| `layer-driver` | types, controller ports, drivers |

A driver changes no file, starts no program, reads no clock and creates no random value. Such a call goes through a port of a controller, so a command can show every change before it asks the user. For the feature `layer-driver` the engine therefore also runs clippy with two groups of forbidden functions.

- Every function that a port kind lists under `owns`, such as `std::fs::write`, `std::process::Command::new` and `uuid::Uuid::new_v4`.
- Every other function that reads or changes files, such as `std::fs::remove_dir_all`.

A driver may still use sockets, the terminal and a pause such as `tokio::time::sleep`. An `allow` attribute in the code does not stop this clippy run. Test code of a driver may call every function.

The directory `controller` holds the trait and the error of a controller in one generated file. The implementation sits in other files behind the feature `layer-controller`, so the driver run does not contain it. A controller error holds the cause as `Box<dyn std::error::Error + Send + Sync>`, so the driver run needs no adapter port.

A forbidden use does not compile, because the layer that it names is absent. The compiler reads the code, so an alias, a macro or a relative path cannot hide a forbidden use.

The check stops mistakes. The check does not stop a person who changes the check itself. The engine goldenpath-lint refuses the known ways around the check, such as a `cfg` attribute other than `cfg(test)`, a library that starts in another file than `src/lib.rs` and a changed layer feature. Four gaps stay.

- The engine goldenpath-lint reads the text of a layer and does not find a macro that builds a `cfg` attribute from three or more separate pieces.
- A build script made by hand can print `cargo:rustc-cfg=feature="layer-port"` and turn a layer on in every part of the crate. No engine reads a build script made by hand.
- A macro made by hand can receive the word `impl` as a parameter, for example `hand!(@ impl; Store for HandStore)` with the arm `(@ $word:tt; $($head:tt)*) => { $word $($head)* {} }`. The engine goldenpath-lint reads the text and finds no `impl` before the port, so no engine reports this adapter.
- A file made by hand counts as generated when its name starts with `zz_generated` and a comment before its first code line copies the header of a generator. Cargo builds such a file in `src/bin`, for example `src/bin/zz_generated_hand.rs`, without a `mod` line, so no engine reports an adapter in this file.

A test inside a layer follows the same rule. The test of a controller uses mocks of the ports and never a driver, an adapter or `tokio`.

Apart from the forbidden functions of a driver, a lint such as `dead_code` or `unused_imports` never fails the check, also when the crate denies the lint. A part of a crate leaves code unused that the complete crate uses, so a lint has no meaning there. The clippy stage of the repo reports these lints for the complete crate.

The four parts compile at the same time. Cargo locks its target directory during a build, so each part has its own directory. The path of this directory is `layer-check`, then the path of the crate, then the name of the feature, all below the target directory of cargo. Two crates that share one target directory do not disturb each other. The first check compiles the dependencies for each part, and later checks compile only the crate.

## Features in Cargo.toml

`Cargo.toml` declares the features. A crate that only one layer may use is optional, and the feature of this layer lists it.

```toml
[features]
default = ["layer-main"]
layer-port = []
layer-controller-port = []
layer-controller = ["layer-port", "layer-controller-port"]
layer-adapter = ["layer-port", "dep:rusqlite"]
layer-driver = ["layer-controller-port", "dep:axum", "dep:tokio"]
layer-main = ["layer-adapter", "layer-controller", "layer-driver", "dep:tokio"]
```

The engine goldenpath-lint refuses every other feature that names a layer, and every dependency that no layer owns.

## Output

A passing crate reports four passed tests, one for each part. A failing crate reports the compiler message of every failed part. When cargo fails without a compiler message, the report holds the text of cargo and the exit code or the signal.

## Next

- [schema.md](schema.md)
