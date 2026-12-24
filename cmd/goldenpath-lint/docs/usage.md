# goldenpath-lint

Fail a repo when its layout departs from the golden path.

## Why

A repo that drifts from the hexagonal layout hides the boundary between
business logic and the outside world.

## Use

```yaml
test:
  - name: goldenpath
    runner: forge://goldenpath-lint
    spec:
      layout: rust
```

The `go` layout checks a Go repo. The `rust` layout checks one crate. The older
spelling `rust-core-app` still names the `rust` layout.

## One crate

A service is one crate. Under `src` the only directories are the layers
`adapter`, `bin`, `config`, `controller`, `driver`, `port` and `types`, plus the
cells. Any other directory holding rust is flagged as `rust-src-layout`.

The crate carries a `Cargo.toml`, a `forge.yaml` and a `src/lib.rs`. A crate
that holds `zz_generated` files under `src` also carries a `forge-dev.yaml`.

## Cells

A directory under `src` that holds a `forge-dev.yaml` is a cell. A second
generator fills it. `src/rest`, `src/grpc` and `src/udp` are cells like any
other.

Inside a cell the only directories are the five layers `adapter`, `controller`,
`driver`, `port` and `types`. Another directory holding rust is flagged as
`rust-cell-layout`.

A cell that holds `zz_generated` files also holds a `zz_generated_cell.yaml`.
A missing manifest is flagged as `rust-cell-manifest`.

## Flat layers

A layer directory holds files only. A subdirectory inside `adapter`, `config`,
`controller`, `driver`, `port` or `types`, at the root and in every cell, is
flagged as `rust-layer-not-flat` and the message names the subdirectory.

`src/bin` is exempt from the flat rule. Cargo discovers a binary at
`src/bin/<name>.rs` and at `src/bin/<name>/main.rs`, so a binary directory
there is legal.

A layer holds rust files and the known manifests `forge-dev.yaml`,
`zz_generated_cell.yaml` and `zz_generated.runnable.yaml`. `mod.rs` passes
because it ends in `.rs`. Any other file is flagged as `rust-layer-stray-file`
and the message names the file. The rule reads only the top level of `src/bin`,
so a file inside a binary directory is never flagged.

## Ways around the layer check

The engine layer-check compiles each layer without the layers that it must not
know. The rules in this table refuse the changes that would hide a use from
that check.

| Finding | Refused |
|---|---|
| `rust-dependency-without-layer` | a dependency that is not optional, and a test dependency that repeats an optional dependency |
| `rust-layer-feature` | a layer feature that is missing, that turns on a wrong layer, or that lists a crate for the ports or the controllers, and every other feature that names a layer |
| `rust-hidden-code` | a `cfg` other than `cfg(test)`, a macro that builds an attribute from pieces, a `path` attribute and an `include!` in a layer |
| `rust-clippy-link` | a `clippy.toml` that is not a symbolic link to `zz_generated_clippy.toml` |
| `rust-module-root` | anything but mod lines and lint attributes in `src/lib.rs` and in the `mod.rs` of a cell |
| `rust-adapter-uses-adapter` | the word `adapter` or `super` as a part of a path in an adapter or as an argument of a macro that the crate declares, except in test code. A generated file is skipped, because generated adapters share generated files and the engine generated-drift refuses an edit of such a file. `pub(super)` is allowed |
| `rust-hand-written-adapter` | an adapter file that no generator wrote, and an implementation or a second name of a port trait in any hand written file, except in test code. A `$` of a macro between `impl` and `for` is refused too, because the text does not show which trait the macro implements. Without a `for`, only `impl $name` with one parameter is allowed. A `$` between `<` and `>` is allowed |
| `rust-library-root` | a `path` under `[lib]` that starts the library in another file than `src/lib.rs`, because this file would have no features for the layers |

The generated code uses the crates `chrono`, `prost`, `serde`, `serde_json`,
`thiserror` and `uuid` in every layer, so these crates are not optional. A repo
names further crates without input or output under `cratesOfEveryLayer`.

```yaml
spec:
  layout: rust
  cratesOfEveryLayer: [regex]
```

## Mounted files

A layer directory carries a generated `mod.rs`. A layer that holds a hand
written rust file and carries no generated `mod.rs` is flagged once as
`rust-layer-mod-rs`. No file inside that layer is flagged.

Every rust file beside a generated `mod.rs` that the generator did not write is
reached by one `mod <name>;` line in that `mod.rs`. A file nothing reaches is
flagged as `rust-file-not-mounted` and the message names the `mod.rs` that
should reach it.

`src/bin` carries no `mod.rs`. Cargo discovers a binary by name, so no file
there is ever flagged as unmounted.

A file counts as generated only when its name starts with `zz_generated` and a
comment before the first code line carries the generator header. A `mod.rs` with
this header also counts as generated. Every other file counts as hand written,
also with a copied header.

## Output

Passing tree returns zero findings. A failing tree lists one finding per
violation, then fails the report.

## Next

- [schema.md](schema.md)
