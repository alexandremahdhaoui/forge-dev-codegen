# rest-rust

rest-rust is a forge-dev generator that turns one OpenAPI document into a
driver or into a client of a Rust program. A driver is a server that calls
the controllers of the program. A client is an adapter that calls another
program.

The directory of the cell decides what the generator writes. A cell in
`src/driver/<name>` becomes a driver. A cell in `src/adapter/<name>_client`
becomes a client. The engine refuses a cell in any other directory.

The document defines the outside model, and the program has its own types in
`controllers.yaml`. The two models are never one type. The generated driver
converts between them, so a change inside the program cannot change the public
API without a refusal of the generator.

## Driver

The file `src/driver/rest/forge-dev.yaml` stands inside the cell, and the build
step points `src` at the directory `src/driver/rest`.

```yaml
name: greeter
kind: rest
language: rust
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/rest-rust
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

`calls` names the controller method that answers each operation of the document.
An operation without an entry and an entry without an operation are refused.

| Key of an entry | Holds |
|---|---|
| `method` | the controller and its method in `controllers.yaml`, such as `Greeting.create` |
| `request` | the name of a controller field and the name of its parameter or property |
| `reply` | the name of a controller field and the name of its property in the response |

The generator pairs two fields with the same name. `greetingId` and
`greeting_id` are the same name. `request` and `reply` are needed only for two
fields with different names.

The driver needs `controllers.yaml` beside `Cargo.toml`. The generator writes
four files into the cell.

| File | Holds |
|---|---|
| `mod.rs` | `HttpDriver`, `HttpDriverParts`, `HttpDriverConfig`, the router and one handler for each operation |
| `zz_generated_connection.rs` | the connection that stays open until the method has ended |
| `zz_generated_wire.rs` | one struct for each schema and the conversions to the types of the program |
| `zz_generated_cell.yaml` | the cell manifest that hexagonal-rust reads |

`new` takes the struct `HttpDriverParts` with these fields:

| Field | Content |
|---|---|
| `config` | `HttpDriverConfig` |
| `random_number` | a function that returns a random number |
| `now` | a function that reads the clock |
| one field for each controller, such as `note_controller` | the controller |
| `observability_controller` | the controller that records the metrics and traces |

The list `metrics` in the cell manifest tells main that the struct has the two
functions and the `ObservabilityController`. The random number creates the ids of a
request, and the clock measures its duration. The guide of hexagonal-rust describes
the metrics and traces under `Metrics and traces`.

`bind` opens the listener on
`config.addr`. `local_port` returns the port of the listener. `announce` prints
`LISTENING <port>`. `serve` runs until the server stops. hexagonal-rust writes
the main that calls these functions.

`stop_with` takes the receiver of a channel. After a message on this channel the
server accepts no new connection, answers every open request and ends. The key
`drains: true` in the cell manifest tells main that the driver has this function.

Each request gets a new request id with 16 characters. The answer carries the
request id in the header `x-request-id`, which replaces the header `traceparent` in
an answer. The server reads the trace id from the header `traceparent` of W3C Trace
Context. A request without a valid `traceparent` starts a new trace.

`wrap_with` takes a function that gets the `Router` of axum and returns another
`Router`. Main uses the function for the key `injectErrors` in `wiring.yaml`, so a
request can carry the wish for an error. The key `wraps: true` in the cell
manifest tells main that the driver has this function.

### Differences between the two models

The generator refuses each difference that `request` or `reply` does not
explain, and the message names both fields.

| Difference | Result |
|---|---|
| A parameter or a property of a request has no field in the input | refused |
| `reply` maps a field, and the answer has no field | refused, because the key has no effect |
| A field of the input gets no value | refused |
| A property of a response has no field in the answer | refused |
| A field of the answer has no property in the response | accepted, the client never sees the field |
| The types differ, or only one side is optional | refused |
| An `enum` of a request has a value that the type of the program lacks | refused |
| The type of the program has a value that the `enum` of a response lacks | refused |
| A response has an `enum` and the field of the program is any text | refused |

A method that answers a list fits a response whose schema has exactly one
property and this property is a list. A method that carries `changes: true` is
refused, because a server cannot show the changes and ask a person.

### Errors

Every error answer has the form of RFC 9457, the standard for errors of web
servers. The content type of the answer is `application/problem+json`. The server
gives three kinds of errors.

An entry below `errors` in `controllers.yaml` declares an error of your own:

```yaml
errors:
  memoIsUnknown:
    httpStatus: 404
    message: 'no memo has the title "{memoTitle}"'
  tooManyMemos:
    httpStatus: 429
    message: you wrote too many memos
    retryAfter: 1m30s
```

```json
{
  "type": "/errors/memoIsUnknown",
  "title": "Memo is unknown",
  "status": 404,
  "detail": "no memo has the title \"today\"",
  "memoTitle": "today"
}
```

| Field | Content |
|---|---|
| `type` | `/errors/` and the name of the entry |
| `title` | the name of the entry as words |
| `status` | `httpStatus` |
| `detail` | the text of `message` with its values |
| `memoTitle` | each value of `message` stands in its own field as a text |

`httpStatus` is a number from 400 to 599. A missing `httpStatus` is refused with
the line of the entry. A program without a REST server and without a gRPC server
sends no status, so the generator refuses `httpStatus` there.

`retryAfter` is optional and says how long a client waits before it tries again.
The server sends the number of seconds in the header `Retry-After`. The time has
whole seconds, such as `60s` or `1m30s`, and only an error with the status 429 or
503 can have the key.

The name of a value has at least three letters, and the name is not `type`,
`title`, `status`, `detail`, `instance` or `errors`.

The second kind is a wrong request. The answer lists every wrong value, so a client
can show all of them at once:

```json
{
  "type": "/errors/requestNotValid",
  "title": "Request not valid",
  "status": 400,
  "detail": "2 values of the request are wrong.",
  "errors": [
    {
      "type": "/errors/valueIsMissing",
      "detail": "The value homes/1/street is required.",
      "pointer": "#/homes/1/street"
    },
    {
      "type": "/errors/valueHasWrongForm",
      "detail": "The value limit must be an integer.",
      "parameter": "limit"
    }
  ]
}
```

`pointer` is the place of a value in the body, in the form of a JSON Pointer. `#`
is the whole body. `parameter` is the name of a parameter in the path or in the
query. The list holds at most 100 values and 16384 bytes, and `detail` always counts
all wrong values. A name in a place that has more than 64 letters ends with `...`.

The third kind is a standard error. The answer has only the standard name and the
status, because the reason is nothing that a client can change:

```json
{
  "type": "about:blank",
  "title": "Service Unavailable",
  "status": 503
}
```

| Status | Title | Reason |
|---|---|---|
| 401 | Unauthorized | the request has no ticket, or the ticket is not valid |
| 404 | Not Found | no operation has the path of the request |
| 405 | Method Not Allowed | no operation of the path has the method of the request, and the header `Allow` lists the methods |
| 408 | Request Timeout | the body did not arrive within `requestTimeLimit` |
| 413 | Content Too Large | the body is larger than 2097152 bytes |
| 415 | Unsupported Media Type | the content type is not `application/json` |
| 500 | Internal Server Error | an adapter failed |
| 503 | Service Unavailable | the database is busy for more than 5 seconds, the adapter `jwks` cannot load the keys of the login server, or the server works on `openRequests` requests already |

The driver prints the whole cause of a 500 and of a 503 to stderr. The client
never sees the cause.

An entry below `errors` cannot have the name `requestNotValid`, `valueIsMissing` or
`valueHasWrongForm`. The name of a standard error of HTTP, such as `conflict` or
`serviceUnavailable`, is refused too. Choose a name that says what happened, such as
`roomIsTaken`.

## Login

`x-auth: bearer` on an operation makes the driver read the ticket from the header
`Authorization: Bearer <ticket>`. The driver hands the ticket to the
`AuthenticationController` and gives the `Subject` of the ticket to the
controller method. The method carries `subject: true` in `controllers.yaml`. An
operation with `x-auth` and a method without `subject` are refused, and the
opposite pair is refused too.

A request without a ticket gets 401 with the header `WWW-Authenticate: Bearer`, and
no controller runs. A refused ticket gets 401 with the header
`WWW-Authenticate: Bearer error="invalid_token"`, and the driver prints the reason to
stderr. A verifier that cannot answer gives 500.

## Parameters

A parameter is a string or an integer, in the path or in the query. A name in
both places and a name that is declared twice are refused. A parameter in a
header or in a cookie, a response header and `parameters` directly below a path
are refused by name, because the engine generates none of them.

A missing required parameter, an integer that cannot be read and a parameter that
is not valid UTF-8, such as `/notes/%FF` or `/notes?after=%FF`, answer 400 with
the type `/errors/requestNotValid`. An entry of `errors` names each wrong parameter,
and the controller never runs. The server never replaces a wrong byte with the sign `�`.

```yaml
parameters:
  - name: after
    in: query
    schema:
      type: string
```

The driver never changes a text that a client sends. The controller gets every
string of a request body, of the query and of the path as the client sent the
string, with every space, tab and newline at its ends. A program that wants a
text without those characters removes them in the controller.

## Body of a request

The driver compares a body with its schema before the controller runs. A body of
another form answers 400 and the type `/errors/requestNotValid`. The list `errors`
names the place of every wrong value, such as `#/homes/1/street`, and says what the
place must hold. The answer never repeats a value that the client sent, because the
value can be a secret. The place holds the real keys of an object with free names.

A text that is no JSON answers 400 with the place `#`. A request without the content
type `application/json` answers 415. A body above 2097152 bytes answers 413, and the
server logs one line with the operation and this limit.

A request with more than 65536 bytes of headers gets status 431, also when its headers have
not ended yet. The address of the request counts as a part of the headers. The server logs one
line with this limit. No setting changes the number.

## Bounds

A string may declare the bounds `enum`, `minLength`, `maxLength` and `pattern`.
The driver checks the bounds of every path parameter, every query parameter and
every string of a request body before the driver calls the controller. A string
inside a named schema or inside an array is checked too. A bound applies to the
text as sent, so `minLength: 1` accepts a text of one space. A length counts
characters and never bytes. An optional value is checked only when the request
carries the value, and null is never checked.

A value outside a bound gives the type `/errors/requestNotValid`. An entry of
`errors` names the place and the bound, and the entry never repeats the value.

A `pattern` is a regular expression of JavaScript, as JSON Schema says. A pattern
without `^` and `$` matches a part of the text. The driver compiles each pattern
once with the crate `regex`. The engine translates a pattern, because Rust reads
some signs differently.

Declare `maxLength` beside every `pattern` of a request. The time of a check
grows with the length of the text and with the size of the pattern. The driver
checks the length first, so a text above `maxLength` never reaches the pattern.

| Pattern | Meaning in the driver |
|---|---|
| `\d` | the ASCII digits |
| `\w` | the ASCII letters, the ASCII digits and `_` |
| `\s` | the white space of JavaScript |
| `.` | every character except a line end of JavaScript |
| `$` | the end of the text, never the place before a last line break |

The engine refuses by name what the driver cannot check like JavaScript:

- a look ahead, a look behind, a back reference and a word boundary
- a group that is not `(`, `(?:` or `(?<name>`
- `\D`, `\W` and `\S` inside a character class
- an escape that names no character
- a count above 1000 and more than 50 nested groups, because the crate `regex`
  refuses a pattern that is nested too deeply
- a bound of a request inside an object without a name
- a bound of a request inside `allOf`, `anyOf`, `oneOf` or
  `additionalProperties`, also beside a type and also in a named schema
- a bound inside a schema of a request body that holds itself
- a bound on a property that is not a string
- an `enum` value that is not a string and an empty `enum`
- a negative length and a `minLength` above the `maxLength`

A bound on a schema that no request carries describes the text, and the driver
runs no check for the text. The generated client checks no bound.

## Formats and ranges

The driver checks the `format` of every parameter and of every value in a request
body. The driver also checks `minimum` and `maximum` of an integer and of a
number, and both limits belong to the right values. A wrong value gives the type
`/errors/requestNotValid`, and an entry of `errors` names the place. The check also
reaches the values of an object with free names and a schema that holds itself. JSON
has no NaN and no infinity, so the driver refuses both.

| Format | Type | A right value |
|---|---|---|
| `byte` | string | base64 with its `=` signs, such as `aGVsbG8=` |
| `date` | string | a day of the calendar, such as `2026-12-25` |
| `date-time` | string | a date, a capital `T`, a time and `Z` or an offset, such as `2026-12-25T09:30:00Z` |
| `uuid` | string | 32 hexadecimal digits in five groups, such as `0b7c6a52-94de-4e0f-9c3b-0123456789ab` |
| `int32` | integer | a number from -2147483648 to 2147483647 |
| `int64` | integer | every integer that the driver can read |
| `double` | number | every number |

The driver refuses a leap second such as `23:59:60Z`, although RFC 3339 allows
it.

The generated client checks the formats and the ranges of every answer. A wrong
answer gives the error `Runtime`, and the message names the place of the value. A
wrong event of a stream goes to stderr, and the client reads the next event.

The engine refuses by name:

- every other `format`, and a format on another type
- every key of a schema that the engine does not check, such as `maxItems` or
  `default`, and every misspelled key. The engine accepts the keys that only
  describe a schema: `title`, `description`, `example`, `examples`, `deprecated`,
  `externalDocs`, `$comment` and every key that starts with `x-`
- `minimum` and `maximum` on a type that is not `integer` or `number`, a limit
  with a fraction on an `integer`, and a `minimum` above the `maximum`
- `exclusiveMinimum` and `exclusiveMaximum`
- a format or a range of a request or of an answer inside an object without a
  name, and inside `allOf`, `anyOf` or `oneOf`

## Null and absent

A property allows null when its `type` lists `string` and `"null"`, or with `nullable: true`. The
driver keeps null apart from an absent property.

| Property in the document | Field in controllers.yaml | Rust type |
|---|---|---|
| required | `string` | `String` |
| required, allows null | `optional` with `string` below | `Option<String>` |
| optional | `optional` with `string` below | `Option<String>` |
| optional, allows null | `optional` with a second `optional` below, and `string` below the second one | `Option<Option<String>>` |

An absent required property is refused. For the last row, `None` is an absent
property and `Some(None)` is null. An optional property that does not allow null
reads a null as `None`. An `enum` on a property that allows null lists null too.

A url cannot carry null. A path parameter and a required query parameter that
allow null are refused by name.

## Shared components

A parameter, a request body and a response may be a `$ref` to
`#/components/parameters`, `#/components/requestBodies` and
`#/components/responses`. The engine generates the same files as for the inline
form. A target that does not exist is refused by name. A path that is a `$ref`
and a schema that is only a `$ref` are refused by name.

## Streams

An operation whose response has the content `text/event-stream` answers a stream.
The operation is a GET without a request body, and its controller method has the
key `stream`. The driver sends each event as one `data:` frame until the receiver
of the controller ends or the client goes away. The driver sends a comment frame
after 15 seconds without an event, so the driver notices a client that went away.

```yaml
responses:
  "200":
    description: One event for each new chat line
    content:
      text/event-stream:
        schema:
          $ref: "#/components/schemas/ChatLine"
```

The events of a store come from one list that all clients share. The size of this list
is `keptEvents` in `wiring.yaml`, and the guide of `hexagonal-rust` describes the key.
Each event of a store has the line `id:` with its position in the list:

```text
id: 5b1f09c2d7a4e683-812
data: {"chatId":"chat-1","text":"hello"}
```

- **A client that connects again continues after its last event.** The client sends the
  last `id` in the header `Last-Event-ID`, and a browser does so by itself. The driver
  first sends an `id` without an event, so a client without an event can continue too.
- **A client that is too far behind gets the event `reset`.** The list no longer holds the
  next event of this client. The client reads the state again with a normal request, and
  the stream goes on with the new events. The server logs one line such as
  `the stream watchNotes is 1200 events behind and must read the state again`. The number
  counts the events of all keys of the store.
- **A restart of the server also gives a `reset`.** The list is in memory, so the first part
  of the `id` is different after each start.
- **The `id` shows how busy the store is.** The number counts the events of all keys, so a
  client of one chat can see how many events all chats had since the start of the server.
- **Each copy of a program has its own list.** A client that moves to another copy gets a
  `reset`. A stream never sends the events of writes in another copy.

```text
event: reset
id: 5b1f09c2d7a4e683-2012
data: {}
```

A client opens the stream first and reads the state second. An event between both steps is
then not lost. The client can get an event that the state already contains.

## Many requests at the same time

The key `openRequests` in `wiring.yaml` is required for each server. It is the
largest number of requests that this server works on at the same time:

```yaml
binary: memo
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
count, so they answer when every place is in use.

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

The server logs no line when a client sends the start of a second request together with
the end of the first one and then stops. The connection still ends in time.

The limit ends no method, because the request has arrived completely before the method
starts. The limit also ends no event stream, not even when the client reads none of its events.

A request that arrived completely runs to its end, also when its client closes the
connection. The server keeps the connection open until the method has ended. A
request that arrived only in part never runs.

When a client sends several requests in one write and closes the connection, the
server runs the first request and can drop the later ones. A client that needs all
of them must read every answer before it closes the connection. Go servers behave
in the same way.

A server behind the program that never answers cannot block a request without an
end, because each generated client has a `timeLimit`.

A client that opens a stream and never reads needs no memory for the events of a store,
because all streams share one list with a stated size. The section Streams describes
the list.

The server can answer before it has read the complete text of a request, for example
with 401, 404, 405, 413 or 415. This answer has the header `Connection: close`.

When the login of the client is valid, or when the operation needs no login, the server reads
the rest of the text after its answer and throws the rest away. A client that is still sending
then gets its answer. The server closes the connection when the text has arrived or when the
`requestTimeLimit` is over. In the second case it logs one line. The request counts below
`openRequests` until then. When the server stops, it does not wait for the rest of such a text
and logs one line for each of them. The same happens to a text for an operation without a request
body, because no method reads the text.

In all other cases the server throws away at most 262144 bytes and closes the connection at
most 500 milliseconds after its answer. The server logs one line when it drops such bytes and
the client keeps the connection open.

- A client without a valid login can lose its 401 when it still sends 500 milliseconds later.
  This short wait keeps strangers from using up the places of `openRequests`.
- The same is true for status 404 of an unknown path and for status 405.
- When the limit of `openRequests` is reached, a client that is still sending can lose its 503.
- After status 408 the time for the text is over.

An operation without a login gives no such protection. Any client can hold a place there with
a slow text until the `requestTimeLimit` is over.

Go servers behave in the same way, but they log no line about dropped bytes.

When open connections use up the limit of open files, the server accepts no new
connection, and the health checks do not answer either. The server then pauses for 1 second
before it tries again and logs one line for each pause. The guide of hexagonal-rust
lists every fixed number in one table.

A program needs up to one thread for each open request, one for each CPU and a few
more. An open event stream needs no thread. The sum of `openRequests` of all servers
gives the largest number of threads for requests. Each port of the kind `callInParallel`
adds up to `maxConcurrentCalls` threads. A limit of threads or processes, for example
`pids.max` in a cluster, must be higher than the sum of all these numbers. Below it, the
open requests can take every thread. The program then answers no request any more, but
`/healthz` still answers 200.

A method can wait for a database or for another server without stopping other
requests, because the driver runs it with `tokio::task::block_in_place`. This
function panics in a runtime with one thread. A test that starts the driver
needs `#[tokio::test(flavor = "multi_thread")]`.

## Client

The file `src/adapter/identity_client/forge-dev.yaml` makes a client for the
program whose document it names.

```yaml
name: greeter
kind: rest
language: rust
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/rest-rust
openapi:
  specPath: ../../../.forge/spec-cache/identity.v1.yaml
```

The name of the directory ends with `_client`, and this name gives the port. The
directory `identity_client` gives the port `IdentityClient`, the adapter
`IdentityRestClient` and the messages in `src/types`. A controller lists the port
under `ports` and never sees HTTP. A client has no key `calls`, because a client
calls no controller.

Each operation becomes one method with one request message and one reply message.

| Operation | Message |
|---|---|
| a request body and no parameter | the schema of the body |
| any parameter, or no request body | `<Operation>Request` with the parameters and the properties of the body |
| a response without content | `<Operation>Reply` without fields |

An `enum` of the other program is a text in a message, so a new value of the other
program breaks no client.

The configuration key `base_url` holds the address of the other program.

A client that runs inside of a request sends the header `traceparent` with the trace
id of this request, so one trace covers both programs. A client of a command sends no
`traceparent`, and the other program starts a new trace.

The client encodes each text of a path parameter, so an id with a slash reaches the
right operation. The texts `.` and `..` have a meaning in a path, and the client
refuses both with the type `requestNotValid` before it sends anything.

The client repeats a failed `GET` up to two times. The client waits 100 ms before
the second try and 200 ms before the third try. A failure that can pass is a lost
connection, an answer that breaks off, the status 429 and a status of 500 or more.
Another method never runs twice, because a creation or a deletion could happen
twice. A stream is not repeated either.

The key `timeLimit` in `wiring.yaml` is required for each client. It is the
longest time of one call together with all repeated calls, and there is no default:

```yaml
binary: memo
ports:
  IdentityClient:
    adapters:
      identity_client:
        adapterPolicy:
          defaultOperation:
            timeLimit: 5s
          maxConcurrentCalls: 20
```

A call without an answer in this time is a `Runtime` error. The client also logs
one line with the operation and the time limit. For a stream, the time limit ends
when the server accepts the request, so an open stream has no time limit. An
operator changes the time with `--identity-client-default-operation-time-limit`.

The key `maxConcurrentCalls` is optional and limits the calls of the client that run at
the same time. The next call waits until another call ends, and the waiting time counts as
a part of `timeLimit`. When such a call has no answer in time, its log line also tells how
long the call waited for a free place. An open stream occupies no place. An operator
changes the number with `--identity-client-max-concurrent-calls`. A client without the
key makes every call at once.

The error of a client has two variants. `Refused` holds the `error_type` and the
message of the other server. A controller compares `error_type` with a name:

| Answer of the other server | `error_type` |
|---|---|
| `type` is `/errors/memoIsUnknown` | `memoIsUnknown` |
| `type` is `about:blank` or is missing | the standard name of the status, such as `notFound` for 404 or `serviceUnavailable` for 503 |
| `type` is any other address | the whole address |

The message is `detail`, followed by the `detail` of each entry in `errors`. An
answer without `detail` gives its `title`. The client itself gives `Refused` with the
type `requestNotValid` for the texts `.` and `..` in a path. Every other failure is
`Runtime`: the server is not reachable, the answer is a standard error with the
status 500, or the content type of the answer is not `application/problem+json`.

A client never replaces a byte that is not valid UTF-8. Such an answer is a
`Runtime` error. The client drops such an event of a stream and logs one line.

The client follows up to ten redirects on the same server. A redirect to another
scheme, host or port is a `Runtime` error with both addresses. The client sends no
token, password or text to the other server.

A client whose document has `x-auth` takes the port `TokenSource` and sends its
token. A failure of the `TokenSource` is a `Runtime` error. A method of a
client blocks its thread inside the tokio runtime, so a controller stays a plain
function. A stream method gives `Events` from `crate::types::event_stream`. The client
reads the next event from the network only after your program took the last one. The event
`reset` of the server arrives as `NoEvent::Reset`.

## Crates in Cargo.toml

A driver needs `axum`, `serde`, `serde_json`, `thiserror` and `tokio`. A driver
with a stream needs `http-body-util` with the feature `channel`. A driver with a
`pattern` needs `regex`. A client needs `reqwest` with the feature `json`,
`serde`, `serde_json`, `thiserror` and `tokio`. The generator refuses a missing crate by name.
The guide of hexagonal-rust shows the feature that lists each crate.
