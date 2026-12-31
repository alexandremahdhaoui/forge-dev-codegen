# hexagonal-go

`hexagonal-go` writes everything around the decisions of one Go program. A
person writes the methods of the controllers and one file for each function of
an adapter.

The generator reads `controllers.yaml`, `wiring.yaml` and the manifest of each
cell in `layout.cells`. The manifest is the file `zz_generated_cell.yaml`. `cli-go`
writes the manifest of the commands, and `rest-go` writes the manifest of a
server.

## Cell

The cell is the root of the program, the directory of `go.mod`.

```yaml
name: desk
kind: hexagonal
version: 0.1.0
description: Keep notes in files
language: go
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/hexagonal-go
configGenerator:
  engine: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/configgen-gen
  outputDir: cmd/desk
wiring:
  specPath: ./wiring.yaml
generate:
  packageName: main
layout:
  cells:
    - driver/clidriver
```

`outputDir` is the directory of main, `cmd/` with the name of the binary.

`forge://go-build` writes the version of the release into the variable `version` of main.
`--version`, the list of tools for agents and the log lines of a server show this value.
A program that `go build` builds without this value shows the key `version` above.

| Path | Holds | Written by |
|---|---|---|
| `controllers.yaml` | settings, types, ports, controllers and errors | a person |
| `wiring.yaml` | the name of the binary, the default storage of a domain and the default adapter of a port | a person |
| `internal/controller/NAMEcontroller/*.go` | the methods of the controller | a person |
| `internal/adapter/PORTadapter/*.go` | one file for each function of an adapter | a person |
| `internal/types/BINARYtypes` | the types and the errors | hexagonal-go |
| `internal/types/runtypes` | the requests of the port kinds | hexagonal-go |
| `internal/adapter/runadapter` | the adapters of the port kinds | hexagonal-go |
| `internal/controller/changescontroller` | the list of changes | hexagonal-go |
| `internal/util/texts` | functions that make a text safe to print | hexagonal-go |
| `internal/util/requestids` | the request id and the trace id of a request to a server | hexagonal-go |
| `internal/util/logs` | functions that write a log line | hexagonal-go |
| `internal/adapter/observabilityadapter` | the port `Observability` and its two adapters | hexagonal-go |
| `internal/controller/observabilitycontroller` | the metrics and the span of each request | hexagonal-go |
| `internal/driver/clidriver` | the commands | cli-go |
| `internal/driver/NAMEdriver` | the server `NAME` | rest-go |
| `internal/types/formattingtypes` | the answer of a command with `formatting` as data without a type | hexagonal-go |
| `internal/adapter/formatteradapter` | one adapter for each format, such as `json` | hexagonal-go |
| `internal/controller/formattingcontroller` | the choice of the format | hexagonal-go |
| `internal/driver/healthdriver` | the health checks of a program with a server | hexagonal-go |
| `cmd/BINARY/zz_generated.main.go` | main | hexagonal-go |
| `cmd/BINARY/zz_generated.config.go` | one config loader for each command | configgen-gen |

### A handwritten main

An old program can move to the generated commands one after the other. The key
`main` in `wiring.yaml` keeps the main of a person during the move:

```yaml
binary: desk
main: handwritten
```

The generator then writes no function `main`. The main of the person stands in
`cmd/desk/main.go` and hands the words of a command to the generated function
`runCommands`, which returns the exit code:

```go
func main() {
	if len(os.Args) > 1 && os.Args[1] == "old" {
		runTheOldCommand()

		return
	}

	os.Exit(runCommands(os.Args[1:]))
}
```

Your `main.go` must not declare the variable `version`, because the generated file
already declares it. Your code can read the version of the build from this variable.

Remove the key and `main.go` after the last command has moved. A program without
commands and a program in Rust cannot use the key.

## Controller

```yaml
types:
  Greeting:
    host: string
    name: string
  Guest:
    name: string
controllers:
  Greeting:
    ports:
      - kind: runConcreteFunctions
        name: Machine
        adapters:
          - system
        spec:
          methods:
            - name: hostName
              answers: string
    methods:
      greet:
        input: Guest
        answer: Greeting
```

The package `greetingcontroller` gets the interface `Controller`, the struct
`controller`, the struct `Ports` and the function `New`. A person writes the
method in a file of any name. The method gets the ports as its second argument:

```go
func (c *controller) Greet(ctx context.Context, ports Ports, input hellotypes.Guest) (hellotypes.Greeting, error) {
	host, err := ports.Machine.HostName(ctx)
	if err != nil {
		return hellotypes.Greeting{}, fmt.Errorf("naming the machine: %w", err)
	}

	return hellotypes.Greeting{Host: host, Name: input.Name}, nil
}
```

A missing method does not compile. A controller without ports has no struct
`Ports`, and its methods get no argument `ports`. A test calls `New` with the
struct `ControllerPorts`.

A method with `changes: true` gets the argument `changes`. The method adds each
change to the list, and the generated code performs the list after the answer
of the user.

A controller explains a dangerous change with `changes.Announce(TEXT)`. The
command prints the text on its own line before the list, also with `--force` and
in a preview. The text is no change, so a list with only such texts prints
`Nothing to do`. An agent reads the text below the key `warnings`.

A controller calls `changes.FailAfter(TEXT)` when a part of the work is not
possible and the rest is still useful. The command performs every change and then
ends with the exit code 1 and the text. A preview ends in the same way after its list.

A method that only reads gets the same function through the key `failAfter: true`.
The method gets the last argument `failures *failuretypes.Failures` and calls
`failures.FailAfter(TEXT)`. The command prints the answer and then ends with the
exit code 1 and the text. The guide of `hexagonal-rust` shows the key in
`controllers.yaml`. When the method ends with an error, the command prints only
this error and no text of `FailAfter`.

### Methods that only read

A command with `readOnly: true` below `mcp` in `cli.yaml` calls a method that gets
`ReadOnlyPorts` instead of `Ports`:

```go
func (c *controller) Find(ctx context.Context, ports ReadOnlyPorts, input staytypes.Key) (staytypes.Stay, error)
```

A write in this method does not compile:

```text
ports.StayStore.Put undefined (type storeadapter.StayStoreReadOnly has no field or method Put)
```

| Port | Functions that a method with `readOnly: true` can call |
|---|---|
| store | `Get`, `GetBy...` and `Page...` |
| feed of a store | `Subscribe` |
| `ports.Reads` | each function, except the functions of `editFile`, `gitFetch`, `callEngineTool` and `readProgramOutput` |
| `runConcreteFunctions`, `callTool` and `callInParallel` | none |
| each other port with a kind, such as `readClock` | each function |

A function of another program or of an adapter that a person writes can change
something, and the generator cannot look into this code. A port without a function
that reads is missing in `ReadOnlyPorts`.

The transaction of such a method reads the saved rows while another program writes.
The first store call waits up to 5 seconds when the other program commits at this
moment. Methods of the same program still run one after the other.

A method with `Ports` calls a reading method with
`c.Find(ctx, ports.ReadOnly(), input)`.

## Servers

A cell such as `driver/restdriver` adds the server `rest` to the program. A program
can have several servers, with or without commands:

```yaml
layout:
  cells:
    - driver/clidriver
    - driver/restdriver
```

`wiring.yaml` configures the server with the same keys as in Rust:

```yaml
binary: greeter
ports:
  Observability:
    default: observability_directory
    adapters:
      observability_collector:
        adapterPolicy:
          defaultOperation:
            timeLimit: 5s
drivers:
  rest:
    enabled: true
    limits:
      openRequests: 256
      requestTimeLimit: 30s
```

The server records metrics and traces through the port `Observability`. With the
default above, the server writes them into the files `observability/metrics.jsonl` and
`observability/traces.jsonl` below the directory where the server starts. Both files
grow with each request, and nothing deletes them. The guide of hexagonal-rust
describes the size of the files, the adapter for a collector and the metrics under
`Metrics and traces`. `go.mod` must require these libraries, and the generator refuses
a missing library by name:

```sh
go get go.opentelemetry.io/otel \
  go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp \
  go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp \
  go.opentelemetry.io/otel/metric \
  go.opentelemetry.io/otel/sdk \
  go.opentelemetry.io/otel/sdk/metric \
  go.opentelemetry.io/otel/trace
```

The server writes each log line as one JSON object to stderr, with the trace id and the
request id of the request. A command writes plain text. The guide of hexagonal-rust
describes the keys under `Log lines`.

| Call | Result |
|---|---|
| `greeter` | starts the servers of a program without commands |
| `greeter serve` | starts the servers of a program with commands |
| `greeter write` | runs one command, no server starts |

Each server prints `LISTENING PORT` after it opened its address. After SIGTERM or
Ctrl-C the server accepts no new request and finishes the open requests. After 5
seconds the server closes every connection that is still open, for example an
event stream. The server logs one line for each request and each event stream that
still runs at this moment. A request runs until its complete answer is sent, so a
client that reads a large answer slowly also gives a line. The line contains the
operation and the limit of 5 seconds. The guide of `hexagonal-rust` lists every fixed
number of the programs in Go and Rust in one table.

A program with a server answers health checks over HTTP on the setting
`healthAddr`:

| Moment | `/healthz` | `/readyz` |
|---|---|---|
| the program starts | 200 `ok` | 500 `not ready` |
| every enabled server listens | 200 `ok` | 200 `ok` |
| the program stops | 200 `ok` | 500 `not ready` |

A method with the key `stream` returns `eventstream.Events`:

```go
func (c *controller) Watch(ctx context.Context, ports Ports, input chattypes.Room) (eventstream.Events[chattypes.Line], error) {
	return ports.LineSubscribe.Subscribe(ctx, input.Name)
}
```

The server cancels `ctx` when the client disconnects or the program stops. A method that
makes its own events sends them on a channel and returns `eventstream.From(channel)`. Such a
method closes the channel after the last event and stops sending when `ctx` is canceled.

## Clients

A cell such as `adapter/placesclientadapter` adds a client for another program.
`rest-go` writes the port and the client, and `hexagonal-go` writes the types of the
requests and replies to `internal/types/placesclienttypes`:

```yaml
layout:
  cells:
    - driver/restdriver
    - adapter/placesclientadapter
```

A controller lists the port, for example `PlacesClient`, below `ports`. The key
`ports.PlacesClient.adapters.places_client.adapterPolicy.defaultOperation.timeLimit` in
`wiring.yaml` is required. A method of a command with `readOnly: true` gets only the methods of the client
that send a `GET`. The guide of `rest-go` describes the client.

## Login

A program needs the block `login` when a method has `subject: true`:

```yaml
types:
  Draft:
    text: string
controllers:
  Note:
    methods:
      write:
        subject: true
        input: Draft
login:
  adapters:
    - secret
```

The adapter `secret` accepts one ticket. The settings are
`ticketVerifierSecretSecret` for the ticket and `ticketVerifierSecretId` for the
`Id` of the `Subject`. The secret needs at least 8 characters.

The adapter `client` asks another program through a client cell. In this example
the cell provides the port `IdentityClient`:

```yaml
login:
  adapters:
    - client
    - secret
  spec:
    client:
      port: IdentityClient
      rpc: verifyTicket
      request:
        token: token
      reply:
        id: account_id
```

The `Id` of the `Subject` must be a UUID, because an event of the table `outbox` names a
user only by UUID. The generator refuses a REST document without `format: uuid` at this
field. A program with another value in `ticketVerifierSecretId` ends at its start, and a
login with another id fails with `internalServerError`.

`rpc` is the `operationId` of the method. `request` maps each field of the request
to `token`, and `reply` maps the field `id` of the `Subject` to a field of the
answer. A program with both adapters chooses one of them with
`ports.TicketVerifier.default` in `wiring.yaml`, for example
`ticket_verifier_client`. The guide of `hexagonal-rust` describes how the errors of
the other program become `unauthorized`, `serviceUnavailable` or
`internalServerError`. The rules are the same in Go.

The port kind `verifyToken` checks the token of another service, for example of a
Google account. The guide of `hexagonal-rust` describes the kind and its adapters
`secret` and `jwks`. The rules are the same in Go. The package of the port has an
error type, and `Refusal` holds the reason when the token is not valid. `Cause` is
set when the check itself failed. When the keys of the login server cannot be
loaded, a REST server answers 503 with the text `the login server is not available,
try again`. The adapter `jwks` needs `defaultOperation` with a
`timeLimit` in its `adapterPolicy` in `wiring.yaml`, as in Rust.

Go and Rust accept and reject the same tokens, except for these unusual ones. Only
the owner of the signing key can create such a token:

| Token or key set | Go | Rust |
|---|---|---|
| `kid`, `alg`, `sub` or `exp` appears twice | accepted, the last value counts | rejected |
| `typ` or `cty` is a number | accepted | rejected |
| A claim that the program does not read contains half of a surrogate pair, such as `\ud800` | rejected | accepted |
| A claim that the program does not read is `1e400` or 20,000 lists deep | rejected | accepted |
| `exp` is 18446744073709551615 | rejected | accepted |
| The list of keys contains `null`, or `keys` and `kid` are in capital letters | accepted | error |
| The key set is larger than 10 MB | error | accepted |

## Adapter

The kind `runConcreteFunctions` declares the functions of an adapter. The
adapter `system` of the port `Machine` has these files in
`internal/adapter/machineadapter`:

| File | Holds |
|---|---|
| `system.go` | `type system struct` |
| `system_open.go` | `func openSystem(ctx context.Context, config SystemConfig) (*system, error)` |
| `system_host_name.go` | `func systemHostName(ctx context.Context, adapter *system) (string, error)` |

An argument `title` of a function has the name `givenTitle` in generated code, so
no name in the YAML can meet a name of the generated code. You choose the names
in your own files.

The key `directory: dataDir` in the block of an adapter gives the value of the
parameter `dataDir` to the adapter as `config.Directory`. The adapter gets no flag of
its own for this path. The guide of `hexagonal-rust` shows every key of the block.

Every adapter gets the version of the program as `config.ProgramVersion`. An adapter
needs this version for example to start an engine of the same release. The generator
refuses `programVersion` as a name below `config`.

The generator names every missing file with its signature in one refusal. An
adapter with `target` compiles for one system. Its files start with the line
`//go:build linux`, `//go:build darwin` or `//go:build windows`, and the adapter
answers an error on every other system.

## Port kinds

A port kind is an adapter that the generator writes completely.

| Kind | Setting | Does |
|---|---|---|
| `readDirectoryNames` | `directory` | returns the names of the directories directly below the directory and of the symlinks to a directory, and `nil` when the directory is missing |
| `readFile` | `directory` | reads one file below the directory |
| `readFiles` | `directory` | reads every file below the path with its path, its mode and its content, and refuses when one file is not readable |
| `readReadableFiles` | `directory` | reads the same files, and answers each file and each directory that is not readable in the list `Unreadable` with its path and the reason |
| `readTypedDocuments` | `directory`, `schema` | reads every YAML file below the path, checks each file against a schema and returns structs |
| `editFile` | `directory`, `program` | opens one file in the editor of the user, waits for the end of the editor and returns the new text |
| `writeFile` | `directory` | writes one file below the directory, or none after a failure |
| `writeManagedFile` | `directory` | writes one file, and refuses a file that somebody else wrote or edited |
| `removeFile` | `directory` | removes one file that the command read before, and refuses when the file changed after the read |
| `removeManagedFile` | `directory` | removes one file that the program wrote for the `Owner` in the request |
| `removeOtherManagedFiles` | `directory` | removes every file that the program wrote below the directory, except the files of the list `Keep` and the files of each owner in a call of `LeaveFilesOf` |
| `readCronTable` | `program` | returns the cron table of the user, `program` is the command `crontab` |
| `writeCronTable` | `program` | replaces the cron table of the user together with the files, or changes nothing |
| `readProgramOutput` | `program` | starts a program that changes nothing, and answers its exit code and both outputs |
| `runProgram` | `program` | starts the program after the files are written |
| `callEngineTool` | `directory` | starts an engine in the directory and calls one tool through the protocol MCP |
| `gitReadBranch` | `directory`, `program` | returns the name of the checked out branch, for example `main` |
| `gitReadSkippedFiles` | `directory`, `program` | returns the paths of the files that `git add --all` leaves out of a commit, and `nil` when the path is no repository. A repository inside of the repository, a worktree and a submodule are one path each |
| `gitBuildCommit` | `directory`, `program` | builds a commit and moves no branch, no index and no file |
| `gitBuildMerge` | `directory`, `program` | joins two commits into one new commit, and names each file with a conflict |
| `gitClone` | `directory`, `program` | clones a repository into a new directory below `directory` |
| `gitMoveBranch` | `directory`, `program` | moves the branch, the index and the working files to a commit, all of them or none |
| `gitPush` | `directory`, `program` | pushes one commit to a branch at an address, after the files are written |
| `gitFetch` | `directory`, `program`, `signersDirectory` | fetches one branch from an address, and can refuse a commit without an allowed signature |
| `gitVerifyCommit` | `directory`, `program`, `signersDirectory` | checks the signature of the checked out commit without a network |
| `countUp` | none | returns the next number, starts at one and never fails. In a program with `--mcp`, each call of a tool starts at one again |
| `readConfig` | `setting` | returns the value of one entry of the block `settings` and never fails |
| `readClock` | `instant`, `span` | reads the milliseconds since the year 1970, and the milliseconds since an earlier moment |
| `createUuid` | none | creates a random uuid of version 4 |
| `verifyToken` | `subject`, `jwks` | checks a token and returns its owner |

The kinds `readClock` and `createUuid` have a `name` and the adapters `system`
and `memory`. The memory clock starts at a configured moment and moves one
millisecond with each reading. The memory adapter of `createUuid` counts, so a
test gets the same ids in every run.

```yaml
types:
  Instant:
    millis: integer
  Span:
    millis: integer
controllers:
  Note:
    ports:
      - kind: readClock
        name: Clock
        adapters:
          - memory
          - system
        spec:
          instant: Instant
          span: Span
      - kind: createUuid
        name: Ids
        adapters:
          - system
    methods:
      start:
        answer: Instant
```

A controller calls `Clock.Now`, `Clock.Elapsed` and `Ids.Create`.

A controller reads a value that an operator can change through `readConfig`. The
key `setting` names the entry of `settings`, and this entry has the type, the
default and the description:

```yaml
settings:
  noteLimit:
    type: integer
    default: 80
    description: Number of characters that a reader gets
types:
  Page:
    text: string
controllers:
  Note:
    ports:
      - kind: readConfig
        name: NoteLimit
        adapters:
          - setting
        spec:
          setting: noteLimit
    methods:
      show:
        answer: Page
```

The controller calls `ports.NoteLimit.Get(ctx)`. The operator changes the value
through the key `noteLimit`, and the port adds no other key. A string and an `enum`
arrive as `string`, an integer as `int64` and a boolean as `bool`. A string with
`format: duration` arrives as `int64` in milliseconds. The generator refuses a list,
a map and the path of a directory or of a program by name.

The other kinds belong to commands and use a setting of the program:

```yaml
settings:
  noteDir:
    type: string
    format: directory
    default: "{homeDir}/notes"
    description: Directory that holds the notes
types:
  Title:
    title: string
controllers:
  Note:
    ports:
      - kind: readFile
        spec:
          directory: noteDir
      - kind: writeFile
        spec:
          directory: noteDir
    methods:
      write:
        input: Title
        changes: true
```

All files of one run change together. When a run stops in the middle, the next
command that changes something puts every file back before it starts. The program
stops when the log of the stopped run is damaged. The error names the log and
says what to compare before you delete the log.

`readFiles` answers `nil` when the directory is missing, and a list without an
entry when the directory contains no file. Use `readFiles` when a missing file has a
consequence, for example when the command removes the installed file. Use
`readReadableFiles` when the command can still answer without some of the files, for
example a search. The path `.` in `Unreadable` is the directory itself.

`editFile` starts the editor from the variable `VISUAL`, then `EDITOR`, then `vi`, in
the same way as git. The key `program` is a shell such as `sh`, because these
variables can contain arguments, for example `code --wait`. The editor needs the
terminal of the user, so give the command no key `mcp`. The user can also open a managed
file with `editFile`, and the next run then treats this file as edited by the user.

A managed file is a file that the program wrote with `writeManagedFile`. The file
`written.json` in the state directory lists each managed file with its checksum and
its `Owner`. The owner is a name that the controller chooses, for example the
repository from which the file comes. `removeOtherManagedFiles` gets the known
owners in `Owners`. The command stops when an installed file has an owner that nobody
named, and the error lists the files of this owner.

A run that removes the last managed file removes `written.json` in the same run and the
state directory after the run. The directory stays when it contains a file of the user.
The command to uninstall a program calls `removeOtherManagedFiles` with an empty list
`Keep`, and `removeFile` for each other file of the program.

Call `changes.LeaveFilesOf(owner, hint)` for each owner whose files must stay as they
are, for example in a command that works on one repository only. The command stops when
another change of the same run would change a file of this owner. The error ends with the
hint, for example `Run notes sync without --only to move the file`. An empty hint is
refused. An owner in this call and in `Owners` is refused too.

The command also stops when somebody edited a managed file, and the error names the
command that moves the file away. When the user replaced an installed directory by a
symlink to another directory, the next command says so once and treats each installed
file below it as edited. An installed file on a disk that is not mounted counts as a
missing file, so the program can forget its owner.

Call `changes.Force(input.Force)` in a command with the parameter `force`. `--force`
then decides two things. The command overwrites an edited file, and the list shows
`change edited managed FILE` with each changed line. The command leaves a file as it is
when the file belongs to an owner of `LeaveFilesOf` or to an owner that nobody named. The
command then performs every other change and ends with the exit code 1. The list shows
`error: FILE stays as it is, because it belongs to OWNER. HINT`.
`gitClone` and `gitMoveBranch` stop also with `--force`, because a repository without
one of its files looks like an edit of the user.

`runProgram` waits for the started program. Ctrl-C reaches both programs, and a
request to end with SIGTERM goes on to the started program, so an editor has the
time to save.

Each kind of git takes `Path`, the path of the repository below the setting
`directory`, so one command can work on many repositories.

`gitClone` does nothing when `Path` already exists. The clone gets a hidden name until
git is ready, so a stopped command never leaves a part of a repository. A complete
clone stays when a later change of the same run fails. The port refuses an address
with a password, because the list of changes shows the address. After Ctrl-C or
SIGTERM git gets 10 seconds to end.

`gitBuildCommit` returns the hash of the new commit and all its files. `Content` is
either the working directory or some paths of an old commit. The commit of the working
directory holds exactly what `git add --all` and `git commit` would commit. The port answers the
parent when the content does not change. The port refuses a repository with an open
merge, rebase, cherry-pick, revert or `git am`, and a changed file with the marks
`<<<<<<<`, `=======` and `>>>>>>>` of a conflict.

```go
built, err := ports.Reads.GitBuildCommitInDataDir(ctx, runtypes.GitBuildCommit{
	Path:    "private",
	Parent:  "HEAD",
	Content: runtypes.CommitContent{WorkingDirectory: true},
	Message: "Save the settings",
})
```

`gitBuildMerge` joins the commits `Ours` and `Theirs` and returns the merged commit
like `gitBuildCommit`. The port answers the newer commit when it already contains the
other one. A conflict is an error that names each file with a conflict, and the
working directory stays without marks.

`gitMoveBranch` moves the current branch to the commit `To`. `From` is the commit
that the working files show, and the port refuses a file with another content. The
commit `To` must contain the commit of the branch, so no commit gets lost. The list
of changes shows each committed file, the number of merged commits, each changed
working file and each staged version that gets lost. A
stopped run moves the branch, the index and the files back together. A commit that a
person made in the meantime always stays.

A run tries each `gitPush`, also after another push failed, and the error names each
failure. A `runProgram` after a failed push does not start and stops the run. A failed
`runProgram` stops the run too. The error lists each change that did not start. A push
without a new commit shows no line in the list and does not start. `gitPush` takes the
complete hash of a commit, and the branch must still have the commit that the last
`gitFetch` or `gitPush` saw. Call `gitFetch` before each push. A push sends only the
commit and its history, so the settings `push.followTags` and `push.recurseSubmodules`
of the user have no effect. The setting `push.pushOption` has no effect either, because
its texts can contain a secret. The setting `push.gpgSign` still works, because the user
wants the signature and it contains no free text. The hook `pre-push` of the user still
runs, and the program does not search what the hook sends.

`gitFetch` and `gitPush` accept a URL or a path that contains a `/`, and refuse the name
of a remote. The settings `insteadOf` and `pushInsteadOf` of git replace addresses. The
list shows the address that git really uses, for example
`push 2 commits of setup, branch main to git@example.org:me/setup.git`. A real address
with `http` or `https` loses its path in every list, because this path can hold a token.
Both functions stop when git fetches from one address and pushes to another one. A push
also sends nothing when the same run installed new settings of git and the address in the
list is no longer the address of the push. The user then starts the command again. The
push compares only the settings of git. A new `HostName` in an installed `~/.ssh/config`
leads the same address to another server without an error. The remote name `TOOL:address`
belongs to the program, and a repository with a remote of this name is refused.

`gitFetch` changes no file in the working directory and returns one of these types:

| Type | Meaning |
|---|---|
| `runtypes.FetchedCommit` | the branch exists at the address, and `Commit` is the hash of its newest commit |
| `runtypes.FetchedEmpty` | the address answers and has no such branch |
| `runtypes.FetchedNotSigned` | the rule for signatures refuses the checked out commit or the newest commit of the server, and `Commit` describes the refused commit |
| `runtypes.FetchedRewritten` | the checked out branch holds a commit which this computer once saw on this address, and the branch on the server no longer holds this commit. `ServerCommit` is the newest commit of the server, and is empty when the server has no such branch any more. This type comes before the check of signatures, so install nothing after it. `OwnCommits` counts the commits of the checked out branch that this computer never saw on the server |
| `runtypes.FetchedUnreachable` | the address does not answer or refuses the login, and `Reason` holds the text of git |

A person who takes the new history of the server ends the answer
`runtypes.FetchedRewritten`. The README of forge-dev-codegen names the removed
commits that `gitFetch` does not notice.

`AllowedSigners` is the path of a file with the allowed SSH keys, and a relative path starts
in the directory of the setting `signersDirectory`. With this path,
`gitFetch` checks the checked out commit and the newest commit of the server, also when the
server does not answer or is empty. `gitVerifyCommit` checks the checked out commit without a
network and returns `runtypes.VerifiedNoCommit`, `runtypes.VerifiedNotSigned`,
`runtypes.VerifiedSigned` with the hash, the date and the key, or
`runtypes.VerifiedSignersInRepository` when the list of keys stands inside of a repository.
`gitFetch` returns an error for such a list. Both functions return an error during an
unfinished merge, rebase, cherry-pick, revert or `git am`, because the working directory can
then hold files of another commit. Both functions use the same
rule for trusted commits. The README of forge-dev-codegen explains the rule, the trust commit
and the cases that the rule does not notice. Call one of the two functions before
`gitBuildCommit` and `gitBuildMerge` with `Sign: true`, because a new signed commit must
stand on a trusted one. Pass the returned hash to the next call, because the branch can move
after the signatures were verified. After Ctrl-C or SIGTERM git gets 10 seconds to end.

`callEngineTool` takes the field `TimeLimit` in seconds with every call. An
engine without an answer in this time gets stopped. An engine that ignores the
request to end lives up to 10 seconds longer.

`readCronTable` returns an empty table for a user without a cron table.
`writeCronTable` gets this table as `Known` and refuses a table that somebody changed
in the meantime. A stopped run brings the old table back, and an edit that a person
made after the stop stays. Each table must end with a line break.

`readProgramOutput` starts the program at once, and no list of changes shows the
start. An exit code above 0 is an answer and no error. The port stops the program
after 10 seconds or after 10000000 bytes of one output, and answers an error.

The kinds for files and programs need the library `golang.org/x/sys`,
`readTypedDocuments` also needs `github.com/alexandremahdhaoui/forge`, and
`callEngineTool` needs `github.com/modelcontextprotocol/go-sdk`. Every program
needs `gopkg.in/yaml.v3` for its config file. The generator names every missing
library of a port kind.

### Typed documents

The kind `readTypedDocuments` gives a controller the content of YAML files as Go
structs. The kind reads every file below a directory whose name ends with `.yaml`
or `.yml`. The kind refuses all wrong files together, before the controller gets a
value. A schema is the description of one kind of file in an OpenAPI document.
`openapi.specPath` in the `forge-dev.yaml` of the root names the document.

```yaml
openapi:
  specPath: ./media.yaml
```

```yaml
settings:
  shelfDir:
    type: string
    format: directory
    description: Directory of the books and films
types:
  Place:
    path: string
  FileOfAMedium:
    path: string
controllers:
  Library:
    ports:
      - kind: readTypedDocuments
        spec:
          directory: shelfDir
          schema: Medium
    methods:
      listFiles:
        input: Place
        answer:
          list: FileOfAMedium
```

The controller calls
`ports.Reads.ReadTypedDocumentsInShelfDir(ctx, runtypes.ReadTypedDocuments{Path: input.Path})`.
`Path` is a directory below `shelfDir`, and an empty `Path` reads all files. The
answer is a list in the order of the paths. Each entry has the fields `Path`, `Text`
and `Document`. A file with several YAML documents gives one entry for each document.
A missing `shelfDir` gives an empty list, because a new program has no files yet.

`ports.Reads.ReadTypedDocumentsOf(ctx, files)` checks files that are not on the disk,
for example the files of a git commit. Each file is a `runtypes.NamedFile` with a
`Path` and a `Content`. The answer equals the answer for a directory with the same
files, so the function skips a name without the ending `.yaml` or `.yml`. An error
names the path that the controller passed. The function exists when the ports of the
controller name exactly one schema.

The generator writes one struct for each object of the schema into the package of
the types.

| Schema | Go |
|---|---|
| `type: string`, also with `enum` and `pattern` | `string` |
| `type: integer`, `type: number`, `type: boolean` | `int64`, `float64`, `bool` |
| `type: array` with `items` | a slice |
| `type: object` with a schema in `additionalProperties` | a map with `string` keys |
| an object with `properties`, also joined with `allOf` | a struct |
| `oneOf` with `discriminator` | a struct with one pointer for each choice |
| a property that `required` does not name, or a value with `nullable: true` | a pointer |

Exactly one pointer of a `oneOf` is set, for example `Book` or `Film` in a `Medium`.

A method can answer the schema that a port of its controller reads. A command can
then print the content of the files, and nobody describes the fields a second time
below `types`. A command with a `oneOf` as its answer needs `formatting`.

```yaml
controllers:
  Library:
    ports:
      - kind: readTypedDocuments
        spec:
          directory: shelfDir
          schema: Medium
    methods:
      listMedia:
        input: Place
        answer:
          list: Medium
```

The library `documentcontroller` of forge checks the files. Go and Rust name the same
mistakes with the same words, except in a text that is not YAML. The message for such
a text comes from the YAML library of the language, and the line in Go can be too small.

```text
invalid medium files:
/home/ada/shelf/june.yaml:2:1: unknown key "titel", did you mean "title"?
/home/ada/shelf/june.yaml:4:8: expected a string but found 8080, add quotes: "8080"
```

The YAML libraries of Go and Rust read a few rare texts differently. Go refuses the
line `%YAML 1.2` and an emoji that is written as two `\u` codes, and Rust accepts both.
Rust refuses an alias to an anchor of an earlier document in the same file and a byte
order mark as a value, and Go accepts both. A message about a wrong value with a tab
shows the tab in Go and `\t` in Rust.

The kind also refuses a file that the user cannot read, a file that is not written
in UTF-8, and a symlink that has the name of a YAML file or leads to a directory. A
file has no limit for its size. A file is refused when more than 128 lists and
objects stand inside of each other, or when its aliases give more than 100000 values.

## Tools of another program

The kind `callTool` calls the tools of one program that speaks MCP over its input
and output. The spec declares each tool with its input and its answer, so the
controller works with types and never with JSON.

```yaml
types:
  Line:
    line: integer
    text: string
  Lines:
    items:
      list: Line
  Title:
    title: string
controllers:
  Neighbor:
    ports:
      - kind: callTool
        name: OtherDesk
        adapters:
          - system
        spec:
          methods:
            - name: lines
              takes:
                - name: title
                  type: string
              answers: Lines
          system:
            program: desk
            config:
              desk:
                type: string
                format: program
                default: desk
                description: Program of the other desk
    methods:
      borrow:
        input: Title
        answer:
          list: Line
```

`timeLimit` in `wiring.yaml` is the longest time that a call waits for its answer. The key
is required and has no default:

```yaml
binary: desk
ports:
  OtherDesk:
    adapters:
      other_desk_system:
        adapterPolicy:
          defaultOperation:
            timeLimit: 10s
```

An operator changes the value with
`--other-desk-system-default-operation-time-limit`. When the time is over, the adapter ends
the program, the call fails with `OtherDeskTooSlow`, and the program logs one line with the
tool and the limit. `zz_generated.adapter_policies.yaml` lists the final numbers of each
operation, and the guide of `hexagonal-rust` explains the file.

The package `otherdeskadapter` gets the interface `OtherDesk`, the adapter and
the type `OtherDeskError`. The field `Failure` of the error names the kind of the
failure, so a controller can treat each kind in its own way:

| Failure | Meaning |
|---|---|
| `OtherDeskNotStarted` | the program is missing, did not start or ended before its first answer |
| `OtherDeskNoTool` | the program runs and does not have the tool, so the program is too old |
| `OtherDeskRefused` | the tool answered with an error |
| `OtherDeskTooSlow` | no answer came within `timeLimit` |
| `OtherDeskEnded` | the program ended before the answer, or the caller stopped the call |
| `OtherDeskWrongAnswer` | the output is no message of MCP, is larger than 10000000 bytes or does not fit the declared type |

`callTool` needs the library `golang.org/x/sys`. The guide of `hexagonal-rust`
describes the keys and the rules of an answer. Three rare answers differ. Go
accepts `-0` for an integer, and Go ignores a number like `1e999` in a field that
no type declares. Rust refuses both answers. A program that sends more than 1000
questions and never reads the replies can end with `TooSlow` in Go. Use
`callEngineTool` only when the controller learns the program and the tool while
it runs.

## Calls at the same time

The kind `callInParallel` calls one method of another controller for each entry of a
list. The calls run at the same time, and each call has its own transaction. The guide
of `hexagonal-rust` shows the declaration, the key `maxConcurrentCalls` of
`wiring.yaml` and the rules.

The port `Guests` for the method `Guest.visit` gets one function:

```go
CallInParallel(ctx context.Context, inputs []inntypes.Visit) []GuestsResult
```

A `GuestsResult` holds the `Answer` and the `Err` of one call. `Err` is the error of
the method itself, so `TypeOf` gives the declared type. A call that panics gives the
type `internalServerError`, and the place of the panic stands on stderr. A program that ends
through `os.Exit` or `log.Fatal` ends all calls.

## Stores

A store keeps rows of one type under a key. The block `stores` has the same keys
as in Rust, and the guide of `hexagonal-rust` describes each key and each rule. A
Go program and a Rust program with the same `controllers.yaml` read and write the
same SQLite file, also with secrets. Both overwrite a deleted row in the file, and the
guide of `hexagonal-rust` lists the places where a copy of deleted text can stay.

```yaml
types:
  Ticket:
    id: string
    accountId: string
    secret:
      type: string
      x-secret: true
stores:
  TicketStore:
    storage: tickets
    row: Ticket
    key: id
    lookups:
      - by:
          - secret
        answers: one
      - by:
          - accountId
        answers: page
    adapters:
      - sqlite
      - memory
controllers:
  Tickets:
    ports:
      - TicketStore
    methods:
      find:
        input: Ticket
```

`storage` names the domain of the store. All stores of a domain live in one database,
and the user chooses this database once for the domain, for example with
`--tickets-storage sqlite --tickets-storage-sqlite-path tickets.db`. `wiring.yaml`
names the default:

```yaml
binary: desk
storage:
  tickets:
    default: sqlite
```

The guide of `hexagonal-rust` describes the settings of a domain, the refusal of a
file that lacks a table and the move of an older file. The rules are the same in Go. A method
can change the tables of only one domain.

All stores of a program are in the package `storeadapter`. The package gets the
interface `TicketStore`:

| Method | Answer |
|---|---|
| `Put` | writes a row under its key, or replaces the row with the same key |
| `Update` | replaces every field except the secret, only for a row with a secret |
| `Get` | the row with the key, or `nil` |
| `Delete` | removes the row, and the failure `TicketStoreMissing` when no row has the key |
| `GetBySecret` | one method for each lookup that answers `one` |
| `PageByAccountId` | one method for each lookup that answers `page` |
| `PageAll` | the method of the lookup by no field |

- `Put` takes a `Ticket` with its plain text. Every read answers a
  `StoredTicket`, which is a `Ticket` without the secret. The function
  `StoredTicketOf` makes a `StoredTicket` from a `Ticket`.
- A page takes a cursor and a limit, and `nil` means no cursor or no limit. The
  cursor is the last key that the caller read. With `order` the cursor is a
  `TicketCursor`, and `TicketCursorOf` makes the cursor from a row.
- A lookup by a field whose type has `enum` takes that type and no string, such as
  `PageByState(ctx, types.StayStateBooked, nil, nil)`. A text that `enum` does not
  list is an error that names the allowed values.
- The type `TicketStoreError` has the field `Failure`, so a controller can treat
  each kind of failure in its own way. A lookup of a secret or of a field with
  `personalData: true` shows the word `hidden` in the text of an error.
- A type with a field that has `personalData: true` prints `hidden` in place of the
  value, for example with `%v`. The guide of `hexagonal-rust` lists every place that
  leaves the value out.
- A store with `publishes` sends an event for each `Put` to every subscriber of
  the key. The method `Subscribe` of the feed answers `eventstream.Events`, and its
  method `Next` waits for the next event. The events end when the context of the
  subscriber ends. The feed keeps each event once for all subscribers, in a list with the
  size `keptEvents` of `wiring.yaml`. A subscriber that is too far behind gets an
  `*eventstream.ResetError` and reads the state again. The guide of `hexagonal-rust`
  describes the key.

Each method of a controller runs in one transaction with the same rules as in
Rust, and the guide of `hexagonal-rust` describes them. When the method returns an
error or panics, no write is saved and no event goes out. When the method returns
no error, every write is saved, and then the events go out. A method that waits
for its own event therefore waits forever.

When the database is busy for more than 5 seconds, the method fails and nothing has
changed. `ErrorOf` in the package of the types returns the type `serviceUnavailable`
and the text `the database is busy, try again` for such an error, and a REST server
answers 503. Wrap the error of a store with `%w`, because `ErrorOf` looks for the
cause.

A transaction does not end when the client disconnects. The method decides with
`ctx` whether it stops. A store call after the end of the method returns the error
`transaction already ended`, for example a call from a goroutine that sends events.

A test outside of a controller makes the databases itself. Stores that get the same
`storeadapter.NewSqliteDatabases()` share one connection for each file.

The adapter `sqlite` needs the library `modernc.org/sqlite` in `go.mod`. The
library is written in Go, so the program needs no compiler for C.

## Errors on request

The key `injectErrors` in `wiring.yaml` lets a test make a port fail:

```yaml
binary: hello
injectErrors:
  default: false
```

The feature is off until the test environment sets `HELLO_INJECT_ERRORS=true`. The
program then prints one line to stderr at its start. A request brings its wish in
the header `forge-injection`, and a command reads the wish from the variable
`FORGE_INJECTION`. The guide of `hexagonal-rust` describes the wish, the names of the
errors and the ports in its section with the same name. A Go program accepts the same
correct wishes. Both languages refuse a wish that contains a key twice.

A Go program differs in three ways:

- A `delay` stops only its own request, and the end of the `ctx` ends the pause.
- The message has other words than in Rust when a wish is not valid JSON or when a
  value has a wrong type, such as a number for `port`.
- Go refuses a few unusual texts that Rust accepts, such as a `delay` of `+1ms`.

The controller must pass the `ctx` of its method to each port. A port that gets
another `ctx` never sees the wish of a request.

## Operator

An operator is a program that keeps objects of Kubernetes in a wanted state. A
program with the block `reconcilers` in `controllers.yaml` lists the cell of
`reconciler-go` in place of the commands:

```yaml
layout:
  cells:
    - controller/reconcilercontroller
```

`wiring.yaml` holds only the keys `binary` and `envPrefix`. The key `envPrefix`
is optional and starts the name of each environment variable. Without the key,
`binary` in capital letters starts each name, such as `WEBSITE_HEALTH_ADDR`. The
generator writes main, the config document and the driver
`internal/driver/operatordriver`. The driver creates the manager, the part of the
library controller-runtime that starts all reconcilers.

| Setting | Default | Meaning |
|---|---|---|
| `healthAddr` | `0.0.0.0:8081` | address of `/healthz` and `/readyz` |
| `leaderElection` | `false` | only one copy of the program works at a time |
| `metricsAddr` | `0.0.0.0:8080` | address of `/metrics` |
| `namespace` | empty | the one namespace to watch, and an empty text means all |

`/readyz` answers 200 after the program holds a copy of the objects that it
watches. The lock of the leader has the name of the binary with the ending
`-leader`. The lock stands in the watched namespace, or in the namespace of the
pod when the program watches all namespaces. The driver carries the access
rights for its lock as markers `+kubebuilder:rbac`, so controller-gen has to read
`internal/driver/operatordriver` too.

The demo `demo/website` shows a complete operator.

## Mocks

Mocks come from mockery. The file `.mockery.yaml` stands at the root:

```yaml
all: true
dir: internal/mocks/{{.SrcPackageName}}mock
filename: "zz_generated.{{.InterfaceName}}.go"
force-file-write: true
formatter: goimports
include-auto-generated: true
packages:
  example.org/desk/internal:
    config:
      recursive: true
pkgname: "{{.SrcPackageName}}mock"
template: testify
```

The line `include-auto-generated` is needed, because the interfaces of the ports
stand in generated files. The engine `forge://go-gen-mocks` starts mockery.
The demo `demo/desk` has tests with these mocks and the cases of its commands.

## What it refuses

- the adapter `client` of the block `login`, because only Rust programs support it
  yet
- a client whose document has `x-auth`, because no generator writes the adapter that
  gives the token
- a method that no command and no server calls
- the key `injectErrors` in a program without a port that can fail on request, such
  as an operator
- the adapter `sqlite` in a program whose `go.mod` misses `modernc.org/sqlite`
- commands and reconcilers in one program
- a reconciler without Kubernetes, because its driver does not exist yet
- the blocks `controllers`, `errors`, `settings` and `types` beside `reconcilers`,
  because a reconciler declares no port yet
- a port without a kind and without the cell of a client
- a port kind without Go code
- a file of an adapter that is missing or has another signature
- a method or an adapter whose file name Go would read as a system or as a test
- two names that give one name in Go
