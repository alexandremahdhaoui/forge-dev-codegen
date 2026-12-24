# no-comment-lint

Fail a repo when a hand written source file carries a comment.

## Why

Comments rot. The code must explain itself instead.

## Use

```yaml
test:
  - name: no-comments
    runner: forge://no-comment-lint
```

## Generated files

The scan skips a generated file. A file counts as generated only when its name
starts with `zz_generated` and a comment before the first code line carries the
generator header. A `mod.rs` with this header also counts as generated.

## Output

Passing tree returns zero findings. A failing tree lists every finding with
file, line and text, then fails the report.

## Next

- [schema.md](schema.md)
