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

The engine runs `cargo check` four times. Each run compiles one part of the crate, and the test code of this part too.

| Run | Compiled layers |
|---|---|
| no feature | types |
| `layer-controller` | types, adapter ports, controller ports, controllers |
| `layer-adapter` | types, adapter ports, adapters |
| `layer-driver` | types, controller ports, drivers |

The directory `controller` holds the trait and the error of a controller in one generated file. The implementation sits in other files behind the feature `layer-controller`, so the driver run does not contain it. A controller error holds the cause as `Box<dyn std::error::Error + Send + Sync>`, so the driver run needs no adapter port.

A forbidden use does not compile, because the layer that it names is absent from the run. The compiler reads the code, so an alias, a macro or a relative path cannot hide a forbidden use.

A test inside a layer follows the same rule. The test of a controller uses mocks of the ports and never a driver, an adapter or `tokio`.

The four runs start at the same time. Cargo locks its target directory during a build, so each run has its own directory under `layer-check` in the target directory of the crate. The first check compiles the dependencies for each run, and later checks compile only the crate.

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

The engine goldenpath-lint refuses other features and every dependency that no layer owns.

## Output

A passing crate reports four passed runs. A failing crate reports the compiler message of every failed run.

## Next

- [schema.md](schema.md)
