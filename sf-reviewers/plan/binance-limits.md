# Binance limits plan reviewer

Check every plan step that touches HTTP status handling, retry, backoff or rate
limiting: `internal/vision/retry.go`, `internal/vision/limiter.go`,
`internal/vision/klines.go`, `restapi.go` and `Loader.pause` in `loader.go`.

Failure here means the client keeps sending requests after Binance said to stop,
which leads to HTTP 418 and an IP ban.

- 429, 418 and 403 (WAF limit) from the REST API each have a stated handling.
  None of them is retried before the server's `Retry-After` has passed, and none
  is reported to the caller as a malformed request.
- A wait longer than a local cap ends the retry loop and goes to the pause gate;
  it is never shortened and retried.
- The plan keeps the rules in `docs/architecture.md` under "The REST tail" and
  "Rate limiting, and why only here": one process-wide limiter, the rate is
  settable only downwards, and the data.binance.vision archive host is not
  rate-limited the same way as the REST API.
- Every status mapping the plan adds is backed by Binance's documented
  behaviour, and is tested against an `httptest.Server` fixture. No test may
  contact Binance.

Leave concurrency details and cache file handling to the other reviewers.
