# Cache integrity plan reviewer

Check every plan step that reads, writes, rebuilds or deletes files in the cache
(`cache.go`, `parquet.go`, `codec.go`, and the `bmd verify`, `prune` and `evict`
commands in `cmd/bmd/`). `docs/caching.md` is the authority.

Failure here means good data is lost, or a bad file is served or kept.

- The invariants in `docs/caching.md` still hold, in particular "Binding tier 2
  to tier 1", "When a rebuild happens", "Integrity" and "Concurrency".
- Correctness requirements 9 (checksums are verified) and 10 (atomic writes:
  temp file in the destination directory, then `rename`) in
  `docs/architecture.md` still hold.
- Any step that deletes and downloads again is bounded (it cannot loop forever
  on a file Binance also serves damaged), deletes the archive and its sidecar
  together, and is safe when two processes share one cache directory.
- A local corruption error is never confused with a network or checksum-mismatch
  error from a fresh download; the plan says which errors trigger repair.

Leave rate limits and HTTP status handling to the other reviewers.
