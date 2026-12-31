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
    mcp:
      enabled: true
      readOnly: true
  write:
    description: Write a note
    parameters:
      - text
    arguments:
      - title
    calls: Note.write
    mcp:
      enabled: true
      readOnly: false
```

`cli.yaml` names no language, so Rust and Go read the same keys. The guide of
`cli-rust-clap` explains each key.

A command with `formatting` prints the same text in both languages, letter by
letter, for each of the formats `json`, `name`, `table` and `yaml`. `hexagonal-go`
writes the adapters of the formats, and they need no library.

## Tools for agents

A command with `enabled: true` below the key `mcp` is a command and a tool. An
agent such as Claude Code starts the program with the flag `--mcp` and calls the
tool through the protocol MCP, the Model Context Protocol. The tool has the
name, the description and the parameters of the command. The command `test run`
gives the tool `test-run`.

| Key below `mcp` | Meaning |
|---|---|
| `enabled` | `true` when an agent may call the command |
| `readOnly` | `true` when the command changes nothing |

Both keys are required, and `mcp` holds no other key. The generator refuses
`readOnly: true` on a command whose method carries `changes: true`. The
generator also refuses `enabled: true` when the controller of the command uses
the port kind `editFile`, because an agent has no editor and no terminal. A
parameter or a setting with the name `mcp` is refused in a program with a tool.

An agent also reads three hints about each tool. The generator works out the
hints from the ports of the controller, and an unknown port gives the careful
value.

| Hint | The careful value | Another value |
|---|---|---|
| `destructiveHint` | `true` | `false` when no port of the command can replace or delete something |
| `openWorldHint` | `true` | `false` when no port of the command leaves the machine or starts another program |
| `idempotentHint` | `false` | `true` when every port writes only a complete file, so a second call changes nothing more |

A command with `readOnly: true` always gives `destructiveHint: false` and
`idempotentHint: true`. The method of such a command gets ports that only read, so
a write into a store does not compile. The guide of `hexagonal-go` lists the
functions that the method can call.

A command with `preview` runs the method of another command, and this method keeps
the normal ports. The preview shows the changes and saves nothing. When the method
writes a row into a store, the row is gone after the preview, and no event is sent.

- The input of the tool goes through the config loader of the command, so an
  agent and a person get the same checks.
- The answer holds every field of the answer of the method. A list stands below
  the key `items`. A secret field answers the text `hidden`.
- An error of the command is an error of the tool. The text of an error below
  `errors` in `controllers.yaml` begins with the name of the error, for example
  `noteIsUnknown: no note has the title "today"`.
- A tool that changes something performs the changes at once and asks no
  question. The permissions of the agent decide if the agent may call the tool.
  The answer holds each change below the key `changes`, with the same text as in
  the terminal. The key `warnings` holds each file that an earlier or a failed
  run kept, and each text that the controller announces. An error with the text `The command stopped before its end` also holds
  the list of changes. An error with the text `Nothing changed` or
  `Stopped: all changes were undone` holds no list. A controller that called
  `FailAfter` gives an error with its text, the line `The command made these changes:`
  and the list.
- A method with `failAfter: true` can give an answer together with a failure. The
  result of the tool is then an error with the text of the failure, the line
  `The command gave this answer:` and the answer. The answer also stands in
  `structuredContent`.
- Two changes at the same time do not wait long for each other. The second one can
  answer `Nothing changed: another run is active`, and the agent can call the tool
  again.
- A canceled call never leaves half of its files changed. A program in Go stops the
  reading at once, completes the files of a change that has begun, and starts no
  further program. Before the version `2026-07-28` of the protocol, a program in Go
  still answers a canceled call.
- A command with `preview` answers the same list and changes nothing.
- The input of a tool never names a secret parameter. The program reads the
  secret from its variable or from the config file, and a missing secret gives
  an error with the name of the variable. Every answer and every error show the
  text `hidden` in place of the secret.
- A program that a tool starts prints to the error output, because the normal
  output belongs to the protocol. The generated code does not hide a secret that
  a started program prints.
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
question. The flag `--force` skips the question, and a method can read the flag
through the parameter `force`, as the guide of `cli-rust-clap` explains. A command with `preview` prints
the list and changes nothing. A list that removes files ends with their number,
for example `2 files will be removed`.

A command refuses an empty word in a list with exit code 1, as in `show a ""`.
Without this rule, a script with an empty variable would run the command as if
nobody had typed a word.

A program with a secret parameter never prints an unknown word of the command
line, because the word can be the secret.
