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
| `type: string` with `minLength: 1` | text, an empty text is refused |
| `type: string` with `x-secret: true` | a secret text with at least 8 characters, `minLength` can demand more |
| `type: string` with the list `enum` | one of the listed values, the case of the letters from A to Z is ignored |
| `type: array` with `type: string` below `items` | a list of texts |
| `type: array` with `type: object` below `items` | a list of objects, only the config file can set the list |
| `type: object` with `type: string` below `additionalProperties` | a map from text to text |
| `type: string` with `format: config-file` | the path of the config file |

Go, Rust, Python and TypeScript read every kind of key in this table. A key
with an `enum` is an enum in Rust, a `Literal` in Python, a union of texts in
TypeScript and a `string` in Go.

The flag is the key in kebab case. The environment variable is the name of
the binary and the key in upper case. `x-flag` and `x-env` replace the
derived names. A key that is not text needs a default or a place in
`required`. The field of the key `homeDir` is `home_dir` in Rust and in
Python, `HomeDir` in Go and `homeDir` in TypeScript.

A Spec schema with no properties gives a loader with no keys. Such a loader
still refuses every flag. A document with no Spec schema is refused.

The emitters for Python and TypeScript refuse the words `x-commands` and
`x-general`. The message names the key and the word.

```
key "name" carries x-general and the python emitter has no such rule yet
```

`description` becomes a comment above the field in Go, in Rust and in
TypeScript. The Python loader writes a docstring below the field.

## Refused specs

Every key in the Spec schema generates code, or the generator refuses the
key by name. The generator refuses an unknown key, a key with no value, a
key written twice, a required key with a default, a default that does not
parse as its type, and two keys with one flag or one environment variable.
The generator also refuses `false` and an empty list outside of a default,
because a missing key means the same. The Rust emitter refuses a key such as
`self` and an enum value such as `1st`, because Rust has no such name. A text that YAML reads as a number or a boolean needs quotes in a default
and in an enum. A whole number of 2^53 or more needs quotes in a default, because
such a number can lose a digit without them.

## Order of precedence

1. The flag.
2. The environment variable.
3. The config file.
4. The default.

A higher source replaces a whole list or a whole map. The loader never
merges two sources. The loader refuses a required key with no value and a
flag that the Spec schema does not declare. The Rust loader names the key and
its source in every refusal, and refuses a variable that is not valid UTF-8.

Every loader names all missing values and all wrong values of the flags and the
variables in one message. Each mistake has its own line:

```
reading timeout from --timeout: parsing duration "5"
resolving token: set it with --token, DEMO_TOKEN or the config file
```

Three mistakes stop the loader before it reads the other values:

- An unknown flag stops the loader, because the flag can be the misspelled name
  of a missing value.
- A mistake in the config file stops the loader, because the file can hold the
  missing values.
- A missing or wrong value stops the loader when the loader cannot know the path
  of the config file without this value, because the file can hold the other
  values.

A key without a value gets no line of its own when the choice that it waits on
has a line. The same rule holds for a key whose default names a value that has a
line, unless a choice requires the key.

A failed load gives one error. The type of the error is the type of the mistake
when there is only one mistake. Several mistakes give `ConfigError::Several` in
Rust and a plain `ConfigError` in Python and TypeScript. The Go error fulfills
`errors.Is(err, ErrMissingRequired)` when at least one value is missing.

Every refusal names the key and its source, with two exceptions. The loaders of
Go, Python and TypeScript name only the key of an empty or short secret. The Go
loader names only the key of a wrong number, boolean or duration.

## Lists and maps

```yaml
tags:
  type: array
  items:
    type: string
  default: []
labels:
  type: object
  additionalProperties:
    type: string
  default:
    team: core
```

| Source | List | Map |
|---|---|---|
| flag | `--tags a --tags b` | `--labels team=core --labels tier=one` |
| environment variable | `DEMO_TAGS=a,b` | `DEMO_LABELS=team=core,tier=one` |

A config file gives the same values as a YAML list and a YAML map.

```yaml
tags:
  - a
  - b
labels:
  team: core
  tier: one
```

`--tags=` and `DEMO_TAGS=` both give an empty list. The same rule holds for a
map. An empty entry beside another entry is refused. An entry that contains a
comma needs the flag or the config file.

## Lists of objects

```yaml
configFile:
  type: string
  format: config-file
  default: ""
repositories:
  type: array
  items:
    type: object
    required:
      - address
      - namespace
    properties:
      address:
        type: string
      label:
        type: string
      namespace:
        type: string
  default: []
```

Only the config file can set a list of objects, so the spec also needs a key with
`format: config-file`. The list has no flag and no environment variable.

```yaml
repositories:
  - namespace: team
    address: git@github.com:team/setup.git
  - namespace: private
    address: git@github.com:ada/setup.git
    label: laptop
```

The list keeps the order of the file. Each property is a text. A property that
`required` does not list is optional, so an entry of the file can leave out this key.
The only possible default of the list is `[]`. An unknown key, a missing required key
and a key without a value are refused with their line.

| Language | Type of an optional property | Entry without the key |
|---|---|---|
| Go | `*string` | `nil` |
| Rust | `Option<String>` | `None` |
| Python | a key of the `dict` | the `dict` has no such key |
| TypeScript | an optional property | `undefined` |

```
reading config file "/home/ada/demo.yaml": line 4 column 5: unknown field `adress`, expected one of `address`, `label`, `namespace`
```

## A default that names another key

The default of a text key can name other text keys in braces. The loader
resolves the named keys first.

```yaml
homeDir:
  type: string
  x-env: HOME
stateDir:
  type: string
  default: "{homeDir}/.local/state/demo"
```

The generator refuses an unknown name, a name of a key that is not text and
two defaults that name each other.

## Config file

One key can carry `format: config-file`. The loader reads that file as YAML.
Every entry is the name of a key in camel case, so the key `memo_store` is
the entry `memoStore`.

```yaml
homeDir:
  type: string
  x-env: HOME
configFile:
  type: string
  format: config-file
  default: "{homeDir}/.config/demo/config.yaml"
output:
  type: string
  enum:
    - yaml
    - json
  default: yaml
```

- A missing file at the default path sets nothing.
- A missing file named by a flag or an environment variable is refused.
- An empty path reads no file. With `minLength: 1` an empty path is refused.
- An unknown entry is refused with the file, the line and the known entries.
- An entry with no value and an entry written twice are refused.
- An entry for `configFile` or `homeDir` is refused, because the path of the
  file depends on both keys. The message names the flag and the environment
  variable to use.
- A number or a boolean without quotes is refused where the spec says string. The
  rule covers a text key, an enum, an entry of a list, a name and a value of a
  map, and a property of a list of objects. The words `yes`, `no`, `on`, `off`,
  `y` and `n` need quotes too, because older YAML readers read them as booleans.
- A text in the file stays as written, so `version: "1.10"` gives `1.10`.
- A wrong value in the file is refused even when a flag replaces the value.
- No error shows a line of the file. An address in an error loses its login and
  its query, so `https://ada:secret@example.com/x?key=1` becomes
  `https://***@example.com/x?***`. When a key carries `x-secret: true`, the error
  also hides every other text of the file and shows the names of the secret keys.
- The YAML reader of Go gives no column for a syntax error, and for some errors
  no line.
- With a secret key an error hides the path that the user gave and the name of
  an unknown entry, because both can be the secret in the wrong place. The
  error names the flag or the variable of the path, the line of the entry and
  the known entries.

```
reading config file "/home/ada/demo.yaml": line 2 column 10: expected a string but found 1.10, add quotes: "1.10"
reading config file from --config-file: No such file or directory (os error 2)
reading config file {homeDir}/.config/demo/config.yaml: line 2 column 1: unknown entry, expected apiKey, greeting. The entry is not shown because the file may contain apiKey
```

A program that holds such a loader needs a YAML reader. A loader with no config
file needs none.

| Language | Dependency |
|---|---|
| Rust | `serde` with the feature `derive` and `serde-saphyr` 3.1 |
| Go | `gopkg.in/yaml.v3` 3.0.1 |
| Python | `pyyaml` 6 |
| TypeScript | `yaml` 2.9 |

Only the Rust loader reads the YAML merge key `<<` and a YAML tag such as
`!!binary`. The loaders of Go, Python and TypeScript refuse both, but every
loader reads `!!str`. The text `null` and a number behind a single `!` are texts in
Rust and TypeScript, and Go and Python refuse both. A hexadecimal, octal
or binary number of more than 128 bits without quotes is a text in Rust, and the
other three loaders refuse it.

## A key that waits on a choice

`x-required-when` names a choice in `key` and a value in `equals`. The
loader resolves the choice first. The loader refuses a waiting key with no
value only while the choice holds that value.

```yaml
account_sqlite_path:
  type: string
  x-required-when:
    key: account_store
    equals: account_sqlite
```

The generator refuses a waiting key that sits in `required`, a choice that
the schema does not declare, a choice that waits itself, a choice that is
no text and no enum, and a value that the enum does not list.

## Address on which the program listens

`x-listen-protocol` marks a text key as an address on which the program waits for
connections or datagrams. The value is `TCP` or `UDP`.

```yaml
gameAddr:
  type: string
  default: ":7777"
  x-listen-protocol: UDP
```

The loader reads such a key like every other text. `chart-gen` makes a port of
the container and of the Kubernetes service from the address. The generator
refuses every other value, and it refuses `x-listen-protocol` on a key with
another type, with `enum`, with `format` or with `x-secret`.

## Secret keys

`x-secret: true` marks a value that no output may show. The debug output,
the JSON output and every error message show the name of the key and the word
`hidden`.

Only a key with `type: string` can be a secret, without `enum` and without
`format`. A number, a boolean, a duration and a listed value are easy to guess,
so the generator refuses `x-secret` on them.

A loader with a secret key also hides a wrong value of every other key,
because a secret can land in the wrong flag, variable or entry. The loaders
of all four languages follow this rule. An error about an unknown flag lists
the known flags and hides the unknown one.

```
parsing retries hidden as int
```

The generator refuses a key without `x-secret` whose default names a secret
key, because the visible key would print the secret.

These rules are for a config secret, a value that a program reads at its start.
A stored secret of a REST API follows the rules in the guide of rest-rust.

A config secret has at least 8 characters. `minLength: 20` on a secret key demands 20
characters, and the generator refuses a `minLength` below 8 and a shorter
default. The loader refuses a shorter secret in all four languages. A short
text is easy to guess. A tool also puts the word `hidden` in place of every
match, so a secret with one letter would change ordinary words.

```
reading apiKey from --api-key: the secret is shorter than 8 characters, a short text is easy to guess and can stand inside an ordinary word
```

The loader refuses an empty text for a required secret and for a waiting
secret while its choice holds the value. An empty text for any other secret
means that nobody set the secret. An environment variable that is set to
nothing is an empty text. An empty text for any other key stays legal, unless
the key carries `minLength: 1`.

## One loader for each command

A command line tool gives each command its own loader. The Spec schema lists
the commands in `x-commands`, and each key lists the commands that read the
key.

```yaml
Spec:
  x-commands:
    - write
    - read
  required:
    - greeting
  properties:
    greeting:
      type: string
      x-commands:
        - write
    mode:
      type: string
      default: fast
      x-commands:
        - write
        - read
```

A binary named `demo` gets `DemoWriteConfig` and `DemoReadConfig`. The
command `read` works without `greeting` and refuses the flag `--greeting`.
All commands read one config file. A key can only name a command that also
reads every key of its default.

A key that lists `write` in `x-argument-of` is a word without a flag in the command
`write`. The loader then names the argument in its errors in place of the
flag. Each name in `x-argument-of` also stands in `x-commands` of the key.

A key with `x-general: true` belongs to the whole program. Every loader accepts
the flag and refuses a wrong value. Only the loaders of the commands in
`x-commands` need the value and have the field. `x-commands` may be missing on
a general key. The default of a general config file can only name general keys.
When such a key has no value, the program starts without the file.

Rust and Go read `x-commands`, `x-argument-of` and `x-general`.
`hexagonal-rust` and `hexagonal-go` write all three keys, so nobody writes them
by hand.

## JSON

Each loader can print the resolved config as JSON with sorted keys. The values
are the same in every language. The text can differ, because Go writes `<`, `>`
and `&` as escapes such as `\u003c`.
