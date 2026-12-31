# rest-rust-axum

A forge-dev generator that fills the rest-api x rust cell with a axum
server. The surface is the OpenAPI paths, exactly like the builtin go
cell:

```yaml
kind: rest-api
language: rust
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/rest-rust-axum
```

Each operation routes to a handler the author writes beside the module:
one function per operationId taking the path parameters and answering a
status and a body. The route table derives from the paths verbatim, so
the server cannot drift from the spec; main binds <NAME>_ADDR (default
127.0.0.1:0) and prints LISTENING <port> once bound. A demo consumer
pins the behavior, and a conformance stage holds all four cells to one
answer.

The server opens exactly one address. When `<NAME>_ADDR` holds a name with several
addresses, the server opens the first IPv4 address, so `localhost:8080` opens
`127.0.0.1:8080` and not `[::1]:8080`. The server opens an IPv6 address only for a name
without an IPv4 address. The simple servers in Python and TypeScript choose the same address
for `localhost`. The log line `listening on 127.0.0.1:8080` names the open address.

The server answers `/healthz` and `/readyz` on `<NAME>_HEALTH_ADDR`, and the
default is `0.0.0.0:8081`. `/healthz` gives 200 while the program lives.
`/readyz` gives 200 while the server takes requests, and 500 before the server
listens and after SIGTERM or Ctrl-C. After the signal the server finishes its
open requests, and the process ends at most 5 seconds later. The health checks
open at the start of `serve`, so work that the author does before `serve` runs
without health checks. The process prints one log line with the cause and ends with the
exit code 1 when an address is wrong or taken.

The server writes each log line as one JSON object to stderr. A line `request ended`
names the operation, the status and the duration of each request, and a health check
gives no line. The answer has the request id in the header `x-request-id`. The guide of
`hexagonal-rust` describes the keys under `Log lines`. The crash of a handler gives a
line with `ERROR` and the ids of the request. The text of `eprintln!` in a handler stays
plain text.

A handler answers an error with a status from 400 to 599. The server writes every
error answer in the form of RFC 9457, the standard for errors of web servers, and
puts the text of the handler into `detail`:

```json
{"type": "about:blank", "title": "Not Found", "status": 404, "detail": "no word has the id a"}
```

`title` is the standard name of the status. A handler that panics gives the status 500
without `detail`, and the text of the panic stands only on stderr. A status without a
standard name, such as 499, gives 500 too, and the server prints the name of the
operation. A status below 400 answers the text of the handler as plain text.

Some errors do not have this form. The library hyper answers without a text before the
generated code runs, and hyper has no setting for these answers. The answer is 400 for
a request that is not valid HTTP and 431 for more than 100 headers.

A request with more than 65536 bytes of headers gets 431 without a text, and the server
prints one line. The address of the request counts too.

No handler gets the text of a request, so the server accepts a text with any `Content-Type`
and also a text without this header. The server still reads the whole text before the
handler runs. The server drops each part of the text at once and keeps only the number of
bytes. The server refuses these texts and prints one line with the reason:

| Text of the request | Answer |
|---|---|
| The text is not complete 30 seconds after the headers | 408 |
| The text breaks off or has a broken chunk | 400 |
| The text is longer than 2097152 bytes | 413 |

A `Content-Length` above 2097152 gets 413 before the server reads the text. A client with
the header `Expect: 100-continue` therefore never sends such a text. After status 413 the
server drops the rest of the text and closes the connection only when the text has arrived. A
client that is still sending its text therefore gets its answer. The limit of 30 seconds
counts for the rest of the text too.

A client has 30 seconds for the headers of each request. After this time the server closes
the connection without an answer and prints one line. The same happens to a new connection
on which a client sends nothing. A connection that a client keeps open after an answer also
ends after 30 seconds without a new request, and the server prints no line for it.

The server ends a connection when the client reads nothing of its answer for 30 seconds. The
client then has only a part of the answer, and the log holds the line
`ending a connection: the client did not read its answer within 30s`. A client that reads
slowly keeps its answer, because the 30 seconds start again after each part that the server
can send. The complete answer may therefore take much longer than 30 seconds. A client that
reads less than 8192 bytes each second can still lose its answer, because its system reports
free room to the server only after a larger part is read.

A handler gets every parameter of the path as unchecked text. The engine
therefore refuses by name each part of an operation that no handler gets: a
request body, a parameter outside the path, a parameter with a type other than
`string`, and a rule of a parameter such as `format`, `enum` or `pattern`. The
engine rest-rust reads and checks all of them.
