// Package cachefs holds the filesystem rules that more than one part of this
// module has to obey identically: the per-archive lock that coordinates every
// reader and writer of a shared cache directory, the durable publication steps
// the cache commits tier 1 with, and the context-aware hashing and sidecar
// reads that verification is built from.
//
// # Why this is a package of its own
//
// Because two packages need it and neither can import the other. The library
// (the root package) fills, verifies, prunes and evicts the cache; the bmd
// command's `verify -rm` deletes from it directly. Both must take the same lock
// on the same file before touching an entry, or the lock protects nothing. An
// internal package is how Go shares code between the two without making it part
// of the public API: the compiler refuses an import of anything under
// internal/ from outside this module.
//
// # The protocol in one paragraph
//
// Every cache entry — an archive, its .CHECKSUM sidecar and the parquet built
// from them — has one lock file, stored outside the entry's own directory under
// <root>/.bmd-locks/. Readers take it shared, writers and deleters take it
// exclusive. A reader that finds no lock file at all is reading a cache no
// writer of this version has touched yet (a "legacy" key): it reads without a
// lock, then checks again, and throws its result away if a lock file appeared
// in the meantime. Lock files are never deleted. docs/caching.md has the whole
// narrative, including what this does not coordinate with.
package cachefs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/algo-one/binance-data-downloader/internal/errkind"
)

// LockDir is the directory, directly under the cache root, that holds every
// lock file.
//
// # Why not beside the entry it protects
//
// Because a lock file can never be deleted (see [Lock]), and a data directory
// holding one can therefore never be emptied. Eviction removes the directories
// it empties, and `bmd cache` reports an emptied tree as empty; both would stop
// being true the first time a lock was taken. A separate tree mirrors the data
// layout, keeps every data directory removable, and is one name for the cache
// walks to skip.
//
// The leading dot keeps it out of a casual listing, and the bmd- prefix keeps
// it from colliding with anything a person might put in a directory they
// pointed the cache at.
const LockDir = ".bmd-locks"

// lockExt is the lock file's extension. It is deliberately not .zip, .parquet
// or .CHECKSUM, so nothing that classifies cache files by name can mistake one
// for data.
const lockExt = ".lock"

// lockPerm and lockDirPerm are the modes lock metadata is created with.
//
// World-readable, for the same reason cache files are: a second user sharing a
// cache directory must be able to open a lock file to take it shared, and
// there is nothing secret in an empty file.
const (
	lockPerm    fs.FileMode = 0o644
	lockDirPerm fs.FileMode = 0o755
)

// pollStart and pollMax bound how often a blocked acquisition retries.
//
// # Why polling at all
//
// Because a blocking flock(2) cannot be cancelled. The call sits in the kernel
// until the lock is free, and no context can reach it there — a goroutine
// parked in it would outlive the caller that gave up. A non-blocking attempt in
// a loop, with a timer between attempts that a context can interrupt, turns
// "wait for the lock" into something select can abandon.
//
// The interval doubles from 1 ms to 50 ms. Most waits are short — a reader
// queued behind a parquet build — and are answered within a few milliseconds;
// a wait behind a download settles into twenty attempts a second, which costs
// nothing measurable.
const (
	pollStart = time.Millisecond
	pollMax   = 50 * time.Millisecond
)

// errBusy is what a platform's tryLock reports when another holder has the
// lock. It never leaves this package: [acquire] turns it into another attempt.
var errBusy = errors.New("lock is held")

// Lock is one held lock on one cache entry.
//
// # Ownership
//
// A Lock is owned by exactly one operation, from acquisition to [Lock.Release],
// and released on every path out of it — success, failure and cancellation —
// with a defer at the acquisition site. Nothing hands a Lock to another
// goroutine, and nothing yields an iterator result while holding one: a
// consumer that runs arbitrary code between results could otherwise hold every
// other reader and writer of that entry for as long as it liked.
//
// # What it is on disk
//
// An OS advisory lock on an open file descriptor: flock(2) on Unix,
// LockFileEx on Windows. Both are tied to the descriptor (the open file
// description, in POSIX terms), not to the process, so two Loaders in one
// process exclude each other exactly as two processes do. Both are released by
// the kernel when the descriptor closes, which includes the process exiting or
// being killed — a crashed writer cannot leave a key locked forever.
//
// The file itself is empty and stays on disk forever. Deleting it would be a
// race nobody can win: a second process that opened the old file a moment
// before the unlink would lock an inode no longer reachable by name, a third
// would create a new file, and the two would each believe they held the only
// lock on the key.
type Lock struct {
	f *os.File
}

// Release gives the lock back by closing its descriptor.
//
// It is safe on a nil Lock and safe to call twice, so a deferred Release never
// needs a guard. The close error is dropped deliberately: closing an empty file
// that was opened only to be locked has nothing to flush, and the kernel drops
// the lock with the descriptor either way.
func (l *Lock) Release() {
	if l == nil || l.f == nil {
		return
	}

	_ = l.f.Close()
	l.f = nil
}

// LockPath returns the lock file for the cache entry whose files sit in dir and
// share stem — e.g. stem BTCUSDT-1h-2024-01 for BTCUSDT-1h-2024-01.zip, its
// sidecar and its parquet.
//
// The path mirrors dir's position under root inside [LockDir]:
//
//	<root>/spot/klines/BTCUSDT/1h/monthly/BTCUSDT-1h-2024-01.zip
//	<root>/.bmd-locks/spot/klines/BTCUSDT/1h/monthly/BTCUSDT-1h-2024-01.lock
//
// # Keyed by the root and the entry, and canonical by construction
//
// Two Loaders pointed at the same directory by different spellings — a
// relative path and an absolute one, or a path through a symlink — compute
// different strings here. They still reach the same lock, because the string is
// resolved by the kernel when the file is opened, and the lock lives on the
// inode it resolves to rather than on the name. Nothing in memory is keyed by
// this string, so there is no in-process table that two spellings could split.
//
// A dir outside root is refused rather than mapped somewhere: a lock taken in
// the wrong place protects nothing and fails silently.
func LockPath(root, dir, stem string) (string, error) {
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return "", fmt.Errorf("cache: locating the lock for %s: %w", filepath.Join(dir, stem), err)
	}

	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("cache: %s is outside the cache root %s", dir, root)
	}

	return filepath.Join(root, LockDir, rel, stem+lockExt), nil
}

// Shared takes the lock at path for reading, waiting until no writer holds it
// or until ctx ends.
//
// It never creates anything. The file is opened read-only, and a lock file that
// does not exist is reported as an error wrapping [fs.ErrNotExist] — which is
// not a failure but the legacy case [ReadShared] handles. Readers must work on
// a cache mounted read-only, and on one written by an older version of this
// library that never created lock files.
//
// flock(2) does not care how the descriptor was opened, and LockFileEx needs
// only read access, so a read-only descriptor is enough for a shared lock on
// both.
func Shared(ctx context.Context, path string) (*Lock, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	if err := acquire(ctx, f, false); err != nil {
		_ = f.Close()

		return nil, fmt.Errorf("cache: taking %s shared: %w", path, err)
	}

	return &Lock{f: f}, nil
}

// Exclusive takes the lock at path for writing, creating the lock file and its
// directories if they are not there yet, and waits until no other holder has it
// or until ctx ends.
//
// Creating the file is the step that makes a key "participating": from this
// moment every reader of this version takes the lock rather than reading
// unlocked, which is why a writer must call this *before* it changes any of an
// entry's files.
func Exclusive(ctx context.Context, path string) (*Lock, error) {
	if err := ctx.Err(); err != nil {
		return nil, interrupted(ctx, path)
	}

	// Clean is a no-op on a path LockPath built, and it is here anyway: this
	// creates directories and a file, so it states at the point of creation
	// that the name has no "." or ".." elements left to walk anywhere
	// unexpected. gosec's taint check recognises it as that statement.
	path = filepath.Clean(path)

	if err := os.MkdirAll(filepath.Dir(path), lockDirPerm); err != nil {
		return nil, fmt.Errorf("cache: creating lock directory for %s: %w", path, err)
	}

	// O_CREATE without O_TRUNC or O_EXCL: open the file if it is there, create
	// it if it is not, and never change it. Two processes racing to create it
	// both succeed and both open the same inode, which is exactly what a lock
	// file needs.
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, lockPerm)
	if err != nil {
		return nil, fmt.Errorf("cache: opening lock %s: %w", path, err)
	}

	if err := acquire(ctx, f, true); err != nil {
		_ = f.Close()

		return nil, fmt.Errorf("cache: taking %s exclusive: %w", path, err)
	}

	return &Lock{f: f}, nil
}

// Exists reports whether the lock file at path is there, as a hint.
//
// It is only ever a hint, because the answer can change the moment it is given.
// The cache uses it to decide whether a cold download may be staged before any
// lock metadata is created; what makes that safe is the re-check under the
// exclusive lock afterwards, not this answer.
func Exists(path string) bool {
	_, err := os.Lstat(path)

	return err == nil
}

// ReadShared runs read under the read-only half of the protocol, and returns
// its error.
//
// read may run more than once, and only its last run counts: a caller must
// reset whatever it collects at the top of read, not accumulate across runs.
//
// # The two cases
//
// A key with a lock file is read under a shared lock: no writer can change its
// files while read runs.
//
// A key with *no* lock file was last written by nothing that takes these locks
// — a cache from an older binary, or one that has only ever been read. It is
// read without a lock, and then the lock file is looked for again. Only if it
// is absent at both points is the result kept, because a writer of this version
// creates the lock file before touching any data file and never removes it: if
// it is still absent afterwards, no participating writer can have run in
// between. If it appeared, a writer may have changed files while read was
// looking, so the result is discarded and read runs again under a shared lock.
//
// Nothing here creates a file or a directory, which is what lets a dry run work
// on a cache mounted read-only.
func ReadShared(ctx context.Context, lockPath string, read func() error) error {
	for {
		lk, err := Shared(ctx, lockPath)
		if err == nil {
			// Released before returning, on every path — including a read that
			// panics, since a deferred call still runs while a panic unwinds.
			defer lk.Release()

			return read()
		}

		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}

		// The legacy path: absent before.
		readErr := read()

		switch _, err := os.Lstat(lockPath); {
		case errors.Is(err, fs.ErrNotExist):
			// Absent after as well. The result stands, whatever it was.
			return readErr

		case err != nil:
			// The question could not be answered, and an answer this function
			// cannot vouch for is not one to hand back.
			return fmt.Errorf("cache: checking for lock %s: %w", lockPath, err)
		}

		// A lock file appeared while read ran. Discard and go round again;
		// the next pass takes it shared.
	}
}

// acquire takes the lock on f, retrying a busy lock until it is free or ctx
// ends. See pollStart for why it polls.
func acquire(ctx context.Context, f *os.File, exclusive bool) error {
	delay := pollStart

	for {
		if ctx.Err() != nil {
			return interrupted(ctx, f.Name())
		}

		err := tryLock(f, exclusive)
		if err == nil {
			return nil
		}

		if !errors.Is(err, errBusy) {
			return err
		}

		t := time.NewTimer(delay)

		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()

			return interrupted(ctx, f.Name())
		}

		delay = min(delay*2, pollMax)
	}
}

// interrupted is the error for a wait that ctx ended.
//
// It is marked with [errkind.Interrupted] at the point of failure, which is the
// convention the cache's singleflight retry depends on: a waiter decides
// whether to ask again from how the shared load's error is marked, never from
// a context whose state may have changed since.
func interrupted(ctx context.Context, path string) error {
	return errkind.Interrupted(ctx, fmt.Errorf("cache: waiting for lock %s: %w", path, ctx.Err()))
}
