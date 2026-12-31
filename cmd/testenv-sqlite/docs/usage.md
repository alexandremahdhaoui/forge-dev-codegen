# testenv-sqlite

A testenv subengine that creates one sqlite file for each named domain of
a `controllers.yaml`. A domain is the group of stores with the same value
of the key `storage`. The file carries the tables and the indexes that
the sqlite adapters of `hexagonal-rust` and `hexagonal-go` open, so a
program under test starts with a real database and needs no migration
step.

```yaml
test:
  - name: integration
    runner: forge://generic-test-runner
    testenv:
      - engine: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/testenv-sqlite
        spec:
          specPath: controllers.yaml
          storage:
            - hotel
          seed: .forge/spec-cache/testdata/cases.json
          keep: false
```

The name of a domain names its file and its environment variable. The
domain `hotel` gives `hotel.db` and `STORAGE_HOTEL_PATH`. The name of a
store without the word `Store` names its table, so `StayStore` gives the
table `stay`. The key `pathEnv` gives a domain another environment
variable:

```yaml
pathEnv:
  hotel: HOTEL_HOTEL_STORAGE_SQLITE_PATH
```

Each file holds one table for each store,
`"<snake>"("<key>" TEXT PRIMARY KEY, body TEXT NOT NULL)`, and the table
`outbox` with the columns `position`, `id`, `event` and `confirmedAt`. `<key>` is the field
that `key` of the store names. Every identifier is quoted, so a key
named after a SQL keyword or spelled in camelCase gives a valid table.
A row of `seed` adds no event to `outbox`, because no program changed it.

Every lookup that answers `one` becomes `"<snake>_unique_by_<joint>"`, a
unique index over the fields it reads. Every lookup that answers `page`
becomes one index over the fields it reads and the order of the page. A
lookup with an empty `by` list reads every row and gets no index.

A domain that no program opens as a sqlite file is refused by name. The
adapter `sqlite` must stand in the list `adapters` of its stores.

`seed` names a vectors file. Every case whose `operation` starts with
`create` and carries a `controllerReply` becomes one row keyed by the
key of the reply. The reply goes to the store whose required fields it
covers. A case whose `controllerReply` is absent or null is an error
case and seeds nothing. A create case whose reply fits no store of the
listed domains is refused, naming the case, the operation and the stores.

A field with `x-secret: true` keeps its plain text in the vectors file.
The seed writes the SHA-256 digest of the text into the database, the
same digest as the store adapters write.

A seed inserts. A seed never replaces a row. Two rows that share a key,
or that share the fields a `one` lookup reads, make sqlite refuse the
script, and the stage fails with the text of sqlite. A shared key prints
`UNIQUE constraint failed: <snake>.<key>`, naming the table and the key
column. A shared `one` lookup prints `UNIQUE constraint failed: index
'<snake>_unique_by_<joint>'`, naming the index.

The artifact lists `sqlite.<domain>` under files and reports the row
count of each table in metadata. With `keep: false` the files are managed
resources and are removed with the environment.

The engine writes the file through the `sqlite3` binary when it is on
`PATH`, and through `python3` with its `sqlite3` module otherwise. One
of the two must exist on the machine that runs the stage.
