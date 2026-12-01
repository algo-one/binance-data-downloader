# Go conventions reviewer

Check changed Go code and tests against the rules in `CLAUDE.md`. Skip what
`golangci-lint` already enforces (`errorlint`, `noctx`, `bodyclose`, `gosec`,
formatting); `mise run ci` catches those.

- A new or changed error wraps a sentinel from `errors.go` with `%w` and keeps
  its cause with `%w`, never `.Error()` or `%v`. Callers can classify it with
  `errors.Is`.
- Every function that does I/O, including file I/O, takes `ctx
context.Context` first, and a long read or copy can be cancelled.
- Logic never calls `time.Now()`; time is injected. Delays and backoff are tested
  in a `testing/synctest` bubble; tests that drive an `httptest.Server` use an
  injected clock.
- Prices and volumes are `udecimal.Decimal`, never `float64`.
- Nothing needs Go newer than 1.25; the `go` line in `go.mod` did not move.
- Tests are table-driven, use committed fixtures under `testdata/`, and never
  contact Binance. Each fixed bug has a test that fails without the fix.
- An exported change in the root package was listed for owner approval.
