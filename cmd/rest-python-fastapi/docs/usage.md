# rest-python-fastapi

A forge-dev generator that fills the rest-api x python cell with a fastapi
server. The surface is the OpenAPI paths, exactly like the builtin go
cell:

```yaml
kind: rest-api
language: python
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/rest-python-fastapi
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
`127.0.0.1:8080` and not `[::1]:8080`. The server does not start for a name without an IPv4
address. The simple servers in Rust and TypeScript choose the same address for `localhost`.
The log line `listening on 127.0.0.1:8080` names the open address.

The server answers `/healthz` and `/readyz` on `<NAME>_HEALTH_ADDR`, and the
default is `0.0.0.0:8081`. `/healthz` gives 200 while the program lives.
`/readyz` gives 200 while the server takes requests, and 500 before the server
listens and after SIGTERM or Ctrl-C. After the signal the server finishes its
open requests within 5 seconds. The health checks open before
`new_rest_handlers()` runs, so open a database inside this function and not at
the top level of `handlers.py`.

The server writes each log line as one JSON object to stderr. A line `request ended`
names the operation, the status and the duration of each request, and a health check
gives no line. The answer has the request id in the header `x-request-id`. The guide of
`hexagonal-rust` describes the keys under `Log lines`. A handler writes an own line with
the module `logging` of Python, and the line has the ids of the request. Python drops
lines of `logging.info` until `handlers.py` calls `logging.getLogger().setLevel(logging.INFO)`.
Libraries can then write lines with this level too, and these lines can hold an address with
its parameters. Only a mistake that Python finds while it loads `handlers.py` stays plain text.

No handler gets the text of a request, so the server accepts a text with any `Content-Type`
and also a text without this header. The server reads the complete text, throws it away and
calls the handler after that. It answers some requests without a call of the handler and
prints one line for each of them:

| Request | Status |
|---|---|
| The text is not complete 30 seconds after the headers | 408 |
| The text is longer than 2097152 bytes | 413 |

After status 413 the server drops the rest of the text and closes the connection only when
the text has arrived. A client that is still sending its text therefore gets its answer. The
limit of 30 seconds counts for the rest of the text too.

A client has 30 seconds for the headers of a request. After this time the server closes the
connection without an answer and prints one line. The same happens to a new connection on
which a client sends nothing.

The server ends a connection when the client reads nothing of its answer for 30 seconds. The
client then has only a part of the answer, and the log holds the line
`ending a connection: the client did not read its answer within 30s`. A client that reads
slowly keeps its answer, because the 30 seconds start again after each part that the client
takes. A client that reads less than 8192 bytes each second can still lose its answer, because
its system reports free room to the server only after a larger part is read. Windows does not
tell the server how many bytes a client has not read yet. On Windows the 30 seconds start
again only when the server can hand the next part to the system, so a slow client can lose its
answer there even when it reads more than 8192 bytes each second.

A handler answers an error with a status from 400 to 599. The server writes every
error answer in the form of RFC 9457, the standard for errors of web servers, and
puts the text of the handler into `detail`:

```json
{"type": "about:blank", "title": "Not Found", "status": 404, "detail": "no word has the id a"}
```

`title` is the standard name of the status. A handler that raises an exception
gives the status 500 without `detail`, and the exception stands only on stderr. A
status without a standard name, such as 499, gives 500 too, and the server prints the
name of the operation. A status below 400 answers the text of the handler as plain
text.

One error does not have this form. When a request is not valid HTTP, for example a
header without a colon, uvicorn answers 400 with plain text before the generated code
runs, and uvicorn has no setting for this answer.

A handler gets every parameter of the path as unchecked text. The engine
therefore refuses by name each part of an operation that no handler gets: a
request body, a parameter outside the path, a parameter with a type other than
`string`, and a rule of a parameter such as `minimum`, `enum` or `pattern`. The
engines rest-rust and rest-go read and check all of them.
