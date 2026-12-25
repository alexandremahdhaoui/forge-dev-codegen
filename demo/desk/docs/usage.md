# desk

desk keeps notes in files. The demo shows a complete Go program from
`hexagonal-go`, `cli-go` and `configgen-gen`.

A person writes these files:

| File | Holds |
|---|---|
| `controllers.yaml` | settings, types, ports, controllers and errors |
| `wiring.yaml` | the name of the binary and the default clock |
| `internal/driver/clidriver/cli.yaml` | the commands and their parameters |
| `internal/controller/notecontroller/note.go` | the decisions about notes |
| `internal/controller/mailcontroller/mail.go` | the question to an engine |
| `internal/adapter/clockadapter/*.go` | two clocks, one file for each function |

Every other Go file is generated.

## Try it

```sh
go run ./cmd/desk write today --text hello --pin 4711-4711-4711-4711
go run ./cmd/desk show today
go run ./cmd/desk --mcp
```

`write` prints the list of changes and asks before it writes. The notes stand in
`~/notes`. `--mcp` offers the commands `show` and `lines` to an agent.
