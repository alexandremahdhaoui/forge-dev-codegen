# skill-lint

Fail when a skill names something that the code of forge-dev-codegen does not have.

## Why

A skill tells an agent where a file goes and which engine to use. A wrong name in a skill sends every agent to the wrong place.

## Use

```yaml
test:
  - name: skills
    runner: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/skill-lint
    spec:
      namesOfOtherRepositories:
        - forge-dev
        - generic-builder
```

The engine reads each file `skills/NAME/SKILL.md`. The engine carries the code of its own version of forge-dev-codegen, so the names come from the code and not from a second list.

## What the engine compares

| Text in a skill | Compared with |
|---|---|
| a path that starts with `src/` | the list of directories in `internal/goldenpath`. `NAME` and `<name>` stand for any name |
| the tree of the layout | the same list. One block shows each directory and each spec file at the start of a line |
| a word with dashes in code marks, such as `rest-rust` | the engines, the layer features and the findings of the linters |
| a word such as `readFile` in code marks | the port kinds and the keys of the generators |
| keys with dots in code marks, such as `layout.cells` | the keys of the generators, each part alone |
| an address that ends with `forge-dev-codegen/cmd/NAME` | the engines |
| a block with the language `yaml` | the reader of the file. The first line is a comment with the name of the file, such as `# controllers.yaml` |

The readers know `cli.yaml`, `controllers.yaml`, `lsp.yaml` and `wiring.yaml`.

A name of another repository stands under `namesOfOtherRepositories`. An unknown name that no entry lists fails.

The engine does not judge a single word in lower case, such as `types`, because the word can be normal text.

## Output

A failing skill gives one line for each wrong name, with the file and the line number.

## Next

- [schema.md](schema.md)
