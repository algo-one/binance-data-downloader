package binancedata

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/algo-one/binance-data-downloader/internal/cachefs"
	"github.com/algo-one/binance-data-downloader/internal/errkind"
	"github.com/algo-one/binance-data-downloader/internal/vision"
)

// This file is the cache: two tiers on disk, and the rules for when each may be
// believed. docs/caching.md is the design; this is the implementation of it.
//
// # The two tiers
//
// Tier 1 is the archive exactly as Binance served it, beside the .CHECKSUM
// sidecar it was published with. It is the source of truth, it is immutable
// once written, and it is never re-downloaded.
//
// Tier 2 is a parquet file derived from tier 1 by [writeKlines]. It is what
// reads actually hit, and it is disposable by construction: anything wrong with
// it is answered by building it again from tier 1.
//
//	cache/spot/klines/BTCUSDT/1h/monthly/
//	    BTCUSDT-1h-2024-01.zip
//	    BTCUSDT-1h-2024-01.zip.CHECKSUM
//	    BTCUSDT-1h-2024-01.parquet
//
// # What a hit costs
//
// Reading the sidecar — 91 bytes — and the parquet footer, which is one seek to
// the end of the file. Under a millisecond, against the ~62 ms of CSV parsing
// it replaces. On that path the archive is never opened and never re-hashed:
// re-hashing tier 1 on every read would cost more than the parse this whole
// design exists to avoid.
//
// # Every write is atomic
//
// Nothing is written to a final path. Bytes go to a temporary file in the
// destination directory and are renamed into place, so a crash leaves either
// the old file or the new one. Writing straight to the destination is the trap:
// an interrupted run leaves a truncated file that looks perfectly valid to the
// next process to open it, and a parquet file truncated after its footer is a
// short candle range with nothing to say it is short.

const (
	// cacheDirPerm and cacheFilePerm are what the cache creates.
	//
	// They are the ordinary permissions for a cache under a user's home
	// directory rather than the tighter 0700/0600: nothing here is secret —
	// every byte came from a public bucket — and one of the stated benefits of
	// tier 2 being parquet is that other tools can read it. A file this
	// library's own CLI can read but pandas cannot would forfeit that for no
	// gain.
	//
	// The two are not reached the same way, and the difference is easy to state
	// wrongly. cacheDirPerm goes to os.MkdirAll, which creates, so the process
	// umask filters it: under umask 077 a cache directory is 0700. cacheFilePerm
	// goes to os.Chmod, which sets a mode outright and is *not* umask-filtered,
	// so a cache file is 0644 whatever the umask says. That asymmetry is a
	// consequence of writing atomically — os.CreateTemp hardcodes 0600, so the
	// mode has to be set after the fact — and it is left as it is on purpose,
	// because the reason above is about the file rather than about the caller's
	// default. A private umask should not quietly make the parquet tier
	// unreadable to the tools it exists for.
	cacheDirPerm  fs.FileMode = 0o755
	cacheFilePerm fs.FileMode = 0o644

	// parquetExt and archiveExt are the two file extensions in a cache
	// directory. The sidecar's suffix comes from [vision.ChecksumSuffix],
	// because it is Binance's name for it rather than ours.
	archiveExt = ".zip"
	parquetExt = ".parquet"

	// cacheRetriesOnForeignCancel bounds how often [cache.klines] will re-ask
	// for work that was abandoned by a *different* caller's cancellation. See
	// the comment on that method for what this is defending against, and why a
	// bound rather than an unconditional loop.
	cacheRetriesOnForeignCancel = 2
)

// cache stores archives and their decoded form under a root directory.
//
// It is safe for concurrent use, and more than merely safe: concurrent requests
// for the same archive are collapsed into one piece of work by the singleflight
// group below.
type cache struct {
	// root is the directory holding every cached file, as an absolute path.
	// Absolute because a relative one would follow the process's working
	// directory, and a long-running program that calls os.Chdir would then have
	// two caches without ever being told.
	root string

	// dl fetches archives that are not on disk yet.
	dl *vision.Downloader

	// sf collapses duplicate concurrent work.
	//
	// # What singleflight is
	//
	// A map from a key to a call that is currently running. Ten goroutines that
	// ask for the same key while the first one is still working share its
	// result: the function runs once and the other nine wait. Nothing is
	// remembered afterwards — it merges calls that overlap in time, which makes
	// it a deduplicator rather than a cache.
	//
	// # Why this type needs one
	//
	// Two overlapping requests — January to March and February to April for the
	// same symbol — both want February. Without this they both download the
	// same archive and both build the same parquet file, and while the atomic
	// rename means neither corrupts the other, the second one is pure waste:
	// twice the bytes off the network and twice the CPU.
	//
	// This is also where the ported implementation had a real bug. It
	// registered its deduplication entry *after* taking a concurrency permit,
	// so a saturated pool let several tasks past the check before any of them
	// registered, and the same month was downloaded several times over.
	// Registration here happens on the way in, before any I/O, which is what
	// correctness requirement 5 asks for; Stage 7's bounded pool then sits
	// outside this, never between the check and the work.
	//
	// The zero value is ready to use, which is why there is no constructor call
	// for it in [newCache].
	sf singleflight.Group

	// flightMu serializes participant registration with the final pause decision.
	flightMu sync.Mutex
	flights  map[string]*cacheFlight

	// limit takes one permit of the owning Loader's concurrency limit and
	// returns the function that gives it back. Nil means no limit, which is
	// what a cache built on its own in a test has.
	//
	// # Why it is taken inside the shared load and not before it
	//
	// It is called at the top of the function singleflight runs, so the one
	// load that actually happens holds one permit for its own lifetime, and
	// releases it whatever way that load ends. Every caller registers or joins
	// the key *before* anybody waits for a permit, which keeps requirement 5
	// true however full the pool is, and a caller that merely joins holds no
	// permit at all — it is waiting on work, not doing it.
	//
	// The other order is the bug the loader once had. A caller that took a
	// permit first and then joined somebody else's load held a slot while doing
	// nothing; and a caller that walks away from a load it joined must not be
	// able to give back a permit it never took. Here it cannot: the permit
	// belongs to the load, and only the load releases it.
	//
	// The load runs under its leader's context, so a leader cancelled while
	// waiting for a permit ends the load with a context error. Joiners see that
	// as a foreign cancellation and ask again — the edge [cache.klines]
	// already retries around.
	limit func(context.Context) (release func(), err error)

	// testHookRegistered, when set, is called with the key each time a caller
	// has registered with or joined the singleflight group. Tests use it to
	// observe the order and the moment of registration, which nothing else
	// exposes. Nil in production.
	testHookRegistered func(key string)

	// testHookStep, when set, is called at the named points of the cache's
	// file protocol — between discovering a key and locking it, between the
	// steps of a tier-1 publication — with the path the step concerns. A
	// non-nil return fails the operation there, as if the step itself had
	// failed. Tests use it to pause or interleave another cache instance at an
	// exact point, which is the only way an interleaving across two processes
	// can be made deterministic. Nil in production. See cacheStep.
	testHookStep func(step, path string) error

	// testOps, when set, replaces individual durability steps of tier-1
	// publication so that a test can make exactly one of them fail. Nil in
	// production, and any nil field inside it means "the real one". See
	// publishOps.
	testOps *publishOps
}

// newCache returns a cache rooted at dir, downloading through dl.
//
// An empty dir means [defaultCacheDir]. dl is required: a cache that cannot
// fetch what it does not have is one that reports an unhelpful error the first
// time it is asked for anything, and a constructor that returns an error is the
// place to say so.
func newCache(dir string, dl *vision.Downloader) (*cache, error) {
	if dl == nil {
		return nil, fmt.Errorf("cache: a downloader is required: %w", ErrInvalidRequest)
	}

	if dir == "" {
		d, err := cachefs.DefaultDir()
		if err != nil {
			return nil, err
		}

		dir = d
	}

	// Resolved once, here, rather than on every path built from it.
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("cache: resolving %q: %w", dir, err)
	}

	// The directory is deliberately not created here. Constructing a loader
	// should not touch the filesystem, and the write path creates what it needs
	// anyway — so a caller that only ever gets cache hits, or one whose
	// requests all fail validation, leaves no empty directory tree behind.
	return &cache{root: abs, dl: dl}, nil
}

// defaultCacheDir is where the cache lives when nobody says otherwise: a "bmd"
// directory inside the operating system's own cache location. The rule itself
// lives in internal/cachefs, because the bmd command needs the same answer to
// find the cache's lock files; see [cachefs.DefaultDir].
func defaultCacheDir() (string, error) {
	return cachefs.DefaultDir()
}

// cachePaths is where one archive's three files live.
//
// They are computed together because they share a directory and a stem, and
// because computing them separately is how two of them end up disagreeing.
type cachePaths struct {
	// name is the archive's file name, e.g. BTCUSDT-1h-2024-01.zip. It is what
	// the sidecar must name and what the parquet footer records.
	name string

	// archive, sidecar and parquet are absolute paths.
	archive string
	sidecar string
	parquet string

	// lock is the entry's lock file, under the cache root's .bmd-locks tree
	// rather than beside the three files — see [cachefs.LockDir] for why. It
	// is metadata, not part of the entry: nothing counts, verifies, prunes or
	// evicts it, and nothing ever deletes it.
	lock string
}

// paths locates ref's three files inside the cache.
//
// Every component is validated first, for the reason archivePrefix validates
// the same four values: each of them formats into something that looks like a
// legal path segment, so an unset interval becomes a directory named
// "Interval(0)" and an empty symbol lets the interval slide into its place.
// A bucket key built that way 404s, which is at least visible. A *file* path
// built that way is worse — it silently creates a second cache tree that will
// never be hit again and never cleaned up.
func (c *cache) paths(ref archiveRef) (cachePaths, error) {
	market, err := marketPath(ref.Market)
	if err != nil {
		return cachePaths{}, err
	}

	if !ref.Agg.valid() {
		return cachePaths{}, fmt.Errorf("aggregation %s: %w", ref.Agg, ErrInvalidRequest)
	}

	if !ref.Interval.IsValid() {
		return cachePaths{}, fmt.Errorf("interval %s: %w", ref.Interval, ErrInvalidRequest)
	}

	if err := checkNormalizedSymbol(ref.Symbol); err != nil {
		return cachePaths{}, err
	}

	name, err := archiveName(ref.Symbol, ref.Interval, ref.Agg, ref.Period)
	if err != nil {
		return cachePaths{}, err
	}

	// filepath.Join, not path.Join: these are filesystem paths, and on Windows
	// the separator is a backslash. The bucket keys in availability.go use
	// path.Join for the mirror-image reason — URLs are always forward slashes.
	dir := filepath.Join(c.root, market, dataTypeKlines.String(), ref.Symbol, ref.Interval.String(), ref.Agg.String())
	stem := strings.TrimSuffix(name, archiveExt)

	lock, err := cachefs.LockPath(c.root, dir, stem)
	if err != nil {
		return cachePaths{}, err
	}

	return cachePaths{
		name:    name,
		archive: filepath.Join(dir, name),
		sidecar: filepath.Join(dir, name+vision.ChecksumSuffix),
		parquet: filepath.Join(dir, stem+parquetExt),
		lock:    lock,
	}, nil
}

// klines returns every candle in one archive, from the cache where possible.
//
// This is the cache's whole public surface within this package. Stage 7 calls
// it once per chunk; everything below it — which tier answered, whether
// anything was downloaded, whether the parquet had to be rebuilt — is this
// file's business.
//
// # Concurrency
//
// Calls that name the same archive while one is already running are collapsed
// into that one call. The waiters get a copy of its result rather than the
// result itself, because a []Kline handed to two callers is a slice two callers
// can write into: Stage 7 merges and trims these in place, and one caller's
// trim would silently truncate another's range.
//
// # The retry loop
//
// singleflight has one sharp edge, and it is worth understanding rather than
// working around. The function runs under the context of whichever caller
// arrived first, so if *that* caller cancels — a backtest interrupted, a
// timeout elapsed — every other caller waiting on the same archive is handed
// its context error, marked by the operation that observed the interruption.
// A live waiter asks again, since the abandoned call has already left the
// group and a fresh one runs under a live context. An independent network
// timeout can match the same deadline sentinel but does not trigger this retry.
//
// It is bounded rather than unconditional because "ask again" is only certainly
// progress if nobody else is cancelling in a loop, and an unbounded retry that
// depends on the good behaviour of other callers is a hang waiting for the
// right workload.
func (c *cache) klines(ctx context.Context, ref archiveRef, spec decodeSpec) ([]Kline, error) {
	return c.klinesWithCompletion(ctx, nil, false, ref, spec)
}

type cacheFlight struct {
	participants map[*flightParticipant]struct{}
	admitted     bool
}

type flightParticipant struct {
	ctx    context.Context
	loader *Loader
	retry  bool
}

// klinesWithCompletion lets any eligible live participant publish a throttle
// before the shared load releases its permit.
func (c *cache) klinesWithCompletion(ctx context.Context, loader *Loader, retry bool, ref archiveRef, spec decodeSpec) ([]Kline, error) {
	p, err := c.paths(ref)
	if err != nil {
		return nil, err
	}

	if err := spec.validate(); err != nil {
		return nil, err
	}

	// A context that is already dead gets no work started for it.
	//
	// This is not a shortcut — it is the only place the caller and the work can
	// still be separated. Below, singleflight.DoChan runs load in a *new*
	// goroutine, and the select deliberately abandons it on cancellation rather
	// than stopping it: whoever else is waiting still wants the download, and
	// if nobody is, it finishes and populates the cache for the next run. That
	// is the right policy for a cache whose directory outlives any one request.
	//
	// It is the wrong policy for a caller who was cancelled before asking,
	// because there is no "whoever else" — the entry is created by this call.
	// The goroutine would run load with the same dead context, get as far as
	// writeAtomic's MkdirAll and CreateTemp (both of which happen *before* the
	// callback where the cancelled download actually fails), and only then give
	// up. So a call that returned an error still left directories and a
	// temporary file behind, written after the caller had gone.
	//
	// That surfaced as a flaky test rather than as a bug report: t.TempDir's
	// cleanup runs RemoveAll on the cache root the instant the test returns,
	// races the abandoned goroutine creating paths inside it, and fails with
	// "directory not empty" perhaps once in a hundred runs.
	//
	// The same shape as [Policy.wait], which checks ctx even for a zero delay
	// so that a cancelled context cannot perform one more request.
	//
	// It sits inside the loop rather than in front of it, which matters for the
	// one path that comes back around: the foreign-cancellation retry below
	// re-enters DoChan, and between that decision and this point the caller's
	// own context can end. Guarding only the entrance would leave the last
	// attempt starting exactly the abandoned goroutine the guard exists to
	// prevent — rarely, and therefore worse.
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		// DoChan rather than Do, because Do offers no way to stop waiting.
		// A caller whose own context is cancelled has to be able to walk away
		// from a download that is still running for somebody else, and only a
		// channel can be selected against ctx.Done().
		participant := &flightParticipant{ctx: ctx, loader: loader, retry: retry}
		c.flightMu.Lock()
		if c.flights == nil {
			c.flights = make(map[string]*cacheFlight)
		}
		if c.flights[p.parquet] == nil {
			c.flights[p.parquet] = &cacheFlight{participants: make(map[*flightParticipant]struct{})}
		}
		flight := c.flights[p.parquet]
		participants := flight.participants
		participants[participant] = struct{}{}
		if flight.admitted {
			signalSourceAdmission(ctx)
		}
		ch := c.sf.DoChan(p.parquet, func() (any, error) {
			// The permit belongs to this load, not to any caller. See the
			// note on cache.limit.
			if c.limit != nil {
				release, err := c.limit(ctx)
				if err != nil {
					c.flightMu.Lock()
					c.sf.Forget(p.parquet)
					delete(c.flights, p.parquet)
					c.flightMu.Unlock()
					if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
						return nil, errkind.Interrupted(ctx, err)
					}
					return nil, err
				}
				defer release()
			}

			// Registration and admission share the mutex: late joiners see the
			// admitted flight, and current joiners wake without taking a permit.
			c.flightMu.Lock()
			flight.admitted = true
			for participant := range participants {
				signalSourceAdmission(participant.ctx)
			}
			c.flightMu.Unlock()

			// The result crosses back as `any`, which is Go's empty interface:
			// a value of any type at all. It is what a library written before
			// generics has to use, and the type assertion below is the price.
			klines, err := c.load(ctx, ref, spec, p)
			// Retire this flight under the same lock as registration. A late
			// caller starts a new flight instead of missing the pause decision.
			c.flightMu.Lock()
			if err != nil && !errkind.IsContextInterruption(err) {
				for participant := range participants {
					if participant.ctx.Err() == nil && participant.loader != nil {
						err = participant.loader.completeSource(err, participant.retry)
						var published *publishedPauseError
						if errors.As(err, &published) {
							break
						}
					}
				}
			}
			c.sf.Forget(p.parquet)
			delete(c.flights, p.parquet)
			c.flightMu.Unlock()
			return klines, err
		})
		c.flightMu.Unlock()

		// DoChan has returned, so this caller is registered — as the leader
		// whose call is now running, or as a waiter on one already running.
		if c.testHookRegistered != nil {
			c.testHookRegistered(p.parquet)
		}

		select {
		case <-ctx.Done():
			c.flightMu.Lock()
			delete(participants, participant)
			c.flightMu.Unlock()
			// Walking away does not cancel the work. Whoever else is waiting
			// still wants it, and if nobody is, it finishes and populates the
			// cache for the next run.
			return nil, ctx.Err()

		case res := <-ch:
			c.flightMu.Lock()
			delete(participants, participant)
			c.flightMu.Unlock()
			// Both select cases can be ready. The caller's own error wins,
			// regardless of which result the shared load produced.
			if err := ctx.Err(); err != nil {
				return nil, err
			}

			if res.Err != nil {
				if errkind.IsContextInterruption(res.Err) {
					if attempt < cacheRetriesOnForeignCancel {
						continue
					}

					// Keep the last cause inspectable and the exhausted
					// waiter's failure distinct from its own cancellation.
					return nil, fmt.Errorf("cache: %s: abandoned %d times by %w (last: %w)",
						p.name, attempt+1, errkind.ErrForeignCacheCancellation, res.Err)
				}

				return nil, res.Err
			}

			// The comma-ok form of a type assertion cannot panic, which matters
			// here: a panic in a library is a caller's crash, and there is a
			// perfectly good error to return instead. It should be impossible —
			// load returns []Kline and nothing else does.
			klines, ok := res.Val.([]Kline)
			if !ok {
				return nil, fmt.Errorf("cache: %s: %w %T", p.name, errUnexpectedCacheResult, res.Val)
			}

			if res.Shared {
				// Shared reports that more than one caller received this
				// value, so the copy is only paid for when it is needed.
				klines = slices.Clone(klines)
			}

			return klines, nil
		}
	}
}

// load, the tier-1 publication it falls back to, and build live in
// cache_publish.go, beside the lock protocol they are written against.

// readParquetFile opens a tier-2 file and reads it if it may be used.
//
// A missing file returns an error wrapping [fs.ErrNotExist], which the caller
// distinguishes from every other failure: it is the ordinary state of a cache
// entry that has not been built yet, not a fault.
func readParquetFile(ctx context.Context, path string, want parquetStamp) ([]Kline, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("cache: %s: %w", filepath.Base(path), err)
	}

	// An *os.File is an io.ReaderAt, which is what parquet needs: the format is
	// read by seeking to the footer and then to the pages that are wanted,
	// never front to back. That is the same requirement archive/zip has, and
	// the reason both take a size alongside the reader — neither format can be
	// located without knowing where the end is.
	return readKlines(ctx, f, info.Size(), want)
}

// readSidecar reads a .CHECKSUM file from disk and returns the hash in it.
//
// wantName is the archive the sidecar must name. Checking it here as well as on
// the network path is what stops a mismatched pair — one archive's sidecar
// beside another's data, which no ordinary accident produces but a hand-edited
// or hand-copied cache directory does — from surfacing later as a checksum
// failure that sends the reader hunting for corruption that never happened.
//
// # The context
//
// This used to be a stated exception to the CLAUDE.md rule that I/O takes a
// context first, on the grounds that a 91-byte read cannot block long enough to
// matter. It takes one now because it is called from inside operations that
// do have long steps — a verification walk, a prune, a lock wait — and a
// cancelled operation should not start new file work on its way out, however
// small. The read itself is bounded, so one check before it is all a context
// can usefully buy. The body lives in [cachefs.ReadSidecar], which the bmd
// command's `verify -rm` shares.
func readSidecar(ctx context.Context, path, wantName string) (string, error) {
	return cachefs.ReadSidecar(ctx, path, wantName)
}

// writeAtomic writes a tier-2 file by writing another one and renaming it.
//
// # Why not just write the file
//
// Because a write is not one operation. Bytes reach the disk in pieces, and a
// process that is killed — or a machine that loses power — between the first
// piece and the last leaves a file that exists, has a plausible size, and is
// wrong. Every reader afterwards is entitled to believe it. This is the tenth
// of the correctness requirements in docs/architecture.md and the tenth of the
// ported implementation's bugs.
//
// rename(2) is the fix, because within one filesystem it is atomic: any other
// process sees either the old file or the new one, never a mixture and never a
// partial. The temporary file therefore has to be created in the *destination
// directory* rather than in the system temp directory, since a rename across
// filesystems is a copy followed by a delete, which is exactly the
// non-atomic write this avoids.
//
// # The cleanup
//
// The deferred function removes the temporary file unless the rename succeeded,
// so every failure — a network error mid-download, a corrupt archive, a
// cancelled context — leaves the cache exactly as it was.
//
// # Nothing is created until there are bytes
//
// The directory tree and the temporary file used to be made first, before the
// callback ran, which meant every failure that happened before the first byte
// still left something behind. Fetching a month Binance never published — an
// ordinary answer, not an error in the system — created the data directory and
// a temporary file inside it purely to learn that there was nothing to put
// there. Deferring both to the first Write means a write that never starts
// leaves no trace at all. See [tempFile].
//
// # The context, and where it stops being consulted
//
// The long work happens in the write callback — the parquet build — which
// takes its own context. This function looks at ctx once more after the bytes
// are written and synced, immediately before the rename: that rename is the
// commit, and a cancelled caller should not publish anything. Once the rename
// has started the change is made, and the directory sync after it runs to
// completion; no system call here could be interrupted by a context anyway.
//
// # Tier 2 only
//
// The directory sync after the rename is best effort here, because a parquet
// lost to a crash is a rebuild and never a wrong answer. Tier 1 is published by
// [cache.publishArchive] and [cache.writeSidecar], which use the same
// temporary-file discipline but require every durability step to succeed.
func writeAtomic(ctx context.Context, path string, write func(io.Writer) error) error {
	return writeAtomicWith(ctx, path, write, os.Rename, func(dir string) error {
		syncDir(dir)

		return nil
	})
}

// writeAtomicWith is writeAtomic with the rename and the post-rename sync
// supplied by the caller, so that tier 1 can make both of them strict.
func writeAtomicWith(
	ctx context.Context, path string, write func(io.Writer) error,
	rename func(oldpath, newpath string) error, afterRename func(dir string) error,
) error {
	dir := filepath.Dir(path)

	// The pattern's "*" is where CreateTemp puts its random suffix. The leading
	// dot hides the file from a casual listing, and the name deliberately does
	// not end in .zip or .parquet so that nothing scanning the directory for
	// cache entries can mistake a half-written one for a finished one.
	t := &tempFile{dir: dir, pattern: "." + filepath.Base(path) + ".tmp-*"}

	renamed := false

	defer func() {
		if !renamed {
			t.discard()
		}
	}()

	if err := write(t); err != nil {
		return err
	}

	tmp, err := t.finish()
	if err != nil {
		return err
	}

	// The last point at which cancellation is honoured. See the note on the
	// context above.
	if err := ctx.Err(); err != nil {
		return errkind.Interrupted(ctx, fmt.Errorf("cache: not publishing %s: %w", filepath.Base(path), err))
	}

	if err := rename(tmp, path); err != nil {
		return fmt.Errorf("cache: renaming %s: %w", tmp, err)
	}

	renamed = true

	// The file's own bytes were synced in finish; this syncs the directory
	// entry that now points at them. They are two separate pieces of state,
	// and only the second one records that the name exists at all — so
	// without it a crash just after the rename can come back to a directory
	// that never heard about it, even though every byte of the file is safely
	// on the platter.
	return afterRename(dir)
}

// tempFile is the destination [writeAtomic] hands to its callback: an io.Writer
// that brings its own file into existence the first time it is written to, and
// not before.
//
// # Why this is not just an *os.File
//
// Because creating the file is itself a side effect on a shared directory, and
// the decision to write can fail after the writer exists and before any byte
// reaches it — a 404 for an archive that was never published, a cancelled
// context, a checksum that will not match. Creating eagerly turns every one of
// those into a directory tree and a temporary file that outlive the call.
//
// # What it still leaves behind
//
// Directories, once a write has genuinely begun and then failed. Those are not
// removed, and the reason is a race rather than an oversight: several months of
// one symbol share a directory, Stage 7 fetches them concurrently, and a failed
// writer tidying away a directory it created can delete the one another writer
// has just created and is about to write into. An empty directory costs an
// inode; a spurious ENOENT costs a download. The trade is not close.
type tempFile struct {
	dir     string
	pattern string

	// f is nil until the first write. Its presence is the record of whether
	// anything needs cleaning up.
	f *os.File
}

// Write implements io.Writer, creating the file on the way past if it does not
// exist yet.
func (t *tempFile) Write(p []byte) (int, error) {
	if err := t.create(); err != nil {
		return 0, err
	}

	return t.f.Write(p)
}

// create makes the directory and the temporary file, once. Calling it again is
// free, which is what lets Write call it on every byte without checking.
func (t *tempFile) create() error {
	if t.f != nil {
		return nil
	}

	if err := os.MkdirAll(t.dir, cacheDirPerm); err != nil {
		return fmt.Errorf("cache: creating %s: %w", t.dir, err)
	}

	f, err := os.CreateTemp(t.dir, t.pattern)
	if err != nil {
		return fmt.Errorf("cache: creating a temporary file in %s: %w", t.dir, err)
	}

	t.f = f

	return nil
}

// discard closes and removes the file if there is one, and does nothing at all
// if the write never started.
//
// Both errors are ignored deliberately, and the explicit assignment says so at
// the call site rather than leaving a reader to wonder. Close after a failed
// write is very likely to fail again, and Remove after a failed Close cannot be
// acted on — the operation being reported is the one that already went wrong.
func (t *tempFile) discard() {
	if t.f == nil {
		return
	}

	_ = t.f.Close()
	_ = os.Remove(t.f.Name())
}

// finish makes the written file ready to rename: synced, closed and readable by
// everyone. It returns the temporary file's path.
//
// A write that succeeded without producing a byte still has to produce a file,
// or the rename has nothing to rename and a successful call would leave no
// cache entry. Nothing this library writes is legitimately empty, so the
// create here is the guard for a case that should not arise rather than a path
// with a use — which is exactly the kind worth handling, since the alternative
// is a nil dereference.
//
// After finish the file is closed, and discard still removes it: Close on an
// already-closed file returns an error discard ignores, and the name is still
// known.
func (t *tempFile) finish() (string, error) {
	if err := t.create(); err != nil {
		return "", err
	}

	f, tmp := t.f, t.f.Name()

	// Sync asks the operating system to put the bytes on the physical device.
	// Without it the rename can reach the disk before the data does, so a
	// crash leaves a correctly named file full of zeroes — the exact failure
	// atomic writing exists to prevent, arrived at by a different route.
	if err := f.Sync(); err != nil {
		return "", fmt.Errorf("cache: syncing %s: %w", tmp, err)
	}

	// Closed before the rename, which Windows requires: it will not rename a
	// file that is open.
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("cache: closing %s: %w", tmp, err)
	}

	// CreateTemp makes the file readable only by its owner, which is right for
	// a temporary file and wrong for a cache entry. Chmod rather than a mode on
	// creation, and so deliberately not umask-filtered — see cacheFilePerm.
	if err := os.Chmod(tmp, cacheFilePerm); err != nil {
		return "", fmt.Errorf("cache: setting permissions on %s: %w", tmp, err)
	}

	return tmp, nil
}

// syncDir flushes a directory's own metadata, which is what makes a rename into
// it survive a crash. It is best effort, and it reports nothing — which makes
// it right for tier 2 and wrong for tier 1. Tier 1 uses the checked steps in
// internal/cachefs; see [cache.publishArchive].
//
// # Why every error here is dropped
//
// Because by the time this runs a tier-2 write has already succeeded by every
// measure the caller has: the rename returned, and the file is readable now by
// this process and any other. What is still in question is only whether that
// fact survives a power loss in the next few milliseconds — and the answer when
// it does not is a missing parquet, which is rebuilt from tier 1, not a wrong
// answer.
//
// Tier 1 is different, and is why this used to be wrong there. A sidecar names
// the hash every parquet built beside it is stamped with, so a crash that
// brings back an *old* sidecar beside a *new* archive makes the next build
// stamp new rows with an old hash. Publication there must fail rather than
// carry on when durability cannot be confirmed.
//
// It is also not portable. Syncing a directory is a POSIX idea: Windows will
// not open a directory handle this way at all, and some filesystems answer with
// EINVAL or ENOTSUP rather than doing anything. Reporting those would break
// cache writes on platforms where the extra durability was never on offer.
//
// The explicit assignments are this repository's convention for an error that
// was considered and dropped, rather than one that was forgotten.
func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}

	_ = d.Sync()
	_ = d.Close()
}

// ---------------------------------------------------------------------------
// Verification on demand
// ---------------------------------------------------------------------------

// CacheEntry is one cached archive and what verifying it found.
type CacheEntry struct {
	// Path is the archive's absolute path on disk.
	Path string

	// Sidecar is the absolute path of the .CHECKSUM file that names this
	// archive's published hash. It is always set, including when reading it is
	// what failed, because a caller acting on a failed entry needs to name both
	// halves of it.
	//
	// It is a field rather than something a caller derives, and the reason is
	// worth stating: deriving it means knowing that the suffix is ".CHECKSUM"
	// and that it is appended to the whole file name rather than replacing the
	// extension. That is Binance's naming rule, not this library's, and a
	// caller who hardcodes it has taken on a rule it cannot see change. The
	// cost of the rule moving is silent — a delete that removes the archive and
	// leaves an orphan — which is the kind of coupling a field cheaply removes.
	Sidecar string

	// Size is the archive's size in bytes, which is what makes a progress
	// display possible: hashing is proportional to it.
	Size int64

	// Err is nil when the archive's bytes hash to the value in its .CHECKSUM
	// sidecar. Otherwise it says why not, and the three answers call for
	// different responses:
	//
	//   - wrapping [ErrChecksum]: the bytes on disk are not what Binance
	//     published. Delete the file; the next fetch downloads it again.
	//   - wrapping [fs.ErrNotExist]: half an entry. The cache writes the
	//     archive first and the sidecar second, so a crash between the two
	//     leaves exactly this. It is not corruption, and the read path already
	//     treats it as a cache miss — but what is left cannot be verified or
	//     used, so deleting it is safe and reclaims the space.
	//   - anything else: an I/O failure reading one of the two files, or a
	//     sidecar whose contents will not parse. This is a fact about the disk
	//     rather than about the data, and the archive may be perfectly good.
	//     Do not delete on this one; report it and let a person look.
	//
	// Compare with [errors.Is], never with ==. The first two cases are
	// deliberately distinguishable that way, because "delete it" and "leave it
	// alone" is the decision every caller of [Loader.VerifyCache] has to make.
	Err error
}

// verify re-hashes every archive under the cache root against its .CHECKSUM
// sidecar, yielding one [CacheEntry] per archive in directory order.
//
// [Loader.VerifyCache] is the exported door to it, and carries the part of this
// comment a caller needs. What follows is why it is written the way it is.
//
// This is the on-demand half of correctness requirement 9. The read path
// deliberately does not do it: verification is paid once, at download, and
// re-hashing a 93 MB archive on every read would cost more than the CSV parse
// the whole second tier exists to avoid. That leaves one gap — a file that was
// correct when written and rotted afterwards — and this is how it is closed,
// when a caller decides to spend the I/O.
//
// # What the two error channels mean
//
// The yielded error is the one that ends iteration: the cache directory could
// not be walked, or the context was cancelled. A per-archive verdict is not
// that, and does not stop anything — reporting every bad file is the entire
// job, so a mismatch arrives in [CacheEntry.Err] with a nil error beside it.
// This is the same split [Loader.Stream] uses.
//
// # What it does not check
//
// The second tier. A parquet file carries the source archive's hash and the
// codec version in its footer, and the read path checks both on every read and
// rebuilds when either fails — so tier 2 is verified continuously by the code
// that uses it, and a scan here would only repeat work that already happens.
// Tier 1 is the tier nothing re-reads, which is why it is the tier this walks.
//
// # Cancellation never becomes a verdict
//
// A hash stopped by ctx is not a digest, and comparing a partial digest with the
// sidecar would report a healthy archive as corrupt — which `bmd verify -rm`
// would then delete. So a cancelled hash, sidecar read or lock wait ends the
// iteration through the yielded error and never appears in [CacheEntry.Err].
//
// # Locking
//
// Each archive is read under its entry's shared lock, and the lock is released
// before the entry is yielded. Holding it across the yield would hand the
// consumer's loop body — which may be `bmd verify -rm` asking for the same
// entry exclusively — a lock it cannot get. An archive that was pruned or
// evicted between the walk finding it and the lock being taken is no longer
// there to verify, and is skipped.
//
// An empty cache yields nothing and no error. So does a cache directory that
// was never created, since a cache with no files in it is exactly what that is.
func (c *cache) verify(ctx context.Context) iter.Seq2[CacheEntry, error] {
	return func(yield func(CacheEntry, error) bool) {
		root := c.root

		// The walk itself — and the cancellation check between files — lives in
		// walkCacheFiles. See it for why a missing cache root is not an error.
		err := walkCacheFiles(ctx, root, func(path string, _ fs.DirEntry) error {
			if filepath.Ext(path) != archiveExt {
				return nil
			}

			if err := c.step(stepVerifyDiscovery, path); err != nil {
				return err
			}

			entry, ok, err := c.verifyArchive(ctx, path)
			if err != nil {
				return err
			}

			if !ok {
				return nil
			}

			if !yield(entry, nil) {
				// The consumer broke out of the range loop. fs.SkipAll ends
				// the walk without reporting an error, which is right: nothing
				// failed, somebody stopped asking.
				return fs.SkipAll
			}

			return nil
		})
		if err != nil {
			yield(CacheEntry{}, fmt.Errorf("cache: verifying %s: %w", root, err))
		}
	}
}

// entryKey is one cache entry as a walk finds it: the directory its files
// share and the stem they share. It is the unit the per-entry lock protects.
type entryKey struct {
	dir  string
	stem string
}

// keyOf returns the entry a cache file belongs to, and false for a file that
// is not one of an entry's three.
func keyOf(path string) (entryKey, bool) {
	stem, ok := entryStem(filepath.Base(path))
	if !ok {
		return entryKey{}, false
	}

	return entryKey{dir: filepath.Dir(path), stem: stem}, true
}

func (k entryKey) archive() string { return filepath.Join(k.dir, k.stem+archiveExt) }
func (k entryKey) sidecar() string { return k.archive() + vision.ChecksumSuffix }
func (k entryKey) parquet() string { return filepath.Join(k.dir, k.stem+parquetExt) }

// lockPath is the entry's lock file. See [cachefs.LockPath].
func (c *cache) lockPath(k entryKey) (string, error) {
	return cachefs.LockPath(c.root, k.dir, k.stem)
}

// verifyArchive re-hashes one archive against its sidecar, under the entry's
// shared lock, and reports false if the archive is no longer there.
//
// Every per-archive failure lands in the returned entry, because this
// function's caller is a walk that must not stop for a bad file. The returned
// error is reserved for what must stop it: the context, or a lock that could
// not be taken.
func (c *cache) verifyArchive(ctx context.Context, path string) (CacheEntry, bool, error) {
	k, _ := keyOf(path)

	lock, err := c.lockPath(k)
	if err != nil {
		return CacheEntry{}, false, err
	}

	var (
		entry CacheEntry
		found bool
	)

	err = c.readShared(ctx, lock, func() error {
		var err error

		entry, found, err = verifyArchive(ctx, path)

		return err
	})
	if err != nil {
		return CacheEntry{}, false, err
	}

	return entry, found, nil
}

// verifyArchive re-hashes one archive and compares it with its sidecar. The
// caller holds whatever lock the protocol asks for.
//
// found is false when the archive is not there at all. The error is non-nil
// only when ctx ended; see the note on cancellation in [cache.verify].
func verifyArchive(ctx context.Context, path string) (entry CacheEntry, found bool, err error) {
	// Both paths are filled in before anything can fail, so every return below
	// — including the ones that never get as far as opening the sidecar —
	// describes a whole cache entry rather than half of one.
	entry = CacheEntry{Path: path, Sidecar: path + vision.ChecksumSuffix}

	// Lstat, as the DirEntry the walk used to hand over did: a symlink is
	// described rather than followed.
	info, err := os.Lstat(path)

	switch {
	case errors.Is(err, fs.ErrNotExist):
		return CacheEntry{}, false, nil

	case err != nil:
		entry.Err = err

		return entry, true, nil
	}

	entry.Size = info.Size()

	// The sidecar first, and deliberately so: it is 91 bytes against up to
	// 93 MB, so a cache entry missing its sidecar costs one open instead of a
	// full hash to diagnose. readSidecar also checks that the sidecar names
	// this archive, which catches a file copied out of the wrong directory.
	want, err := readSidecar(ctx, entry.Sidecar, filepath.Base(path))
	if err != nil {
		if ctx.Err() != nil {
			return CacheEntry{}, false, errkind.Interrupted(ctx, err)
		}

		entry.Err = err

		return entry, true, nil
	}

	sum, err := hashFile(ctx, path)
	if err != nil {
		if ctx.Err() != nil {
			return CacheEntry{}, false, errkind.Interrupted(ctx, err)
		}

		entry.Err = err

		return entry, true, nil
	}

	if sum != want {
		entry.Err = fmt.Errorf("cache: %s hashes to %s, sidecar says %s: %w",
			filepath.Base(path), sum, want, ErrChecksum)
	}

	return entry, true, nil
}

// hashFile returns the SHA-256 of a file's contents, in lowercase hex.
//
// It reads in bounded pieces and checks ctx between them, so a cancelled
// `bmd verify` stops within a piece rather than at the end of a 93 MB archive,
// and it never returns the digest of a partial read. The body lives in
// [cachefs.HashFile], which `bmd verify -rm` shares.
func hashFile(ctx context.Context, path string) (string, error) {
	return cachefs.HashFile(ctx, path)
}

// ---------------------------------------------------------------------------
// Disk accounting and pruning
// ---------------------------------------------------------------------------

// CacheUsage is what a cache directory holds, counted in files and bytes.
//
// The four size categories are disjoint and cover every file under the root, so
// they sum to [CacheUsage.Total]. Prunable is not one of them: it is a subset of
// Archives, counted again because it is the number a caller deciding whether to
// prune actually wants.
//
// One directory is not counted at all: .bmd-locks, directly under the root,
// which holds the empty lock files that coordinate Loaders and processes
// sharing the cache. They are metadata rather than cached data — they hold no
// bytes, are never deleted, and appear in no total, count, verification, prune
// or eviction. See docs/caching.md, "Sharing a cache directory".
//
// # A coherent sample per entry
//
// The cache may be in use while it is measured. Each entry's archive, sidecar
// and parquet are measured together, under that entry's shared lock, at the
// moment the walk first meets one of them — so an entry being repaired,
// refetched or pruned is counted wholly before or wholly after the change,
// never half of each. Prunable is decided in the same look. Entries are not
// all sampled at one instant, though: the totals describe each entry at the
// time it was reached.
type CacheUsage struct {
	// Root is the directory these numbers describe, absolute.
	Root string

	// Archives and ArchiveCount are tier 1 — the .zip files exactly as Binance
	// served them.
	//
	// This is the smaller of the two tiers, which is worth knowing before
	// deciding what pruning is worth. Measured on BTCUSDT 1m for 2024-01: the
	// archive is 2,169,570 bytes and the parquet built from it is 3,226,820, so
	// tier 1 is about 40% of the entry. Tier 2 is larger on purpose — snappy
	// where the zip uses deflate, and fixed-width DECIMAL(38,8) where the CSV
	// uses text — because it is the tier that is read, and docs/caching.md
	// costs the whole trade at roughly 2× the archive alone.
	Archives     int64
	ArchiveCount int

	// Sidecars and SidecarCount are the .CHECKSUM files. Around ninety bytes
	// each — 64 hex digits, two spaces and the archive's own file name, so the
	// size moves with the length of that name and nothing here depends on a
	// fixed figure. Either way they will never matter to a disk-space decision,
	// and they are counted
	// separately anyway because of what they mean: the hash in a sidecar is what
	// the parquet beside it is validated against, so a sidecar is the one part
	// of tier 1 that pruning must leave behind. Deleting them would strand
	// tier 2 exactly as deleting tier 2 would.
	Sidecars     int64
	SidecarCount int

	// Parquet and ParquetCount are tier 2 — the derived files that reads
	// actually hit.
	Parquet      int64
	ParquetCount int

	// Other and OtherCount are every file under the root that is none of the
	// three. Both are zero in a healthy cache, and they are reported rather
	// than quietly folded into a total because a non-zero value has exactly one
	// ordinary cause worth knowing about: every cache write goes to a temporary
	// file in its destination directory, so a process killed mid-write leaves
	// one behind and nothing ever collects it.
	Other      int64
	OtherCount int

	// Prunable and PrunableCount are the archives a prune would delete — those
	// whose parquet can already serve reads without them. See
	// [Loader.PruneArchives] for what that means and what it costs.
	//
	// This is a subset of Archives and is deliberately not subtracted from it.
	Prunable      int64
	PrunableCount int
}

// Total is every byte under the cache root.
//
// It sums the sizes of the files themselves, so expect it to read slightly
// under du(1), which counts whole filesystem blocks and the directories too.
func (u CacheUsage) Total() int64 {
	return u.Archives + u.Sidecars + u.Parquet + u.Other
}

// PruneOptions controls one prune.
//
// It is a struct rather than a bare parameter for the reason [AvailabilityQuery]
// is: a call reading PruneOptions{DryRun: true} says at the call site what
// prune(ctx, true) would leave the reader to look up — and this is a call whose
// second argument decides whether files are deleted.
type PruneOptions struct {
	// DryRun decides everything and deletes nothing. Every [PruneResult] comes
	// back with the verdict it would have acted on, and Removed false
	// throughout.
	DryRun bool
}

// PruneResult is one archive a prune considered, and what it decided.
//
// The three outcomes are distinguishable without comparing anything to a
// sentinel: Kept non-nil means the archive is still needed, Removed true means
// it is gone, and Err non-nil means it should have gone and would not.
type PruneResult struct {
	// Path is the archive's absolute path.
	Path string

	// Size is its size in bytes — what pruning it reclaims, and what it still
	// occupies if it was kept.
	Size int64

	// Kept says why this archive was not pruned, and is nil when it was
	// prunable.
	//
	// A non-nil value is not a failure. The ordinary cause is an archive whose
	// parquet has not been built yet, or was built by an older [CodecVersion]:
	// in both cases tier 1 is the only copy of that data there is, and deleting
	// it would turn a rebuild into a download.
	Kept error

	// Removed reports whether this call deleted the file. It is false whenever
	// Kept is non-nil, and false in a dry run even for an archive that was
	// prunable — which is why a caller totalling "what would this free" must
	// count Kept == nil rather than Removed.
	Removed bool

	// Err is set when the archive was prunable and deleting it failed. The
	// archive is still there; nothing else about the cache changed.
	Err error
}

// EvictOptions selects which cache entries [Loader.EvictCache] removes.
//
// # Why every field is a filter and none is a policy
//
// Because the two automatic policies a cache usually gets are both unreliable
// here, and it is worth saying which and why rather than leaving the absence to
// look like an oversight.
//
// *Expire by age* would have to read a file's modification time, and that
// records when an entry was **downloaded**, not when it was last used. A
// symbol-month a backtest reads on every run expires on schedule while one
// fetched yesterday and never opened again survives — the wrong axis, applied
// confidently.
//
// *Evict least-recently-used under a size cap* needs a recency signal the
// filesystem does not reliably give. Access times are off or coarse on most
// Linux configurations (`noatime`, or `relatime`'s once-a-day update), so the
// library would have to record reads itself: a write on every cache hit,
// against a read path whose whole claim is that a hit opens the sidecar and a
// parquet footer and touches nothing else. Paying for that on every read to
// answer a question asked once a month is the wrong trade.
//
// What is left is the signal the caller actually has, and it is a good one: "my
// window moved on, drop 2019", "I am done with these symbols". So this is a
// selection rather than a rule, and the deleting happens when it is asked for.
//
// # At least one selector is required
//
// A zero EvictOptions is an error rather than "everything", because the zero
// value of a struct is what a caller gets by forgetting to fill one in, and the
// cost of that mistake here is the whole cache. Deleting everything is a
// legitimate request and has its own spelling: All, which may not be combined
// with a filter.
type EvictOptions struct {
	// Symbols limits the eviction to these trading pairs, in any spelling
	// [NormalizeSymbol] accepts. Empty means every symbol.
	Symbols []string

	// Intervals limits it to these candle periods. Empty means every interval.
	Intervals []Interval

	// Before limits it to entries that end at or before this instant —
	// entries covering *only* instants earlier than it.
	//
	// The bound is on the data, not on the file: it is read from the archive's
	// own name, so it means the same thing whenever the entry was downloaded.
	// It is also exclusive at the whole-entry level rather than trimming, since
	// an entry is the unit the cache stores: January's monthly archive survives
	// a Before of 2024-01-15, because half of it is still wanted and there is
	// no way to keep half a file. Set Before to 2024-02-01 to remove it.
	//
	// Must be UTC when set. The zero value means every period.
	Before time.Time

	// All evicts the entire cache. It is the only way to run with no filter,
	// and setting it alongside one is an error rather than a redundancy — a
	// call that says both "everything" and "only these" has two readings and
	// neither is safe to guess.
	All bool

	// DryRun reaches every verdict and deletes nothing. Each [EvictResult]
	// comes back with the files it would have removed and Removed false.
	DryRun bool
}

// evictFilter is EvictOptions after validation: the same question, in the form
// the walk asks it.
//
// The sets are nil rather than empty when a dimension is unfiltered, and the
// difference carries meaning that a length check would have to re-derive at
// every call site: a nil set matches everything, and an empty non-nil set would
// match nothing. Only one of those can be built here, because validate rejects
// an EvictOptions naming no symbol at all.
type evictFilter struct {
	symbols   map[string]bool
	intervals map[Interval]bool
	before    time.Time
}

// validate checks the options and returns the filter they describe.
func (o EvictOptions) validate() (evictFilter, error) {
	filtered := len(o.Symbols) > 0 || len(o.Intervals) > 0 || !o.Before.IsZero()

	switch {
	case o.All && filtered:
		return evictFilter{}, fmt.Errorf(
			"evict: All cannot be combined with a filter: %w", ErrInvalidRequest)

	case !o.All && !filtered:
		return evictFilter{}, fmt.Errorf(
			"evict: name at least one of Symbols, Intervals or Before, or set All: %w", ErrInvalidRequest)
	}

	var filter evictFilter

	if len(o.Symbols) > 0 {
		filter.symbols = make(map[string]bool, len(o.Symbols))

		for _, symbol := range o.Symbols {
			// Normalised here for the same reason a Request's symbol is: the
			// cache tree is keyed by the normalised form, so "BTC/USDT" would
			// otherwise match no directory and evict nothing while reporting
			// success.
			normalized, err := NormalizeSymbol(symbol)
			if err != nil {
				return evictFilter{}, fmt.Errorf("evict: %w", err)
			}

			filter.symbols[normalized] = true
		}
	}

	if len(o.Intervals) > 0 {
		filter.intervals = make(map[Interval]bool, len(o.Intervals))

		for _, iv := range o.Intervals {
			if !iv.IsValid() {
				return evictFilter{}, fmt.Errorf("evict: interval %s: %w", iv, ErrInvalidRequest)
			}

			filter.intervals[iv] = true
		}
	}

	if !o.Before.IsZero() {
		// The same rule Request.Validate applies to Start and End, and for the
		// same reason: a local-zone instant here would select a different set
		// of entries on two machines running the same command.
		if o.Before.Location() != time.UTC {
			return evictFilter{}, fmt.Errorf(
				"evict: Before is %s, must be UTC: %w", o.Before.Location(), ErrInvalidRequest)
		}

		filter.before = o.Before
	}

	return filter, nil
}

// EvictResult is one cache entry an eviction considered, and what it decided.
//
// An entry is the unit the cache stores and therefore the unit this removes:
// the archive, its .CHECKSUM sidecar and the parquet built from it, however
// many of the three are still on disk. A previously pruned entry has two of
// them and is evicted exactly like any other.
type EvictResult struct {
	// Name is the entry's archive name without its extension, e.g.
	// "BTCUSDT-1h-2024-01". It is what to print: the date in it is formatted
	// the way the entry's own granularity formats it, so a monthly entry reads
	// as 2024-01 and a daily one as 2024-01-15 without the caller deciding.
	Name string

	// Symbol and Interval are the entry's, taken from the cache tree it sits
	// in rather than parsed out of Name.
	Symbol   string
	Interval Interval

	// Period is the first instant the entry covers, UTC. Whether it spans a
	// month or a day is visible in Name.
	Period time.Time

	// Files are the entry's files that were on disk, absolute, in the order
	// archive, sidecar, parquet — skipping any that was already gone.
	Files []string

	// Size is their total in bytes: what evicting this entry reclaims, or
	// would have.
	Size int64

	// Removed reports whether this call deleted them. It is false in a dry
	// run, and false when Err is set.
	//
	// A partial failure counts as not removed: if one of the three files could
	// not be deleted, Err says so and Removed stays false even though the
	// others are gone. The entry is unusable either way — a read needs all
	// three or a rebuild — and reporting it as removed would overstate what
	// was reclaimed.
	Removed bool

	// Err is set when a file should have gone and would not.
	Err error
}

// evict removes whole cache entries the filter selects.
//
// [Loader.EvictCache] is the exported door and carries the reasoning; this is
// the walk.
//
// # Why this walks directories and prune walks files
//
// Because the two operate on different units, and the difference is not
// cosmetic. A prune considers archives, so a file walk with an extension test
// is the whole of its traversal. An eviction considers *entries*, which are one
// to three files sharing a stem — and, crucially, an entry that has already
// been pruned has no .zip at all. Anchoring on the archive would skip precisely
// the entries a previous prune left behind, which are the ones a cache
// accumulates.
//
// Walking the tree by directory answers both problems at once. The leaf
// directory is market/klines/symbol/interval/granularity, so the symbol and the
// interval come from the path rather than from parsing a file name, and one
// ReadDir hands over every file of every entry in it together.
//
// # Nothing is deleted that this code cannot name
//
// A file whose name is not one this library would have generated is left alone,
// and so is a directory level that does not parse. That is the same strictness
// [parseArchiveDate] applies to a bucket listing, and here it is what keeps a
// stray file — a half-written temporary, something a person dropped in — from
// being swept up by a command that was asked to remove 2019.
func (c *cache) evict(ctx context.Context, opts EvictOptions) iter.Seq2[EvictResult, error] {
	return func(yield func(EvictResult, error) bool) {
		filter, err := opts.validate()
		if err != nil {
			yield(EvictResult{}, err)

			return
		}

		// The same question walkCacheFiles settles before its walk, and for the
		// same reason: a root that has never been created is an empty cache,
		// not a fault, and deciding that from an error the walk produced later
		// cannot tell it from a file that vanished mid-walk.
		if _, err := os.Stat(c.root); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return
			}

			yield(EvictResult{}, fmt.Errorf("cache: evicting from %s: %w", c.root, err))

			return
		}

		stopped := false

		err = filepath.WalkDir(c.root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}

			if !d.IsDir() {
				return nil
			}

			if err := ctx.Err(); err != nil {
				return err
			}

			leaf, ok := c.leafDir(path, filter)
			if !ok {
				// Not a directory this walk should descend into: either a level
				// that does not match the filter, or one that is not part of
				// the layout at all. Either way its subtree holds nothing to
				// evict.
				return fs.SkipDir
			}

			if leaf == nil {
				return nil // an ancestor of the leaves; keep descending
			}

			if !c.evictDir(ctx, *leaf, filter, opts.DryRun, yield) {
				stopped = true

				return fs.SkipAll
			}

			// The leaf is done, and it has no subdirectories worth visiting.
			return fs.SkipDir
		})

		if err != nil && !stopped {
			yield(EvictResult{}, fmt.Errorf("cache: evicting from %s: %w", c.root, err))
		}
	}
}

// evictLeaf is one data directory of the cache tree, with the identity its path
// encodes already recovered.
type evictLeaf struct {
	dir      string
	symbol   string
	interval Interval
	agg      aggregation
}

// leafDir classifies a directory inside the cache tree.
//
// It returns (nil, true) for a directory the walk should descend into, a
// non-nil leaf for one holding entries, and ok false for anything to skip —
// including a level that the filter has ruled out, which is what makes
// `-symbol BTC/USDT` cost one directory read rather than a walk of every symbol
// on the machine.
//
// The layout it decodes is the one [cache.paths] builds:
//
//	<root>/<market>/klines/<symbol>/<interval>/<granularity>/
func (c *cache) leafDir(path string, filter evictFilter) (*evictLeaf, bool) {
	rel, err := filepath.Rel(c.root, path)
	if err != nil {
		return nil, false
	}

	if rel == "." {
		return nil, true
	}

	parts := strings.Split(rel, string(filepath.Separator))

	switch len(parts) {
	case 1:
		// The market segment. Every value marketPath can produce is accepted
		// rather than enumerated here, because "spot" is the only one today and
		// a futures tree would be evictable the moment it existed. The one
		// name refused is the lock tree: lock files are never evicted, and
		// never deleted at all — see cachefs.LockDir.
		return nil, parts[0] != cachefs.LockDir

	case 2:
		// The data type. Only klines are written, and a directory named
		// anything else was not put there by this library.
		return nil, parts[1] == dataTypeKlines.String()

	case 3:
		return nil, filter.symbols == nil || filter.symbols[parts[2]]

	case 4:
		// ParseInterval rather than a scan of Intervals(), and it round-trips
		// with the directory name because cache.paths names the directory with
		// Interval.String. It accepts the REST spelling too, which cannot
		// appear here — a directory named "1M" is not one this library wrote,
		// and evicting from it would be evicting from a tree nothing reads.
		iv, err := ParseInterval(parts[3])
		if err != nil || iv.String() != parts[3] {
			return nil, false
		}

		return nil, filter.intervals == nil || filter.intervals[iv]

	case 5:
		// The interval is re-parsed rather than carried down from case 4,
		// because WalkDir calls this with a path and no memory of the parent.
		// It cannot fail: this directory was only descended into because case 4
		// accepted its parent.
		iv, err := ParseInterval(parts[3])
		if err != nil {
			return nil, false
		}

		agg, ok := parseAggregation(parts[4])
		if !ok {
			return nil, false
		}

		return &evictLeaf{dir: path, symbol: parts[2], interval: iv, agg: agg}, true

	default:
		// Deeper than the layout goes.
		return nil, false
	}
}

// parseAggregation is the inverse of [aggregation.String], over the two
// directory names cache.paths writes.
func parseAggregation(name string) (aggregation, bool) {
	for _, agg := range []aggregation{aggMonthly, aggDaily} {
		if agg.String() == name {
			return agg, true
		}
	}

	return 0, false
}

// evictDir evicts the entries of one leaf directory, reporting each through
// yield. It returns false when iteration is over — the consumer stopped, or an
// error that ends the operation (the context, a lock) has been yielded.
//
// The ReadDir here only *discovers* entries and decides which the filter
// selects, from their names. What an entry consists of is looked at again
// under its lock, in evictEntry, so a file published after this listing — an
// archive refetched into a pruned entry, say — is measured and removed with
// the rest of its entry rather than left behind.
func (c *cache) evictDir(
	ctx context.Context, leaf evictLeaf, filter evictFilter, dryRun bool, yield func(EvictResult, error) bool,
) bool {
	entries, err := os.ReadDir(leaf.dir)
	if err != nil {
		return yield(EvictResult{}, fmt.Errorf("cache: evicting from %s: %w", leaf.dir, err))
	}

	// Grouped by stem, in the order ReadDir hands them over — which is sorted
	// by name, and the dates in these names are ISO, so entries come out
	// oldest first without a sort. The same property the S3 listing relies on.
	var (
		stems []string
		seen  = make(map[string]bool, len(entries))
	)

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		stem, ok := entryStem(entry.Name())
		if !ok {
			continue // not one of ours; see the note on evict
		}

		if !seen[stem] {
			seen[stem] = true
			stems = append(stems, stem)
		}
	}

	evicted := 0

	for _, stem := range stems {
		period, ok := parseArchiveDate(stem+archiveExt, leaf.symbol, leaf.interval, leaf.agg)
		if !ok {
			// The name matched an extension but not the stem this library
			// builds — a different symbol or interval than the directory it is
			// sitting in, which is not a file we put there.
			continue
		}

		if !selectedByBefore(period, leaf.agg, filter.before) {
			continue
		}

		if err := c.step(stepEvictKey, filepath.Join(leaf.dir, stem)); err != nil {
			yield(EvictResult{}, err)

			return false
		}

		result, err := c.evictEntry(ctx, leaf, stem, period, dryRun)
		if err != nil {
			yield(EvictResult{}, fmt.Errorf("cache: evicting %s: %w", stem, err))

			return false
		}

		if result.Removed {
			evicted++
		}

		if !yield(result, nil) {
			return false
		}
	}

	// A directory emptied by this call is removed, and the parents that its
	// removal emptied with it. os.Remove refuses a directory that still holds
	// anything, so this needs no emptiness test of its own and cannot delete a
	// tree something else is using: the failure is the guard. Errors are
	// ignored for the same reason — a directory that would not go is a
	// directory that was not empty, which is the ordinary case.
	if evicted > 0 && !dryRun {
		c.removeEmptyDirs(leaf.dir)
	}

	return true
}

// entryStem recovers the shared name of a cache entry's files, and reports
// whether the file is one of the three an entry consists of.
//
// The sidecar is tested first, and the order is load-bearing: a sidecar is
// named <archive>.CHECKSUM, so it ends in ".CHECKSUM" and *contains* ".zip".
// Testing the archive suffix first would leave a stem ending in ".zip" and the
// sidecar would group under a key of its own.
func entryStem(name string) (string, bool) {
	for _, suffix := range []string{archiveExt + vision.ChecksumSuffix, archiveExt, parquetExt} {
		if stem, ok := strings.CutSuffix(name, suffix); ok {
			return stem, true
		}
	}

	return "", false
}

// selectedByBefore reports whether an entry covering this period ends early
// enough to be evicted.
//
// The comparison is against the entry's **end** rather than its start, and that
// is the difference between a bound on data and a bound on file names. A
// monthly archive for 2024-01 covers the whole of January, so a caller asking
// to keep everything from 2024-01-15 onward must keep it: half of it is still
// wanted, and a file is not divisible. Comparing the start instead would delete
// the fifteen days the caller said they still needed.
func selectedByBefore(period time.Time, agg aggregation, before time.Time) bool {
	if before.IsZero() {
		return true
	}

	var end time.Time

	switch agg {
	case aggMonthly:
		end = period.AddDate(0, 1, 0)
	case aggDaily:
		end = period.AddDate(0, 0, 1)
	default:
		// Unreachable: leafDir only builds a leaf for a granularity
		// parseAggregation recognised. Keeping the entry is the safe reading of
		// a case that cannot happen.
		return false
	}

	return !end.After(before)
}

// evictEntry deletes one entry's files, or measures them for a dry run, under
// the entry's lock.
//
// The files are enumerated here, under the lock, rather than taken from the
// directory listing that discovered the entry: between that listing and this
// lock another Loader may have refetched a pruned archive or rebuilt a parquet,
// and an eviction that removed only the files it had listed would leave those
// behind — and report a size that was never what it freed. A deleting
// eviction holds the lock exclusively from the look to the last unlink; a dry
// run looks under the read-only protocol and changes nothing, so it creates no
// lock file on a cache that has none.
func (c *cache) evictEntry(
	ctx context.Context, leaf evictLeaf, stem string, period time.Time, dryRun bool,
) (EvictResult, error) {
	k := entryKey{dir: leaf.dir, stem: stem}

	lock, err := c.lockPath(k)
	if err != nil {
		return EvictResult{}, err
	}

	var result EvictResult

	// enumerate lists the entry's files as they are now, in the order
	// cache.paths lists them — tier 1, its sidecar, then tier 2 — and adds up
	// their sizes. Only the ones that exist are included: a pruned entry has
	// no archive, and saying it had one would misreport what was reclaimed.
	enumerate := func() error {
		result = EvictResult{Name: stem, Symbol: leaf.symbol, Interval: leaf.interval, Period: period}

		for _, path := range []string{k.archive(), k.sidecar(), k.parquet()} {
			size, err := lstatSize(path)
			if err != nil {
				return err
			}

			if size < 0 {
				continue
			}

			result.Files = append(result.Files, path)
			result.Size += size
		}

		return nil
	}

	if dryRun {
		if err := c.readShared(ctx, lock, enumerate); err != nil {
			return EvictResult{}, err
		}

		return result, nil
	}

	lk, err := cachefs.Exclusive(ctx, lock)
	if err != nil {
		return EvictResult{}, err
	}

	defer lk.Release()

	if err := enumerate(); err != nil {
		return EvictResult{}, err
	}

	if len(result.Files) == 0 {
		return result, nil
	}

	for _, file := range result.Files {
		// ErrNotExist is success. Something that does not take the lock
		// removing the file first is indistinguishable from this call removing
		// it, and the caller's question — "is this entry out of the cache" —
		// is answered yes.
		//
		// cachefs.Remove rather than os.Remove: on Windows it is the form whose
		// result survives a crash. An eviction that stopped after the sidecar
		// and before the parquet would otherwise leave a sidecar that is gone
		// only for now, and the next changed-digest publication relies on the
		// barrier treating every unlink the cache made as already durable.
		if err := cachefs.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			result.Err = err

			return result, nil
		}
	}

	result.Removed = true

	return result, nil
}

// removeEmptyDirs deletes dir and the ancestors its removal empties, stopping
// at the cache root, which is left in place because the caller may not own it.
func (c *cache) removeEmptyDirs(dir string) {
	for dir != c.root && strings.HasPrefix(dir, c.root+string(filepath.Separator)) {
		if err := os.Remove(dir); err != nil {
			return
		}

		dir = filepath.Dir(dir)
	}
}

// usage walks the cache root and adds up what is in it.
//
// [Loader.CacheUsage] is the exported door. The one thing worth knowing about
// the cost is that this is not a pure size walk: deciding Prunable opens the
// parquet beside every archive to read its footer. That is one open and one seek
// per archive against the full hash `bmd verify` pays, and it is what makes the
// report answer the question it is run to answer rather than merely reciting
// sizes.
//
// # The walk discovers keys; the lock measures them
//
// The walk is only how entries are found. The first time it meets any of an
// entry's three files, the entry is measured as a whole under its shared lock:
// archive, sidecar and parquet, as they are at that moment, and Prunable from
// the same look. Later files of an already-measured entry are skipped. So an
// entry whose archive a prune removed after the walk listed the directory is
// counted with no archive and nothing reclaimable, and one a repair replaced
// is counted at its new size — never at a mixture of the two.
//
// Files that belong to no entry — a stranded temporary file, something a
// person put there — are counted under Other at the moment the walk meets
// them, as they always were. Lock files are not counted at all.
//
// Cancellation anywhere — a lock wait, the Prunable check — returns the
// context's error and no totals: a report that stopped part-way is not a
// smaller cache.
func (c *cache) usage(ctx context.Context) (CacheUsage, error) {
	usage := CacheUsage{Root: c.root}
	seen := make(map[entryKey]bool)

	err := walkCacheFiles(ctx, c.root, func(path string, d fs.DirEntry) error {
		if k, ok := keyOf(path); ok {
			if seen[k] {
				return nil
			}

			seen[k] = true

			if err := c.step(stepUsageKey, path); err != nil {
				return err
			}

			m, err := c.measureEntry(ctx, k)
			if err != nil {
				return err
			}

			usage.Archives += m.Archives
			usage.ArchiveCount += m.ArchiveCount
			usage.Sidecars += m.Sidecars
			usage.SidecarCount += m.SidecarCount
			usage.Parquet += m.Parquet
			usage.ParquetCount += m.ParquetCount
			usage.Prunable += m.Prunable
			usage.PrunableCount += m.PrunableCount

			return nil
		}

		info, err := d.Info()
		if err != nil {
			// WalkDir hands back a DirEntry that has not been stat'd, so this
			// is where a file that went away between ReadDir and now shows up.
			// It is the ordinary outcome of measuring a cache while something
			// is writing to it: every cache write goes through a temporary
			// file in its destination directory, and writeAtomic renames those
			// away. A file that is gone occupies nothing, so counting nothing
			// for it is the accurate answer rather than a concession.
			//
			// Only that one error. EACCES on a directory that lost search
			// permission, or EIO from a volume having a bad day, means this
			// walk cannot see what it is being asked to measure, and a size
			// report is worthless if it is allowed to guess.
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}

			return err
		}

		// Not one of an entry's three names. A sidecar-suffixed file that does
		// not name a .zip is still counted as a sidecar, as it always was:
		// the classification by suffix belongs to Binance's naming, not to
		// whether this library would have written that exact name.
		if strings.HasSuffix(path, vision.ChecksumSuffix) {
			usage.Sidecars += info.Size()
			usage.SidecarCount++

			return nil
		}

		usage.Other += info.Size()
		usage.OtherCount++

		return nil
	})
	if err != nil {
		return CacheUsage{}, fmt.Errorf("cache: measuring %s: %w", c.root, err)
	}

	return usage, nil
}

// measureEntry counts one entry's files and decides whether its archive is
// prunable, all under one shared read of the entry.
func (c *cache) measureEntry(ctx context.Context, k entryKey) (CacheUsage, error) {
	lock, err := c.lockPath(k)
	if err != nil {
		return CacheUsage{}, err
	}

	var m CacheUsage

	err = c.readShared(ctx, lock, func() error {
		m = CacheUsage{}

		archive, err := lstatSize(k.archive())
		if err != nil {
			return err
		}

		sidecar, err := lstatSize(k.sidecar())
		if err != nil {
			return err
		}

		parquet, err := lstatSize(k.parquet())
		if err != nil {
			return err
		}

		if archive >= 0 {
			m.Archives, m.ArchiveCount = archive, 1
		}

		if sidecar >= 0 {
			m.Sidecars, m.SidecarCount = sidecar, 1
		}

		if parquet >= 0 {
			m.Parquet, m.ParquetCount = parquet, 1
		}

		// Prunable from the same look: the archive that was just measured,
		// against the sidecar and parquet that were just measured beside it.
		if archive < 0 {
			return nil
		}

		if err := c.step(stepUsagePrunable, k.archive()); err != nil {
			return err
		}

		kept := archivePrunable(ctx, k.archive())
		if ctx.Err() != nil {
			return errkind.Interrupted(ctx, fmt.Errorf("cache: deciding whether %s is prunable: %w",
				filepath.Base(k.archive()), ctx.Err()))
		}

		if kept == nil {
			m.Prunable, m.PrunableCount = archive, 1
		}

		return nil
	})
	if err != nil {
		return CacheUsage{}, err
	}

	return m, nil
}

// lstatSize returns the size of the file at path, or -1 if nothing is there.
// Any other failure to look is an error: see the note in [cache.usage].
func lstatSize(path string) (int64, error) {
	info, err := os.Lstat(path)

	switch {
	case err == nil:
		return info.Size(), nil

	case errors.Is(err, fs.ErrNotExist):
		return -1, nil

	default:
		return 0, err
	}
}

// prune deletes tier-1 archives that tier 2 no longer needs, yielding one
// [PruneResult] per archive considered.
//
// [Loader.PruneArchives] is the exported door and carries the part of this a
// caller needs. What follows is why it is safe.
//
// # The rule
//
// An archive may go when the parquet beside it would be accepted by the read
// path: same source hash, same [CodecVersion], same schema. That is not a
// similar rule to the reader's, it is [checkParquet] — the same two gates
// cache.load opens with — so the two cannot drift into disagreeing about which
// files are usable.
//
// What that buys is stated as an invariant rather than a hope: **every read
// that succeeds before a prune succeeds after it.** Step 1 of cache.load reads
// the sidecar and the parquet and touches neither the archive nor the network,
// and this deletes nothing that step 1 was not already answering from.
//
// # Under the entry's lock
//
// The walk only discovers archives. A deleting prune then takes the entry's
// lock exclusively, looks at the archive, sidecar and parquet as they are now,
// decides, deletes, and releases the lock before yielding — so it never
// removes an archive a load is decoding from, and never decides from a parquet
// a repair is about to replace. A dry run reaches the same verdict under a
// shared lock and changes nothing; on a cache that has never had a lock file
// it creates none, so it works on a cache mounted read-only.
//
// An archive that is gone by the time its lock is held — pruned or evicted by
// somebody else — is skipped rather than reported.
//
// # What it costs
//
// A future one. Tier 1 is what a rebuild is built from, so a pruned cache pays
// a download wherever it would otherwise have paid a decode — when
// [CodecVersion] moves, or when a parquet fails a page checksum. That is the
// trade docs/caching.md describes, and it is why this is a command rather than
// something the cache does on its own.
//
// # Two error channels, as everywhere else here
//
// The yielded error ends the iteration: the root could not be walked, a lock
// could not be taken, or ctx was cancelled — including in the middle of a
// verdict, which is never reported as a Kept reason. An archive that was kept
// is not that and stops nothing — it arrives in [PruneResult.Kept] with a nil
// error beside it, because reporting on every archive is the whole job.
func (c *cache) prune(ctx context.Context, opts PruneOptions) iter.Seq2[PruneResult, error] {
	return func(yield func(PruneResult, error) bool) {
		err := walkCacheFiles(ctx, c.root, func(path string, _ fs.DirEntry) error {
			// Extension alone, and no second test for the sidecar suffix. A
			// sidecar is named <archive>.CHECKSUM, so its filepath.Ext is
			// ".CHECKSUM" and this arm has already excluded it — a HasSuffix
			// check beside this one can never fire, and a guard that cannot
			// fire reads as though it were protecting against something.
			if filepath.Ext(path) != archiveExt {
				return nil
			}

			if err := c.step(stepPruneKey, path); err != nil {
				return err
			}

			result, ok, err := c.pruneArchive(ctx, path, opts.DryRun)
			if err != nil {
				return err
			}

			if !ok {
				return nil
			}

			if !yield(result, nil) {
				return fs.SkipAll
			}

			return nil
		})
		if err != nil {
			yield(PruneResult{}, fmt.Errorf("cache: pruning %s: %w", c.root, err))
		}
	}
}

// pruneArchive reaches the verdict on one archive and, unless dryRun, acts on
// it, under the entry's lock. ok is false when the archive is no longer there.
func (c *cache) pruneArchive(ctx context.Context, path string, dryRun bool) (PruneResult, bool, error) {
	k, _ := keyOf(path)

	lock, err := c.lockPath(k)
	if err != nil {
		return PruneResult{}, false, err
	}

	var (
		result PruneResult
		ok     bool
	)

	// consider is the verdict, shared by both branches so a dry run and a
	// real run cannot disagree about it.
	consider := func() error {
		result, ok = PruneResult{Path: path}, false

		// Size is read before the verdict so that a kept archive still
		// reports what it is occupying. A caller explaining why a prune
		// freed nothing needs that number as much as the freed one.
		info, err := os.Lstat(path)

		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil

		case err != nil:
			result.Kept, ok = err, true

			return nil
		}

		result.Size = info.Size()
		result.Kept = archivePrunable(ctx, path)
		ok = true

		if ctx.Err() != nil {
			return errkind.Interrupted(ctx, fmt.Errorf("cache: deciding whether %s is prunable: %w",
				filepath.Base(path), ctx.Err()))
		}

		return nil
	}

	if dryRun {
		if err := c.readShared(ctx, lock, consider); err != nil {
			return PruneResult{}, false, err
		}

		return result, ok, nil
	}

	lk, err := cachefs.Exclusive(ctx, lock)
	if err != nil {
		return PruneResult{}, false, err
	}

	defer lk.Release()

	if err := consider(); err != nil {
		return PruneResult{}, false, err
	}

	if ok && result.Kept == nil {
		// Only the archive. The sidecar stays because tier 2 is validated
		// against the hash in it, and the parquet stays because it is the
		// whole point — see cachePaths for the three files and
		// CacheUsage.Sidecars for what deleting the wrong one would cost.
		//
		// cachefs.Remove, like every other deletion of a cache file, so that
		// on Windows the unlink is durable (see evictEntry).
		if err := cachefs.Remove(path); err != nil {
			result.Err = err
		} else {
			result.Removed = true
		}
	}

	return result, ok, nil
}

// archivePrunable reports whether the archive at this path may be deleted,
// returning nil when it may and the reason it may not otherwise.
//
// The two files it consults are derived from the archive's own path rather than
// from an [archiveRef], because a walk of the cache tree has a path and would
// have to parse a symbol, an interval and a period back out of it to build one.
// Deriving downward is the direction that cannot be wrong: cachePaths built
// these three names from one stem, and this rebuilds the same two from the same
// stem.
//
// # The context
//
// This used to be a stated exception to the rule that I/O takes a context. It
// takes one now because it runs inside a walk and under a lock, and a
// cancelled caller must neither start new file work nor have its cancellation
// read back as a verdict. The callers check ctx after it returns, so a reason
// that is really a cancellation is never reported as one.
func archivePrunable(ctx context.Context, archive string) error {
	name := filepath.Base(archive)

	// The sidecar first, and not only because it is smaller. Its hash is half
	// of what the parquet is checked against, so there is no verdict to reach
	// without it — an archive whose sidecar is missing or unreadable is one
	// whose tier 2 cannot be validated at all, and therefore one to keep.
	sum, err := readSidecar(ctx, archive+vision.ChecksumSuffix, name)
	if err != nil {
		return err
	}

	return checkParquetFile(
		ctx,
		strings.TrimSuffix(archive, archiveExt)+parquetExt,
		parquetStamp{SourceFile: name, SourceSHA256: sum},
	)
}

// checkParquetFile is [checkParquet] against a path, and the footer-only sibling
// of [readParquetFile]: same open, same stat, same reason for needing the size,
// and it stops before the first row.
//
// The footer read is bounded — one seek to the end of the file — so ctx is
// checked once, before the file is opened.
func checkParquetFile(ctx context.Context, path string, want parquetStamp) error {
	if err := ctx.Err(); err != nil {
		return errkind.Interrupted(ctx, fmt.Errorf("cache: checking %s: %w", filepath.Base(path), err))
	}

	f, err := os.Open(path)
	if err != nil {
		return err
	}

	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("cache: %s: %w", filepath.Base(path), err)
	}

	return checkParquet(f, info.Size(), want)
}

// walkCacheFiles calls fn for every regular file under root, in directory order.
//
// It exists because three commands now walk this tree and the interesting part
// of each is what it does with a file, not the three pieces of boilerplate that
// get it there: WalkDir reports its own errors through the callback, a cache
// root that has never been created is an empty cache rather than a fault, and a
// cancelled caller should not wait out the rest of the tree.
//
// The lock tree, [cachefs.LockDir], is skipped whole: lock files are metadata,
// and no walk counts, verifies or deletes them.
//
// WalkDir over Walk, as everywhere here: it hands back an fs.DirEntry and does
// not stat what it passes, so a caller that only wants archives pays one syscall
// per file instead of two.
//
// A callback returning fs.SkipAll ends the walk without an error, which is how
// an iterator built on this reports a consumer that stopped asking.
func walkCacheFiles(ctx context.Context, root string, fn func(path string, d fs.DirEntry) error) error {
	// "The cache root has never been created" is settled here, once, before the
	// walk starts — and deliberately not by matching fs.ErrNotExist out of
	// whatever the walk came back with.
	//
	// Those look like the same question and are not. One ErrNotExist means the
	// root is absent, which is an empty cache; another means a file went away
	// while the walk was looking at it, which is a walk that saw part of the
	// tree. A cache is written through temporary files in the destination
	// directory, so the second happens whenever `bmd cache` runs during a
	// download: ReadDir lists .BTCUSDT-1h-2024-01.zip.tmp-9134, writeAtomic
	// renames it away, and the callback's d.Info() returns ENOENT. Deciding
	// from the final error alone cannot tell the two apart, so a walk that
	// stopped after twelve of four hundred entries would return nil and the
	// caller would print twelve as the whole cache.
	//
	// Stat answers only the first question, and every error the walk yields
	// after this point is a real one belonging to the caller.
	if _, err := os.Stat(root); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}

		return err
	}

	locks := filepath.Join(root, cachefs.LockDir)

	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// A directory that vanished under us, or one we cannot read.
			// Returning it stops the walk, which is the honest outcome: a
			// report that silently skipped a subtree would describe the cache
			// as smaller, or cleaner, than it was ever able to see.
			return err
		}

		if d.IsDir() {
			if path == locks {
				return fs.SkipDir
			}

			return nil
		}

		if err := ctx.Err(); err != nil {
			return err
		}

		return fn(path, d)
	})
}
