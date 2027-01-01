# Terminal driver of demo-tui-rust

`tui.yaml` declares the command that opens the screen, the keys and the
controller method behind each input. tui-rust writes every other file of this
directory.

Write the files again after a change of `tui.yaml` or of `controllers.yaml`.

```sh
forge build gen-demo-tui-rust-tui
```
