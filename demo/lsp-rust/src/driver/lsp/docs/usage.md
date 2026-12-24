# Language server of menu

`lsp.yaml` declares the files that the server handles and the controller method
behind each event. lsp-rust writes every other file of this directory.

Write the files again after a change of `lsp.yaml`, of `controllers.yaml` or of
`api/menu.v1.yaml`.

```sh
forge build gen-demo-lsp-rust-lsp
```
