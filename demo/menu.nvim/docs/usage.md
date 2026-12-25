# menu.nvim

`menu.nvim` is the Neovim plugin of the demo tool `menu`. lsp-rust writes the
file `plugin/zz_generated_menu.lua` from the file `lsp.yaml` of the tool. Neovim
loads the file at its start and runs `menu lsp` for the files of the tool.

The program `menu` must stand in `PATH`.

Run the plugin in a real Neovim.

```sh
forge test run demo-menu-nvim
```
