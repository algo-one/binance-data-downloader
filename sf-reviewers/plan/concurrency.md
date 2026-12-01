# Concurrency plan reviewer

Check every plan step that touches goroutines, channels, the `Loader` semaphore
(`loader.go`), the pause gate, or the cache's `singleflight` group (`cache.go`).

- For each permit, lock or channel the plan adds or moves, the plan says who
  acquires it, who releases it, and on which path (success, error, cancel). A
  step that can hold a permit while waiting on a consumer or on another permit
  is a deadlock; flag it.
- Context ownership is explicit: the plan separates the caller's `ctx`, the
  shared `singleflight` context and an `http.Client.Timeout`, and says which one
  an error came from before it is classified.
- Correctness requirement 5 in `docs/architecture.md` still holds: the in-flight
  key is registered before any concurrency limit is acquired.
- Each fix to a hang or race names a test that would fail before the fix. Tests
  use `testing/synctest` where no `httptest.Server` is involved, or an injected
  clock where one is.

Leave error wrapping, naming and general test quality to the general reviewer.
