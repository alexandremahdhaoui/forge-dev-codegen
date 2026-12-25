# cli-go

`cli-go` writes the driver for the commands of one Go program from the file
`cli.yaml`. The driver reads the command line, prints the answers, asks before a
change and offers commands to agents.

## Cell

The cell is the directory `internal/driver/clidriver`. The generator refuses
every other directory.

| File | Holds | Written by |
|---|---|---|
| `cli.yaml` | the parameters and the commands | a person |
| `forge-dev.yaml` | the name and the description of the program | a person |
| `zz_generated.*.go` | the driver | cli-go |
| `zz_generated_cell.yaml` | the commands for `hexagonal-go` | cli-go |

```yaml
name: desk
kind: cli
version: 0.1.0
description: Keep notes in files
language: go
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/cli-go
wiring:
  specPath: ./cli.yaml
```

Build this cell before the cell `hexagonal-go` at the root of the program.

## Commands

```yaml
parameters:
  title:
    type: string
    description: Title of the note
commands:
  show:
    description: Print the facts of a note
    arguments:
      - title
    calls: Note.show
    print: "{title} is {mood}"
    tool: true
```

`cli.yaml` names no language, so Rust and Go read the same keys. The guide of
`cli-rust-clap` explains each key. The key `tool` has Go code only. The key
`formatting` has Rust code only, and `cli-go` refuses `formatting` by name.

## Tools for agents

A command with `tool: true` is a command and a tool. An agent starts the
program with the flag `--mcp` and calls the tool through the protocol MCP. The
tool has the name, the description and the parameters of the command.

- The input of the tool goes through the config loader of the command, so an
  agent and a person get the same checks.
- The answer holds every field of the answer of the method. A list stands below
  the key `items`. A secret field answers the text `hidden`.
- An error of the command is an error of the tool.
- A command that changes something cannot carry `tool`, because an agent cannot
  answer the question behind the list of changes.
- A command with a secret parameter cannot carry `tool`, because the agent would
  have to know the secret. A secret below `settings` is fine, and the answer and
  the error of the tool show the text `hidden` in place of the secret.
- The program needs the library `github.com/modelcontextprotocol/go-sdk` in
  `go.mod`. The generator names the library when the line is missing.

## Behavior

| Exit code | Meaning |
|---|---|
| 0 | the command worked |
| 1 | the command failed or the user said no |
| 2 | the command line names something unknown |
| `exitCodeWhenPrinted` | the command worked and printed at least one line |

A command that changes something prints the list of changes and asks one
question. The flag `--force` skips the question. A command with `preview` prints
the list and changes nothing.

A program with a secret parameter never prints an unknown word of the command
line, because the word can be the secret.
