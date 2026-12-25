# authz-gen

A forge-dev generator with two kinds.

| Kind | Reads | Writes |
|---|---|---|
| `authz` | one service's `authz.yaml` | the OpenFGA module, its test file, its wire form, its manifest |
| `combine` | the manifests of several modules | `zz_generated_fga.mod`, one merged `zz_generated_fga.yaml`, one merged `zz_generated_fga.model.json`, a copy of every module file |

The internal model is backend neutral. A Cedar emitter lands beside the
Cedar adapter.

## The authz kind

The cell is one directory in the spec repo with `forge-dev.yaml` and
`authz.yaml` side by side.

```yaml
name: session-authz
kind: authz
version: 0.1.0
description: The authorization module of the session service.
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/authz-gen
wiring:
  specPath: ./authz.yaml
generate:
  packageName: main
  docsBaseURL: https://raw.githubusercontent.com/example/session-spec/refs/heads/main
```

The `generate` tool takes the normalized forge-dev model. `kind` must be
`authz`. `wiringSpec` is the text of `authz.yaml`. Every emitted path is
relative to the cell directory and named `zz_generated`.

## The authz.yaml format

| Key | Meaning |
|---|---|
| `module` | The module name. A lower case identifier. It names the emitted files and the `module` line. |
| `references` | Types of other modules this module names in subjects, expressions or vectors. Each entry names the module and its types. A type lists the relations this module reads. |
| `types` | The types this module declares. Each has a name and relations. |
| `extends` | Types of another module this module adds relations to. Each entry names the module and the types with their new relations. |
| `conditions` | CEL conditions. Each has a name, typed parameters and an expression. |
| `vectors` | Test cases. Each has a name, the tuples it needs and the checks it asserts. |

A relation has a name and one or both of `subjects` and `expression`.
`subjects` lists the types it accepts directly. A subject is a type, a
wildcard `type:*` or a userset `type#relation`. `condition` names a
condition every direct subject is guarded by. `expression` computes the
relation from others with `or`, `and`, `but not`, parentheses and
`relation from tupleset`. One operator per level. Group the rest with
parentheses. A relation with both renders as `[subjects] or expression`.

A condition parameter type is one of `bool`, `string`, `int`, `uint`,
`double`, `duration`, `timestamp`, `ipaddress`, `list<T>` or `map<T>`,
where `T` is one of those scalars. That is the set `CONDITION_PARAM_TYPE`
and `CONDITION_PARAM_CONTAINER` name in `OpenFGALexer.g4` at
github.com/openfga/language. Anything else is refused with the parameter,
the type given and the allowed types. There is no `any` and no `bytes`.

Every key is refused by name when its shape is wrong. A `types` written
as a mapping answers `reading authz.yaml types: expected a list of
types, got a mapping`. A list entry is named by its `name` when it has
one, so a bad subject list reads
`authz.yaml types.session.relations.member.subjects`.

A relation whose expression reaches itself is refused with the cycle
path. `a: a` and the pair `b: c` and `c: b` are both refused. A
`relation from tupleset` reads through another type and is never a
cycle.

A tuple is `user`, `relation`, `object` and an optional `condition` with
a `name` and a `context`. A check is `user`, `relation`, `object`,
`expected` as `true` or `false` and an optional `context`. A check names
one user, never a wildcard.

The engine refuses, each with a message naming the fix. A module name
that is not a lower case identifier. A key whose shape is wrong. An
unknown subject type. An expression naming an unknown relation. A
relation computed from itself. A `from` relation through a computed
relation. A case naming an unknown type or relation. A check without
`expected`. An unknown condition. An unknown condition parameter type.
An extension repeating a relation of the referenced type. An unknown
key.

`self` and `this` are reserved words in OpenFGA. Never name a relation
either one.

## Three modules

A base module. Accounts own characters. A session has a host and members.

```yaml
module: session
types:
  - name: account
  - name: character
    relations:
      - name: owner
        subjects:
          - account
      - name: create_session
        expression: owner
      - name: delete_character
        expression: owner
  - name: session
    relations:
      - name: host
        subjects:
          - character
      - name: member
        subjects:
          - character
      - name: join
        expression: member
      - name: leave
        expression: member
vectors:
  - name: a member may join
    tuples:
      - user: character:alice
        relation: member
        object: session:s1
    checks:
      - user: character:alice
        relation: join
        object: session:s1
        expected: true
      - user: character:bob
        relation: join
        object: session:s1
        expected: false
```

A referencing module. A channel belongs to a session. Only a session
member may post.

```yaml
module: chat
references:
  - module: session
    types:
      - name: character
      - name: session
        relations:
          - member
          - host
types:
  - name: channel
    relations:
      - name: session
        subjects:
          - session
      - name: member
        expression: member from session
      - name: post
        expression: member
vectors:
  - name: a member may post and a non member may not
    tuples:
      - user: session:s1
        relation: session
        object: channel:c1
      - user: character:alice
        relation: member
        object: session:s1
    checks:
      - user: character:alice
        relation: post
        object: channel:c1
        expected: true
      - user: character:bob
        relation: post
        object: channel:c1
        expected: false
```

An extending module. The session gains a turn owner. A monster can be
attacked by the turn owner while it is alive.

```yaml
module: play
references:
  - module: session
    types:
      - name: character
      - name: session
        relations:
          - member
          - host
extends:
  - module: session
    types:
      - name: session
        relations:
          - name: turn_owner
            subjects:
              - character
          - name: end_turn
            expression: turn_owner
types:
  - name: monster
    relations:
      - name: session
        subjects:
          - session
      - name: alive
        subjects:
          - "character:*"
        condition: monster_alive
      - name: attack
        expression: alive and turn_owner from session and member from session
conditions:
  - name: monster_alive
    parameters:
      - name: hp
        type: int
    expression: hp > 0
vectors:
  - name: a dead monster refuses attack
    tuples:
      - user: session:s1
        relation: session
        object: monster:boar
      - user: character:alice
        relation: member
        object: session:s1
      - user: character:alice
        relation: turn_owner
        object: session:s1
      - user: "character:*"
        relation: alive
        object: monster:boar
        condition:
          name: monster_alive
    checks:
      - user: character:alice
        relation: attack
        object: monster:boar
        context:
          hp: 0
        expected: false
```

The three live under `demo/authz-gen` with their generated output.

## The emitted files

`zz_generated_<module>.fga` is the module. The `module` line, the types,
the `extend type` blocks, the conditions. No `model` block. The schema
version lives in `zz_generated_fga.mod`.

```
module play

type monster
  relations
    define session: [session]
    define alive: [character:* with monster_alive]
    define attack: alive and turn_owner from session and member from session

extend type session
  relations
    define turn_owner: [character]
    define end_turn: turn_owner

condition monster_alive(hp: int) {
  hp > 0
}
```

`zz_generated_<module>.fga.yaml` is the test file. `model_file` names
`zz_generated_fga.mod`, the file the combine kind writes, so it runs
once the modules are combined. One entry under `tests` per vector with
its tuples and one check per assertion.

```yaml
name: "play"
model_file: "zz_generated_fga.mod"
tests:
  - name: "a dead monster refuses attack"
    tuples:
      - user: "character:*"
        relation: "alive"
        object: "monster:boar"
        condition:
          name: "monster_alive"
    check:
      - user: "character:alice"
        object: "monster:boar"
        context:
          hp: 0
        assertions:
          "attack": false
```

`zz_generated_<module>.model.json` is the wire form. It is what a module
travels as. The authorization service reads it, merges every saved module into one
model and writes that to the backend, so no service parses the DSL.
`github.com/openfga/language/pkg/go` makes it from the module file, the
same package the `fga` binary uses, so nothing here writes JSON by hand.

The module name rides on three places, and the third one is narrower
than it looks.

| Where | Field | When |
|---|---|---|
| a type | `type_definitions[].metadata.module` | always |
| a condition | `conditions[<name>].metadata.module` | always |
| a relation | `type_definitions[].metadata.relations[<name>].module` | only when the relation is written inside an `extend type` block |

A relation a type declares in its own `type` block carries no module of
its own. It inherits the module on its type. That is what makes a merge
possible. A relation written inside an `extend type` block carries its
file's module, and the merge folds it into the type the extend block
names.

The rule is syntactic. In a modular model the listener sets the module on
every relation whose block carries the `extend` keyword. It never asks
which module owns the type, so a block that extends a type of this same
module tags its relations too. `github.com/openfga/language/pkg/go`
decides it in `transformer/dsltojson.go`, `ExitRelationDeclaration`. The
proto at `openfga/v1/authzmodel.proto` only declares the field on
`RelationMetadata`.

A module that extends a type it declares itself lands twice in
`type_definitions`, once for the `type` block and once for the `extend
type` block, both carrying this module on the type and only the second
carrying it on the relations. A consumer that reads a relation module as
ownership gets that case wrong. The engine refuses the shape by name, so
nothing it emits carries it, and a consumer of arbitrary input cannot
rely on the signal.

```json
{
  "schema_version": "1.2",
  "type_definitions": [
    {
      "type": "monster",
      "metadata": {
        "module": "play",
        "relations": {"alive": {}, "attack": {}, "session": {}}
      }
    },
    {
      "type": "session",
      "metadata": {
        "module": "play",
        "relations": {"turn_owner": {"module": "play"}}
      }
    }
  ],
  "conditions": {
    "monster_alive": {"metadata": {"module": "play"}}
  }
}
```

The module file carries no schema line, so the wire form carries the
schema version the `fga.mod` names.

`zz_generated_authz.json` is the manifest. The combine kind reads one
per module.

```json
{
  "module": "play",
  "schema": "1.2",
  "model": "zz_generated_play.fga",
  "tests": "zz_generated_play.fga.yaml",
  "wire": "zz_generated_play.model.json",
  "types": ["monster"],
  "references": [{"module": "session", "types": ["character", "session"]}],
  "extends": [{"module": "session", "types": ["session"]}],
  "cases": ["a dead monster refuses attack"]
}
```

## The combine kind

One model holds every module. The `fga` CLI reads one `fga.mod` and one
test file, and it refuses a `contents` entry that climbs out of the
directory the `fga.mod` sits in. So the combine cell copies every module
file beside its own `fga.mod`.

The cell is one directory with `forge-dev.yaml` and `combine.yaml` side
by side. It lives at a tracked path, such as `authz/` in the spec repo of the authorization service,
never under `.forge/`, which the spec repos ignore. How that cell reaches
another repo's module is open. Today the only answer is a path, so the
combination of several repos waits on a decision.

```yaml
name: authz-combined
kind: combine
version: 0.1.0
description: The combined OpenFGA model of every module.
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/authz-gen
wiring:
  specPath: ./combine.yaml
generate:
  packageName: main
  docsBaseURL: https://raw.githubusercontent.com/example/authz-spec/refs/heads/main
```

`combine.yaml` names one manifest per module, each path relative to the
cell. `demo/authz-gen/combined` names three sibling cells.

```yaml
modules:
  - ../session/zz_generated_authz.json
  - ../chat/zz_generated_authz.json
  - ../play/zz_generated_authz.json
```

A base module comes before the modules that reference or extend it. The
engine refuses a module whose reference is not listed, a module listed
twice, a manifest that is not on disk and two modules on different
schemas.

The cell answers `zz_generated_fga.mod`, one merged
`zz_generated_fga.yaml`, one merged `zz_generated_fga.model.json` and a
copy of every module file.

```yaml
schema: "1.2"
contents:
  - zz_generated_session.fga
  - zz_generated_chat.fga
  - zz_generated_play.fga
```

The merged test file names the `fga.mod` beside it. Every case carries
its module, so two modules may name a case the same way.

```yaml
name: "authz-combined"
model_file: "zz_generated_fga.mod"
tests:
  - name: "session: a member may join"
```

`zz_generated_fga.model.json` is the same model the `fga.mod` describes,
in one document, so a consumer seeds a store in one call. Every
extension is folded into the type it extends and keeps the extending
module on each relation it added.

## Running the vectors in a spec repo

The `fga` CLI runs the tests. It is a toolchain binary the factory
provisions. The test stage runs `fga model test` on the merged file.

```yaml
test:
  - name: authz
    runner: forge://generic-test-runner
    spec:
      command: fga
      args:
        - model
        - test
        - --tests
        - authz/zz_generated_fga.yaml
```

The same command by hand.

```sh
fga model test --tests authz/zz_generated_fga.yaml
```

`demo/authz-gen/combined` is the living proof. Its stage is
`demo-authz-fga`.

A module change does not reach the combination on an ordinary build. forge
tracks `combine.yaml`, not the manifests it names, so the combine cell is
skipped as unchanged. The `generated` stage catches it. It builds with no
artifact store, so every cell regenerates, and it names any file that no
longer matches what is committed.
