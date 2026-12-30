# no-comment-lint

Fail a repo when a hand written source file carries a comment.

## Why

Comments rot. The code must explain itself instead.

## Use

```yaml
test:
  - name: no-comments
    runner: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/no-comment-lint
```

## Texts that look like a comment

A `//` or a `#` inside a text is no comment. The scan knows the rules of each language.

| Language | Known texts |
|---|---|
| Go | every text, because the scan uses the scanner of the Go library |
| Rust | normal texts, raw texts such as `r#"forge://x"#`, texts of bytes and of C, single characters, lifetimes and nested block comments |
| Python | normal, raw, long and formatted texts, with the fields and the format inside a formatted text |
| TypeScript | normal texts, templates with code inside, and regular expressions |

The scan does not know the text between two tags of a `.tsx` file. The address in `<a>https://example.com</a>` counts as a comment, and `<a>{"https://example.com"}</a>` does not.

## Functions that Go exports to C

The line `//export NAME` tells the Go compiler that C can call the function `NAME`. The
line has the form of a comment, and the compiler needs it. The scan accepts the line only
in a Go file, only in this exact form and only directly above the function `NAME`.

```go
//export search
func search(path *C.char) *C.char {
```

## License header

The comments before the first empty line are a license header when no code stands in these lines.

## Generated files

The scan skips a generated file. A file counts as generated only when its name
starts with `zz_generated` and a comment before the first code line carries the
generator header. A `mod.rs` with this header also counts as generated.

## Output

Passing tree returns zero findings. A failing tree lists every finding with
file, line and text, then fails the report.

## Next

- [schema.md](schema.md)
