# testenv-sqlite

A testenv subengine that creates one sqlite file for each named store of
a `controllers.yaml`. The file carries the tables and the indexes that
the sqlite adapter of `hexagonal-rust` opens, so a program under test
starts with a real store and needs no migration step.

```yaml
test:
  - name: integration
    runner: forge://generic-test-runner
    testenv:
      - engine: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/testenv-sqlite
        spec:
          specPath: controllers.yaml
          stores:
            - GreetingStore
          seed: .forge/spec-cache/testdata/cases.json
          keep: false
```

The name of a store without the word `Store` names its file, its table
and its environment variable. `GreetingStore` gives `greeting.db`, the
table `greeting` and `STORE_GREETING_PATH`. The key `pathEnv`
gives a store another environment variable.

Each file holds two tables:
`"<snake>"("<key>" TEXT PRIMARY KEY, body TEXT NOT NULL)` and
`outbox(id TEXT PRIMARY KEY, event TEXT NOT NULL)`. `<key>` is the field
that `key` of the store names. Every identifier is quoted, so a key
named after a SQL keyword or spelled in camelCase gives a valid table.
A row of `seed` adds no event to `outbox`, because no program changed it.

Every lookup that answers `one` becomes `"<snake>_unique_by_<joint>"`, a
unique index over the fields it reads. Every lookup that answers `page`
becomes one index over the fields it reads and the order of the page. A
lookup with an empty `by` list reads every row and gets no index.

A store that no program opens as a sqlite file is refused by name. The
adapter `sqlite` must stand in the list `adapters` of the store.

`seed` names a vectors file. Every case whose `operation` starts with
`create` and carries a `controllerReply` becomes one row keyed by the
key of the reply. The reply goes to the store whose required fields it
covers. A case whose `controllerReply` is absent or null is an error
case and seeds nothing. A create case whose reply fits no listed store
is refused, naming the case, the operation and the stores.

A field with `x-secret: true` keeps its plain text in the vectors file.
The seed writes the SHA-256 digest of the text into the database, the
same digest as the store adapters write.

A seed inserts. A seed never replaces a row. Two rows that share a key,
or that share the fields a `one` lookup reads, make sqlite refuse the
script, and the stage fails with the text of sqlite. A shared key prints
`UNIQUE constraint failed: <snake>.<key>`, naming the table and the key
column. A shared `one` lookup prints `UNIQUE constraint failed: index
'<snake>_unique_by_<joint>'`, naming the index.

The artifact lists `sqlite.<snake>` under files and reports row counts
in metadata. With `keep: false` the files are managed resources and are
removed with the environment.

The engine writes the file through the `sqlite3` binary when it is on
`PATH`, and through `python3` with its `sqlite3` module otherwise. One
of the two must exist on the machine that runs the stage.
