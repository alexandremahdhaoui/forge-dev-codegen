# rest-go

`rest-go` generates a REST server or a REST client of a Go program from an OpenAPI
document. A server calls the controllers of the program. A client is an adapter
that calls another program. Both use only the standard library. A server in Go and
a server in Rust with the same files answer a request in the same way. A client in
Go and a client in Rust with the same files send the same requests and give the
same errors. The last section lists the differences.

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

A request gets the standard error 503 when the database is busy for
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
with 401, 404, 405, 413 or 415. This answer has the header `Connection: close`.

When the login of the client is valid, or when the operation needs no login, the server reads
the rest of the text after its answer and throws the rest away. A client that is still sending
then gets its answer. The server closes the connection when the text has arrived or when the
`requestTimeLimit` is over. In the second case it logs one line. The request counts below
`openRequests` until then. When the server stops, it does not wait for the rest of such a text
and logs one line for each of them.

In all other cases the server closes the connection 500 milliseconds after its answer:

- A client without a valid login can lose its 401 when it still sends 500 milliseconds later.
  This short wait keeps strangers from using up the places of `openRequests`.
- The same is true for status 404 of an unknown path and for status 405.
- When the limit of `openRequests` is reached, a client that is still sending can lose its 503.
- After status 408 the time for the text is over.

An operation without a login gives no such protection. Any client can hold a place there with
a slow text until the `requestTimeLimit` is over.

Rust servers behave in the same way.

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
      requestTimeLimit: 30s
```

The server answers each request above the limit at once with status 503. It also logs
one line with the operation and the limit. An operator changes the limit with
`--rest-open-requests`.

A request counts from the end of its headers until its method ends. The check of a
login and the arrival of the text count too. The server checks the login before it
reads any part of the text, so a client without a valid login uses no memory for
texts. The server therefore reads at most `openRequests` texts at the same time, and
one text has at most 2097152 bytes.

An event stream counts only until the stream is open. The health checks do not
count.

The key `requestTimeLimit` in `wiring.yaml` is required too. It is the longest time
from the first byte of a request until its headers and its text have arrived. An
operator changes the limit with `--rest-request-time-limit`.

- When the text is too slow, the server answers with status 408 and logs one line with
  the operation and the limit.
- When the headers are too slow, the server closes the connection without an answer and
  logs one line. The same happens to a new connection on which a client sends nothing.
- When a client keeps its connection open after an answer and sends no new request, the
  server closes the connection after the same time without a log line.
- When a client reads nothing of its answer, the server closes the connection after the same
  time and logs one line. The time starts again after each part that the server can send, so a
  slow client keeps its answer. A client that reads less than 8192 bytes each second can still
  lose it.

The limit ends no method, because the request has arrived completely before the method
starts. The limit also ends no event stream, not even when the client reads none of its events.

A request text above 2097152 bytes gets status 413. The server logs one line with
the operation and this limit.

A request with more than 65536 bytes of headers gets status 431, also when its headers have
not ended yet. The address of the request counts as a part of the headers. The server logs one
line with this limit. No setting changes the number.

## Null and absent

| Property in the document | Field in controllers.yaml | Go type |
|---|---|---|
| required | `string` | `string` |
| required, allows null | `optional` with `string` below | `*string` |
| optional | `optional` with `string` below | `*string` |
| optional, allows null | `optional` with a second `optional` below, and `string` below the second one | `**string` |

For the last row, `nil` is an absent property, and a pointer to `nil` is null.

## Client

The file `internal/adapter/placesclientadapter/forge-dev.yaml` makes a client for
the program whose document it names:

```yaml
name: greeter
kind: rest
language: go
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/rest-go
openapi:
  specPath: ../../../.forge/spec-cache/places.v1.yaml
```

The name of the directory ends with `clientadapter`. A client has no key `calls`,
because a client calls no controller. List the client in the `forge-dev.yaml` of the
program, and generate the client before the program:

```yaml
layout:
  cells:
    - driver/restdriver
    - adapter/placesclientadapter
```

A controller lists the port of the client. The name of the port in small letters
and the word `adapter` give the name of the directory:

```yaml
types:
  Place:
    name: string
controllers:
  Slip:
    ports:
      - PlacesClient
    methods:
      findPlace:
        input: Place
        answer: Place
```

The key `timeLimit` in `wiring.yaml` is required for each client and has no default. The
key `maxConcurrentCalls` is optional and limits the calls that run at the same time:

```yaml
binary: greeter
ports:
  PlacesClient:
    adapters:
      places_client:
        adapterPolicy:
          defaultOperation:
            timeLimit: 5s
          maxConcurrentCalls: 20
```

The next call waits until another call ends, and the waiting time counts as a part of
`timeLimit`. A client without `maxConcurrentCalls` makes every call at once.

Each operation becomes one method with one request and one reply. The types of both
come from the document and are in `internal/types/placesclienttypes`:

```go
func (c *controller) FindPlace(ctx context.Context, ports Ports, input greetertypes.Place) (greetertypes.Place, error) {
	found, err := ports.PlacesClient.GetPlace(ctx, placesclienttypes.GetPlaceRequest{Name: input.Name})

	return greetertypes.Place{Name: found.Name}, err
}
```

A method for an event stream returns `eventstream.Events`. Its method `Next` waits for the
next event. `Next` answers `eventstream.ErrEnded` when the stream ends and an
`*eventstream.ResetError` when the server sends the event `reset`. The stream ends when the
server closes it or when the `ctx` of the call ends, so a caller that reads no more events
cancels its `ctx`.

An error of the client is a `*placesclientadapter.PlacesClientError`. Its field
`Failure` has one of two values. With `PlacesClientRefused`, the field `ErrorType`
contains the name of the error, for example `placeIsUnknown` or `notFound`, and
`Message` contains its text. Every other failure is `PlacesClientRuntime`, for
example a failure of the network or a wrong answer. The guide of `rest-rust` lists
the cases.

The settings `--places-client-base-url` and
`--places-client-default-operation-time-limit` have the same names as in Rust. The guide of `rest-rust` describes the names of the messages,
the repeated calls, the time limit, the checks of an answer, the redirects and the
texts of a path.
The rules are the same in Go.

The client sends the header `traceparent` of the request in `ctx`, as the client in
Rust does. Pass the `ctx` of the controller method to each call.

A client whose document has `x-auth` needs a function that returns the current
token. No generator writes an adapter for this port `TokenSource` yet, neither in Go
nor in Rust, so `hexagonal-go` refuses a program whose controller uses such a client.

| File | Content |
|---|---|
| `zz_generated.client.go` | the port, its errors and the HTTP client |
| `zz_generated.events.go` | the event streams, only for a document with a stream |
| `zz_generated.values.go` | the checks of an answer |
| `zz_generated_cell.yaml` | the manifest that `hexagonal-go` reads |

## Differences from rest-rust

- A path with a wrong percent sign, such as `/notes/%zz`, gets status 400 in Go,
  because the Go library rejects the address. Rust passes `%zz` to the
  controller.
- A path parameter must be a whole segment, such as `/files/{name}`. `rest-go`
  rejects `/files/{name}.json`.
- A Go client and a Rust client can give different errors for an unusual redirect
  address, such as an empty `Location`, `http:/x` or `mailto:a`. Neither client
  sends anything to another server.
- A Go client sends only the token when an operation has a token and `base_url`
  contains a password. A Rust client sends two headers `Authorization`.
- The HTTP libraries of Go and Rust refuse some unusual requests before the
  generated code runs. These errors do not have the form of RFC 9457. The Go library answers with
  plain text, or without a text for a wrong `Expect`. The Rust library always
  answers without a text. The two libraries also handle some requests differently:

| Request | Go | Rust |
|---|---|---|
| The request is not valid HTTP, for example a header without a colon | 400 | 400 |
| More than 65536 bytes of headers | 431 | 431 |
| The header `Transfer-Encoding` has an unknown value | 501 | 400 |
| The first line has the version `HTTP/3.0` | 505 | 400 |
| A query contains the sign `"` or a byte that is not valid UTF-8, without a percent sign | the server checks the value as usual | 400 |
| The header `Host` is missing, invalid or sent twice | 400 | the server answers as usual |
| More than 100 headers | the server answers as usual | 431 |
| The header `Expect` has an unknown value | 417 | the server answers as usual |
