# cli-rust-clap

A forge-dev generator that writes the command line of a Rust program. The
generator has two forms.

| Form | Declared in | Written |
|---|---|---|
| a cell of commands | the file that `wiring.specPath` names | the whole cell with drivers, controllers, ports and adapters |
| a dispatcher | `layout.commands` | one file, `zz_generated_cli.rs` |

A `forge-dev.yaml` that holds both is refused by name.

## A cell of commands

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
of hexagonal-rust. `layout.cell` names the module of the cell and defaults to
`cli`.

`cli.yaml` declares each parameter once at the top and lists the parameters
of each command below.

```yaml
parameters:
  memoDir: { type: string, format: directory, default: "{homeDir}/memos", description: Directory that holds the memos }
  text: { type: string, description: Text of the memo }
commands:
  write:
    description: Write a memo into the directory
    parameters: [text]
    ports:
      - { kind: writeFile, spec: { directory: memoDir } }
  preview:
    description: Print the changes of write and change nothing
    preview: write
errors:
  memoHasNoText: the memo "{title}" has no text
```

### Parameters

One parameter becomes a flag, an environment variable, an entry of the
config file and a typed field. The parameter `memoDir` of the program `memo`
becomes `--memo-dir`, `MEMO_MEMO_DIR`, `memoDir` and `memo_dir`. The flag wins
over the variable, the variable wins over the config file and the config file
wins over the default.

| Key | Meaning |
|---|---|
| `type` | `string`, `integer`, `boolean`, `array` or `object`, with the meaning of configgen-gen |
| `enum` | the texts that a string accepts, the Rust type is an enum |
| `format` | `directory`, `program` or `duration` |
| `default` | a parameter without a default is required, `{homeDir}` puts the value of another parameter into a text |
| `description` | the text of `--help`, always required |
| `x-env` | another name for the environment variable |
| `x-secret` | a command that reads the parameter prints the word `hidden` in place of the value, only for `type: string` without `enum` and without `format` |
| `minLength` | only for a secret, the smallest number of characters, 8 without this key and never less than 8 |

A command hides only the secrets that it reads. A command that does not read
a secret cannot recognize the value of the secret in a text that it prints.

A secret can also land in the wrong place, for example in
`memo write --mood=a-secret`. A tool with a secret parameter therefore never
shows a value that it cannot read. The error names the parameter, the source
and the word `hidden`.

An empty value of `configFile` and of a parameter with `format: directory` or
`program` is refused with the name and the source of the parameter. An
empty text of a secret is refused in the same way. An empty value of an
ordinary string is a valid text.

A parameter with `format: directory` or `format: program` arrives as a
`PathBuf`. Main turns a relative directory into an absolute directory. A
setting of a port accepts only a parameter with the format that its kind asks
for.

### Config file

Every program reads a config file, and `cli.yaml` needs no line for it. The
generator adds two parameters.

| Parameter | Flag | Variable | Default |
|---|---|---|---|
| `configFile` | `--config-file` | `MEMO_CONFIG_FILE` | `{homeDir}/.config/memo/config.yaml` |
| `homeDir` | `--home-dir` | `HOME` | none |

One line below `parameters` chooses another default path. The line accepts no
other key than `default`.

```yaml
parameters:
  configFile: { default: "{homeDir}/.memo.yaml" }
```

- A missing file at the default path is accepted.
- A missing file that the user names with the flag or the variable is refused.
- A program without a home directory, for example in a container, starts
  without the config file.
- The generator adds `homeDir` only when a default names `{homeDir}`. A
  parameter with another name and `x-env: HOME` takes the place of `homeDir`.
- `configFile` and `homeDir` have no entry in the config file, because the path
  of the file depends on both.

### General parameters

A parameter that no command lists in `parameters` or `arguments` belongs to
the whole tool. The flag of a general parameter works before and after the
command, like in `kubectl`.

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
- A general parameter that a port or a default names stays out of the input of
  the commands. `memoDir` in the example above belongs to the port.
- A general parameter that no port and no default names reaches the input of
  every command.
- `--help` lists the general parameters below `General options`.

### Arguments

An argument is a word without a flag, such as `friday` in `memo show friday`.
A command lists its arguments below the key `arguments` in the order of the
words.

```yaml
commands:
  show:
    description: Print a memo
    arguments: [title]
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

### Ports

Each entry of `ports` holds a `kind` and a `spec`. The kind says what the port
does. Each setting below `spec` names a parameter. An entry may also be the
name of a port of another cell, such as `GreetingStore`, and the wiring
document picks the adapter. hexagonal-rust refuses a port without an error
type, such as a port of the kind `countUp`, in a command.

A tool with a port that changes something gets the parameter `stateDir`, the
directory of the lock, the log and the list of written files. The default is
`{HOME}/.local/state/NAME`.

A command that changes something gets the flag `--force`, which performs the
changes without the question. Only the flag counts. No environment variable
skips the question, and the entry `force` in the config file is refused.

`--force` takes no value. Before, between and behind the words of a list
`--force` stays the flag and never becomes an entry of the list. The word
`false` directly behind `--force` is refused, because a person who types
`--force false` probably wants the question. `--force -- false` gives the
argument `false`.

### Controllers

A person writes one file for each command, `controller/<command>_controller.rs`.

```rust
impl ShowController for ShowControllerImpl {
    fn run(&self, input: &ShowInput) -> Result<String, CommandError> { .. }
}

impl WriteController for WriteControllerImpl {
    fn run(&self, input: &WriteInput, changes: &mut WriteChanges) -> Result<(), CommandError> { .. }
}
```

A command that only reads answers the text to print. A command that changes
something fills the list of changes and performs nothing. `self.reads` holds
the functions that read, and `?` passes their errors on.

`errors` of `cli.yaml` maps the name of an error to its message. Each entry
becomes one function of `CommandError`, and each `{title}` in the message
becomes an argument. The entry `memoHasNoText` becomes
`CommandError::memo_has_no_text(title)`. The generator refuses two messages
that can print the same text, because no end to end case can tell them apart.

`CommandError` is closed. A controller builds one with a declared error, or
passes the error of a port on with `?`. A text written in the controller does
not compile as an error. Two places still carry a text that no case proves:

- A value of a declared error, such as `{reason}`, holds any text.
- The error of a port holds the text of its adapter, such as the message of
  the system for a file that nobody can read.

A controller that changes a file reads the file first and passes the answer as
`known`. The command refuses the change when another program edited the file
after this read.

### Layers

| Layer | Holds | Receives |
|---|---|---|
| driver | reads the command line, prints the list, asks the question | traits of controllers |
| controller | the controllers of a person, the check of the list, the run of the list, the recovery | traits of the port layer |
| adapter | the functions that read and the run on the disk | nothing |

A driver never receives a trait that an adapter implements. The generated
controller `changes` stands between the driver and the run. The trait of a
controller and its implementation live in two files, so the file that a driver
imports names no port.

| File below `controller/zz_generated_` | Holds |
|---|---|
| `<command>_port.rs`, `changes.rs`, `command_error.rs` | the traits and the errors that a driver sees |
| `<command>_impl.rs`, `changes_run.rs`, `port_errors.rs` | the parts that use the port layer |

Each layer stands behind a Cargo feature, so the engine `layer-check` compiles
each layer alone. A driver that names a port of the port layer does not
compile in this check. `Cargo.toml` lists the crates of the command cell under
the feature of their layer.

| Feature | Crates of the command cell |
|---|---|
| `layer-adapter` | `rustix` and `sha2`, when a port needs them |
| `layer-driver` | `clap` |
| `layer-main` | `anyhow` and `serde-saphyr` |

`demo/memo/Cargo.toml` is a complete example.

### What a user sees

A changing command prints its list, asks once and performs the list. A no or
a missing answer changes nothing and returns exit code 1. A command with
`preview` prints the list of the other command and changes nothing.

```
create /home/me/memos/today.txt
  + buy bread
Perform this change? [y/N]
```

A directory that a setting names can be missing, for example on a new
machine. A command that reads there finds no file. A command that writes there
creates the directory, and the list opens with the line
`create the directory /home/me/memos`.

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
  - 1 line is hidden, because the command reads a secret
  + 2 lines are hidden, because the command reads a secret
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
| 2 | the command line names something unknown or holds a word that is not UTF-8 text |

### What it refuses

- an unknown key, a key without a value and a key that appears twice
- a key that generates nothing, such as `ports: []` or `x-secret: false`
- a format that the table of the keys does not list
- a parameter or a command without a description
- a parameter name or a value of `enum` that gives no Rust name
- an `enum` parameter whose Rust type already exists in the generated file
- an unknown name in `parameters`, in `arguments`, in `preview` or in a
  setting of a port
- a parameter in both `parameters` and `arguments` of one command
- a boolean in `arguments`, because a word does not say which value it turns on
- a list or a map in `arguments` that does not stand in the last place
- an argument with a default in front of an argument without a default
- a secret with a default, and a secret that is a number, a boolean, a
  duration, a path, a list, a map or a value of `enum`
- `minLength` below 8, and `minLength` on a parameter that is no secret
- the parameter names `stateDir`, `force` and `help`
- the command names `serve` and `help`
- the error name `failed`, and an error message without a word of its own
- a parameter `homeDir` without `x-env: HOME`
- an argument that the path of the config file depends on
- another key than `default` in the line `configFile`
- a crate that a kind needs and `Cargo.toml` misses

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
compile. The demo program in the matching golden repository pins the behavior,
and the stage clidemo-conformance of golden-e2e holds the command line cells of
all languages to the same vectors.
