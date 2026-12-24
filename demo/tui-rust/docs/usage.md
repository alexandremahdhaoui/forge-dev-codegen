# demo-tui-rust

`demo-tui-rust` is the demo program of tui-rust. The program shows a board in
the terminal and moves an at sign with the keys `h`, `j`, `k` and `l` or with
the arrow keys. The key `q` ends the program. Enter opens a prompt, and the text
of the prompt becomes the message below the board.

A person writes these files. Every other file is generated.

| File | Holds |
|---|---|
| `controllers.yaml` | the types of the frame and of the keys, the controller and the error |
| `src/controller/board_controller.rs` | the decisions for each key, each line and each tick |
| `src/driver/tui/tui.yaml` | the size of the board, the keys and the method behind each input |
| `src/driver/tui/forge-dev.yaml` | the generator of the driver |
| `wiring.yaml` | the driver that runs |
| `tests/terminal.rs` | the tests that run the driver inside a terminal |
| `Cargo.toml` | the crates, each one under the feature of its layer |
| `forge.yaml` | the build steps and the test stages |

`clippy.toml` is a symbolic link to the generated list of forbidden functions.

Build and run the program.

```sh
forge build demo-tui-rust
demo/tui-rust/target/debug/demo-tui-rust
```

Run the tests inside a terminal of the program `script` of util-linux.

```sh
forge test run demo-tui-rust
```
