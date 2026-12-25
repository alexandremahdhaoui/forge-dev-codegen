# menu

`menu` is the demo tool of lsp-rust. The tool checks the dishes and the weeks of
a menu. One program holds one command and one language server.

A person writes these files. Every other file is generated.

| File | Holds |
|---|---|
| `controllers.yaml` | the settings, the types and the controller |
| `src/controller/menu_controller.rs` | the checks that no schema can describe, and the guests |
| `src/driver/lsp/lsp.yaml` | the files that the server handles, and the method behind each event |
| `src/driver/cli/cli.yaml` | the command `guests` |
| `src/driver/*/forge-dev.yaml` | the generator of each driver |
| `api/menu.v1.yaml` | the keys of the files |
| `wiring.yaml` | the name of the program |
| `e2e/cases.yaml` | the end to end cases |
| `Cargo.toml` | the crates, each one under the feature of its layer |

`clippy.toml` is a symbolic link to the generated list of forbidden functions.

Build the tool and print the guests of the file `guests.txt`.

```sh
forge build demo-lsp-rust
demo/lsp-rust/target/debug/menu guests --menu-dir .
```

Run the end to end cases inside bubblewrap.

```sh
forge test run demo-lsp-rust-e2e
```
