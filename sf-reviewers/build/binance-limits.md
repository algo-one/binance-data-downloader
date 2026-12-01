# Binance limits reviewer

Check changed code in `internal/vision/` (`retry.go`, `limiter.go`,
`klines.go`, `client.go`), `restapi.go`, and `Loader.pause` in `loader.go`.

Failure here means the client keeps sending requests after Binance said to stop.
That leads to HTTP 418 and an IP ban, which also hits any trading process on the
same machine.

- 429, 418 and 403 from the REST API never lead to a retry before the server's
  `Retry-After` has passed. A wait above the local cap stops the retry loop and
  goes to the pause gate; it is never shortened.
- None of these statuses is reported to the caller as `ErrInvalidRequest`.
- All REST calls go through the one process-wide limiter, and each spends the
  right weight (`KlinesWeight`).
- The archive host (data.binance.vision) and the REST API keep their separate
  rules, as `docs/architecture.md` describes under "The REST tail".
- Each changed status path has a test against an `httptest.Server` with a
  committed fixture. No test contacts Binance.

Changes to the limiter constants or retry counts are owner decisions; flag them
if the plan did not list them for approval.
