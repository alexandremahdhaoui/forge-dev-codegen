# demo-tui-rust

`demo-tui-rust` is the demo program of tui-rust. The command `setup` opens a
screen with a board, and the user moves an at sign and saves the board.

| Key | Does |
|---|---|
| `h`, `j`, `k`, `l` and the arrow keys | move the at sign |
| `a` and space | write a message in another color |
| enter | opens the input, and the typed text becomes the message |
| `e` | opens the file `notes.txt` of the boards in your editor |
| `s` | shows the changes, and `y` saves the board |
| `q` | ends the program |

The flags `--rows` and `--title` fill the first screen. With `--force` or without
a terminal the same command saves the board on the command line.

A person writes these files. Every other file is generated.

| File | Holds |
|---|---|
| `controllers.yaml` | the types of the frame and of the keys, the controllers and the error |
| `src/controller/board_controller.rs` | the first frame and the decisions for each key, each typed text and each tick |
| `src/controller/archive_controller.rs` | the changes that save the board |
| `src/driver/cli/cli.yaml` | the command `setup` and its flags |
| `src/driver/cli/forge-dev.yaml` | the generator of the command line |
| `src/driver/tui/tui.yaml` | the command of the screen, the keys and the method behind each input |
| `src/driver/tui/forge-dev.yaml` | the generator of the driver |
| `wiring.yaml` | the name of the program |
| `tests/terminal.rs` | the tests that run the program inside a terminal |
| `Cargo.toml` | the crates, each one under the feature of its layer |
| `forge.yaml` | the build steps and the test stages |

`clippy.toml` is a symbolic link to the generated list of forbidden functions.

Build and run the program.

```sh
forge build demo-tui-rust
demo/tui-rust/target/debug/demo-tui-rust setup
```

Run the tests inside a terminal of the program `script` of util-linux.

```sh
forge test run demo-tui-rust
```
