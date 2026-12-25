# goldenpath-lint

Fail a repo when a file stands in the wrong place.

## Why

A repo that drifts from the hexagonal layout hides the boundary between business logic and the outside world. Each message of the engine names the right place and the repair.

## Use

```yaml
test:
  - name: goldenpath
    runner: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/goldenpath-lint
    spec:
      layout: rust
```

The `go` layout checks a Go repo. The `rust` layout checks one Rust crate. The older spelling `rust-core-app` still names the `rust` layout.

The engine rust-check runs the same rules after each save in an editor, with the settings of this stage.

## Rules for a Go program

| Directory | Holds | May import |
|---|---|---|
| `cmd/NAME` | the generated main and config loader | every layer |
| `internal/adapter/NAMEadapter` | a generated port and one handwritten file per function | types, util |
| `internal/controller/NAMEcontroller` | decisions | adapter, controller, types, util |
| `internal/driver/NAMEdriver` | the input of the program | controller, types, util |
| `internal/types/NAMEtypes` | plain data | types, util |
| `internal/util/NAME` | pure functions | util |

A test may import every layer. Generated files follow the same directions.

| Finding | Refused |
|---|---|
| `go-LAYER-imports-LAYER` | an import that the table above does not allow, such as `go-driver-imports-adapter` |
| `go-import-outside-layout` | a layer that imports a handwritten package outside of the layers, the package beside `go.mod`, or a package below `testdata` |
| `go-controller-builds-adapter`, `go-driver-builds-controller` | a constructor outside of main |
| `go-outside-of-adapter` | a file, a process, the network, the clock or a random value outside of an adapter. Controllers, types and utils may import only the packages of the standard library that compute, such as `strings` and `encoding/json`. A driver may use the network and the terminal |
| `go-environment` | a flag or a variable of the environment outside of the generated config loader |
| `go-hidden-use` | an import with a dot, `unsafe`, C code and `//go:linkname` |
| `go-interface-in-types` | an interface in the types |
| `go-layout` | a file outside of the layers, or a package with a wrong name |
| `go-spec-place` | `controllers.yaml` or `wiring.yaml` that is not beside `go.mod`, `cli.yaml` outside of `internal/driver/clidriver`, and `cases.yaml` outside of `e2e` |

A program with `wiring.yaml` gets its main and its ports from hexagonal-go. Three
more rules apply to such a program.

| Finding | Refused |
|---|---|
| `go-hand-written-main` | a handwritten file in `cmd` |
| `go-hand-written-adapter` | an adapter without a generated port |
| `go-concrete-function` | a public function, type, variable or constant in a handwritten file of an adapter |

## Directories of a Rust crate

| Directory | Holds |
|---|---|
| `src/adapter` | one generated file for each adapter of a port kind |
| `src/adapter/NAME` | a generated client, or the concrete functions of one adapter |
| `src/bin` | the generated main |
| `src/config` | the generated config loader |
| `src/controller` | the controllers of `controllers.yaml` |
| `src/driver` | one directory for each driver |
| `src/driver/cli` | the commands of a program |
| `src/driver/grpc` | a gRPC server |
| `src/driver/lsp` | a language server |
| `src/driver/rest` | a REST server |
| `src/driver/timer` | the calls that a clock starts |
| `src/driver/tui` | a terminal interface |
| `src/driver/udp` | a UDP server |
| `src/driver/NAME` | a driver written by a person, for an input that no generator covers |
| `src/port` | the traits that adapters implement |
| `src/types` | plain data |
| `src/util` | pure functions for several places |

The list stands in `internal/goldenpath/layout.go`. The engine skill-lint reads the same list.

Each spec file has one place.

| File | Place |
|---|---|
| `controllers.yaml` and `wiring.yaml` | beside `Cargo.toml` |
| `cli.yaml` | `src/driver/cli` |
| `lsp.yaml` | `src/driver/lsp` |
| `timers.yaml` | `src/driver/timer` |
| `tui.yaml` | `src/driver/tui` |
| `cases.yaml` | `e2e` |

A cell is one directory with one `forge-dev.yaml` that one generator fills. A server is a cell in `src/driver`, and a client of another service is a cell in `src/adapter`.

## Rules for places

| Finding | Refused |
|---|---|
| `rust-src-layout` | a directory that the first table does not list, such as `src/cli` or `src/core` |
| `rust-spec-place` | a spec file in another place than the second table says |
| `rust-cell-place` | a `forge-dev.yaml` in a directory that is no driver and no client |
| `rust-cell-manifest` | a cell with generated files and without `zz_generated_cell.yaml` |
| `rust-layer-stray-file` | a file in a layer that is no Rust file and no known manifest |
| `rust-layer-mod-rs` | a layer with a hand written file and without a generated `mod.rs` |
| `rust-file-not-mounted` | a Rust file that no `mod` line of a generated `mod.rs` reaches |
| `rust-cargo-toml`, `rust-lib-rs`, `rust-forge-yaml`, `rust-forge-dev-yaml` | a crate without this file |

Cargo finds a program in `src/bin` by its name, so no file there needs a `mod` line.

## Rules for uses

| Finding | Refused |
|---|---|
| `rust-driver-uses-driver` | a driver that names another driver |
| `rust-adapter-uses-adapter` | an adapter that names another adapter |
| `rust-util-not-pure` | a function in `src/util` that names a layer, or that reads or changes something outside |
| `rust-concrete-function` | in a hand written file of `src/adapter/NAME`: a public method on the struct of the adapter, an `impl` for a type of another directory, an `extern` block, the words `static`, `mod` and `macro_rules`, and every attribute except `derive` and `repr` |
| `rust-hand-written-adapter` | an adapter that no generator wrote, and a hand written implementation or a second name of a port trait. Test code may implement a port |

Code outside of an adapter reaches the adapter only through the functions of its port. A helper method on the struct starts with `pub(super) fn`.

## Ways around the layer check

The engine layer-check compiles each layer without the layers that it must not know. The rules in this table refuse the changes that would hide a use from that check.

| Finding | Refused |
|---|---|
| `rust-dependency-without-layer` | a dependency that is not optional, and a test dependency that repeats an optional dependency |
| `rust-layer-feature` | a layer feature that is missing, that turns on a wrong layer, or that lists a crate for the types, the ports or the controllers, and every other feature that names a layer |
| `rust-hidden-code` | a `cfg` other than `cfg(test)`, a macro that builds an attribute from pieces, a `path` attribute, an `include!`, an import of `include`, the name of the lint `incomplete_include` and another name for `std` or `core` in a layer. The generated `src/adapter/mod.rs` may choose an adapter by operating system. A generated adapter may hold a block with `cfg(unix)`, because the check runs on Linux and reads this block |
| `rust-clippy-link` | a `clippy.toml` that is not a symbolic link to `zz_generated_clippy.toml` |
| `rust-module-root` | anything but `mod` lines and lint attributes in `src/lib.rs` and in the `mod.rs` of a layer |
| `rust-library-root` | a `path` under `[lib]` that starts the library in another file than `src/lib.rs`, because this file would have no features for the layers |

A macro between `impl` and `for` is refused in a hand written file, because the text does not show which trait the macro implements.

The generated code uses the crates `chrono`, `prost`, `serde`, `serde_json`, `thiserror` and `uuid` in every layer, so these crates are not optional. A repo names further crates without input or output under `cratesOfEveryLayer`.

```yaml
spec:
  layout: rust
  cratesOfEveryLayer:
    - regex
```

## Generated files

A file counts as generated only when its name starts with `zz_generated` and a comment before the first code line carries the header of the generator. A `mod.rs` with this header also counts as generated. Every other file counts as hand written, also with a copied header.

## Output

A correct crate gives no finding. A failing crate gives one finding for each violation.

## Next

- [schema.md](schema.md)
