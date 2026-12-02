package binancedata

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/algo-one/binance-data-downloader/internal/cachefs"
	"github.com/algo-one/binance-data-downloader/internal/errkind"
	"github.com/algo-one/binance-data-downloader/internal/vision"
)

// This file is the cache's write side: how one entry is read, rebuilt,
// downloaded, repaired and published while other Loaders — in this process or
// another — may be reading or writing the same entry. docs/caching.md tells the
// same story at design level, under "Sharing a cache directory".
//
// # Two kinds of coordination, at two scopes
//
// singleflight (cache.sf, in cache.go) collapses identical work *inside one
// cache value*: ten goroutines that want February share one load. It knows
// nothing about a second Loader on the same directory, or a second process.
//
// The per-entry lock in internal/cachefs covers exactly that gap. Every reader
// of an entry's files takes it shared; every writer and deleter takes it
// exclusive. So a reader never sees an entry half-way through a change, and two
// writers never interleave their steps. The two mechanisms stack: a load is
// deduplicated in memory first, and the one load that runs then takes the lock.
//
// # The order a load tries things in
//
//  1. Under a shared lock: the sidecar and the parquet. A hit returns here and
//     never opens the archive — the cost claim docs/caching.md makes.
//  2. If nothing on disk can be built from and no lock file exists yet, the
//     download is staged before any lock metadata is created, so that asking
//     for a month Binance never published still leaves nothing behind.
//  3. Under the exclusive lock: look again, because somebody else may have
//     done the work while this load waited. Then rebuild from the local
//     archive, or publish a downloaded one, or — the one repair the cache does
//     on its own — replace a local archive that no longer matches its sidecar.

// publishOps are the durability steps of tier-1 publication, named so a test
// can fail one at a time.
//
// rename and afterRename publish a finished temporary file and confirm the
// rename is durable; barrier confirms that earlier changes to a directory (an
// unlink) are durable before anything is renamed into it; remove unlinks a
// file. Production uses the internal/cachefs versions, which on Windows reach
// the same guarantees by a different route: the removal itself is a
// write-through rename, so the barrier has nothing left to wait for.
type publishOps struct {
	rename      func(oldpath, newpath string) error
	afterRename func(dir string) error
	barrier     func(dir string) error
	remove      func(path string) error
}

// ops returns the publication steps to use: the real ones, with any test
// override laid over them field by field.
func (c *cache) ops() publishOps {
	ops := publishOps{
		rename:      cachefs.Rename,
		afterRename: cachefs.SyncAfterRename,
		barrier:     cachefs.SyncBarrier,
		remove:      cachefs.Remove,
	}

	if t := c.testOps; t != nil {
		if t.rename != nil {
			ops.rename = t.rename
		}

		if t.afterRename != nil {
			ops.afterRename = t.afterRename
		}

		if t.barrier != nil {
			ops.barrier = t.barrier
		}

		if t.remove != nil {
			ops.remove = t.remove
		}
	}

	return ops
}

// The steps a test can observe or fail through cache.testHookStep. Constants
// rather than string literals at the call sites so that a typo in a test is a
// compile error rather than a hook that silently never fires.
const (
	stepExclusive       = "exclusive"        // the exclusive lock is held, nothing checked yet
	stepInvalidated     = "invalidated"      // a differing sidecar was unlinked, before the barrier
	stepArchiveRenamed  = "archive-renamed"  // the archive was renamed, before its durability check
	stepBeforeSidecar   = "before-sidecar"   // the archive is durable, the sidecar not yet written
	stepUsageKey        = "usage-key"        // a key was discovered by CacheUsage, not yet read
	stepUsagePrunable   = "usage-prunable"   // CacheUsage is about to decide Prunable for a key
	stepEvictKey        = "evict-key"        // a key was selected by an eviction, not yet locked
	stepPruneKey        = "prune-key"        // an archive was discovered by a prune, not yet locked
	stepLegacyRead      = "legacy-read"      // a read ran without a lock file, before the re-check
	stepVerifyDiscovery = "verify-discovery" // an archive was discovered by verify, not yet read
)

// step runs the test hook for one named point, if there is one.
func (c *cache) step(name, path string) error {
	if c.testHookStep == nil {
		return nil
	}

	return c.testHookStep(name, path)
}

// readShared is [cachefs.ReadShared] with the legacy-read test hook threaded
// through, so a test can make a lock file appear in the middle of an unlocked
// read.
func (c *cache) readShared(ctx context.Context, lock string, read func() error) error {
	locked := cachefs.Exists(lock)

	return cachefs.ReadShared(ctx, lock, func() error {
		if err := read(); err != nil {
			return err
		}

		if !locked {
			// Only the first pass can be unlocked; a retry is under a lock.
			locked = true

			return c.step(stepLegacyRead, lock)
		}

		return nil
	})
}

// load is the body of one cache lookup, run once per archive by singleflight.
//
// See the comment at the top of this file for the order it tries things in.
// The archive is deliberately not required for a hit: tier 1 is only needed to
// build, so a cache whose archives have been pruned to reclaim disk still
// serves every read that does not need a rebuild.
func (c *cache) load(ctx context.Context, ref archiveRef, spec decodeSpec, p cachePaths) ([]Kline, error) {
	var (
		hit    bool
		klines []Kline

		// stale is the reason a parquet that was there could not be used.
		// Worth carrying: "there was a file here and it could not be used"
		// is the interesting half of a later failure. A file that simply does
		// not exist yet is not, and is the ordinary first-run case.
		stale error

		// local reports that the archive is, or might be, on disk — anything
		// but a definite "absent". It decides only whether a download may be
		// staged before taking the lock; the decision that matters is made
		// again under it.
		local bool
	)

	err := c.readShared(ctx, p.lock, func() error {
		// Reset at the top: a legacy read whose lock file appeared midway runs
		// this again, and only its last pass counts.
		hit, klines, stale, local = false, nil, nil, false

		sum, err := readSidecar(ctx, p.sidecar, p.name)
		if err != nil {
			if ctx.Err() != nil {
				return errkind.Interrupted(ctx, err)
			}

			// No sidecar, or one this read cannot use. Neither is a fault at
			// this point: the only thing to do about it is the locked pass.
			sum = ""
		}

		if sum != "" {
			k, err := readParquetFile(ctx, p.parquet, parquetStamp{SourceFile: p.name, SourceSHA256: sum})
			err = errkind.MarkContextInterruption(ctx, err)

			switch {
			case err == nil:
				hit, klines = true, k

				return nil

			case ctx.Err() != nil:
				// The leader's context has ended. Keep the read error as
				// classified above and avoid starting a download.
				return errkind.Interrupted(ctx, err)

			case !errors.Is(err, fs.ErrNotExist):
				stale = err
			}
		}

		_, err = os.Stat(p.archive)
		local = !errors.Is(err, fs.ErrNotExist)

		return nil
	})
	if err != nil {
		return nil, err
	}

	if hit {
		return klines, nil
	}

	// staged is reassigned below, so the deferred cleanup reads the variable
	// through a closure rather than binding today's nil.
	var staged *stagedArchive

	defer func() { staged.discard() }()

	if !local && !cachefs.Exists(p.lock) {
		// Nothing local to build from, and no writer of this version has ever
		// touched the key. Download first, into a temporary file in the
		// destination directory, so that a month Binance never published —
		// a 404 on the sidecar — leaves no lock file, no directory and no
		// temporary file behind. The exclusive pass below re-checks before
		// publishing what was staged.
		s, err := c.stage(ctx, ref, p)
		if err != nil {
			return nil, err
		}

		staged = s
	}

	lk, err := cachefs.Exclusive(ctx, p.lock)
	if err != nil {
		return nil, err
	}

	defer lk.Release()

	if err := c.step(stepExclusive, p.lock); err != nil {
		return nil, err
	}

	return c.loadExclusive(ctx, ref, spec, p, &staged, stale)
}

// sidecarState is what is at an entry's sidecar path.
type sidecarState struct {
	// present reports that a file is there at all, usable or not.
	present bool

	// sum is its hash when it parses and names this entry's archive, and ""
	// otherwise.
	sum string
}

// readSidecarState reads the sidecar and classifies it.
//
// Three outcomes are not errors: absent, usable, and present-but-unusable (it
// does not parse, or names another archive). The last is treated as a sidecar
// that differs from anything a download could produce, so publication removes
// it — the same answer the cache always gave such a file, which was to download
// again and write over it.
//
// A failure to *read* is an error, though, and stops the load: an EACCES or EIO
// says nothing about what the file holds, and replacing tier 1 on the strength
// of a question that was never answered is the mistake ensureArchive's stat
// check has always refused to make.
func readSidecarState(ctx context.Context, p cachePaths) (sidecarState, error) {
	sum, err := readSidecar(ctx, p.sidecar, p.name)

	var pathErr *fs.PathError

	switch {
	case err == nil:
		return sidecarState{present: true, sum: sum}, nil

	case ctx.Err() != nil:
		return sidecarState{}, errkind.Interrupted(ctx, err)

	case errors.Is(err, fs.ErrNotExist):
		return sidecarState{}, nil

	case errors.As(err, &pathErr):
		return sidecarState{}, fmt.Errorf("cache: %s: %w", p.name, err)

	default:
		return sidecarState{present: true}, nil
	}
}

// loadExclusive is the part of a load that runs under the entry's exclusive
// lock. staged is a download made before the lock was taken, or nil; anything
// this function downloads is put there too, so the caller's deferred cleanup
// removes it whatever happens.
func (c *cache) loadExclusive(
	ctx context.Context, ref archiveRef, spec decodeSpec, p cachePaths, staged **stagedArchive, stale error,
) ([]Kline, error) {
	side, err := readSidecarState(ctx, p)
	if err != nil {
		return nil, err
	}

	// Look again. Another Loader — another process, even — may have built or
	// repaired this entry while this one waited for the lock, and the winning
	// generation is the one to use.
	if side.sum != "" {
		k, err := readParquetFile(ctx, p.parquet, parquetStamp{SourceFile: p.name, SourceSHA256: side.sum})
		err = errkind.MarkContextInterruption(ctx, err)

		switch {
		case err == nil:
			return k, nil

		case ctx.Err() != nil:
			return nil, errkind.Interrupted(ctx, err)

		case !errors.Is(err, fs.ErrNotExist):
			stale = err
		}
	}

	archivePresent, err := present(p.archive)
	if err != nil {
		// Anything other than "it is not there" is a fault in the filesystem,
		// not an empty cache slot: a directory that lost search permission, a
		// network mount returning EIO, a stale NFS handle. Falling through on
		// one of those would overwrite tier 1 on the strength of a question
		// that was never actually answered.
		return nil, fmt.Errorf("cache: %s: %w", p.name, err)
	}

	parquetPresent, err := present(p.parquet)
	if err != nil {
		return nil, fmt.Errorf("cache: %s: %w", filepath.Base(p.parquet), err)
	}

	if !archivePresent || side.sum == "" {
		// Cold, pruned, or half an entry (an archive with no usable sidecar).
		// In every case the bytes have to come from Binance.
		return c.replace(ctx, ref, spec, p, staged, side, archivePresent, parquetPresent, stale, false)
	}

	// Both halves of tier 1 are here: rebuild from them, which is the
	// ordinary path after a codec upgrade and never touches the network.
	klines, err := c.build(ctx, spec, p, side.sum)
	if err == nil {
		return klines, nil
	}

	err = errkind.MarkContextInterruption(ctx, err)
	if ctx.Err() != nil || !errors.Is(err, ErrCorruptArchive) {
		return nil, withPrior(err, stale, "rebuilt after")
	}

	// The archive would not decode. Whether that is damage the cache may
	// repair turns on one question: do the bytes still hash to the sidecar?
	// This is the only place a load re-hashes tier 1, and it is reached only
	// after a decode has already failed — never on a hit and never on an
	// ordinary rebuild.
	got, herr := hashFile(ctx, p.archive)

	switch {
	case ctx.Err() != nil:
		return nil, errkind.Interrupted(ctx, err)

	case herr != nil:
		return nil, withPrior(err, fmt.Errorf("re-hashing the archive failed: %w", herr), "and")

	case got == side.sum:
		// The bytes are exactly what Binance published and still do not
		// decode. Downloading them again would produce the same bytes, so
		// this stays what it is: a decode error, for a person to look at.
		return nil, withPrior(err, stale, "rebuilt after")
	}

	// The archive no longer matches the sidecar it was published with: bit
	// rot, a truncated copy, a hand edit. Tier 1 is re-derivable by
	// definition, so the cache replaces it — once, from a checksum-verified
	// download — rather than failing every read of this month until somebody
	// runs `bmd verify -rm`.
	prior := fmt.Errorf("%s hashes to %s, its sidecar says %s, and decoding it failed: %w", p.name, got, side.sum, err)
	if stale != nil {
		prior = fmt.Errorf("%w; the parquet beside it: %s", prior, stale.Error())
	}

	return c.replace(ctx, ref, spec, p, staged, side, true, parquetPresent, prior, true)
}

// replace publishes a downloaded archive for p and builds tier 2 from it.
//
// repair marks the one case where an existing, damaged archive is being
// replaced; its failures carry what was found wrong with the old one, because
// "the download failed" alone would hide why a download was attempted at all.
func (c *cache) replace(
	ctx context.Context, ref archiveRef, spec decodeSpec, p cachePaths,
	staged **stagedArchive, side sidecarState, archivePresent, parquetPresent bool,
	prior error, repair bool,
) ([]Kline, error) {
	label := "rebuilt after"
	if repair {
		label = "repairing after"
	}

	if *staged == nil {
		s, err := c.stage(ctx, ref, p)
		if err != nil {
			if repair {
				return nil, withPrior(err, prior, label)
			}

			// A download that fails on an ordinary miss is reported as it
			// always was, without the parquet's story attached: that story is
			// about a file the failure has nothing to do with.
			return nil, err
		}

		*staged = s
	}

	if err := c.publishArchive(ctx, p, *staged, side, archivePresent, parquetPresent); err != nil {
		return nil, withPrior(err, prior, label)
	}

	// Stamped with the hash this process computed over the bytes it just
	// published — the archive this build decodes — rather than anything read
	// back from disk.
	klines, err := c.build(ctx, spec, p, (*staged).sum)
	if err != nil {
		return nil, withPrior(errkind.MarkContextInterruption(ctx, err), prior, label)
	}

	return klines, nil
}

// withPrior attaches an earlier diagnostic to err.
//
// The earlier message is flattened to a string on purpose. Wrapping it with a
// second %w would put it in the error chain, and errors.Is would then answer
// questions about a file that is already gone — reporting ErrCorruptArchive,
// say, for a failure whose actual cause was a 404. The active error stays the
// wrapped cause.
func withPrior(err, prior error, label string) error {
	if prior == nil {
		return err
	}

	return fmt.Errorf("%w (%s: %s)", err, label, prior.Error())
}

// present reports whether something is at path. Only "it is not there" counts
// as absent; any other failure to look is returned.
func present(path string) (bool, error) {
	_, err := os.Stat(path)

	switch {
	case err == nil:
		return true, nil

	case errors.Is(err, fs.ErrNotExist):
		return false, nil

	default:
		return false, err
	}
}

// stagedArchive is a verified download sitting in a temporary file in its
// destination directory, waiting to be renamed into place.
type stagedArchive struct {
	t   *tempFile
	sum string

	// published records that the rename happened, after which there is
	// nothing left to clean up.
	published bool
}

// discard removes the temporary file unless it was published. Safe on nil.
func (s *stagedArchive) discard() {
	if s == nil || s.published {
		return
	}

	s.t.discard()
}

// stage downloads ref into a temporary file beside its final path, verified
// against the checksum Binance publishes.
//
// [fetchArchive] asks for the 91-byte sidecar first and the archive second, and
// the temporary file is not created until the first byte of the archive
// arrives, so a month that was never published costs one small request and
// leaves nothing on disk.
func (c *cache) stage(ctx context.Context, ref archiveRef, p cachePaths) (*stagedArchive, error) {
	t := &tempFile{dir: filepath.Dir(p.archive), pattern: "." + p.name + ".tmp-*"}

	res, err := fetchArchive(ctx, c.dl, ref, t)
	if err != nil {
		t.discard()

		return nil, err
	}

	if _, err := t.finish(); err != nil {
		t.discard()

		return nil, err
	}

	return &stagedArchive{t: t, sum: res.SHA256}, nil
}

// publishArchive renames a staged archive into place and, when the sidecar on
// disk does not already name its hash, publishes a new sidecar after it.
//
// This is the sequence docs/caching.md calls the tier-1 publication protocol,
// and every step's order is load-bearing. The danger it is built against is
// one specific state: a sidecar naming hash A beside an archive with hash B.
// Every parquet built from that pair is stamped A over B's rows, and passes
// every check the read path makes. It cannot be produced by any one step; it
// can be produced by a crash that keeps a later step and loses an earlier one,
// which is what the durability checks are for.
//
// # Two branches
//
// The sidecar already names the staged hash — a pruned archive refetched, or a
// damaged one replaced with the same published bytes. The sidecar is right as
// it stands and is not touched: the archive is renamed over and its rename
// confirmed durable. Any crash leaves either the old archive or the new one
// beside a sidecar that describes the new one, and the old one is damaged or
// absent, never different-and-valid.
//
// Otherwise — no sidecar, one that does not parse, or one naming a different
// hash (Binance republished the month) — the sidecar must be gone, durably,
// before the archive changes:
//
//  1. Unlink the sidecar, then a barrier: return only once the unlink is on
//     disk. On Windows the unlink is itself durable and the barrier is a
//     no-op. If either fails, stop. The old archive has not been touched.
//  2. Rename the archive into place, and confirm the rename is durable. If
//     either fails, stop. The sidecar stays absent, which the next load reads
//     as half an entry and downloads again.
//  3. Write the new sidecar, durably.
//
// The barrier also runs when the sidecar was *already* absent and something of
// the entry is still on disk. An earlier attempt may have unlinked it and
// failed at its barrier, and an unlink this process can no longer see may
// still be undone by crash recovery.
//
// A cold entry — no archive, no sidecar, no parquet — needs no barrier: there
// is no old generation for a crash to bring back.
//
// # Cancellation
//
// ctx is consulted once, before step 1. From there the sequence runs to its
// end or to its first failure, never to a cancellation: stopping between steps
// on a caller's say-so would leave exactly the intermediate states the order
// exists to make brief. Each step is a single filesystem call anyway, and none
// of them could be interrupted.
func (c *cache) publishArchive(
	ctx context.Context, p cachePaths, s *stagedArchive, side sidecarState, archivePresent, parquetPresent bool,
) error {
	if err := ctx.Err(); err != nil {
		return errkind.Interrupted(ctx, fmt.Errorf("cache: not publishing %s: %w", p.name, err))
	}

	ops := c.ops()
	dir := filepath.Dir(p.archive)
	matching := side.sum != "" && side.sum == s.sum

	if !matching {
		switch {
		case side.present:
			if err := ops.remove(p.sidecar); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("cache: invalidating the sidecar of %s: %w", p.name, err)
			}

			if err := c.step(stepInvalidated, p.sidecar); err != nil {
				return err
			}

			if err := ops.barrier(dir); err != nil {
				return fmt.Errorf("cache: %s: the old sidecar's removal could not be made durable, "+
					"so the archive was left as it was: %w", p.name, err)
			}

		case archivePresent || parquetPresent:
			if err := ops.barrier(dir); err != nil {
				return fmt.Errorf("cache: %s: the sidecar's absence could not be made durable, "+
					"so the archive was left as it was: %w", p.name, err)
			}
		}
	}

	if err := ops.rename(s.t.f.Name(), p.archive); err != nil {
		return fmt.Errorf("cache: publishing %s: %w", p.name, err)
	}

	s.published = true

	if err := c.step(stepArchiveRenamed, p.archive); err != nil {
		return err
	}

	if err := ops.afterRename(dir); err != nil {
		return fmt.Errorf("cache: %s was renamed into place but could not be made durable, "+
			"so nothing was published after it: %w", p.name, err)
	}

	if matching {
		return nil
	}

	if err := c.step(stepBeforeSidecar, p.sidecar); err != nil {
		return err
	}

	return c.writeSidecar(ctx, p, s.sum)
}

// writeSidecar publishes the sidecar for an archive that is already durable.
//
// The hash was computed by this process over the bytes as they streamed past,
// and fetchArchive refused to return without it matching Binance's own, so
// what is written is a value this process verified rather than one copied from
// a server on trust. The format is Binance's — sha256sum's — so `sha256sum -c`
// can check a cache directory with no tooling from this project.
//
// The context is detached from cancellation: this is the last step of a
// publication that is already under way, and see publishArchive for why that
// runs to its end.
func (c *cache) writeSidecar(ctx context.Context, p cachePaths, sum string) error {
	ops := c.ops()

	return writeAtomicWith(context.WithoutCancel(ctx), p.sidecar, func(w io.Writer) error {
		_, err := io.WriteString(w, vision.FormatChecksum(sum, p.name))

		return err
	}, ops.rename, ops.afterRename)
}

// build decodes tier 1 into tier 2 and returns the candles.
//
// The archive is not re-hashed on the way through. That is the same decision as
// on the read path, for the same reason — verification happens where it is
// affordable, at download time and on demand — and it has one consequence worth
// naming: the hash this stamps into the footer is the one the sidecar carries,
// so bit rot in a stored archive that still decodes would be inherited by the
// file built from it rather than caught here. Rot that stops it decoding is
// caught, by loadExclusive, which then re-hashes and repairs.
//
// A failed build leaves nothing behind: the parquet is written to a temporary
// file and renamed only after [writeKlines] returns, so a corrupt archive
// produces an error and no cache entry, and the next run tries again rather
// than reading a half-built file.
//
// It runs under the entry's exclusive lock, so the archive it decodes and the
// sidecar hash it stamps belong to the same generation: nothing that takes the
// lock can replace one between the two.
func (c *cache) build(ctx context.Context, spec decodeSpec, p cachePaths, sum string) ([]Kline, error) {
	f, err := os.Open(p.archive)
	if err != nil {
		return nil, fmt.Errorf("cache: opening %s: %w", p.name, err)
	}

	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("cache: %s: %w", p.name, err)
	}

	stamp := parquetStamp{SourceFile: p.name, SourceSHA256: sum}

	var klines []Kline

	err = writeAtomic(ctx, p.parquet, func(w io.Writer) error {
		var err error
		klines, err = writeKlines(ctx, w, decodeArchive(ctx, f, info.Size(), spec), stamp, spec.estimateRows())

		return err
	})
	if err != nil {
		return nil, err
	}

	return klines, nil
}
