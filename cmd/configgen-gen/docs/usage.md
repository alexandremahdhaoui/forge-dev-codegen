# configgen-gen

`configgen-gen` writes the config loader of one binary in Go, Rust, Python
or TypeScript. A cell names the engine under `configGenerator`. The engine
reads the `Spec` schema of the OpenAPI document of the cell.

```yaml
kind: cli
configGenerator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/configgen-gen
```

## Keys

Each property of the Spec schema becomes one typed key.

| Declaration | Key |
|---|---|
| `type: string` | text |
| `type: string` with `format: duration` | a duration such as `1500ms`, stored as whole milliseconds |
| `type: integer` | a whole number |
| `type: boolean` | true or false |

The flag is the key in kebab case. The environment variable is the name of
the binary and the key in upper case. `x-flag` and `x-env` replace the
derived names. A key that is not text needs a default or a place in
`required`, because an empty text is no number, boolean or duration.

## Order of precedence

A flag wins over an environment variable. An environment variable wins over
the default. The loader refuses a required key with no value and a flag
that the Spec schema does not declare.

## A key that waits on a choice

`x-required-when` names a choice in `key` and a value in `equals`. The
loader resolves the choice first. The loader refuses an empty waiting key
only while the choice holds that value.

```yaml
account_sqlite_path:
  type: string
  x-required-when:
    key: account_store
    equals: account_sqlite
```

The generator refuses a waiting key that sits in `required`, a choice that
the schema does not declare, a choice that waits itself, a choice that is
no text and an empty `equals`. Only Rust reads `x-required-when`. The Go,
Python and TypeScript emitters refuse a key that carries it by name.

## JSON

Each loader can print the resolved config as JSON with sorted keys. The
output is the same in every language.
