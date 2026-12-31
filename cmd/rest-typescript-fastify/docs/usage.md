# rest-typescript-fastify

A forge-dev generator that fills the rest-api x typescript cell with a fastify
server. The surface is the OpenAPI paths, exactly like the builtin go
cell:

```yaml
kind: rest-api
language: typescript
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/rest-typescript-fastify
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
without an IPv4 address. The simple servers in Python and Rust choose the same address for
`localhost`. The log line `listening on 127.0.0.1:8080` names the open address.

The server answers `/healthz` and `/readyz` on `<NAME>_HEALTH_ADDR`, and the
default is `0.0.0.0:8081`. `/healthz` gives 200 while the program lives.
`/readyz` gives 200 while the server takes requests, and 500 before the server
listens and after SIGTERM or Ctrl-C. After the signal the server finishes its
open requests, and the process ends at most 5 seconds later. Node runs all
handlers in one thread, so a handler that blocks the thread also blocks the
health checks. The health checks open before `newRESTHandlers()` runs. A top
level `await` in `handlers.ts` runs earlier, without health checks.

The server writes each log line as one JSON object to stderr. A line `request ended`
names the operation, the status and the duration of each request, and a health check
gives no line. The answer has the request id in the header `x-request-id`. The guide of
`hexagonal-rust` describes the keys under `Log lines`. An error of a handler gives a line
with `ERROR` and the ids of the request. The text of `console.error` in a handler stays
plain text.

A client has 30 seconds until its request has arrived completely. After this time the
server closes the connection and prints one line. A request with complete headers and
without an answer gets the status 408 first. The same limit counts for a new connection on
which a client sends nothing.

No handler gets the text of a request, so the server accepts a text with any `Content-Type`
and also a text without this header. The server does not check that a text is right JSON.

A text longer than 2097152 bytes gets 413, and the server prints one line. The server
answers at once, drops the rest of the text and closes the connection only when the text has
arrived. A client that is still sending its text therefore gets its answer. The limit of 30
seconds counts for the rest of the text too.

The server ends a connection when the client reads nothing of its answer for 60 seconds. The
client then has only a part of the answer, and the log holds the line
`ending a connection: the client did not read its answer within 60s`. Node looks at a waiting
answer only every 60 seconds, so a client that never reads can stay up to 120 seconds.

This time is longer than the 30 seconds for a request, because Linux takes a large answer from
Node only in large parts. With 30 seconds a client that reads 32768 bytes each second would
lose a large answer. With 60 seconds such a client gets its complete answer, and a client that
reads less than 24576 bytes each second can still lose it.

A handler answers an error with a status from 400 to 599. The server writes every
error answer in the form of RFC 9457, the standard for errors of web servers, and
puts the text of the handler into `detail`:

```json
{"type": "about:blank", "title": "Not Found", "status": 404, "detail": "no word has the id a"}
```

`title` is the standard name of the status. A handler that throws an exception gives
the status 500 without `detail`, and the exception stands only on stderr. A status
without a standard name, such as 499, gives 500 too, and the server prints the name
of the operation. A status below 400 answers the text of the handler as plain text.

A request that is not valid HTTP and a request with an unknown method such as `FOO` get
400 in this form. A request with more than 16 KB of headers gets 431 in this form. The log
holds one line with the reason, such as `refusing a request: Parse Error: Header overflow`.
A client that sent right requests before the broken one on the same connection gets their
answers first.

A request with HTTP/1.1 and without the header `Host` also gets 400 in this form, and the
log holds the line `refusing a request: the header Host is missing`.

A client can end its connection before its text is complete. The request then gets 400, and the
log holds the line
`refusing a request: the client ended the connection before the end of its text`. A client that
ends the connection inside of the headers gets no answer and no line.

A handler gets every parameter of the path as unchecked text. The engine
therefore refuses by name each part of an operation that no handler gets: a
request body, a parameter outside the path, a parameter with a type other than
`string`, and a rule of a parameter such as `minimum`, `enum` or `pattern`. The
engines rest-rust and rest-go read and check all of them.
