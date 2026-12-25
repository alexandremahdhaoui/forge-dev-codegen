# e2e-test-runner

A test runner of forge that plays the cases of a command line tool. A case is
one declared test in `cases.yaml`. The runner starts the finished program and
compares the output, the exit code and the files with the case. No test code
gets generated, and a changed case runs at once.

The usage text of `vectors-rust` describes the keys of `cases.yaml`. Both ways
read the same file.

## Stage

```yaml
build:
  - name: memo
    src: .
    engine: forge://generic-builder
    spec:
      command: cargo
      args:
        - build
        - --target-dir
        - target
        - --bins

test:
  - name: e2e
    runner: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/e2e-test-runner
    spec:
      cases: e2e/cases.yaml
      binary: ./target/debug/memo
      stepLimit:
        default: 60s
      expect:
        default:
          exit: 0
          stdout: ""
          stderr: ""
          mode: "644"
```

| Key | Meaning |
|---|---|
| `cases` | the file with the cases. The project of the tool is the directory above the directory of this file |
| `binary` | the program that every case starts. A build step builds the program before the stage |
| `stepLimit.default` | the time for one run, or for one step of `editor` |
| `expect.default` | the result of a case that leaves the key out of `expect` |

The runner never builds the program. `forge test-all` builds the program before
the stage. `forge test run e2e` alone plays the program that stands at `binary`
already, so run `forge build memo` first after a change of the source.

Every key is required. The stage therefore shows each default, and the runner
adds none. A case that writes the value of a default gets refused, because the
line says nothing new.

## Sandbox

Each case runs in its own sandbox of `bubblewrap`, a program that starts
another program with a limited view of the machine. The runner builds the
sandbox, so the stage holds no shell script. The runner checks the sandbox
from the inside and plays no case when one door is open.

| Part of the machine | Inside of the sandbox |
|---|---|
| home directories | empty and closed for writing |
| network | absent |
| Windows programs and drives | absent |
| `/tmp` | an empty directory that belongs to the case |
| every other directory | open for reading, closed for writing |
| processes | only the processes of the case |

The program sees only `PATH`, one variable for each parameter with
`format: directory` or `format: program`, and marked values for `USER` and
`LOGNAME` when the tool does not declare them.

A case with `after` plays the earlier cases first, in the same sandbox. The
stage fails when `bwrap` is missing.

## Explain a case

```
e2e-test-runner explain CASE
```

The command `explain` prints what the runner does for one case, and starts
nothing. Run the command in the directory of `forge.yaml`. The output names the
files, the words, the variables, the input and every expected result with its
value, also a value that comes from `expect.default`. When two stages play the
case, the output holds both stages with their names.

The output ends with commands of the shell that repeat the case by hand. The
commands work in a new temporary directory, with the same files, modes, words,
variables and input as the runner. The commands do not use the sandbox, so the
program can reach your network and your files. A case with `editor` has no such
commands, because the runner answers the messages of the server.

## Result

The report names each failed case with every difference.

```
FAILED  write_creates_the_memo_and_the_list
  the mode of memoDir/today.txt is 666, the case expects 600
14 cases, 1 failed
```
