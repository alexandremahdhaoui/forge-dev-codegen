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

The server answers `/healthz` and `/readyz` on `<NAME>_HEALTH_ADDR`, and the
default is `0.0.0.0:8081`. `/healthz` gives 200 while the program lives.
`/readyz` gives 200 while the server takes requests, and 500 before the server
listens and after SIGTERM or Ctrl-C. After the signal the server finishes its
open requests, and the process ends at most 5 seconds later. The health checks
open at the start of `serve`, so work that the author does before `serve` runs
without health checks.

The server writes each log line as one JSON object to stderr. A line `request ended`
names the operation, the status and the duration of each request, and a health check
gives no line. The answer has the request id in the header `x-request-id`. The guide of
`hexagonal-rust` describes the keys under `Log lines`. The crash of a handler gives a
line with `ERROR` and the ids of the request. The text of `eprintln!` in a handler stays
plain text.

A handler gets every parameter of the path as unchecked text. The engine
therefore refuses by name each part of an operation that no handler gets: a
request body, a parameter outside the path, a parameter with a type other than
`string`, and a rule of a parameter such as `format`, `enum` or `pattern`. The
engine rest-rust reads and checks all of them.
