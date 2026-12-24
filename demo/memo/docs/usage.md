# memo

`memo` is the demo tool of cli-rust-clap, hexagonal-rust and vectors-rust.
The tool keeps one short text for each day. One program holds three commands
and one server.

A person writes these files. Every other file is generated.

| File | Holds |
|---|---|
| `controllers.yaml` | the settings, the types, the store, the controllers and the errors |
| `src/controller/*_controller.rs` | the decisions of the commands and of the server |
| `src/driver/cli/cli.yaml` | the parameters and the commands |
| `src/driver/*/forge-dev.yaml` | the generator of each driver, and the methods that the server calls |
| `api/memo.v1.yaml` | the messages of the server |
| `wiring.yaml` | the adapter of each port |
| `e2e/cases.yaml` | the end to end cases of the commands |
| `Cargo.toml` | the crates, each one under the feature of its layer |
| `forge.yaml` | the build steps and the test stages |

`clippy.toml` is a symbolic link to the generated list of forbidden functions.

Build and run the tool.

```sh
forge build demo-memo
demo/memo/target/debug/memo write --api-token a-key --text "buy bread"
```

Run the end to end cases inside bubblewrap. The stage builds the tool from its
current files first, so an old program never passes.

```sh
forge test run demo-memo-e2e
```

Check that no layer uses a layer that it may not see, and that every file has
its place.

```sh
forge test run demo-memo-layers
forge test run demo-memo-goldenpath
```
