# memo cases

`cases.yaml` declares the end to end cases of the demo tool memo. Each case
holds the files before the run, the command, and the expected output and
files. vectors-rust turns the cases into the program `zz_generated_cases.rs`.
The stage `demo-memo-cases` runs this program inside bubblewrap.

The coverage linter of forge-lint fails when a command, a parameter, a value
of an enum, an error or a change of memo has no case.
