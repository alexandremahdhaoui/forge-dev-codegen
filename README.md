# forge-dev-codegen

The first party forge-dev generator engines: one engine per third party
library, each filling one kind and language cell of the forge-dev model
behind the same `generate` contract.

A cell names an engine and gets its generated skeleton from the library
that engine wraps:

```yaml
name: my-tool
kind: cli
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/cli-go-cobra
```

Swap the URI and the skeleton changes library; the author contract and
the behavior contract do not. Every engine here is gated by the same
vectors, so a swap cannot change what a program does.

This repo is a collection, not a gate. The contract is one MCP tool -
`generate`, the normalized forge-dev model in, files out - and any engine
at any `forge://` URI implements it. A generator that finds mistakes in the
documents answers `refusals` instead of files. Each refusal names the document,
the path of keys and the message. A custom engine in your own repo
plugs in exactly the way these do; see `docs/model.md` in forge's
`cmd/forge-dev` for the contract.

## Engines

A library-backed engine is named `<kind>-<language>-<library>`: the cell
it fills, then the library that fills it.

| Engine | Cell | Library |
|---|---|---|
| cli-go | cli x go | the standard library, and the MCP Go SDK for the tools of agents |
| cli-go-cobra | cli x go | github.com/spf13/cobra |
| cli-rust-clap | cli x rust | clap, thiserror, and serde_json for the tools of agents |
| cli-python-typer | cli x python | typer |
| cli-typescript-commander | cli x typescript | commander |
| rest-rust-axum | rest-api x rust | axum |
| rest-python-fastapi | rest-api x python | fastapi |
| rest-typescript-fastify | rest-api x typescript | fastify |
| hexagonal-go | hexagonal x go | the standard library, golang.org/x/sys for files, modernc.org/sqlite for a store |
| hexagonal-rust | hexagonal x rust | thiserror, mockall, rusqlite for a store |
| rest-go | rest x go | the standard library |
| rest-rust | rest x rust | axum for a driver, reqwest for a client |
| grpc-rust-tonic | grpc x rust | tonic, prost, protox |
| udp-rust | udp x rust | prost, tokio |
| tui-rust | tui x rust | ratatui, tokio, and the cell of cli-rust-clap for a screen that changes something |
| lsp-rust | lsp x rust | rust-lsp-common |
| vectors-rust | vectors x rust | mockall, tower |
| reconciler-go | reconciler x go | the standard library, or controller-runtime with Kubernetes |

`cmd/demo-cli-go-cobra` consumes cli-go-cobra and pins its behavior
against the built binary. The demos of the other cells live in one consumer
repository for each language, and a conformance stage holds all four
libraries to one behavior.

`demo/memo` consumes cli-rust-clap, rest-rust, hexagonal-rust and
vectors-rust. The stage `demo-memo-e2e` runs its end to end cases inside
bubblewrap, so this stage needs the program `bwrap`.

`demo/desk` consumes cli-go and hexagonal-go. A person and an agent call the
same commands of this Go program.

`demo/tui-rust` consumes tui-rust, cli-rust-clap and hexagonal-rust. The command
`setup` of this demo opens a screen in a terminal and saves a board after a
question. The stage `demo-tui-rust` runs the program inside a terminal of the
program `script` of util-linux.

`demo/parking` and `demo/website` consume reconciler-go. `demo/parking` runs
without Kubernetes. `demo/website` is an operator, and hexagonal-go writes its
main and its driver. The stage `demo-website` starts the API server and the etcd
of Kubernetes on this machine and runs the operator against this API server. The
test downloads the archive with both programs
once into `~/.cache/envtest`, checks its SHA-512 digest on every run and deletes
the unpacked programs at the end. The test needs a machine with linux/amd64 and
the program `tar`, and it refuses another machine by name.

`demo/lsp-rust` consumes lsp-rust, cli-rust-clap, hexagonal-rust and
vectors-rust. The stage `demo-lsp-rust-e2e` runs the language server of the demo
inside bubblewrap. `demo/menu.nvim` holds the generated plugin of the demo, and
the stage `demo-menu-nvim` runs the plugin in a real Neovim.

The stage `unit` kills a Go server and a Rust server many times and checks that a
collector receives every event. The long form of this test also kills the real collector
`otelcol-contrib`, which runs with the settings of `collector-gen`. Run the long form
before a release that changes the sender of the events or `collector-gen`:

```sh
go test ./internal/restgo -run 'TestGoAndRustAnswerEveryRequestInTheSameWay/outbox/many' -v -timeout 60m -events=3000 -collector
```

A concern engine is named `<concern>-gen`: it fills its own custom kind
in any of the four languages, from one shared renderer
(`internal/concerns`), so two cells naming one concern cannot drift.

| Engine | Kind it fills | Answers |
|---|---|---|
| logging-gen | `kind: logging` | the logging module |
| telemetry-gen | `kind: telemetry` | the metrics and tracing module |
| resilience-gen | `kind: resilience` | the resilience module |
| containerfile-gen | `kind: delivery` | one `zz_generated.Containerfile` per layout binary |
| configgen-gen | the `configGenerator` of any kind | the config loader of one binary, from the Spec schema of its OpenAPI document |
| collector-gen | `kind: collector` | the settings of the OpenTelemetry collector, which keeps each event in files |
| testenv-sqlite | testenv subengine | one sqlite file for each named domain of controllers.yaml, seeded from vectors, exports STORAGE_<UPPER>_PATH |
| e2e-test-runner | test runner | plays the cases of `e2e/cases.yaml` with the finished program of a command line tool, each case in its own bubblewrap sandbox. A case can be a story of calls to a running server |
| no-comment-lint | test runner | fails on any comment in go, rust, python or typescript. license headers and generated files exempt |
| goldenpath-lint | test runner | fails when a file of a Go or Rust repo stands in the wrong place, one driver uses another driver, a function in src/util reaches outside, or a crate opens a way around layer-check |
| layer-check | test runner | fails when one layer of a Rust crate uses a layer that it must not know, or when a driver or a hand written adapter file does the work of a port kind |
| skill-lint | test runner | fails when a skill names a directory, an engine, a port kind or a key that the code does not have |
| forge-lint | test runner | fails on go:// URIs, an unknown engine scheme, a missing artifactStorePath, missing hack scripts, a unit stage with no runner, go-build on a Rust repo, a crate with layers and no stage that runs layer-check or goldenpath-lint, a part of a command line tool without an end to end case, a mistake in the block reconcilers of a Go program, or a Go program with reconcilers and no stage that finds a forgotten state |
| windows-allow | test runner | a dev machine tool, clears a locally built Windows exe past Smart App Control by restamping a copy so its hash changes until the machine allows a build |

A module directory in a consuming repo is the engine cell: it holds a
forge-dev.yaml naming the concern engine and receives the emitted files
in place.

Every generator refuses the characters U+202A to U+202E and U+2066 to U+2069.
These characters change the direction of the text and can hide code from a
reader. Text in Arabic and in Hebrew stays valid. The message names the place,
for example
`openapiSpec.components.schemas.Spec.properties.addr.description holds U+202E`.

Every generator reads a spec with the rules of YAML 1.2, through the package
`internal/yaml12`. A key is always a text, so a property can have the name `y`.
The words `y`, `n`, `yes`, `no`, `on` and `off` without quotes are texts, and
`012` is the number 12. YAML 1.1 reads the words as booleans and `012` as the
number 10.

## Port kinds

A port is a trait through which a controller reaches the outside. A port
kind is the ready definition of such a port. `internal/portkinds` holds
one directory per kind, and every engine that reads `controllers.yaml`
reads that one table. A new kind is a new directory and needs no change in
any engine.

Every port entry has the same outer form. `name` is the name of the
trait. `kind` says what the port does. `adapters` lists the adapters to
emit. `spec` holds the settings that only this kind understands, and a
setting of one adapter sits below the name of that adapter.

```yaml
kind: verifyToken
name: GoogleVerifier
adapters:
  - jwks
  - secret
spec:
  subject: GoogleIdentity
  jwks:
    url: https://www.googleapis.com/oauth2/v3/certs
    issuers:
      - https://accounts.google.com
```

`kind.yaml` declares these settings below `spec` too. A kind or an
adapter without settings has no `spec`.

| File | Holds |
|---|---|
| `kind.yaml` | the settings, methods and adapters of the kind, and the config keys of each adapter |
| `cases.yaml` | calls and answers. A call names `answers`, `refuses` or `random`. `random` holds a pattern in which `#` stands for one hex digit, and no two calls may answer the same text. The unit stage runs each case against the generated adapter |
| `<language>/language.yaml` | the crates each adapter needs, and under `owns` the functions that only this kind may call |
| `<language>/body.rs` | the body of each adapter |

A `body.rs` and a file in `runtime/rust` carry no license header, because the
generator copies the text into every program and the header would name the wrong
owner there. The file `LICENSE` covers these templates.

### Concrete functions

The kind `runConcreteFunctions` has no directory in `internal/portkinds`,
because a person writes its functions. `internal/controllers` reads the
declaration, which names no language. `hexagonal-rust` writes the Rust code
around the functions, and its usage page shows an example.

### Tools of another program

The kind `callTool` calls the tools of a program that speaks MCP, the Model
Context Protocol. A port names its own tools, so `internal/controllers` reads
the declaration, and `hexagonal-rust` and `hexagonal-go` write the port and the
adapter. The code that starts the program and talks to it stands in
`internal/portkinds/runtime/rust/adapter_tool_calls.rs` for Rust and in
`internal/hexgo/templates/tool_calls.go.tmpl` for Go. The tests of both languages
play the same mistakes of a program, so change both files together.

### Calls at the same time

The kind `callInParallel` calls a method of another controller once for each entry of
a list. The kind has no directory in `internal/portkinds`, because its adapter needs a
controller, and main builds this controller before the adapter. `internal/controllers`
reads the declaration and refuses the mistakes. `hexagonal-rust` and `hexagonal-go`
write the port and the adapter. The test program `internal/hexgo/testdata/inn` exists in
both languages, and `parallel_cargo_test.go` gives both the same cases.

### Kinds of a command

A kind with the key `function` works on files and programs of the machine.
A controller lists the kind below `ports` in `controllers.yaml`. The kind
becomes one function, and `function` holds the pattern of its name. Each
value below `spec` names a setting of `controllers.yaml`. Only a command
can call a method with a function that changes something.

```yaml
kind: writeManagedFile
undo: restore
function: write_managed_file_in_{directory}
shows:
  - create managed {directory}/
  - change managed {directory}/
spec:
  directory:
    type: directory
takes:
  - name: path
    type: string
  - name: mode
    type: mode
  - name: content
    type: bytes
  - name: owner
    type: string
```

`shows` holds the words that open the line of this change in the list of a
command. The coverage linter looks for a line of the expected output that
starts with these words. Each kind has its own words, and the generator
refuses two ports of one command whose lines start with the same words.
`undo` says how a change goes back. A kind without `undo` only reads.

| `undo` | Meaning | Order in a run |
|---|---|---|
| `keep` | the change stays when a later change fails | first |
| `restore` | the old state comes back when a later change fails | second |
| `impossible` | nothing brings the old state back | last |

| Kind | `undo` | What the function does |
|---|---|---|
| `readDirectoryNames` | none | answers the names of the directories directly below a directory, and of the symlinks to a directory |
| `readFile` | none | reads one file below a directory |
| `readFiles` | none | reads every file below a directory with its path and mode, and refuses when one file is not readable |
| `readReadableFiles` | none | reads the same files, and answers each file and each directory that is not readable in a second list with its path and the reason |
| `readTypedDocuments` | none | reads every YAML file below a directory, checks each file against a schema and returns structs |
| `readProgramOutput` | none | starts a program and answers its exit code and both outputs |
| `editFile` | none | opens one file below a directory in the editor of the user, waits for the end of the editor and returns the new text |
| `writeFile` | `restore` | writes one file below a directory |
| `writeManagedFile` | `restore` | writes one file, and refuses a file that somebody else wrote or edited. An edited file with a mode that allows its owner to write stays as long as the wanted content is the same. The record keeps the `owner` of the file, for example the list that contains the file |
| `removeFile` | `restore` | removes one file that the command read before, and refuses when the file changed after the read |
| `removeManagedFile` | `restore` | removes one file that the tool wrote for the `owner` in the request |
| `removeOtherManagedFiles` | `restore` | removes every file that the tool wrote below a directory, except the files of the list `keep`. The files of an owner stay as they are after a call of `leave_files_of`. The command stops without `--force` when a file belongs to an owner that nobody named |
| `readCronTable` | none | reads the cron table of the user |
| `writeCronTable` | `restore` | replaces the cron table of the user |
| `gitReadBranch` | none | answers the name of the checked out branch, for example `main` |
| `gitReadSkippedFiles` | none | answers the paths of the files that `git add --all` leaves out of a commit, and answers nothing when the path is no repository. A repository inside of the repository, a worktree and a submodule are one path each |
| `gitFetch` | none | fetches one branch from an address, and can refuse a commit without an allowed signature |
| `gitVerifyCommit` | none | checks the signature of the checked out commit without a network. The answer is `NoCommit`, `NotSigned` with the refused commit, `SignersInRepository` for a list of keys inside of a repository, or `Signed` with the hash, the date and the key of the checked out commit |
| `gitBuildCommit` | none | builds a commit and moves no branch |
| `gitBuildMerge` | none | merges two commits into a new one and moves no branch |
| `gitClone` | `keep` | clones a repository once |
| `gitMoveBranch` | `restore` | moves the branch, the index and the working files to a commit |
| `gitPush` | `impossible` | pushes one commit to a branch at an address |
| `runProgram` | `impossible` | starts a program |

`readProgramOutput` starts the program at once, and no list shows this
start. Use this kind only for a program that changes nothing, such as
`bash -n`. An exit code above 0 is an answer and no error. The program gets
no input. The port stops the program after 10 seconds or after 10000000
bytes of one output, and answers an error. A child that the program moved
to another process group, for example with `setsid`, keeps running.

`editFile` starts the editor from the variable `VISUAL`, then `EDITOR`, then `vi`,
in the same way as git. The key `program` is a shell such as `sh`, because these
variables can contain arguments, for example `code --wait`. The editor needs the
terminal of the user. An agent has no terminal, so the generator refuses
`enabled: true` below the key `mcp` of such a command. The user can also open a managed
file with `editFile`, and the next run then treats this file as edited by the user.

A kind has code for a language when its directory in `internal/portkinds`
holds a directory with the name of the language, `rust` or `go`.

A controller fills a list of changes. The generated run checks the whole
list, shows it and performs it. The run writes a log to the state
directory of the tool before the first change. When a kill, an error or a
full disk stops a run, the next start reads the log and brings the old
state back or finishes the run. A file that a person edited in the
meantime stays, and the report names it. The state directory also holds
`written.json`, the list of all managed files with their checksums.

A run that removes the last managed file removes `written.json` in the
same run. A stopped run therefore never leaves an installed file without
its entry in the list. After the run, the tool also removes the state
directory. The directory stays when it contains a file of the user. The
command to uninstall a tool calls `removeOtherManagedFiles` with an empty
list `keep`, and `removeFile` for each other file of the tool.

Close open editors before a run, because a write through an old file
handle can be lost after the last check. A file handle is old when a
program opened the file before the run replaced it.

A run cannot install a program and start it in the same run, because the
check refuses a program that does not exist yet.

`writeFile`, `removeFile` and `writeCronTable` take the argument `known`, the content
that the controller read before its decision. The run compares `known`
with the current content and refuses a difference. A new file has no
known content, and the run refuses when a file appeared since the read.

Each directory must be an absolute path. A read in a missing directory
finds no file. A write or a clone creates the missing directory, and the
list names it first. A program is an absolute path or
a name that the run finds in `PATH`. The check refuses a missing program,
an unknown commit and a commit that git refuses, before the first file
changes. Only the push itself finds an address that does not answer.

Each kind of git takes the argument `path`, the path of the repository below
the setting `directory`. One command can work on many repositories, because
the controller passes another `path` with each call. `gitFetch` and `gitPush`
take the argument `address`, for example `git@example.org:me/setup.git`, and
use no remote of the repository. An address with a password or a token is
refused, because messages show the address. An address with `http` or `https`
holds no `@`, no `?` and no `#`, so write `%40` for an `@` in a path. The generated
function `has_a_user_or_a_password` in Rust and `HasAUserOrAPassword` in Go
gives a controller the same rule. An error shows an address with `http` or `https`
without its path, because a path can hold a token. `without_a_secret_path` in Rust
and `WithoutASecretPath` in Go shorten an address in the same way. An address is a URL or
a path that contains a `/`, and the name of a remote is refused. The settings `insteadOf`
and `pushInsteadOf` of git replace addresses. The list of changes shows the address that
git really uses. A real address with `http` or `https` loses its path in every list.
`gitFetch` and `gitPush` stop when git fetches from one address and pushes to another one,
because the commits of one server say nothing about the other server. An error of
`gitClone` shows a replaced address exactly as git prints it.

A run can install new settings of git before its push. The push compares the real address
with the address in the list. When both differ, the push sends nothing, the error names both
addresses, and the user starts the command again. The commits and the installed files stay.
The push compares only the settings of git. A run can also install `~/.ssh/config`, and a
new `HostName` in this file leads the same address to another server without an error.
The tool stores the last known commit for each real address. After a new `insteadOf` the
tool knows no commit of the new address, so the first `gitFetch` finds a lost commit only
when a remote of the repository leads to the same address. The remote name `TOOL:address`
belongs to the tool, and a repository with a remote of this name is refused.

`gitFetch` gives one of five answers:

| Answer | Meaning |
|---|---|
| `Fetched` with the commit | the branch exists at the address |
| `Empty` | the address answers and has no such branch |
| `NotSigned` with the refused commit | the rule for signatures below refuses the checked out commit or the newest commit of the server. `commit`, `date`, `key` and `reason` describe the first commit without an accepted signature, and `count` is the number of these commits |
| `Rewritten` with `server_commit` and `own_commits` | the server lost a commit of the checked out branch. `server_commit` is the newest commit of the server, and is empty when the server has no such branch any more. This answer comes before the check of signatures, so install nothing after it. `own_commits` counts the commits of the checked out branch that this computer never saw on the server |
| `Unreachable` with the reason | the address does not answer or refuses the login |

`rewritten` means that the checked out branch holds a commit which this computer
once saw on this address, and the branch on the server no longer holds this
commit. The answer changes when the checked out branch takes the new history of
the server. A branch that is gone on the server comes back when a person pushes
the branch by hand. `gitFetch` compares the server with the
state of the last `gitFetch` or `gitPush`. When the server has the branch,
`gitFetch` also compares the server with `refs/remotes` of each remote that
leads to the same real address. A new address for a remote, set with `git remote set-url`,
can give `rewritten` when the new server lacks the last commits of the old one,
and a push by hand brings the new server up to date.

`gitFetch` does not notice a removed commit when git forgot the old state of the
server before the next `gitFetch`, for example after a `git fetch` by hand or
after a clone from a server that lost the whole branch. `gitFetch` also does not
notice a removed commit that comes back by hand from another branch, from a copy
or from a remote with another spelling of the address.

A fetch that breaks in the middle of the transfer is an error and none of the
five answers, because git also ends so after a mistake on this computer.

`gitFetch` and `gitVerifyCommit` check signatures with one rule. `allowed_signers`
is the path of a file that lists the allowed SSH keys, in the format that `man ssh-keygen`
describes below ALLOWED SIGNERS. A relative path starts in the directory of the key
`signersDirectory` below `spec`, for example the home directory, and never in the repository.
The list of keys must not stand inside the repository that it protects, also not through a
symbolic link, because a commit of another person could then add a key to the list. Both
functions refuse a list whose real path lies in the checked repository or in another
repository of `directory`. `gitFetch` answers with an error, and `gitVerifyCommit` answers
`SignersInRepository` with the real path of this repository and with the first link that
leads into it. The functions do not notice a list in a repository outside of `directory`.

A commit is trusted when an SSH key of this file signed the commit and when the rule trusts
each parent of the commit too. A signature of any other format does not count.

A trust commit is the one exception. A trust commit has a signature of an allowed key, one
parent, no change and the message `Trust HASH`, where `HASH` is the complete hash of the
parent. The rule then trusts everything below the trust commit. Use a trust commit for an
old history without signatures, or for a commit of another person that you have read:

```sh
git log --patch --text -m HASH --not TRUSTED
git commit --allow-empty --only -S -m "Trust HASH"
```

`HASH` is the field `checked_commit` of the answer `NotSigned`, and `TRUSTED` are the commits
in `trusted_commits`. Leave `--not TRUSTED` out when the list is empty. Write the hash and
never `$(git rev-parse HEAD)`, because a pull in the meantime changes this commit. The trust
commit must stand directly on `HASH`, so run `git merge HASH` first when `is_checked_out` is
false. A trust commit that `git pull --rebase` moved to another parent trusts nothing.

`gitFetch` with `allowed_signers` always checks the checked out commit, also when the address
does not answer. `gitFetch` also checks the newest commit of the server when the checked out
branch does not contain this commit. `gitVerifyCommit` checks the checked out commit without
a network. Call one of them before `gitBuildCommit` and `gitBuildMerge` with `sign: true`,
because a new signed commit must stand on a trusted one.

A signature covers a commit and not the files in the working directory. A `git pull` that stops
with a conflict places the files of the other commit there, and the checked out commit is still
the old one. So `gitVerifyCommit`, `gitFetch` with `allowed_signers`, `gitBuildCommit` and
`gitMoveBranch` refuse a repository with an unfinished `git merge`, `git rebase`,
`git cherry-pick`, `git revert` or `git am`, and also a repository with an open conflict. The
functions also refuse `git merge --squash`, `git pull --squash` and `git cherry-pick --no-commit`
until the next commit or `git reset --merge`, also when the directory has no change. Own edits,
staged files and new files are accepted. Save your own edits before you cancel an unfinished
command of git. Each `--abort` and `git reset --merge` delete a staged edit, and
`git rebase --abort` also deletes an edit that is not staged.

The first check of a long history takes time, for example 5 seconds for 200 commits on
one processor core. The tool writes a message to stderr after 3 seconds. The file
`TOOL-good-signatures` in the directory `.git` remembers each commit with a good signature,
so the next run checks only new commits. The rule still reads the complete history in each
run. The file counts only for the same allowed keys, the same `gpg` settings of git and the
same revocation file. A missing or damaged file only means a complete check. A push can
never write into the directory `.git`, and a person who can write there can already run
programs through hooks. So get a repository only with `git clone`, and never as a
copied directory.

To remove a key, delete its line in the file. All commits of this key then need a trust
commit above them. A key in the revocation file `gpg.ssh.revocationFile` of git is
refused too.

A signature proves who signed a commit. It does not prove that the commit is the newest one
or that the commit belongs to this repository. The rule does not notice these cases:

- A server shows an old signed commit to a new clone.
- A person with write access makes a signed side branch the new `main`.
- A person pushes a signed commit of another repository.
- An expired key signs a commit with an old date. Delete the line of a key that you no longer use.
- `git rebase` with automatic signatures signs a commit of another person again with your key.
- A person takes files of another commit into the working directory, and git keeps no mark of it.
  Examples are `git merge --quit`, `git checkout COMMIT -- FILE`, `git restore --source` and `git apply`.
  More examples are `git reset` during a merge or after `git cherry-pick --no-commit`, and
  `git cherry-pick --quit` after a conflict. After `git merge --squash`, `git switch --create NAME`
  removes the mark, and so does `git commit FILE` with only an own file. After
  `git merge --no-commit`, `git stash` removes the mark, and `git stash pop` brings the files back.

The list of changes names the work of git with these lines:

```text
commit private/scripts/morning
commit new file private/scripts/evening
commit removed file private/scripts/night
merge 3 commits into private, branch main
push 2 commits of private, branch main to git@example.org:me/setup.git
```

`gitPush` takes the complete hash of a commit and no name such as `HEAD`,
because a name can lead to another commit during the run. Call `gitFetch` before
each push. A push arrives only when the branch at the address still has the
commit that the last `gitFetch` or `gitPush` saw, and only a commit that contains
this commit is accepted. Git writes `stale info` when the branch has changed in
the meantime. A push shows the number of commits since the last fetch or push of
the same address and branch. A push without a new commit shows no line and does
not start. A push sends only the commit and its history. The settings
`push.followTags` and `push.recurseSubmodules` of the user have no effect, so no tag
and no commit of a submodule leaves the machine. The setting `push.pushOption` has no
effect either, because its texts can contain a secret. The setting `push.gpgSign` still
works, because the user wants the signature and it contains no free text. The hook
`pre-push` of the user still runs, and the tool does not search what the hook sends.

One clone moves its branch only once in a run. Two paths that lead to one clone
are refused, for example a directory and a symbolic link to this directory.

A controller can call `fail_after` in Rust or `FailAfter` in Go with a text.
The command performs every change first and then ends with the exit code 1 and
this text. For example, a command installs its files and then reports that an
address did not answer. A preview ends in the same way after its list. When the
method ends with an error, the command prints only this error.

The command stops before every change when somebody edited a file that the tool
wrote. The error names a command such as `mv -n FILE FILE.backup`, which moves the
file and never replaces another file. A controller can call `changes.force` in Rust
or `changes.Force` in Go with the value of the parameter `force`. The error then
also names `--force`.

`--force` decides two things. The command overwrites or removes an edited file, and
the list of changes shows `change edited managed FILE` or `remove edited managed FILE`
with each changed line. The command leaves a file that the run may not touch as it is,
performs every other change and ends with the exit code 1.

The tool never replaces a file that it did not write, also with `--force`.

A run may not touch the files of some owners, for example of a repository that nobody
could read. A controller calls `changes.leave_files_of(owner, hint)` in Rust or
`changes.LeaveFilesOf(owner, hint)` in Go for each of these owners. The hint is a
sentence that tells the user how to change such a file. The command stops before every
change when another change of the same run would change one of these files or its owner.
With `--force` the file keeps its content, its mode and its owner in the record, and the
list shows this line:

```text
error: FILE stays as it is, because it belongs to OWNER. HINT
```

`gitClone` and `gitMoveBranch` stop also with `--force`, because a repository without
one of its files looks like an edit of the user.

The same rule protects an installed file whose present owner nobody named. A run names
an owner in the list `owners` of `removeOtherManagedFiles`, or in the key `owner` of
`writeManagedFile` and `removeManagedFile` for this one file. `writeFile`, `gitClone`
and `gitMoveBranch` name no owner. The command stops and names the files that the user
can delete. For a file of `gitMoveBranch` the error tells the user to add the owner again
or to remove the file from the repository with a commit. When the branch at the address
still changes this file, the next merge has a conflict, and the user solves it with git.
With `--force` the file stays, and the line of the list names the unknown owner. An owner
in `leave_files_of` and in `owners` is a mistake of the program, and the command always
stops. An owner without a name is refused too.

The list of the installed files contains each file once, with the real path of its
directory. A file that a run reaches through a symlink to the directory, or through a
directory above, is the same file. The command refuses a list that names one file twice.

A user can replace an installed directory by a symlink to another directory. The next run
says once that the directory leads to another directory, and treats each installed file
below it as edited by the user. An installed file below a symlink inside this directory
stops the command. With `--force` only this file stays, and the line names its owner.
An installed file on a disk that is not mounted counts as a missing file, so the tool can
forget its owner and later treats the file as a file that somebody else wrote.

A new file from git follows the umask of the user, and an existing file
keeps its permission bits. A stopped run can leave a file with a hidden
name such as `.file.TOOL-1798069249955111041`. `gitBuildCommit` leaves
this file out of the commit, and the list of `gitMoveBranch` names it. A
file that the parent commit already holds always stays in the commit.

`gitBuildCommit` with the working directory commits exactly what `git add --all`
and `git commit` would commit from the index of the user. The index is the list of
files that git prepares for the next commit. A file that git ignores enters the
commit after `git add --force`, and leaves the commit after `git rm --cached`.
The index of the user changes only when `gitMoveBranch` moves the branch.

`gitBuildCommit` and `gitMoveBranch` refuse a repository with an open merge,
rebase, cherry-pick, revert or `git am`, or with an unsolved conflict. `gitBuildCommit`
also refuses a changed file that still contains the marks `<<<<<<<`,
`=======` and `>>>>>>>` at the start of its lines. To commit such a file on
purpose, commit the file with git.

A run tries each `gitPush`, also after another push failed, and reports each
error. A failed `runProgram` stops the run. A `runProgram` after a failed push
does not start and stops the run too. The message lists each change that did
not start.

A run needs a Linux file system that can exchange two files in one step.
Any other file system is refused by name, and every change goes back.

`language.yaml` of such a kind holds two more keys. `helpers` names the
shared modules that the body uses. `states` names the Rust structs that
describe a state outside of files, such as a branch.

## Layers of a Rust crate

A Rust service is one crate with one directory for each layer. The
direction of the ports is strict. The guide
[docs/upgrade-to-controllers-yaml.md](docs/upgrade-to-controllers-yaml.md)
moves a program of the old layout to these directories.

- Adapter ports go into controllers. An adapter port is a trait that an
  adapter implements, such as `AccountStore`.
- Controller ports go into drivers. A controller port is the trait of a
  controller, such as `AccountController`.
- Everyone except util can use the types.
- Everyone can use `src/util`, which holds pure functions for several
  places. `src/util` uses no other layer.
- A driver never sees an adapter port, and a controller never sees a
  driver. No exception exists.
- A driver uses no other driver, and an adapter uses no other adapter.

`internal/goldenpath/layout.go` holds the one list of directories and spec
files. The usage page of `goldenpath-lint` shows the complete table.

Three checks keep the layers apart.

- The engine `goldenpath-lint` refuses a file in a wrong place and an
  adapter that no generator wrote. The message names the right place.
- The engine `layer-check` compiles five parts of the crate, with and without
  the test code. In each part a layer sees only the layers that it may use.
  One more run refuses a driver that does the work of a port kind.
- clippy refuses every function of input or output in a controller, a port,
  a type or a function of `src/util`. `hexagonal-rust` writes the list of these functions into
  `zz_generated_clippy.toml`, and `clippy.toml` is a symbolic link to this
  file. The list joins the key `owns` of every port kind with
  `internal/clippylist/base.yaml`, which holds the functions that no port
  kind owns yet.

`cmd/rust-check` prints the messages of all three checks as JSON. rust-analyzer
starts this command after each save and shows the errors in the editor.

## Build and test

```sh
forge build
forge test-all
```
