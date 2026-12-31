# e2e-test-runner

A test runner of forge that plays the cases of a command line tool and of a
server. A case is one declared test in `cases.yaml`. The runner starts the
finished program or calls the running server, and compares the result with the
case. No test code gets generated, and a changed case runs at once.

A case has one of two forms. A case with `run` starts one command, and the usage
text of `vectors-rust` describes its keys. A case with `steps` is a story, and
the section "Stories" below describes its keys.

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
| `binary` | the program that each `run` starts. A build step builds the program before the stage |
| `targets` | the servers that each `call` asks, see "Stories" |
| `repeatPause.default` | the time between two tries of a step with `within`, see "Stories" |
| `stepLimit.default` | the time for one run, one call, one try or one step of `editor` |
| `expect.default` | the result of a case that leaves the key out of `expect` |

The runner never builds the program. `forge test-all` builds the program before
the stage. `forge test run e2e` alone plays the program that stands at `binary`
already, so run `forge build memo` first after a change of the source.

`cases`, `stepLimit` and `expect` are always required. `binary` is required when a
case has a `run`, `targets` when a step has a `call`, and `repeatPause` when a step
has `within`. The runner refuses a missing key by its name and adds no default. A
case that writes the value of a default gets refused, because the line says
nothing new.

## Mistakes in the editor

The runner has the tool `lint`. forge calls the tool when you lint `cases.yaml`,
for example in your editor with `forge-ls`. The tool returns every mistake with
its file, line and column. The tool plays no case, and you do not have to build
the program first.

## Stories

A story is a case with several steps. One story can create a thing, read the
thing, delete the thing and then try what must fail.

```yaml
a_note_lives_and_ends:
  steps:
    - call: createNote
      input:
        text: bread
      expect:
        status: 201
        body:
          id: <uuid:note>
    - call: getNote
      input:
        id: "{note}"
      expect:
        status: 200
        body:
          text: bread
    - run:
        - show
        - "--server=http://{NOTES_ADDR_HTTP}"
        - "{note}"
      expect:
        stdout: "bread\n"
    - call: deleteNote
      input:
        id: "{note}"
      expect:
        status: 204
    - call: deleteNote
      input:
        id: "{note}"
      expect:
        status: 404
```

Each step has exactly one action.

| Action | What the runner does | Keys beside the action |
|---|---|---|
| `call` | sends one request to a server. The value is an `operationId` of its API document | `at`, `expect`, `input`, `within` |
| `run` | starts one command of the program in `binary` | `expect`, `files`, `stdin`, `within` |
| `program` | starts another program. A name such as `cat` comes from `/usr/bin` or `/bin`, and a path such as `./bin/seed` starts at the directory of `forge.yaml` | `expect`, `stdin` |

| Key | Meaning |
|---|---|
| `input` | the values of the request. The API document says which value stands in the path, in the query, in a header or in the body. A name that the path and the body both declare gets the same value in both places |
| `expect.status` | the status of the answer, required for each `call` |
| `expect.body` | the fields that matter. A field that the case leaves out is not compared. A list must have the same length and order |
| `within` | the runner repeats the step until the result is right or the time ends, such as `5s`. Only a step that changes nothing takes this key, so `GET`, `HEAD` or a command without changes |
| `at` | the name of the target, only when two targets have the operation |

`steps` replaces `run`, `files`, `stdin`, `expect`, `after` and `editor` of the
case. No other case can name a story in `after`.

A step with `run` fails when a file changes and the case does not list the file.
A step with `program` prepares files for the next step, so the runner compares
only the files that this step lists. Start the program under test with `run` and
never with `program`, because `program` does not report an unlisted change.

The runner never compares the content of a directory `.git`, because git chooses
the names and the texts of these files. A step with `run` still fails when a
directory `.git` disappears. A case that expects the end of a repository lists the
path of `.git` below `expect.files` without a value. A step with git checks a
repository:

```yaml
sync_pushes_a_commit:
  steps:
    - program:
        - sh
        - -e
      stdin: |
        git config --global user.name ada
        git config --global user.email ada@example.org
        git init --quiet --bare --initial-branch=main "$HOME/remote/.git"
        git clone --quiet "$HOME/remote/.git" "$NOTES_NOTE_DIR/shared" 2> /dev/null
        git -C "$NOTES_NOTE_DIR/shared" status --short --branch
      expect:
        stdout: "## No commits yet on main...origin/main [gone]\n"
```

A bare repository has its files directly in its own directory. Give this directory
the name `.git`, as in the example, so that the runner leaves the files out.

### Servers of a stage

`targets` names each server. The name is a variable of the test environment, and
the variable holds an address such as `127.0.0.1:8080`. The engine
`testenv-stack` starts a server and provides such a variable.

```yaml
engines:
  - alias: notes-server
    type: testenv
    testenv:
      - engine: forge://testenv-stack
        spec:
          services:
            - name: notes
              binary: ./build/bin/notes
              args:
                - serve
                - "--rest-addr=127.0.0.1:@port.http@"
              addrEnv: NOTES_ADDR
              ports:
                - http
              ready:
                kind: http
                port: http
                path: /healthz
                status: 200

test:
  - name: stories
    testenv: alias://notes-server
    runner: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/e2e-test-runner
    spec:
      cases: e2e/cases.yaml
      binary: ./build/bin/notes
      targets:
        NOTES_ADDR_HTTP:
          document: api/notes.v1.yaml
          tls: none
      stepLimit:
        default: 10s
      expect:
        default:
          exit: 0
          stdout: ""
          stderr: ""
          mode: "644"
```

`document` is the API document of the server. The runner refuses an unknown
operation, an unknown field and a status that the document does not declare,
each one with its line and the allowed names. The document is one file, so the
runner also refuses a `$ref` to another file. `tls: none` means without
encryption, and the runner knows no other value yet.

### Marks and values

A mark stands in `expect` where nobody knows the exact value before the run.

| Mark | Accepts |
|---|---|
| `<uuid>` | a uuid |
| `<number>` | a number |
| `<any>` | any value except null, or the rest of a line |

A mark can name its value. `<uuid:note>` accepts a uuid and remembers the uuid as
`note`. A later step reads the value with `{note}`. The braces also read a
variable of the test environment, such as `{NOTES_ADDR_HTTP}`, and a directory of
the case, such as `{homeDir}`. The runner refuses a name that nobody provides, a
value that a later step returns, and a name that two places provide. The names
from the test environment are checked before the first step.

A quoted value is a text. `size: 5` therefore accepts the number 5, and
`size: "5"` accepts only the text 5. A value such as `count: "{count}"` keeps the
type that the server gave.

### Failure and cleanup

The first step that fails ends the story, because later steps need its result.
The report names the step, its line and every difference.

```
FAILED  a_note_lives_and_ends
  step 2 at line 11: call getNote at NOTES_ADDR_HTTP
    line 17: body.text is "bread", the case expects "milk"
  the steps 3 to 5 did not run
```

`cleanup` is a second list of steps. The runner plays these steps after the last
step and also after a failure. A failed step still returns each value that its
answer held, so the cleanup deletes what the failed step created. A cleanup step
that needs a value which no step returned does not run. A cleanup step that fails
makes the case red, and the next cleanup steps still run.

```yaml
a_note_is_too_long:
  steps:
    - call: createNote
      input:
        text: bread
      expect:
        status: 201
        body:
          id: <uuid:note>
  cleanup:
    - call: deleteNote
      input:
        id: "{note}"
      expect:
        status: 204
```

### Secrets

The API document marks a field or a parameter with `x-secret: true`. The runner
remembers the value of each marked field, in a request and in an answer, and
writes "a hidden value" in its place everywhere in the report. The report
therefore also hides the value in the output of a program and in an address.

A mark hides every value below the marked field. The name of a marked field
stays secret in the whole document, so a field with the same name is hidden in an
answer that the document does not declare. When a document has a mark, the runner
reports only the size of an answer that is no JSON. The runner also hides the
part of a secret that a mark such as `Bearer <any:token>` returns.

The runner does not know which values of the test environment are secrets. Do not
print such a value in a step.

### Coverage

Nobody writes one case for each operation. `forge-lint` counts every declared
answer of every operation over all stories together, and names each answer that no
step proves.

## Sandbox

Each case runs in its own sandbox of `bubblewrap`, a program that starts
another program with a limited view of the machine. The runner builds the
sandbox, so the stage holds no shell script. The runner checks the sandbox
from the inside and plays no case when one door is open.

| Part of the machine | Inside of the sandbox |
|---|---|
| home directories | empty and closed for writing |
| network | absent. A step of a story reaches the addresses on `127.0.0.1` that the step gives to its program with braces, and no other address |
| Windows programs and drives | absent |
| `/tmp` | an empty directory that belongs to the case |
| every other directory | open for reading, closed for writing |
| processes | only the processes of the case |

The program sees only `PATH`, one variable for each parameter with
`format: directory` or `format: program`, and marked values for `USER` and
`LOGNAME` when the tool does not declare them.

A case with `after` plays the earlier cases first, in the same sandbox. All steps
of a story share one sandbox too, so a later `run` finds the files of an earlier
one. The runner sends each `call` itself, from outside of the sandbox. The stage
fails when `bwrap` is missing.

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

For a story, the output shows each `call` as a command of `curl`. A value that
only the run knows stands there as a variable of the shell, such as `$note`. Set
these variables before you use the commands.

## Result

The report names each failed case with every difference.

```
FAILED  write_creates_the_memo_and_the_list
  the mode of memoDir/today.txt is 666, the case expects 600
14 cases, 1 failed
```
