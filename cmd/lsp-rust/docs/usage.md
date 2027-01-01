# lsp-rust

lsp-rust is a forge-dev generator that writes the language server of a Rust
program. A language server is a program that shows mistakes and suggestions in
an editor. The crate `rust-lsp-common` holds the server, and lsp-rust writes the
code that connects the server with the controllers of the program.

A person writes `lsp.yaml` and the controllers. The keys of the files stand in
an OpenAPI document. The server marks an unknown key, offers the allowed keys
and jumps to the definition of a name without any code of the program.

## Cell

The file `src/driver/lsp/forge-dev.yaml` stands inside the cell.
`wiring.specPath` names `lsp.yaml`, and `openapi.specPath` names the OpenAPI
document that describes the files.

```yaml
name: menu
kind: lsp
language: rust
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/lsp-rust
openapi:
  specPath: ../../../api/menu.v1.yaml
wiring:
  specPath: ./lsp.yaml
```

## Document lsp.yaml

```yaml
documents:
  menu:
    files:
      - menu.yaml
    schema: Menu
    calls:
      lintOnSave: Menu.checkPrices
  week:
    files:
      - weeks/*.yaml
    schema: Week
    calls:
      names: Menu.guests
  copy:
    fileType: menu-copy
    calls:
      match: Menu.isCopy
      lint: Menu.warnInCopy
    actions:
      openSource:
        description: Open the source file
        calls: Menu.sourceOfCopy
```

| Key | Meaning |
|---|---|
| `documents` | the kinds of files that the server handles, each with its name |
| `files` | patterns for file names below the root of the project. `*` stands for any text inside one name, and `**/` stands for any number of directories, such as `**/menu.yaml`. A pattern that starts with `**/` is compared with the absolute path of a file, so `**/e2e/cases.yaml` also finds `cases.yaml` when the root is the directory `e2e`. No other character has a special meaning. The generator refuses two documents when one file can fit both |
| `schema` | the schema of the OpenAPI document that describes the files |
| `calls` | the controller method behind each event of the editor |
| `fileType` | the type that Neovim gives a file of this kind when Neovim knows no type for the file. Neovim starts a server only for a file with a type |
| `actions` | the commands that the editor offers in its menu for a file. `description` is the text in the menu, and `calls` names the method |

A kind of file needs `files` or the event `match`. A kind of file without
`schema` needs the event `lint`, the event `lintOnSave` or an action, because
the server would do nothing without them. Each action has its own name in the
whole document. The method of an action answers one place with the fields `path`,
`line`, `column` and `endColumn`, and the editor opens this place.

| Event | When the server calls the method | Answer |
|---|---|---|
| `match` | after a file opens and no pattern in `files` fits | `boolean`, and `true` means that the file belongs to this kind |
| `lint` | after a file opens or changes | a list with the fields `path`, `line`, `column`, `endColumn`, `rule` and `message` |
| `lintOnSave` | after a file opens or gets saved. The method runs in the background, so a slow method never stops the editor | the same list as for `lint` |
| `names` | when the server needs names that no file of the project defines | a list with the fields `set`, `name`, `path`, `line`, `column` and `endColumn` |

Every method takes a document with the fields `path` and `text`. The `path` of a
document is absolute, and the `path` in each answer must be absolute as well,
because the editor cannot open a relative path. A line and a column start at 1,
and a column counts characters. `endColumn` is the first column after the marked
word.

The program declares the types in `controllers.yaml` under any name, and the
driver converts them. When a type lacks a field, the refusal of the generator
shows the missing lines.

```yaml
types:
  Document:
    path: string
    text: string
  Finding:
    path: string
    line: integer
    column: integer
    endColumn: integer
    rule: string
    message: string
    severity: Severity
  Severity:
    enum:
      - error
      - warning
      - info
controllers:
  Menu:
    methods:
      isCopy:
        input: Document
        answer: boolean
      warnInCopy:
        input: Document
        answer:
          list: Finding
```

The field `severity` is optional. The type of the field is an enum with some or
all of the words `error`, `warning` and `info`. Without the field `severity`,
every message is an error. The generator refuses a field of such an enum with
another name, for example `severty`.

The type can have more fields for other parts of the program, for example a
field that a command prints. The editor does not show them.

A document can have more fields than `path` and `text`. Each further field takes
the value of the general parameter with the same name in `cli.yaml`. A general
parameter is a parameter that no command lists. The commands `lsp` and `lint`
read the value once at the start, from the flag, the environment or the config
file. In this example every method that takes a `Document` knows the currency:

```yaml
types:
  Document:
    path: string
    text: string
    currency: string
```

The generator refuses a further field without a general parameter. The generator
also refuses a further field with `x-secret: true`, because a message or a log of
the language server could show the secret.

A method with `subject: true`, a method with `changes: true` and a method with
`stream` are refused.

## Start of the server

The program needs a cell for commands, such as the cell of cli-rust-clap. A
program without a command of its own needs the cell too, but no `cli.yaml`.
hexagonal-rust adds the command `lsp`, and an editor starts the program with
this command. `wiring.yaml` does not name the driver, because nothing can switch
the driver off.

An editor can ask which files belong to the server. `menu lsp --handles PATH`
prints the kind of the file and ends with exit code 0. The command prints nothing
and ends with exit code 1 when the server does not handle the file.

## Findings without an editor

hexagonal-rust also adds the command `lint`. `menu lint DIRECTORY` prints each
finding of the schema and of the methods behind `lint`, `lintOnSave` and
`names`. The directory is the root of the project, and the patterns below `files`
start there. Only a pattern with `**/` at its start also counts the directories
above the root. A finding is one line with the file, the line, the column and the
message:

```
/home/ada/recipes/menu.yaml:3:5: unknown key "minuts", did you mean "minutes"?
/home/ada/recipes/menu.yaml:7:3: warning: stew takes longer than the evening
/home/ada/recipes/menu.yaml:9:3: info: the price of lobster changes every day
```

The exit code is 1 if there is an error or if the directory does not exist.
Messages with `warning` or `info` do not change the exit code. A lint that
cannot run is an error, for example when a program is not installed. A directory
without a file to lint gives a warning with the patterns below `files`.

`menu lint DIRECTORY --only FILE` prints the findings of one file and runs the
methods behind `lint` and `lintOnSave` only for this file. The flag can be used
several times. The command still reads the names of all files in the directory, so
a name that another file defines is known. If FILE holds an unknown name, the command
also prints the errors of the other files, because a broken file can hide the
definition of the name. FILE is a path below the directory. The command refuses a
missing file and a file outside of the directory. A file that the search skips is an
error, because nobody checked the file.

A search with `**` skips hidden directories, links to directories and cache
directories. A cache directory contains the file `CACHEDIR.TAG`, like the
directory `target` of cargo.

A directory that cannot be read is a warning. A file that cannot be read is an
error for this file. The command checks all other files in both cases. An unknown
name is then a warning, because the name may be defined in the part that cannot
be read.

The command does not read a kind of file that has only `match`, because no pattern
finds such a file. `cli.yaml` cannot declare a command with the name `lint` or
`lsp` beside a language server.

## Adapters of the server

hexagonal-rust writes two adapters for the server. `ProjectDirectory` reads the
other files of the project. `EmbeddedDocuments` holds the OpenAPI document.

## Plugin for Neovim

A second cell with `language: lua` reads the same `lsp.yaml` and writes the file
`plugin/zz_generated_menu.lua`. The cell stands at the root of the repository of
the plugin and needs no OpenAPI document.

```yaml
name: menu
kind: lsp
language: lua
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/lsp-rust
wiring:
  specPath: ../menu/src/driver/lsp/lsp.yaml
```

Neovim loads the plugin at its start. The plugin runs `menu lsp --handles PATH`
for each opened file with a type and starts one server for all files of the tool.
The program must stand in `PATH`, and the plugin needs Neovim 0.11 or newer.

## Files of the Rust cell

| File | Holds |
|---|---|
| `mod.rs` | the driver, the kinds of files and the OpenAPI document |
| `zz_generated_wire.rs` | the conversions between the types of the program and the types of the server |
| `zz_generated_cell.yaml` | the cell manifest that hexagonal-rust reads |

## Crates in Cargo.toml

The features `layer-adapter` and `layer-driver` need `rust-lsp-common`, and
`layer-driver` also turns on its feature `server`. The generator refuses a
missing crate by name. The controllers of the program never see this crate.

`demo/lsp-rust` in this repository is a complete program.
