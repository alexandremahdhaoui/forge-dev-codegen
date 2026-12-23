# rust-check

Show the errors of clippy and of the layer check in an editor.

## Why

rust-analyzer runs `cargo check` after each save. The normal check compiles all layers together, so a forbidden use between two layers shows no error in the editor.

## Use

```sh
rust-check file src/rest/controller/account_controller.rs
```

The command finds the crate of the file. Then the command runs clippy and the check of layer-check for each layer, and it prints each cargo message once as JSON. A crate without layers gets only the messages of clippy.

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
