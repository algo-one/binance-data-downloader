# Changes requiring owner approval

These changes need Ivan's explicit approval before they are built. Each one
either breaks a promise to users, changes how hard we hit Binance, risks user
data on disk, or weakens a project rule. A change that only fixes a bug inside
the existing contract does not need approval.

## Public library API

The library is tagged (`v0.1.0` to `v0.1.2`), so the root package is a promise
to importers.

- Add, remove or rename an exported identifier in the root package (types,
  functions, methods, constants, `Option` constructors, error sentinels in
  `errors.go`).
- Change the signature of an exported function or method.
- Change which sentinel an existing error wraps, so that an `errors.Is` check a
  caller already relies on starts or stops matching.
- Change a documented default (cache directory, concurrency, rate) or the
  documented behaviour of `Fetch`, `FetchAll`, `Stream`, `Available`,
  `CacheUsage`, `PruneArchives` or `EvictCache`.

## Dependencies and the Go floor

- Add or remove a direct dependency in `go.mod`, or upgrade one to a new major
  version.
- Any change that moves the `go` directive in `go.mod` (now `1.25.0`), whether
  on purpose or because a dependency pulled it up.
- Change the toolchain pinned in `mise.toml`.

## Traffic to Binance

Getting this wrong gets the user's IP banned (HTTP 418), including any trading
process on the same machine.

- Change `DefaultWeightPerSecond`, `DefaultBurst`, `WeightLimitPerMinute` or
  `KlinesWeight` in `internal/vision/limiter.go`.
- Change `defaultConcurrency` in `options.go`.
- Change the retry policy in `internal/vision/retry.go`: number of attempts,
  backoff, `maxRetryAfter`, or which HTTP statuses are retried.
- Change how 403, 418 or 429 responses are classified, or when the `Loader`
  pause gate triggers.
- Call a new Binance endpoint or host.

## Cache on disk

Users keep years of downloaded data in this cache.

- Add code that deletes or overwrites cache files automatically, outside the
  explicit `bmd verify -rm`, `bmd prune` and `bmd evict` commands and their
  library methods.
- Change the cache layout: directory structure, file names, the sidecar
  format, or the default cache directory.
- Change the Parquet schema, the writer settings in `parquet.go`, or the
  footer metadata.
- Bump `CodecVersion` in `codec.go`. This forces every user to rebuild every
  cached file.
- Relax checksum verification or atomic writes (correctness requirements 9 and
  10 in `docs/architecture.md`).

## Command line (`bmd`)

- Add, remove or rename a command, flag or environment variable (such as
  `BMD_CACHE_DIR`).
- Change an exit status in `cmd/bmd/main.go`.
- Change the columns, order or formatting of `csv`, `json` or `parquet`
  output, or move output between stdout and stderr.

## Numbers

- Use any type other than `udecimal.Decimal` for a price or volume, anywhere.

## Project rules and tooling

- Add an exclusion to `.golangci.yml`, or disable a linter.
- Change `.github/workflows/ci.yml`, the `mise` tasks, or `.goreleaser.yaml`.
- Delete, skip or weaken an existing test.
- Change `CLAUDE.md`, the correctness requirements in `docs/architecture.md`,
  or the invariants in `docs/caching.md`.

## Scope

- Add support for anything other than spot klines (futures, other data types),
  or change one of the three extension points listed in
  `docs/architecture.md`.
