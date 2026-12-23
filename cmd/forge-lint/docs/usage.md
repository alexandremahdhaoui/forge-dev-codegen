# forge-lint

Fail a repo when its forge.yaml carries a stale engine or a missing script, or
when no test stage checks the layers of its Rust crate.

## Why

A stale `go://` URI or a missing `hack/` script breaks a build days after the
edit that caused it. forge-lint catches it at review time.

## Use

```yaml
test:
  - name: forge-lint
    runner: forge://forge-lint
```

## The layers of a crate are checked

A Rust crate has layers when its `Cargo.toml` declares the feature
`layer-port`. Such a repo needs one test stage that runs the engine
layer-check. A repo without this stage is flagged as
`forge-lint-missing-layer-check`.

A repo counts as a Rust repo when it carries a `Cargo.toml` or a `crate` key
under `factory`.

## Output

Passing tree returns zero findings. A failing tree lists one finding per
violation, then fails the report.

## Next

- [schema.md](schema.md)
