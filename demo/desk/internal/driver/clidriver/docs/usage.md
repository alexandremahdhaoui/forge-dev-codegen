# desk commands

This cell is the driver for the commands of the demo tool desk. `cli-go` writes
every Go file of the cell from `cli.yaml`.

| Command | Does | Agents may call it |
|---|---|---|
| `ask` | asks the tool `show` of an engine for a note | no |
| `lines` | prints each line of a note and ends with the exit code 3 | yes |
| `open` | opens a note in the editor | no |
| `preview` | prints the changes of `write` and changes nothing | no |
| `show` | prints the facts of a note | yes |
| `write` | writes a note after a question | no |
