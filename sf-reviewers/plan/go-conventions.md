# Go conventions plan reviewer

Check that the plan keeps the rules in `CLAUDE.md`, and that each changed
behaviour has a test that follows them.

- New or changed errors wrap a sentinel from `errors.go` with `%w`, keep their
  cause with `%w` (not `.Error()`), and are compared with `errors.Is`.
- Every new or changed function that does I/O takes `ctx context.Context` first,
  and a long read or copy can be cancelled.
- Logic does not call `time.Now()`; time is injected. Delays and backoff are
  tested in a `testing/synctest` bubble; tests driving an `httptest.Server` use
  an injected clock.
- Prices and volumes stay `udecimal.Decimal`, never `float64`.
- Nothing needs Go newer than 1.25, and no dependency change raises the `go`
  directive in `go.mod` without saying so.
- Tests are table-driven, use committed fixtures, and never contact Binance.
- A public API change in the root package is called out as one.
