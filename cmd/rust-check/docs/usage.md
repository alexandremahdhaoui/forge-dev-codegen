# rust-check

Show the errors of clippy, of the layer check and of the layout check in an editor.

## Why

rust-analyzer runs `cargo check` after each save. The normal check compiles all layers together, so a forbidden use between two layers shows no error in the editor.

## Use

```sh
rust-check file src/controller/account_controller.rs
```

The command finds the crate of the file. Then the command runs clippy and the check of layer-check for each layer, and it prints each cargo message once as JSON. A crate without layers gets only the messages of clippy.

The command also runs the rules of goldenpath-lint when `forge.yaml` of the crate has a stage with this engine. The settings come from this stage. Each finding is printed as a message of cargo, with the name of the finding as the error code.

| Place of the finding | Files with the message |
|---|---|
| a file | the file, on the line of the finding |
| a directory | every Rust file below the directory, on line 1 |
| a missing file | every Rust file in the directory that needs the file, or `Cargo.toml` |

## rust-analyzer

rust-analyzer starts the command after each save with this setting. rust-analyzer replaces `$saved_file` with the path of the saved file.

```json
{
  "rust-analyzer.check.overrideCommand": ["rust-check", "file", "$saved_file"]
}
```

## Exit code

| Code | Meaning |
|---|---|
| 0 | cargo ran and all messages are printed |
| 1 | cargo did not run, a signal ended cargo, or cargo failed without an error message. The reason is on standard error |
| 2 | the command line is wrong |
