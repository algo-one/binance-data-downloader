# Caching

> **Status:** live as of Stage 5. `cache.go` holds the tiers, the atomic writes
> and the walks, `cache_publish.go` the locked load and tier-1 publication,
> `internal/cachefs` the per-entry locks, `parquet.go` the schema and the footer
> stamp, and `CodecVersion` lives in `codec.go`. Everything below is
> implemented; the measurements are from the code rather than from estimates
> that preceded it. The sharing, publication and repair sections were added by
> the December 2026 review fixes.

## The problem

This library is embedded in a backtesting framework, so the same historical
range is read on every run. Measured on a real `BTCUSDT-1m-2024-01.zip`
(44,640 rows, 2.2 MB compressed):

| Step | Cost |
| --- | --- |
| deflate decompression alone | ~40 ms |
| decompress + split all 12 CSV fields | ~150 ms |
| udecimal parsing (8 fields × 44,640 rows @ ~38 ns) | ~14 ms |

A realistic Go implementation lands around **60–70 ms per symbol-month**. That
is ~4 s per symbol for five years of one-minute data, or **~40 s of startup for
ten symbols — on every single backtest run.**

**Measured, now that the decoder exists (Stage 3):** 1.39 µs per row on the same
machine, so a 44,640-row month decodes in **~62 ms**. The estimate above was made
before the code was written and the code landed inside it, so the rest of this
document rests on a measurement rather than a projection.

Downloading is not the problem; re-parsing is.

## Two tiers

**Tier 1 — the raw ZIP plus its `.CHECKSUM`.** Byte-for-byte what Binance
served. Never re-downloaded once stored, re-verifiable forever, no schema of our
own, no dependency. This is the source of truth.

**Tier 2 — a Parquet file derived from tier 1.** This is what reads actually
hit. Columnar, so a backtest that only needs OHLCV skips the taker-volume
columns entirely; snappy decompresses far faster than deflate; and there is no
text parsing at all.

Disk cost is roughly 2×, about 5 MB per symbol-month. Parquet being readable by
other tools is a free bonus, not a design driver.

## Layout

```
cache/
└── spot/klines/BTCUSDT/1h/
    ├── monthly/
    │   ├── BTCUSDT-1h-2024-01.zip
    │   ├── BTCUSDT-1h-2024-01.zip.CHECKSUM
    │   └── BTCUSDT-1h-2024-01.parquet
    └── daily/
        ├── BTCUSDT-1h-2026-08-16.zip
        ├── BTCUSDT-1h-2026-08-16.zip.CHECKSUM
        └── BTCUSDT-1h-2026-08-16.parquet
```

## Schema

Every decimal column is written as a **fixed `decimal128(38, 8)`** — one schema
for every market and every symbol.

The measured worst case across BTC, PEPE, SHIB, BONK, FLOKI, DOGE and both
futures markets is 20 significant digits and 8 decimal places, so 38 digits of
precision leaves large headroom. Fixing the schema matters: an inferred
per-file precision lets two cached files disagree about the same column, and
every reader then has to reconcile them.

## Binding tier 2 to tier 1

The interesting part. A cached Parquet is only usable if it was built from the
archive still sitting next to it, *and* by the same conversion code. Both facts
are recorded in the Parquet footer at build time
(`parquet.KeyValueMetadata` on write, `(*parquet.File).Lookup` on read):

```
bmd.source.sha256  = <SHA-256 of the source ZIP, i.e. Binance's own checksum>
bmd.source.file    = BTCUSDT-1h-2024-01.zip
bmd.codec.version  = 1
bmd.rows           = 44640
```

The read path's validity rule:

```
parquet is usable  ⟺  footer["bmd.source.sha256"] == sha from the .CHECKSUM sidecar
                   ∧  footer["bmd.codec.version"] == current CodecVersion
```

**Cost of a cache hit:** read the ~90-byte `.CHECKSUM` file and the Parquet
footer (one seek to end of file), then the rows. On a hit **the ZIP is never
opened and never re-hashed** — re-hashing it on every read would defeat the
entire point. `TestCacheHitDoesNotReadTheArchive` proves it by replacing the
archive with garbage and requiring the read to succeed anyway.

Measured on an Apple M1 Pro, for one symbol-month of `1m` candles (44,640 rows):

| | |
| --- | --- |
| Decode the ZIP (Stage 3, the baseline this replaces) | ~62 ms |
| Read the Parquet | **6.1 ms**, 479 allocations |
| Build the Parquet, once per archive | 15 ms on top of the decode |

So a hit is about **ten times cheaper** than re-parsing, which is the margin
that makes a second copy on disk worth having.

### The rows are read a column at a time

That margin was not there in the first implementation, and the difference is
worth recording because it very nearly sank the design.

parquet-go's `GenericReader` reconstructs one Go struct per row through
reflection. Reading the same month that way took **26.5 ms and 99,573
allocations** — against 62 ms to parse the CSV. A cache twice as fast as the
work it replaces does not earn a second copy of the data, a second format, and
a dependency.

Reading each column as one contiguous run instead — `parquet.Int64Reader` for
the two timestamps and the trade count, `parquet.BE128Reader` for the eight
decimals, straight into the `Kline` fields — takes 6.1 ms and 479 allocations.
Same file, same library, 4.3× apart. The column layout is what makes it
possible: 44,640 open times sit together on disk, so a run of one type is
copied in bulk rather than assembled a field at a time.

Both typed readers are an optimisation parquet-go offers rather than a
guarantee it makes, so `readPage` falls back to the generic `ValueReader` for a
page encoded some other way. The fallback is slower and correct, which is the
right trade for a path whose purpose is that a library upgrade cannot turn into
a cache that refuses to read itself.

Reading positionally is only safe because the file's schema is checked against
the expected column names *and* their physical types before any value is read.
A column order that shifted by one would put the high price in the low price's
field, and every value would still parse — the quietest possible bug, and the
same class the twelve named CSV column constants in `codec.go` exist to prevent.

The type half of that check is not symmetry for its own sake. `readPage` picks
its fast path by asserting on the decoded page's type and falls back to a
generic reader when the assertion fails, so a column with the right name and the
wrong storage — an `INT64` where a `DECIMAL(38,8)` belongs — reaches the
fallback's decimal branch and asks an integer for its bytes. parquet-go answers
that with an `unsafe.Slice` over a nil pointer, which panics the goroutine
rather than returning an error the cache could rebuild from. Checking the type
keeps the whole class inside the error type.

## When a rebuild happens

**In the steady state, never.** Same ZIP, same library version, the Parquet is
reused forever. There are exactly three triggers:

| Trigger | How often |
| --- | --- |
| The Parquet does not exist yet | Once, the first time that month is touched |
| ZIP sha ≠ stamped sha | Effectively never — only if Binance republishes a corrected archive |
| `CodecVersion` ≠ stamped version | Once per library upgrade that changed the parser |

Only the third can fire while the cache is byte-identical, and `CodecVersion` is
a **compile-time constant** — it cannot differ between two runs of the same
binary.

A rebuild can find that tier 1 itself is damaged: the archive no longer decodes.
The cache then re-hashes it — the only time a load re-hashes tier 1 — and if the
bytes no longer match the sidecar, replaces the archive once from a
checksum-verified download and rebuilds from that. An archive that still matches
its sidecar and will not decode is exactly what Binance published, so another
download would change nothing; it stays a decode error. See "Repairing a damaged
archive" below.

### Why `CodecVersion` has to exist

"Same ZIP ⟹ same Parquet" only holds if the *conversion* is also unchanged.

Concretely: fix the millisecond/microsecond detection bug and every 2025-or-later
Parquet already in the cache is wrong, while its source ZIP is untouched. No
checksum comparison can detect that, because nothing about the source changed.
Without a codec version the corrected parser would simply never reach data that
was already cached.

The granularity is deliberately coarse — one global `CodecVersion`, not
per-concern tracking. A fix that only affects microsecond files still rebuilds
millisecond ones. That over-rebuilds on upgrade, roughly 40 s for 600 cached
files, offline. It is worth paying to fail safe.

## Three properties that follow

**Reproducible output.** With row-group size, compression and column order
pinned, and no wall-clock timestamp anywhere in the footer, the same
`(ZIP, CodecVersion)` pair yields a byte-identical Parquet. Golden-file tests
become trivial and caches can be diffed across machines. This is worth
deliberately *omitting* a `created_at` stamp to keep.

One knob had to be pinned that the design did not anticipate. parquet-go builds
its `created by` footer string from the module's own build information, so it
changes whenever the library is rebuilt from a different commit — two identical
caches would differ in their footers for a reason having nothing to do with
their contents. It is pinned to `CodecVersion` instead, so the string changes
exactly when the meaning of the rows does. `TestCacheRebuildIsReproducible`
builds the same archive through two independent caches and compares the bytes.

**Free corruption detection.** Parquet writes a CRC32 per data page, so a
damaged tier-2 file is caught on read and rebuilt from tier 1.

**Optional archive pruning.** Tier 1 is only needed to build or rebuild, so it
can be deleted to reclaim disk — at the cost of re-downloading if `CodecVersion`
ever bumps. A command, never the default. The read path has always supported it:
a hit needs the sidecar and the Parquet, never the archive, so a pruned cache
serves every read that does not need a rebuild.

This is built, as `Loader.PruneArchives` and `bmd prune`. Two things about it
were settled by measurement rather than by the obvious guess.

**It reclaims about 40%, not half and not most.** Measured on BTCUSDT `1m` for
2024-01: 2,169,570 bytes of archive against 3,226,820 of Parquet and an 88-byte
sidecar. Tier 2 is the *larger* tier — snappy against the zip's deflate, and
fixed-width `DECIMAL(38,8)` against text — which is the 2× disk cost this
document already quotes at the top, seen from the other side. An earlier draft of
this line said the archive was the bulk of an entry; it is not.

**What may be deleted is decided by the reader's own rule.** An archive goes only
when the Parquet beside it would be accepted by a read: same source hash, same
`CodecVersion`, same schema. That is not a similar rule, it is `checkParquet` —
the same two footer gates `cache.load` opens with — so the pruner and the reader
cannot drift into disagreeing about which files are usable. The invariant that
buys is worth stating plainly: **every read that succeeds before a prune succeeds
after it.**

One residual is accepted rather than closed. The gates read the footer, not the
pages, so bit rot inside a data page is caught by Parquet's per-page CRC on a
later read and not by the prune. That entry then needs a download instead of a
decode — the same cost class as a `CodecVersion` bump, and the alternative was
decoding every cached file to answer a question about disk space.

`bmd cache` reports what `bmd prune` would free, from the same predicate, so the
number in the report is the number the command delivers.

## Eviction: removing the data itself

Pruning reclaims about 40% of an entry and keeps every read working. The other
60% is the data, and there is a second command for it — `Loader.EvictCache` and
`bmd evict`, which delete whole entries: the archive, its sidecar and the
Parquet together.

They are two operations and not one with a flag, because they differ in the only
way that matters when a command deletes things. A prune cannot cost you data; an
eviction is the removal of data, and every read of an evicted entry goes back to
Binance. A guarantee that holds for half of a command's behaviour is not one
anybody can lean on, so `bmd prune` stays the one that is always safe to run.

**Nothing is evicted automatically.** No size cap, no expiry, and that is a
conclusion rather than an omission — both of the usual policies rest on a signal
this cache does not have.

- *Expire by age* would key on a file's modification time, which records when an
  entry was **downloaded** and not when it was last used. The symbol-month a
  backtest reads on every run expires on schedule; the one fetched yesterday and
  never opened again survives. The axis is wrong, and confidently so.
- *Least-recently-used under a size cap* needs a recency signal. Access times
  are unreliable across the platforms this runs on — `noatime`, or `relatime`'s
  once-a-day update — so the library would have to record reads itself. That is
  a write on every cache hit, against a read path whose whole claim is that a
  hit opens the sidecar and a Parquet footer and touches nothing else. Paying
  that on every read to answer a question asked once a month is the wrong trade.

What a caller does have is knowledge of its own window. So eviction is a
selection — symbols, intervals, and a bound on the period the data covers — and
three properties follow from doing it that way.

**At least one selector is required.** A zero `EvictOptions` is an error rather
than "everything", because a zero struct is what a caller gets by forgetting to
fill one in and the cost of that mistake here is the whole cache. `All` is the
spelling for everything, and it may not be combined with a filter.

**`Before` bounds the data, not the file.** An entry is evicted only when it
*ends* at or before the instant given, so `-before 2024-01-15` keeps January's
monthly archive — half of it is data the caller said they still want, and a file
is not divisible. Comparing the period's start instead would delete those
fifteen days and report success.

**A pruned entry is still an entry.** A prune leaves the sidecar and the
Parquet, so everything a prune has been over has no `.zip` — which is most of a
long-lived cache. The walk is therefore over directories and groups files by
their shared stem, rather than looking for archives and working outward from
them. An implementation that anchored on the `.zip` would skip exactly the
entries that accumulate.

Files this library did not write are never touched, at any level: the name has
to be one `archiveName` would have produced for the symbol, interval and
granularity of the directory it sits in. A directory emptied by an eviction is
removed, along with the parents that leaves empty, up to but not including the
cache root. The `.bmd-locks` tree is not data and is never evicted; see "Sharing
a cache directory".

## Integrity

Tier 1 is verified against its `.CHECKSUM` **at download time**, and on demand
via `bmd verify`. It is not re-hashed on every read.

The download half is live as of Stage 4: `fetchArchive` fetches the sidecar
first, streams the archive through a `sha256.Hash` in the same pass that writes
it, and returns `ErrChecksum` on a mismatch — so unverified bytes never reach
the cache, and the hash the cache stamps into the Parquet footer is one that was
computed and checked rather than copied from the sidecar on faith.

A **rebuild** does not re-hash either, as long as the archive decodes. It reads
the stored archive and stamps the Parquet with the hash from the sidecar beside
it, so bit rot that still decodes would be inherited by the file built from it
rather than caught. That is the same trade as the read path — verification
happens where it is affordable — and `bmd verify` in Stage 8 is what closes it.
Rot that stops the archive decoding is caught by the rebuild itself, which then
re-hashes and repairs (below).

The cache writes the sidecar itself, in the format Binance publishes: 64 hex
digits, two spaces, the archive's name, no trailing newline. Two things follow.
`sha256sum -c` verifies a cache directory with no tooling from this project, and
`TestCacheWritesThePublishedSidecar` can compare what the cache wrote against
the genuine published file byte for byte — which it does. The hash in it is one
this process computed over the bytes as they streamed past, not one copied from
a server on faith.

All cache writes go to a temporary file in the destination directory and are
then renamed into place. `rename(2)` within a filesystem is atomic, so a crash
mid-write leaves either the old file or the new one, never a truncated one.
Writing straight to the final path is the trap here: an interrupted run leaves
a torn file that looks valid to the next process to open it. The temporary file
has to be in the *destination directory* rather than the system temp directory,
because a rename across filesystems is a copy followed by a delete — which is
the non-atomic write this is avoiding.

Tier 1 is written archive first, sidecar second. That order gives the stronger
invariant: a sidecar implies the archive beside it, so a crash between the two
leaves an archive with no sidecar, which the next run treats as absent and
downloads again. The reverse would leave a sidecar vouching for a file that is
not there. (A pruned entry is the one deliberate exception: its sidecar stays so
that its Parquet can still be validated.)

### Publishing tier 1 when something is already there

A cold fill writes into an empty slot. Everything else — refetching a pruned
archive, replacing half an entry, repairing a damaged archive, Binance
republishing a month — writes over a generation that already exists, and there
the danger is one specific state: **a sidecar naming hash A beside an archive
with hash B.** Every Parquet built from that pair is stamped A over B's rows and
passes every check a read makes. No single step produces it. A crash can, by
keeping a later step and losing an earlier one, because a rename or an unlink is
atomic but not durable until the directory itself is synced.

So the publication has two branches, and every step in them is checked:

- **The sidecar already names the new archive's hash** (a refetch after
  pruning, or a repair from the same published bytes). It is right as it
  stands, and is never removed or rewritten. The archive is synced, renamed into
  place, and the rename confirmed durable. Then the Parquet is built.
- **Otherwise** — no sidecar, one that will not parse, or one naming another
  hash:
  1. The sidecar is unlinked and the directory synced: the removal is on disk
     before anything else changes. If the sync fails, the old archive is left
     untouched.
  2. If the sidecar was *already* absent, the directory is synced anyway. An earlier attempt may have unlinked it and
     failed at step 1's sync, and an unlink this process can no longer see may
     still be undone by crash recovery.
  3. The archive is renamed into place and the rename confirmed durable. If
     either fails, nothing more is published: the sidecar stays absent, which
     the next load reads as half an entry and downloads again.
  4. The new sidecar is written — temporary file, sync, rename, directory sync.
  5. The Parquet is built from the archive just published and stamped with the
     hash this process computed over its bytes.

Step 2 runs even for an entry that looks cold (no archive, sidecar or Parquet).
On POSIX an eviction or `bmd verify -rm` deletes with a plain unlink and no
directory sync, and a file can be deleted by hand, so an entry that is empty
now can still have its old sidecar brought back by a crash. The barrier makes
those earlier deletions durable before the new archive arrives. It costs one
directory sync per new archive.

Once step 1 begins the sequence runs to its end or its first failure — never to a
caller's cancellation, which is honoured only before it starts. Every state an
interruption can leave is one the next load already knows what to do with: the
old generation intact, or an archive with no sidecar, or a complete tier 1 with
a stale or missing Parquet.

"Durable" uses `fsync` on the directory on Linux and macOS. Windows cannot sync a
directory; its renames use `MoveFileEx` with `MOVEFILE_WRITE_THROUGH`, which is
documented not to return until the move is on disk. It has no durable delete, so
on Windows the cache removes a sidecar by renaming it to a `.tmp-removed`
sibling with that same write-through move and then deleting the sibling. Once the
rename returns the sidecar's name is gone even after a crash, which is all steps
1 and 2 need, so the barrier is a no-op there and every branch, including the
ones that invalidate or find an absent sidecar, works as on Linux and macOS. A
crash between the rename and the delete can leave the `.tmp-removed` file behind;
it is junk like any interrupted temporary file and does not affect the entry.
Every deletion the library makes of a cache file, including `evict` and `prune`,
takes this route. The one thing it cannot cover is a file deleted outside the
library, by hand or by an older version that used a plain delete: Windows cannot
confirm that such a deletion is durable. That is accepted because NTFS commits
metadata through an ordered log, so the write-through rename that publishes a new
archive cannot reach the disk ahead of the earlier delete.

### Repairing a damaged archive

Until December 2026 a damaged archive behind a Parquet that needed rebuilding
failed every read of that month with `ErrCorruptArchive`, although Binance still
served a good copy, until somebody ran `bmd verify -rm`. Now the rebuild that
hits the decode error re-hashes the archive under the entry's exclusive lock:

| What the re-hash finds | What happens |
| --- | --- |
| It still matches the sidecar | Nothing to repair: these are the published bytes. The decode error is returned. |
| It no longer matches | One checksum-verified download replaces it, through the publication above, and the Parquet is built from the replacement. |
| The download fails or does not verify | The failure is returned, with what was wrong with the old archive attached; the old archive and sidecar are left as they were. |

The repair is attempted once per load, never in a loop, and a healthy Parquet
hit never reaches it: a hit does not open the archive at all.

## Concurrency

Two overlapping requests — January–March and February–April for one symbol —
both want February. `singleflight` collapses them: the first caller to ask for
an archive does the work and the others wait on its result, keyed on the Parquet
path. Nothing is remembered once the call returns, which makes it a
deduplicator rather than a third tier.

The key is registered on the way in, before any I/O. That is correctness
requirement 5, and the bug it exists to avoid: the ported implementation
registered its deduplication entry *after* taking a concurrency permit, so a
saturated pool let several tasks past the check before any of them registered
and the same month downloaded several times over. Stage 7's bounded pool sits
outside this, never between the check and the work: the concurrency permit is
taken inside the one shared load after its key is registered. The callback can
start before later callers join; each joins under a briefly held mutex, so a
joiner holds no permit and a full pool cannot keep it from joining.

Waiters receive a copy of the candles rather than the slice itself. Stage 7
merges and trims ranges in place, and one caller's trim writing through into
another's range would be a silent, data-dependent bug.

`singleflight` has one sharp edge worth knowing about: the shared call runs
under the context of whichever caller arrived first, so if *that* caller cancels,
the operation interrupted by that context marks the shared error. A waiter
whose own context is still live asks again, at most twice. If all attempts are
abandoned, the final error retains the last leader's cause. An independent HTTP
timeout, including an HTTP client's own deadline, keeps its network error and
does not trigger another shared load. A caller whose context ends receives its
own cancellation error.

The marking needs evidence of where a cancellation came from, and one transport
withholds it: the standard HTTP/2 implementation reports a cancelled request as
a bare `context.Canceled`. The library recognises that report through a
connection trace only on the transport it builds itself. With a client supplied
through `WithHTTPClient`, an HTTP/2 download interrupted by its leader's
cancellation therefore reaches the live waiters as the original error, and no
new shared load starts — they see `context.Canceled` although their own context
is live. An HTTP/1 download, or any transport that reports the cancellation
through `context.Cause(req.Context())`, is retried as described above.

## Sharing a cache directory

`singleflight` deduplicates inside one cache value. Two Loaders in one program,
two backtests in two processes, a `bmd prune` in a terminal while a download
runs: none of them share that group, and all of them may read and write the same
directory. Since December 2026 they coordinate through one lock per cache entry.

**What is locked.** An entry is an archive, its sidecar and its Parquet. Its lock
is an OS advisory lock — `flock(2)` on Linux and macOS, `LockFileEx` on Windows —
on an empty file under the cache root:

```
cache/
├── .bmd-locks/spot/klines/BTCUSDT/1h/monthly/BTCUSDT-1h-2024-01.lock
└── spot/klines/BTCUSDT/1h/monthly/BTCUSDT-1h-2024-01.{zip,zip.CHECKSUM,parquet}
```

Both kinds of lock belong to the open file, not the process, so two Loaders in
one process exclude each other exactly as two processes do, and both are
released by the kernel when the process exits or is killed. Waiting for one is
cancellable: the library polls a non-blocking attempt between short timer waits
rather than blocking in the kernel, where no context could reach it.

**Who takes it, and how.**

| Operation | Lock |
| --- | --- |
| A load's first look (sidecar + Parquet; a hit returns here) | shared |
| A rebuild, a download, a repair | exclusive, after looking again |
| `VerifyCache`, `CacheUsage`, dry-run prune and evict | shared |
| A deleting prune or eviction, `bmd verify -rm` | exclusive, after looking again |

Every operation releases the lock before it yields a result to an iterator's
loop body, and a shared holder never upgrades in place: it releases, takes the
lock exclusively, and checks the entry again, because another writer may have
got there first. A Loader that queued behind another's fill or repair therefore
reuses the generation the other published instead of downloading its own.

**The walks discover; the lock decides.** `CacheUsage`, prune, eviction and
verification find entries by walking the tree, then look at each entry's files
afresh under its lock. A prune never removes an archive a rebuild is decoding;
an eviction removes and counts a file published after its walk found the entry;
`CacheUsage` counts each entry once, wholly before or wholly after a concurrent
change; and `bmd verify -rm` re-verifies under the exclusive lock, so a report
made before another process repaired or pruned the entry cannot delete it.

**Lock files are metadata.** They are never deleted — a process that opened one
a moment before an unlink would lock an inode no longer reachable by name while
the next process created a fresh one, and each would think it held the only lock.
They hold no bytes, appear in no `CacheUsage` total or count, and are never
verified, pruned or evicted; an eviction still removes the data directories it
empties, because the locks live in their own tree.

**A cache with no lock files.** One written by an older version, or only ever
read, has none. Readers never create them: a reader that finds no lock file
reads without a lock, then looks again, and keeps its result only if the lock
file is still absent. A writer of this version creates the lock file before it
changes anything and never removes it, so "absent before and after" means no
such writer ran in between; if one appeared, the result is thrown away and the
read repeated under a shared lock. This is what lets `bmd cache`, `bmd verify`
and the dry runs work on a cache mounted read-only. A miss on a key with no lock
file downloads into a temporary file *before* creating the lock file, so asking
for a month Binance never published still leaves nothing behind, and checks the
entry again under the lock before publishing what it staged.

**What it does not cover.**

- Older binaries, and any other program writing into the directory. They take
  no locks. Readers of this version still re-check a legacy key, but nothing
  stops an old writer changing files mid-read.
- Network filesystems. Linux emulates `flock` on NFS with POSIX record locks,
  which do not exclude two Loaders in the same process. Use a local filesystem.
- A platform with neither `flock` nor `LockFileEx` (AIX, Plan 9, WebAssembly):
  reading a cache with no lock files works; anything that must take a lock
  fails and says so, rather than pretending to lock.

Prune and eviction keep their convention of running while the cache is idle;
the locks make an overlap safe for this version, not routine.

## What was left out

**A third, in-memory tier.** The stage plan listed one; it was dropped
deliberately. A `Kline` is 312 bytes, so a month of `1m` candles is ~14 MB and a
month of `1s` candles is ~810 MB — a map of decoded ranges needs an eviction
policy that nothing here specifies, and the gain is small for the case that
matters: a backtest reads each candle once, in order, so the second read a
memory tier would accelerate often never happens. The Parquet read is 6 ms and
the operating system's page cache keeps the file warm regardless. Stage 7 can
revisit it with `Fetch` in hand and a benchmark to argue from.
