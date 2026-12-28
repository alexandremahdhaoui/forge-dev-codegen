# rest-go

`rest-go` generates the REST server of a Go program from an OpenAPI document. The
server calls the controllers of the program and uses only the standard library.
A server in Go and a server in Rust with the same files answer a request in the
same way. The last section lists the differences.

## Server

The file `internal/driver/restdriver/forge-dev.yaml` configures the server:

```yaml
name: greeter
kind: rest
language: go
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/rest-go
openapi:
  specPath: ../../../api/hello.v1.yaml
layout:
  calls:
    createGreeting:
      method: Greeting.create
    findGreeting:
      method: Greeting.find
      request:
        id: greetingId
      reply:
        id: greetingId
```

`name` is the name of the program, the same as `binary` in `wiring.yaml`. The
directory is `internal/driver/NAMEdriver`, and `NAME` is the name of the driver in
`wiring.yaml`. The directory `restdriver` gives the driver `rest`.

A program can have several servers. Each server has its own directory and its own
OpenAPI document.

`calls` maps each operation of the document to a method in `controllers.yaml`.
The guide of `rest-rust` describes `calls`, the errors, the request id, the checks
of a request, null and absent values and event streams. The guide of `hexagonal-rust`
describes the metrics and traces of a server. The rules are the same in Go.

| File | Content |
|---|---|
| `zz_generated.operations.go` | the function `New`, one entry for each operation, and the conversion between JSON and the types of the program |
| `zz_generated.driver.go` | the HTTP server |
| `zz_generated.values.go` | the checks of a request |
| `zz_generated_cell.yaml` | the manifest that `hexagonal-go` reads |

List the server under `layout.cells` in the `forge-dev.yaml` of the program:

```yaml
layout:
  cells:
    - driver/clidriver
    - driver/restdriver
```

Generate the server before the program. The guide of `hexagonal-go` describes how
the program starts and stops the server.

## Login

`x-auth: bearer` on an operation protects the operation. The server reads the
ticket from the header `Authorization: Bearer TICKET`, checks the ticket and
passes the `Subject` of the ticket to the method:

```go
func (c *controller) Write(ctx context.Context, ports Ports, subject notetypes.Subject, input notetypes.WriteNote) (notetypes.Note, error)
```

The method needs `subject: true` in `controllers.yaml`. A request without a valid
ticket gets status 401, and the method does not run. The guide of `hexagonal-go`
describes the block `login`.

## Server that is not available

A request gets status 503 and the type `unavailable` when the database is busy for
more than 5 seconds, and also when the adapter `jwks` cannot load the keys of the
login server. The server prints the cause to stderr.

## Client that closes the connection

The method of a request also runs when its client closes the connection. The server
then cancels the `ctx` of the method. A write to a database still finishes.

When a client sends several requests in one write and closes the connection, the
server runs the first request and can drop the later ones. A client that needs all
of them must read every answer before it closes the connection. Rust servers behave
in the same way.

The server can answer before it has read the complete text of a request, for example
with 401, 404, 405, 413, 415 or 503. When fewer than 262144 bytes are still missing,
the Go library first reads the rest and throws it away. Otherwise the server answers
at once with the header `Connection: close`, closes its writing side and closes the
connection completely after 500 milliseconds. A Rust server uses the same two
numbers, and it always answers at once.

## Largest number of open requests

The key `openRequests` in `wiring.yaml` is required for each server. It is the
largest number of requests that this server works on at the same time:

```yaml
binary: greeter
drivers:
  rest:
    enabled: true
    limits:
      openRequests: 256
```

The server answers each request above the limit at once with status 503 and the
type `unavailable`. It also logs one line with the operation and the limit. An
operator changes the limit with `--rest-open-requests`.

A request counts after its text arrived completely, and it counts until its method
ends. The check of a login counts too. The server checks the login before it reads
any part of the text, so a client without a valid login uses no memory for texts.
The number of texts that still arrive has no limit, and one text has at most
2097152 bytes. A client with a valid login, and every client of an operation without
`x-auth`, can fill the memory with many unfinished texts.

An event stream counts only until the stream is open. The health checks do not
count.

A request text above 2097152 bytes gets status 413. The server logs one line with
the operation and this limit.

## Null and absent

| Property in the document | Field in controllers.yaml | Go type |
|---|---|---|
| required | `string` | `string` |
| required, allows null | `optional` with `string` below | `*string` |
| optional | `optional` with `string` below | `*string` |
| optional, allows null | `optional` with a second `optional` below, and `string` below the second one | `**string` |

For the last row, `nil` is an absent property, and a pointer to `nil` is null.

## Differences from rest-rust

- `rest-go` generates servers only, no clients.
- A path with a wrong percent sign, such as `/notes/%zz`, gets status 400 in Go,
  because the Go library rejects the address. Rust passes `%zz` to the
  controller.
- A path parameter must be a whole segment, such as `/files/{name}`. `rest-go`
  rejects `/files/{name}.json`.
- The HTTP libraries of Go and Rust handle unusual requests differently:

| Request | Go | Rust |
|---|---|---|
| The header `Host` is missing, invalid or sent twice | 400 | the server answers as usual |
| More than 100 headers | the server answers as usual | 431 |
| 600 KB of headers | the server answers as usual | 431 |
| An address longer than 64 KB | the server answers as usual | 414 |
| The header `Expect` has an unknown value | 417 | the server answers as usual |
| The client never finishes the headers | the server closes the connection after 30 seconds | the connection stays open for at least 40 seconds |
