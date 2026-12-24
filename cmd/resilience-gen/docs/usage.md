# resilience-gen

One of forge-dev-codegen's composable concern engines: it fills a
`kind: resilience` cell in any of the four languages with the resilience module,
identical to what the repo-level CLI emits - one template, one renderer,
two addresses.

```yaml
name: my-resilience
kind: resilience
language: go
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/resilience-gen
```

A repo composes exactly the concerns it wants: each concern is its own
engine, consumed in place by the module directory that holds the emitted
file. The `generate` tool takes the normalized forge-dev model and
answers files; forge-dev core writes them.

## Rules that every language follows

Go, Rust, Python and TypeScript behave the same under failure. The test in
`internal/concerns/resilience_test.go` runs the breaker cases in all four.

- **Retry.** Only a transport error, a 5xx or a 429 deserves another attempt.
  A transport error has the status 0. Any other 4xx is never retried, because
  the same request fails again and only burns the budget.
- **Backoff.** Attempts count from zero, so attempt 0 is the first call and
  waits 0. Attempt 1 is the first retry and waits `base`. The wait before
  attempt `n` is `base * 2^(n-1)` for every `n` above 0, limited by the
  maximum. The wait has no random part, because a random wait cannot be
  compared across languages.
- **Circuit breaker.** A circuit breaker stops calls to a service that fails.
  The breaker opens after N consecutive failures and refuses every call until
  the pause ends. After the pause, calls pass until one of them fails, and
  this failure starts the next pause. One success sets the count to 0, also
  during the pause, and the pause ends at once.
- **Slow calls.** A call that started earlier and fails during the pause counts
  as a failure, but does not extend the pause.
- **Parallel calls.** One breaker serves many parallel calls. Go, Rust and
  Python protect the count with a lock. TypeScript needs no lock, because one
  thread runs each method to its end.
