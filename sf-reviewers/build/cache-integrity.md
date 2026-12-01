# Cache integrity reviewer

Check changed code that reads, writes, rebuilds, verifies or deletes cache
files: `cache.go`, `parquet.go`, `codec.go`, and `cmd/bmd/verify.go`,
`prune.go`, `evict.go` and `cache.go`. `docs/caching.md` is the authority.

Failure here means good data is lost, or a damaged file is served or kept.

- Every write goes to a temp file in the destination directory, then `rename`
  (requirement 10 in `docs/architecture.md`). No path leaves a torn file.
- Checksums are verified, not only stored (requirement 9).
- A delete removes the archive and its sidecar together, only for the file that
  failed, and a repair is bounded: it cannot loop on a file Binance also serves
  damaged.
- Local corruption, a checksum mismatch on a fresh download, and a network error
  stay distinct errors, and only the intended one triggers repair.
- Two processes sharing one cache directory stay safe ("Concurrency" in
  `docs/caching.md`).
- A change to the Parquet schema, writer settings or footer metadata bumps
  `CodecVersion` in `codec.go`, and the bump is an owner decision.

Leave HTTP status handling and goroutine design to the other reviewers.
