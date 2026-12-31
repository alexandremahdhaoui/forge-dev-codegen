# cli-rust-clap

A forge-dev generator that writes the command line of a Rust program. The
generator has two forms.

| Form | Declared in | Written |
|---|---|---|
| a driver for commands | the file that `wiring.specPath` names, or no file for a program without a command of its own | the flat directory `src/driver/cli` |
| a dispatcher | `layout.commands` | one file, `zz_generated_cli.rs` |

A `forge-dev.yaml` that holds both is refused by name.

## A driver for commands

The file `src/driver/cli/forge-dev.yaml` stands inside the cell, and the build
step points `src` at the directory `src/driver/cli`.

```yaml
name: memo
kind: cli
language: rust
description: Keep one short text for each day
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/cli-rust-clap
wiring:
  specPath: ./cli.yaml
```

`name` is the name of the program and equals `binary` in the wiring document
of hexagonal-rust. The document `cli.yaml` declares each parameter once at the
top and lists the parameters of each command below.

A program that only serves an editor has no command of its own. The cell of such
a program leaves out `wiring`, and no `cli.yaml` exists. hexagonal-rust still
adds the commands of the language server, see the usage text of `lsp-rust`.

```yaml
parameters:
  text:
    type: string
    description: Text of the memo
  title:
    type: string
    default: today
    description: Name of the memo
commands:
  preview:
    description: Print the changes of write and change nothing
    preview: write
  show:
    description: Print a memo
    arguments:
      - title
    calls: Show.find
    print: "{text}"
  write:
    description: Write a memo into the directory
    parameters:
      - text
      - title
    calls: Write.save
```

The commands above belong to this `controllers.yaml` at the root of the
program.

```yaml
settings:
  memoDir:
    type: string
    format: directory
    default: "{homeDir}/memos"
    description: Directory that holds the memos
types:
  Draft:
    text: string
    title: string
  Memo:
    id: string
    text: string
  Title:
    title: string
controllers:
  Show:
    ports:
      - kind: readFile
        spec:
          directory: memoDir
    methods:
      find:
        input: Title
        answer: Memo
  Write:
    ports:
      - kind: writeFile
        spec:
          directory: memoDir
    methods:
      save:
        input: Draft
        changes: true
errors:
  memoHasNoText:
    message: the memo "{title}" has no text
```

### Names of commands

The name of a command has one or two words. Two words group commands that belong
together, and the user types both words, such as `demo test run lint`.

```yaml
commands:
  test list:
    description: Print the results of a stage
    arguments:
      - stage
    calls: Test.list
    print: "{id} {status}"
  test run:
    description: Run a stage
    arguments:
      - stage
    calls: Test.run
    print: "{status}"
```

- The first word alone starts nothing. `demo test` ends with the exit code 2 and
  the text `demo: test needs one of these words behind it: list, run`.
- `demo test --help` prints the help of the whole program with every command.
- No flag stands between the two words.
- The tool for an agent has a dash between the two words, such as `test-run`.
- The generator refuses the command `test` beside `test run`, because `run` could
  also be an argument of `test`. The generator also refuses `test-run` beside
  `test run`, because both tools would have the same name.
- A program with a language server has the commands `lsp` and `lint`. The generator
  refuses a command of two words that begins with one of them, such as `lint all`.

### Words for another program

A command such as `demo ci apply --config x` hands its words to another program.
The key `disableFlagParsing` has the name of the same setting in cobra, a library
for commands in Go:

```yaml
parameters:
  words:
    type: array
    items:
      type: string
    default: []
    description: Words for the other program
commands:
  ci:
    description: Work with the pipeline
    disableFlagParsing: true
    arguments:
      - words
    calls: Companion.ci
```

- Every word behind the command goes into the list without a change, also `--`,
  `--help` and a flag of the whole program.
- A flag of the whole program still works in front of the command.
- `arguments` holds one list of texts, and `parameters` and `formatting` are not
  possible.
- The method cannot carry `changes: true`, because the user could not type
  `--force` behind the command.
- An empty word and a word that is no valid UTF-8 are refused, as in every list.

### Calls

`calls` names the controller method that a command runs. Every command without
`preview` has this key.

The parameters of the command fill the input of the method. The generator pairs
a parameter and a field with the same name, and refuses a parameter without a
field and a field without a parameter.

| Parameter | Type of the field |
|---|---|
| `string`, also with `format: directory` or `format: program` | `string` |
| `string` with `enum` | a type with `enum` that holds every value |
| `integer` | `integer` |
| `string` with `format: duration` | `integer`, the whole milliseconds |
| `string` with `format: file` | a type with only the fields `content: bytes` and `path: string` |
| `boolean` | `boolean` |
| `array` of `string` | `list` with `string` below |
| `array` of `object` | `list` of a type of `controllers.yaml` with the same fields |
| `object` | `map` with `string` below |

The user writes an `array` of `object` only in the config file, so the parameter
has no flag and no line in `--help`.

A secret parameter needs a field with `x-secret: true`, and a secret field needs
a secret parameter. The debug text of the type then hides the value. Main turns a
relative directory into an absolute directory.

A command has no ticket and prints one finished answer. The generator therefore
refuses a method with `subject: true` and a method with `stream`.

### A file of the user

A controller reads files only below the declared directories. A user can also name any
other file on the command line. A generated adapter then reads the file, and the method
gets the path and the bytes.

```yaml
parameters:
  filename:
    type: string
    format: file
    shortFlag: f
    description: File with the repositories, - reads the standard input
commands:
  apply:
    description: Add the repositories of a file
    parameters:
      - filename
    calls: Repository.apply
```

```yaml
types:
  Source:
    content: bytes
    path: string
  Applied:
    filename: Source
controllers:
  Repository:
    ports:
      - kind: writeFile
        spec:
          directory: homeDir
    methods:
      apply:
        input: Applied
        changes: true
```

- `path` is the text that the user typed. A relative path starts at the current
  directory.
- `apply -f -` reads the standard input to its end. `path` is then `standard input`.
- A file that the program cannot read stops the command before the method runs, for
  example with `vib: cannot read a.yaml: No such file or directory`.
- A command that changes something asks its question on the standard input. The
  command therefore refuses `-` without `--force`. The command of `preview` asks
  nothing and accepts `-`.
- An agent uses the standard input for its protocol. A tool therefore refuses `-`.
- A case for `-` gives the content of the file with the key `stdin`.

A command reads at most one file. A setting in `controllers.yaml` cannot be a file.

### Print

`print` gives the line of the terminal. Each `{name}` is a field of the answer.
A method that answers something needs `print`, `formatting` or `exitCode`, and a
method without an answer refuses these keys. The controller returns the data, so a server can call the same
method.

```yaml
commands:
  lint:
    description: Check every resource file
    calls: Validation.checkDirectory
    print: "{path}:{line}: {message} [{rule}]"
    exitCodeWhenPrinted: 1
```

- A method that answers a list prints one line for each item, and an empty list
  prints nothing.
- `exitCodeWhenPrinted` belongs to a list and gives the exit code of a run that
  printed a line. The value is a number from 1 to 125, because a shell uses the
  other numbers itself.
- A line shows texts, numbers, booleans and values of an `enum`. A secret, a
  list, an optional field and a field with a type of its own are refused by name.

### Exit code of the answer

A command such as `demo run` starts another program and ends with the exit code
of this program. The method answers the code in an integer field, and `exitCode`
names the field:

```yaml
commands:
  run:
    description: Start a program of the project
    arguments:
      - target
    calls: Target.run
    exitCode: "{code}"
```

- `exitCode` can stand alone, beside `print` or beside `formatting`. The command
  prints its answer first.
- `exitCode` and `exitCodeWhenPrinted` never stand in one command.
- A code outside of 0 to 255 is an error, and the command ends with 1.
- An error of the method still ends with 1 and an error text.
- An agent reads the code as a field of the answer, and the call is no error.

### Formatting

`formatting` lets the user choose the format of the answer with `--output` or
`-o`. The key replaces `print`. `formats` lists the formats of the command, and
`default` names the format of a run without the flag.

```yaml
commands:
  dishes:
    description: Print each dish of the earlier menus with the file of its menu
    calls: Archive.listDishes
    formatting:
      default: table
      formats:
        - json
        - name
        - table
        - yaml
```

| Format | Output |
|---|---|
| `json` | the whole answer as JSON |
| `yaml` | the whole answer as YAML |
| `name` | the name of each item, one line for each item |
| `table` | one line for each item, with the columns of `columns` or with one column for each field with one value |

`columns` names the columns of the table and the place of each value. A place is
the name of a field, or the names of nested fields with a dot between them. The
format `name` prints the column `NAME`. The formats `json` and `yaml` still show
the whole answer.

```yaml
commands:
  get:
    description: Print the resources
    calls: Resource.list
    formatting:
      default: table
      formats:
        - table
        - yaml
      columns:
        - name: NAME
          value: metadata.name
        - name: NAMESPACE
          value: metadata.namespace
```

`shownWith` at a column names a boolean parameter of the command. The table shows the
column only when the parameter is true. The other formats never change.

```yaml
      columns:
        - name: NAMESPACE
          value: metadata.namespace
          shownWith: allNamespaces
        - name: NAME
          value: metadata.name
```

`selectedBy` names the argument that selects the items of a list. When a person
types exactly one value for this argument, `json` and `yaml` show one object
without a list around the object. No value or several values always give a list,
also when the list holds one item. A value from the environment variable or from
the config file counts like a typed value. A script therefore knows the form
before the command runs, as long as nobody sets the argument in these two places.

```yaml
commands:
  get:
    description: Print the resources with these names, without a name every resource
    arguments:
      - names
    calls: Resource.list
    formatting:
      default: table
      selectedBy: names
      formats:
        - json
        - table
```

- The argument of `selectedBy` has the type `array` and an empty default, and the
  method answers a list. The generator refuses every other argument and every
  other answer.
- The format `table` reads every column, and the format `name` reads only the
  column `NAME`. The generator refuses a column that no listed format reads.
- One typed value with no item or with several items in the answer ends the
  command with exit code 1. The message names the argument and the number of
  items. A controller can refuse an unknown name earlier with an own message.
- A table with `columns` shows every column in the declared order. A place
  without a value shows `<none>`.
- The generator refuses a place that does not exist in the type of the answer, and
  a place that holds a list, a map or a type with fields.
- A table without `columns` sorts its columns by the name of the field. A field
  without a value shows `<none>`, and a field without a value in every line gets
  no column. A list, a map and a field with a type of its own get no column.
- A table is for people. The text `<none>` in a field looks like a missing value,
  and a line break looks like the two letters `\n`. A script reads `json`.
- The value of a secret parameter becomes the word `hidden` before the program
  writes a format.
- `json` and `yaml` leave out a field without a value.
- An empty list prints `[]` as `json` and as `yaml`. The formats `name` and
  `table` print nothing for an empty list.
- JSON has no form for an infinite number, so the command fails with exit
  code 1.
- The generator refuses an answer with a secret or with bytes, because a format
  shows every field.
- The format `name` prints the place of the column with the name `NAME`. Without
  such a column the format prints the field `name`. The place must hold a
  `string` in every answer, and the generator refuses an optional one.
- The format `table` without `columns` needs at least one field with one value.
- `exitCodeWhenPrinted` and `formatting` never stand in one command.

The format `json` needs the crates `serde` and `serde_json`, and the format
`yaml` needs `serde` and `serde-saphyr`. `Cargo.toml` turns an optional crate on
in the feature `layer-adapter`.

### Parameters

One parameter becomes a flag, an environment variable, an entry of the
config file and a typed field. The parameter `memoDir` of the program `memo`
becomes `--memo-dir`, `MEMO_MEMO_DIR`, `memoDir` and `memo_dir`. The key
`envPrefix` in `wiring.yaml` replaces the first `MEMO` of the variable. The flag wins
over the variable, the variable wins over the config file and the config file
wins over the default.

| Key | Meaning |
|---|---|
| `type` | `string`, `integer`, `boolean`, `array` or `object`, with the meaning of configgen-gen |
| `enum` | the texts that a string accepts, the Rust type is an enum |
| `format` | `directory`, `duration`, `file` or `program` |
| `default` | a parameter without a default is required, `{homeDir}` puts the value of another parameter into a text |
| `description` | the text of `--help`, always required, and a text with several lines keeps its lines |
| `shortFlag` | one letter for a short form of the flag |
| `x-env` | another name for the environment variable |
| `x-secret` | a command that reads the parameter prints the word `hidden` in place of the value, only for `type: string` without `enum` and without `format` |
| `minLength` | only for a secret, the smallest number of characters, 8 without this key and never less than 8 |

With `shortFlag: m` at the parameter `mood`, the words `-m calm`, `-mcalm` and
`-m=calm` mean the same as `--mood=calm`. The generator uses `-h`, `-o` and `-V` itself
and refuses these three letters. Two parameters of one command never have the same
letter. A setting in `controllers.yaml` has no short flag.

This generator does not read `wiring.yaml`. A name in `x-env` that equals the
program name and another parameter is therefore refused, for example
`MEMO_TITLE` beside the parameter `title`, also when `envPrefix` gives the other
parameter another variable.

A command hides only the secrets that it reads. A command that does not read
a secret cannot recognize the value of the secret in a text that it prints.

A secret can also land in the wrong place, for example in
`memo write --mood=a-secret`. A tool with a secret parameter therefore never
shows a value that it cannot read. The error names the parameter, the source
and the word `hidden`.

An empty value of `configFile` and of a parameter with `format: directory`,
`file` or `program` is refused with the name and the source of the parameter. An
empty text of a secret is refused in the same way. An empty value of an
ordinary string is a valid text.

A parameter of `cli.yaml` belongs to commands. A value that a port reads, such as
a directory, is a setting of `controllers.yaml`. A default can name a setting,
such as `{homeDir}/notes`. A parameter and a setting with one name are refused.

### Config file

Every program reads a config file, and no file needs a line for it. The
generator adds two settings.

| Setting | Flag | Variable | Default |
|---|---|---|---|
| `configFile` | `--config-file` | `MEMO_CONFIG_FILE` | `{homeDir}/.config/memo/config.yaml` |
| `homeDir` | `--home-dir` | `HOME` | none |

One line below `settings` in `controllers.yaml` chooses another default path. The
line accepts no other key than `default`.

```yaml
settings:
  configFile:
    default: "{homeDir}/.memo.yaml"
```

- A missing file at the default path is accepted.
- A missing file that the user names with the flag or the variable is refused.
- A program without a home directory, for example in a container, starts
  without the config file. A command refuses to start only when one of its
  values keeps a default that names `{homeDir}`.
- The generator adds `homeDir` only when a default names `{homeDir}`. A
  setting with another name and `x-env: HOME` takes the place of `homeDir`.
- `configFile` and `homeDir` have no entry in the config file, because the path
  of the file depends on both.

### General parameters

Every setting of `controllers.yaml` belongs to the whole tool, and a parameter
that no command lists in `parameters` or `arguments` does too. The flag of a
general parameter works before and after the command, like in `kubectl`.

```
memo --memo-dir ./notes show friday
memo show friday --memo-dir ./notes
```

- A flag in both places is refused, because one value has one place.
- A flag of one command works only after its command. The error names the
  command.
- Every command accepts the flag, also a command that does not use the value.
  A general parameter without a default is required only by the commands that
  use the value.
- A setting never reaches the input of a method. The setting `memoDir` in the
  example above belongs to the port.
- A parameter of `cli.yaml` that no command and no default names reaches the
  input of every command, so every input type needs a field with this name. A
  method of a language server gets the value only when its input type has the
  field.
- `--help` lists the general parameters below `General options`.

### Arguments

An argument is a word without a flag, such as `friday` in `memo show friday`.
A command lists its arguments below the key `arguments` in the order of the
words.

```yaml
commands:
  show:
    description: Print a memo
    arguments:
      - title
    calls: Show.find
    print: "{text}"
```

Each name in `arguments` is a parameter from the top of `cli.yaml`. The
parameter `title` still reads `MEMO_TITLE`, the config file and its default
when the word is missing. The flag `--title` does not exist for the command
`show`, because one value has one spelling. Another command can list `title`
below `parameters` and keep the flag.

A list or a map stands in the last place and takes every word that follows.
Each word is one entry. A word that starts with a dash needs `--` in front, as
in `memo show -- -5`. An empty word in a list is refused. The help shows an
argument without a default as `<TITLE>` and an argument with a default as
`[TITLE]`.

### Commands that change something

A command that calls a method with `changes: true` prints the list of changes,
asks once and performs the list. The controller fills the list and performs
nothing. The guide of hexagonal-rust shows such a controller.

A program with such a method gets the setting `stateDir`, the directory of the
lock, the log and the list of written files. The default is
`{homeDir}/.local/state/NAME`. Every command of the program then warns when an
earlier command stopped before its end.

The start of an error tells what happened to the files:

| Start of the error | State of the files |
|---|---|
| `Nothing changed` | The program refused the list before the first change |
| `Stopped: all changes were undone` | An error came during the changes, and the program restored every file |
| `Stopped: all changes were undone except in the kept files` | As above, but somebody edited a file at the same time. The program keeps this file and prints its name after `Kept:` |
| `The command stopped before its end` | Some or all changes are in place. The rest of the error says what to do next |
| `Canceled` or `Interrupted` | The user refused the shown changes, and the program made none of them. When an earlier command had stopped, the program completed or undid the changes of that command before the question |

A file name needs room for a hidden copy with the name of the program and the
time. The program refuses a longer name before the question.

A command that changes something gets the flag `--force`, which performs the
changes without the question. Only the flag counts. No environment variable
skips the question, and the entry `force` in the config file is refused.

A method can read the flag `--force`. This example lets a person go on when one
part of the work is broken:

```yaml
parameters:
  force:
    type: boolean
    default: false
    description: Go on without the part that is broken
commands:
  sync:
    description: Install the files
    parameters:
      - force
    calls: Files.sync
```

The input of the method needs the field `force` with the type `boolean`. The
method decides what the field means. `force` needs `type: boolean`,
`default: false` and a description, and a command that lists `force` gets the flag
also when the command only reads.

`--help` prints the description. The help of a command that changes something
prints `Perform the changes without the question` before the description. A command
with `preview` has the flag of the command that it shows. An agent gives the
parameter `force` to a tool, and a tool never asks a question.

`--force` takes no value. Before, between and behind the words of a list
`--force` stays the flag and never becomes an entry of the list. The word
`false` directly behind `--force` is refused, because a person who types
`--force false` probably wants the question. `--force -- false` gives the
argument `false`.

### Files

| File | Holds |
|---|---|
| `mod.rs` | one driver for each command that prints an answer |
| `zz_generated_changes.rs` | the driver that lists changes, asks and performs them |
| `zz_generated_command_line.rs` | the parser of the words |
| `zz_generated_data.rs` | the conversion of each answer with `formatting` |
| `zz_generated_program.rs` | the types that describe the program to the parser |
| `zz_generated_screen.rs` | the output, the question and the hiding of secrets |
| `zz_generated_tools.rs` | the protocol and the list of the tools, in a program with a tool for agents |
| `zz_generated_cell.yaml` | the cell manifest that hexagonal-rust reads |

A driver receives the trait of a controller and names no port and no adapter.
hexagonal-rust writes the types, the traits, the ports, `ControllerError` and
main. A command builds only the controller that it calls, so a command never
opens a store that it does not need.

The cell needs `clap` and `thiserror` in `Cargo.toml`, and the generator refuses
a missing crate by name. `demo/memo/Cargo.toml` is a complete example with the
features of each layer.

### What a user sees

A changing command prints its list, asks once and performs the list. A no or
a missing answer changes nothing and returns exit code 1. A command with
`preview` prints the list of the other command and changes nothing. Ctrl+C at the
question ends the program without a message and changes nothing, and after a
Ctrl+C during the changes the next command that changes something undoes them.

```
create /home/me/memos/today.txt
  + buy bread
Perform this change? [y/N]
```

A directory that a setting names can be missing, for example on a new
machine. A command that reads there finds no file. A command that writes there
creates the directory, and the list opens with the line
`create the directory /home/me/memos`.

A list that removes files ends with their number, for example
`2 files will be removed`. The line also appears with `--force` and in a preview.

The text shows only the lines that differ. The list also names a change of
the mode, a change of the line endings and a change of the last line break.
The comparison of two files stops at one million pairs of equal lines. Above
this limit the list shows everything between the first and the last difference
as removed and added, and one line says that the file has too many repeated
lines for an exact comparison.

The old content of a file can hold an old secret that the command does not
know. A command that reads a secret therefore prints no content of a file that
already exists. The list shows the number of removed lines and the number of
new lines.

```
change /home/me/memos/today.txt
  - 1 line is not shown because it may contain a secret
  + 2 lines are not shown because they may contain a secret
```

A file that `gitMoveBranch` replaces takes its content from a commit, and an old
commit can also hold an old secret. A command that reads a secret therefore
prints only the numbers of lines for such a file, also when the file is new. A
renamed file is a removed file and a new file.

A new file that a controller writes shows its content, and the word `hidden`
stands in place of the current secret. A command that copies an old secret from
another file into a new file shows the old secret.

The kind `runProgram` prints every argument of the program that it starts. A
secret belongs into the `environment` of the program, because the list prints
only the names of the variables.

| Exit code | Meaning |
|---|---|
| 0 | the command worked |
| 1 | the command failed or the user said no |
| 2 | the command line names something unknown or holds a word that is not valid UTF-8 |
| `exitCodeWhenPrinted` | the command worked and printed at least one line |
| the field of `exitCode` | the command worked, and its answer holds this code |

### Tools for agents

A command with `enabled: true` below the key `mcp` is also a tool for an agent such
as Claude Code. The agent starts the program with the flag `--mcp` and calls the
tool through the protocol MCP, the Model Context Protocol:

```sh
claude mcp add memo -- memo --mcp
```

The guide of `cli-go` explains the keys, the hints, the answers and the errors. A
program in Rust gives the same answers as a program in Go. These rules belong to
Rust:

- The file `zz_generated_tools.rs` contains the protocol. The program needs only the
  crate `serde_json` for its tools, with the feature `float_roundtrip`.
- The program speaks the version `2026-07-28` of the protocol and the four older
  versions from `2024-11-05` to `2025-11-25`. An agent that asks for another version
  gets an error with the list of these versions.
- An agent can send several questions as one JSON list. The program then writes their
  answers as one list, after the last tool of the list has ended.
- Each call of a tool runs in its own thread, so a slow tool does not stop another
  tool.
- A canceled call gets no answer in any version of the protocol, and the tool still
  completes its work. A program in Go does this differently, and the guide of `cli-go`
  explains how.
- The program ends when the agent closes the input and each running tool has its
  end.
- An answer that contains a number without a form in JSON, such as `NaN`, is an error
  of the tool.

### What it refuses

- an unknown key, a key without a value and a key that appears twice
- a key that generates nothing, such as `parameters: []` or `x-secret: false`
- a format that the table of the keys does not list
- a parameter or a command without a description
- a parameter name or a value of `enum` that gives no Rust name
- a method that `controllers.yaml` does not declare
- an unknown name in `parameters`, in `arguments`, in `print` or in `preview`
- a parameter in both `parameters` and `arguments` of one command
- a boolean in `arguments`, because a word does not say which value it turns on
- a list or a map in `arguments` that does not stand in the last place
- an argument with a default in front of an argument without a default
- a short flag with more than one letter, and a short flag that two parameters of one
  command have
- a short flag of a parameter that no command takes as a flag
- two parameters with `format: file` in one command, and such a parameter that no
  command lists
- a secret with a default, and a secret that is a number, a boolean, a
  duration, a path, a list, a map or a value of `enum`
- `minLength` below 8, and `minLength` on a parameter that is no secret
- the parameter names `stateDir`, `configFile` and `help`
- a parameter `force` that no command lists, or with another type, another default,
  no description or the key `x-env`
- the parameter name `output` in a program that has a command with `formatting`
- a parameter `homeDir` without `x-env: HOME`
- an argument that the path of the config file depends on
- the command names `serve` and `help`, also as the first of two words
- a command name with three words or with a capital letter
- `readOnly: true` below `mcp` on a command that changes something
- `enabled: true` below `mcp` on a command whose controller uses the port kind
  `editFile`, because an agent has no editor and no terminal
- a parameter or a setting with the name `mcp` in a program with a tool for agents

## A dispatcher

```yaml
kind: cli
language: rust
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/cli-rust-clap
layout:
  commands:
    - name: greet
      description: Print the greeting.
```

A handler receives its arguments unread and returns the exit code. An unknown
command returns exit code 2 and prints its name. A missing handler does not
compile. A demo program pins the behavior, and a conformance stage holds the
command line cells of all languages to the same vectors.
