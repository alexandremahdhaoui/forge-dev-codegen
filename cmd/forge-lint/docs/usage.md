# forge-lint

Fail a repo when its forge.yaml carries a stale engine or a missing script, when
no test stage checks the layout and the layers of its Rust crate, or when a part of a command
line tool has no end to end case.

## Why

A stale `go://` URI or a missing `hack/` script breaks a build days after the
edit that caused it. forge-lint catches it at review time.

## Use

```yaml
test:
  - name: forge-lint
    runner: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/forge-lint
```

## The layout and the layers of a crate are checked

A Rust crate has layers when its `Cargo.toml` declares the feature
`layer-port`. Such a repo needs two test stages.

| Stage runs | Finding without the stage |
|---|---|
| the engine `layer-check` | `forge-lint-missing-layer-check` |
| the engine `goldenpath-lint` | `forge-lint-missing-goldenpath` |

A repo counts as a Rust repo when it carries a `Cargo.toml` or a `crate` key
under `factory`.

A Go program of `hexagonal-go` has `go.mod` and `wiring.yaml`. Such a program
needs a test stage with the engine `goldenpath-lint`, because this engine checks
the layers of a Go program too. A program without the stage is flagged as
`forge-lint-missing-goldenpath`.

## Reconcilers of a Go program are checked

In a repo with a cell of `reconciler-go`, forge-lint checks the block
`reconcilers` of `controllers.yaml`. forge-lint calls the check of
`reconciler-go` itself, so the build and forge-lint give the same message. Each
mistake is flagged as `forge-lint-reconcilers`.

```
controllers.yaml:3:5: the key watch is unknown here. Repair: use one of object, name, watches, manages
```

The generated reconciler of a Kubernetes object handles each state in one
`switch`. The linter `exhaustive` of
golangci-lint names a state that a `switch` forgets. golangci-lint leaves out
generated files, so the reconcilers need this setting in `.golangci.yaml`:

```yaml
version: "2"
linters:
  enable:
    - exhaustive
  exclusions:
    generated: disable
```

A program with a reconciler needs a test stage that runs golangci-lint with this
setting. The runner `forge://go-lint` is such a stage. Any other finding of a
linter in a generated file appears too. A stage with its own file and
`golangci-lint run --config FILE` keeps the other linters away from generated
files. A program without such a stage is flagged as
`forge-lint-missing-exhaustive`.

forge-lint refuses each setting that hides a forgotten state again:

| Place | Refused |
|---|---|
| `linters.exclusions` | a path or a rule that leaves out a generated reconciler for `exhaustive` |
| `linters.settings.exhaustive` | `default-signifies-exhaustive`, `explicit-exhaustive-switch`, `ignore-enum-members`, `ignore-enum-types` and a `check` without `switch` |
| `issues` | `new`, `new-from-merge-base`, `new-from-patch` and `new-from-rev` |
| `run` | `issues-exit-code: 0` |
| arguments of the stage | every command except `run`, and every argument except `--config` and `./...` |

## Every part of a tool has a case

In a repo with a command cell of `cli-rust-clap` or `cli-go`, forge-lint compares
`cli.yaml` with `e2e/cases.yaml`. A part without a case is flagged as
`forge-lint-case-missing`. No list of exceptions exists.

| Part | Case that proves the part |
|---|---|
| command | a successful run, that is a run with exit code 0, or a run that prints a text and ends with the code of `exitCodeWhenPrinted` |
| parameter of a command | a successful run of this command with a value that differs from the default |
| parameter of a command with `format: directory` or `program` | a successful run of this command with a file in this place, or with `{memoDir}` in the output and not in `run` |
| line `configFile` with another default path | a successful run with this file |
| value of `enum` of a command | a successful run of this command with this value, a default counts |
| format in `formatting` of a command | a successful run of this command with this format, the default counts |
| entry of `errors` | a run that fails with this message |
| port that changes something | a successful run of the same command with a line of the output that starts with the words of the change |

A language server of `lsp-rust` needs a case for each event and each action of
`lsp.yaml`. The steps stand below the key `editor` of the case, and a step counts
only for the kind of file that the step opened.

| Part of `lsp.yaml` | Step that proves the part |
|---|---|
| `match` | `open` with a file that fits no pattern in `files` |
| `lint` | `open` or `change` with a finding of the method |
| `lintOnSave` | `save` with a finding of the method |
| `names` | an unknown name, an offer or a jump |
| action | `act` with the name of the action and with `opens` |

A finding of the method has a rule that the server itself never uses, such as
`price`. The server itself uses rules such as `unknown-key` and `wrong-type`. For
a kind of file without `schema` the server itself uses only the rule
`lint-failed`, so every other rule proves the method.

A case of one command proves nothing for another command. A run of a command
with `preview` counts for the parameters of the command that it previews. A
parameter that no command lists needs one case of any command.

A value counts when it stands in `run` or in the config file of the case.
`60m` and `1h` are the same duration, so `--wait=60m` does not differ from the
default `1h`. The message names the place in `cli.yaml` and holds a case to
copy. The reader of the cases refuses a case that still holds a `<REPLACE ...>`.

```
src/driver/cli/cli.yaml:9:3: no case proves the parameter title of the command show
    Only a successful run with another value than the default shows that the command reads the parameter.
    Add this case to e2e/cases.yaml and replace every <REPLACE ...>:

show_reads_title:
  run:
    - "show"
    - "<REPLACE text>"
  expect:
    stdout: "<REPLACE the output of the command>\n"
```

A repo with cases also needs a test stage that plays them in a sandbox. The
stage with the engine `e2e-test-runner` is one way, and `forge-lint` then reads
the path of the cases and the defaults from this stage. Two stages of
`e2e-test-runner` with two files count together. The stage in the usage
text of `vectors-rust` is the other way. Another stage or a missing stage is
flagged as `forge-lint-cases-outside-of-the-sandbox`.

A story is a case with `steps`. A step with `run` proves the same parts as a case
with `run`.

## Every answer of a server has a step

A stage of `e2e-test-runner` names its servers and their API documents below
`targets`. `forge-lint` reads each of these documents and looks for one step for
each declared answer of each operation, also for the answer `default`. The steps
of all stories and all stages with the same document count together. An answer
without a step is flagged as `forge-lint-answer-missing`, and no list of
exceptions exists. An answer that the server never gives does not belong into the
document.

The message proposes a step for a story that already uses the operation. Only an
operation that no story uses gets a new case.

```
api/notes.v1.yaml:38:9: no step proves the answer 404 of the operation getNote
    Only a call to the real server shows that the server gives this answer.
    Add this step to the story a_note_lives_and_ends in e2e/cases.yaml after the step at line 11, and replace every <REPLACE ...>:

    - call: getNote
      input:
        id: "<REPLACE id>"
      expect:
        status: 404
```

`forge-lint` refuses a step with an unknown operation, an unknown field or an
undeclared status, because such a step proves nothing. A document of a server
that no stage names below `targets` is not read.

## Output

Passing tree returns zero findings. A failing tree lists one finding per
violation, then fails the report.

## Next

- [schema.md](schema.md)
