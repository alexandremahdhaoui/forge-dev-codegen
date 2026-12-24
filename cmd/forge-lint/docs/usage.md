# forge-lint

Fail a repo when its forge.yaml carries a stale engine or a missing script, when
a controller or a driver reaches an adapter, or when a part of a command line
tool has no end to end case.

## Why

A stale `go://` URI or a missing `hack/` script breaks a build days after the
edit that caused it. forge-lint catches it at review time.

A controller that names an adapter loses the port that made it testable. A
driver that names an adapter skips the controller that owns the decision.

## Use

```yaml
test:
  - name: forge-lint
    runner: forge://forge-lint
```

## The adapter stays out of reach

In a Rust repo forge-lint reads every rust file under `src/controller`,
`src/driver` and the same two layers of every cell. A line naming
`crate::adapter`, `super::adapter` or `crate::<cell>::adapter` is flagged as
`forge-lint-adapter-out-of-reach`. The message names the line and the path it
found.

A repo counts as a Rust repo when it carries a `Cargo.toml` or a `crate` key
under `factory`.

## Every part of a tool has a case

In a Rust repo with a command cell of `cli-rust-clap`, forge-lint compares
`cli.yaml` with `cases/cases.yaml`. A part without a case is flagged as
`forge-lint-case-missing`. No list of exceptions exists.

| Part | Case that proves the part |
|---|---|
| command | a run with exit code 0 |
| parameter | a successful run of a command that reads the parameter, with a value that differs from the default |
| parameter with `format: directory` or `program` | a successful run with a file in this place, or with `{memoDir}` in a word or in the output |
| parameter with `format: config-file` | a successful run with this file |
| value of `enum` | a successful run with this value, a default counts |
| entry of `errors` | a run that fails with this message |
| port that changes something | a successful run of the same command that lists the change |

A value counts when it stands in `run` or in the config file of the case. The
message names the place in `cli.yaml` and holds a case to copy.

```
src/cli/cli.yaml:9:3: no case proves the parameter title
    Only a successful run with another value than the default shows that the command reads the parameter.
    Add this case to cases/cases.yaml and replace every text between < and >:

show_reads_title:
  run: ["show", "--title=<text>"]
  expect:
    stdout: "<the output of the command>\n"
```

A repo with cases also needs a test stage that starts `bwrap` with the program
`examples/cases`. A missing stage is flagged as
`forge-lint-cases-outside-of-the-sandbox`. The usage text of `vectors-rust`
holds the stage.

## Output

Passing tree returns zero findings. A failing tree lists one finding per
violation, then fails the report.

## Next

- [schema.md](schema.md)
