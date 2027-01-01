# Commands of demo-tui-rust

This cell holds the command `setup` of the demo. `cli.yaml` declares the command,
its flags and the controller method that saves the board. The command opens the
screen of `driver/tui` in a terminal. The command runs without the screen when a
user gives `--force` or when no terminal exists. Every Rust file of the cell is
generated.
