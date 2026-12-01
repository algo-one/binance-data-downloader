# Code review — 2026-12-01

- **Command:** `/code-review high . --max-findings all`
- **Target:** the whole project, at commit `2993fc1` (branch `main`)
- **Result:** 8 findings — 5 🔴 Important, 3 🟡 Nit

This review checked correctness and the `CLAUDE.md` rules. It did **not** check
the code against the ten correctness requirements in `docs/architecture.md` or
the cache invariants in `docs/caching.md`. That is a separate follow-up step.

## Status

| # | Severity | Location | Summary | Status |
| --- | --- | --- | --- | --- |
| 1 | 🔴 Important | `internal/vision/retry.go:272` | Retries before a long `Retry-After` ends | Open |
| 2 | 🔴 Important | `loader.go:655` | Calling the Loader inside a `Stream` loop can deadlock | Open |
| 3 | 🔴 Important | `cache.go:389` | Network timeout reported as a foreign cancellation | Open |
| 4 | 🔴 Important | `internal/vision/klines.go:189` | REST 403 (WAF limit) reported as an invalid request | Open |
| 5 | 🔴 Important | `cache.go:279` | Cache cannot self-repair a damaged archive on disk | Open |
| 6 | 🟡 Nit | `restapi.go:266` | Some errors wrap no sentinel | Open |
| 7 | 🟡 Nit | `cache.go:1019` | File-I/O functions take no context | Open |
| 8 | 🟡 Nit | `cmd/bmd/download.go:492` | `time.Now()` read inside logic | Open |

---

## 1. 🔴 Retries before a long `Retry-After` ends

**Location:** `internal/vision/retry.go:272`

**Problem.** When Binance asks for a wait longer than 30 s, the client retries
before that wait ends. `retryAfterDelay` cuts the `Retry-After` value down to
`maxRetryAfter` (30 s), and `doWithRetry` then sends the request again. The
comment above `maxRetryAfter` says that past the cap the code should fail and
let the caller decide, but the code does not fail.

**Failure scenario.** The REST API answers 429 with `Retry-After: 50`.
`doWithRetry` sleeps about 30 s and sends again while the weight window is still
closed, and gets another 429. It does this for up to 4 attempts per call, and
each worker does the same. Binance's documented rule is that ignoring 429s leads
to an automatic IP ban (HTTP 418), which can last from minutes to days.

**Fix.** When the `Retry-After` value is above the cap, stop retrying and return
the 429 (or a `RateLimitError` that keeps the full `RetryAfter`), so the
loader's pause gate takes over.

## 2. 🔴 Calling the Loader inside a `Stream` loop can deadlock

**Location:** `loader.go:655`

**Problem.** Calling the same Loader from inside a `Stream` loop can hang
forever. A worker keeps its semaphore permit until the consumer takes its
candles. So while the loop body runs, up to `concurrency` finished workers of
that stream hold every permit. Any `Fetch`, `Stream` or `Available` call made
from inside the loop then blocks for good in `sem.acquire` (first in
`resolveUnderLimit`).

**Failure scenario.** Concurrency is 8 and stream A has 20 chunks. The code does
`for k := range l.Stream(ctx, daily) { l.Fetch(ctx, minuteReqFor(k)) }`. After
chunk 0 is consumed, chunks 1 to 8 finish and block in `out[i] <- klines` while
holding all 8 permits. The inner `Fetch` waits in `resolveUnderLimit` and never
gets a permit. Unless `ctx` is cancelled, the program deadlocks.

**Fix.** Document that the Loader must not be called again from inside a
`Stream` loop. Or let a worker give back its permit once its chunk is fetched,
and limit memory in another way (for example a separate buffer bound).

## 3. 🔴 Network timeout reported as a foreign cancellation

**Location:** `cache.go:389`

**Problem.** A real network timeout is reported as "abandoned by other callers'
cancellations". `isForeignCancellation` treats any error that matches
`context.DeadlineExceeded` as someone else's cancel. But `net/http`'s
`Client.Timeout` error also matches `context.DeadlineExceeded` through
`errors.Is`, even when the caller's own context is still live. Such a load is
retried twice more (each try is a full `doWithRetry` cycle). Then the code
returns an error that drops the cause, because it uses `.Error()` and not `%w`.

**Failure scenario.** The caller uses
`WithHTTPClient(&http.Client{Timeout: 20*time.Second})` and a slow archive
download times out. That makes 3 singleflight rounds of 4 HTTP attempts each,
about 12 slow attempts. The final error says
`abandoned 3 times by other callers' cancellations`, and
`errors.Is(err, context.DeadlineExceeded)` is false, so the caller cannot tell
that it was a timeout.

**Fix.** Count it as foreign only when the error came from the shared context
(for example, check the leader's `ctx.Err()` or wrap it with a marker). Wrap the
last error with `%w`.

## 4. 🔴 REST 403 (WAF limit) reported as an invalid request

**Location:** `internal/vision/klines.go:189`

**Problem.** A 403 from the Binance REST API is reported as an invalid request,
not as a rate limit. `statusCause` maps every status below 500 to
`ErrBadRequest`, and `translateVisionError` turns that into
`ErrInvalidRequest`. Binance documents 403 as a WAF-limit violation, so the
loader never pauses and the caller is told the request is malformed.

**Failure scenario.** Heavy REST paging trips the Binance WAF and the server
returns 403. The chunk fails at once with an error wrapping
`ErrInvalidRequest`, the whole `Stream` ends, and the user is led to look for a
problem in their `Request`.

**Fix.** Map 403 from the REST API to a `RateLimitError` (or at least to its own
sentinel), so `Loader.pause` handles it.

## 5. 🔴 Cache cannot self-repair a damaged archive on disk

**Location:** `cache.go:279`

**Problem.** When the parquet is missing or stale and the sidecar plus archive
exist, `ensureArchive` trusts the on-disk ZIP without checking its hash, and
`build` decodes it. If the ZIP is damaged (zip CRC failure, truncation),
decoding returns `ErrCorruptArchive`. That error goes up as is, so every later
read fails the same way until the user runs `bmd verify -rm`.

**Failure scenario.** `BTCUSDT-1m-2024-01.zip` has bit rot, and a `CodecVersion`
bump makes its parquet stale. Every `Fetch` that covers January 2024 now fails
with `ErrCorruptArchive`, although Binance still serves a good copy.

**Fix.** When `build` fails with `ErrCorruptArchive` or a checksum error on a
local archive, delete the archive and sidecar and download again once.

## 6. 🟡 Some errors wrap no sentinel

**Location:** `restapi.go:266` (also `cache.go:360`, `cache.go:373`)

**Problem.** Some returned errors wrap no sentinel, so callers cannot classify
them. Examples: the `maxRESTPages` error in `restapi.go:266`, the
`"abandoned %d times"` error in `cache.go:360`, and the
`"unexpected result type"` error in `cache.go:373`.

**Rule broken.** `CLAUDE.md`: "Errors are sentinels in `errors.go`, wrapped with
`%w`, compared with `errors.Is`."

**Failure scenario.** A caller doing
`errors.Is(err, binancedata.ErrInvalidRequest)` after a too-large REST range
gets false.

**Fix.** Wrap a sentinel from `errors.go` with `%w` (for example
`ErrInvalidRequest` for the page cap), and wrap the last cause in the cache
retry error.

## 7. 🟡 File-I/O functions take no context

**Location:** `cache.go:1019` (also `verifyArchive` at 973, `archivePrunable` at
1899, `readSidecar`, `writeAtomic` at 679, and the CLI's `writeFileAtomically`)

**Problem.** Several file-I/O functions take no context. `hashFile` reads a
whole archive with `io.Copy`, which can be hundreds of MB for `1s` data.

**Rule broken.** `CLAUDE.md`: "Every function that does I/O takes
`ctx context.Context` first."

**Failure scenario.** A Ctrl-C during `bmd verify` waits until the current
archive is fully hashed. `func hashFile(path string) (string, error)` reads a
whole file and cannot be cancelled.

**Fix.** Pass `ctx` as the first parameter and check it in the copy loop (for
example with a ctx-aware reader).

## 8. 🟡 `time.Now()` read inside logic

**Location:** `cmd/bmd/download.go:492`

**Problem.** `buildRequests` reads the wall clock inside logic to set the
default `End` (`to := time.Now().UTC()`). The comment says this is on purpose,
but the project rule has no exception for it. Also, every request in a
multi-download shares that one instant, so later sequential downloads miss
candles that closed during the run.

**Rule broken.** `CLAUDE.md`: "Time is injected into *logic*, never read from
`time.Now()` inside it."

**Fix.** Inject a clock into `buildRequests` (as the loader does with
`withClock`), or record the exception in `CLAUDE.md`.

---

## Next steps

1. Check the code against the ten correctness requirements in
   `docs/architecture.md` and the cache invariants in `docs/caching.md`. Add
   any new findings here.
2. Fix the 🔴 Important findings first. Update the **Status** column as each
   one lands.
3. Run `mise run ci` after each fix.
