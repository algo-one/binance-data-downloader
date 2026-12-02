package cachefs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/algo-one/binance-data-downloader/internal/errkind"
	"github.com/algo-one/binance-data-downloader/internal/vision"
)

// hashChunk is how much of a file [HashFile] reads between two looks at its
// context.
//
// One mebibyte is a few hundred microseconds of SHA-256 on current hardware, so
// a cancelled `bmd verify` stops within a millisecond however large the archive
// — a 93 MB `1s` month used to be hashed to the end first — while the cost of
// checking is one comparison per megabyte.
const hashChunk = 1 << 20

// DefaultDir is where the cache lives when nobody says otherwise: a "bmd"
// directory inside the operating system's own cache location.
//
// os.UserCacheDir is the portable spelling of a place that differs everywhere —
// ~/Library/Caches on macOS, $XDG_CACHE_HOME or ~/.cache on Linux,
// %LocalAppData% on Windows. Using it means the cache lands where the platform
// expects, which matters because these directories are the ones a system knows
// it may clear: the data here is re-downloadable by definition.
//
// It lives here rather than in the library because the bmd command needs the
// same answer: `verify -rm` takes the cache's locks itself, and a lock path is
// computed from the cache root.
func DefaultDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("cache: locating the user cache directory: %w", err)
	}

	return filepath.Join(base, "bmd"), nil
}

// HashFile returns the SHA-256 of a file's contents, in lowercase hex, checking
// ctx between bounded reads.
//
// # Why not io.Copy
//
// io.Copy runs to the end of the file with no way to stop it, and an archive of
// one-second candles is 93 MB. Reading in [hashChunk] pieces and looking at ctx
// between them is what lets Ctrl-C during `bmd verify` stop the hash rather than
// wait it out. A single read(2) still runs to completion — no system call in Go
// can be interrupted by a context — which is why the pieces are bounded.
//
// A cancelled hash returns an error marked with [errkind.Interrupted], never a
// digest of the bytes read so far. The callers depend on that: a partial digest
// would compare unequal to the sidecar and be reported as corruption.
func HashFile(ctx context.Context, path string) (string, error) {
	if ctx.Err() != nil {
		return "", errkind.Interrupted(ctx, fmt.Errorf("cache: hashing %s: %w", path, ctx.Err()))
	}

	f, err := os.Open(path)
	if err != nil {
		return "", err
	}

	defer func() { _ = f.Close() }()

	h := sha256.New()
	buf := make([]byte, hashChunk)

	for {
		if ctx.Err() != nil {
			return "", errkind.Interrupted(ctx, fmt.Errorf("cache: hashing %s: %w", path, ctx.Err()))
		}

		n, err := f.Read(buf)

		// Write the bytes before looking at the error. io.Reader allows a
		// read to return data *and* io.EOF together, and dropping the data on
		// that path would hash a shorter file than the one on disk.
		h.Write(buf[:n])

		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return "", err
		}
	}

	// Lowercase hex, which is the case Binance publishes its sidecars in and
	// the case vision.ReadChecksum normalises to.
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ReadSidecar reads a .CHECKSUM file from disk and returns the hash in it,
// checking that the sidecar names wantName.
//
// The read is bounded at [vision.MaxChecksumSize] — about a hundred bytes — so
// one check of ctx before opening is enough: there is no long read to break up.
// It is still taken, so that a cancelled caller does not start new file work.
func ReadSidecar(ctx context.Context, path, wantName string) (string, error) {
	if ctx.Err() != nil {
		return "", errkind.Interrupted(ctx, fmt.Errorf("cache: reading %s: %w", path, ctx.Err()))
	}

	f, err := os.Open(path)
	if err != nil {
		return "", err
	}

	defer func() { _ = f.Close() }()

	// The bound and the parse both live in vision, beside the writer of this
	// same format, so the network path and this one cannot disagree about it.
	sum, err := vision.ReadChecksum(f, wantName)
	if err != nil {
		return "", fmt.Errorf("cache: %s: %w", filepath.Base(path), err)
	}

	return sum, nil
}

// Removal is what [RemoveFailed] did with one entry `bmd verify` reported.
type Removal struct {
	// Removed lists the files deleted, archive first.
	Removed []string

	// Kept is why nothing was deleted, when nothing was. Empty when Removed is
	// not.
	Kept string
}

// RemoveFailed deletes a cache entry `bmd verify -rm` reported as failed — but
// only if it still fails now.
//
// # Why it checks again
//
// Because the report is old by the time anybody acts on it. Verification runs
// under a shared lock and releases it before handing the result over, so
// between the verdict and this call another process can have repaired the
// entry, refetched it, or pruned its archive. Deleting on the strength of the
// old verdict would remove a healthy archive, or — worse — the sidecar a pruned
// entry's parquet is validated against.
//
// So this takes the entry's lock exclusively and re-verifies the current
// generation before deleting anything:
//
//   - The archive is gone: it was pruned or evicted since. Nothing is deleted;
//     a retained sidecar and parquet are a working entry.
//   - The archive is there and its sidecar is absent: the half-written entry
//     the cache's write order can leave. The archive goes.
//   - Both are there and the archive hashes to the sidecar's value: it was
//     replaced since the report. Nothing is deleted.
//   - Both are there and they disagree: the archive goes, then the sidecar.
//   - Anything else — an unreadable sidecar, a read error while hashing — is
//     not a confirmed failure, and nothing is deleted.
//
// The parquet is never touched; see removeEntry in cmd/bmd/verify.go.
func RemoveFailed(ctx context.Context, root, archive, sidecar string) (Removal, error) {
	lockPath, err := LockPath(root, filepath.Dir(archive), strings.TrimSuffix(filepath.Base(archive), ".zip"))
	if err != nil {
		return Removal{}, err
	}

	lk, err := Exclusive(ctx, lockPath)
	if err != nil {
		return Removal{}, err
	}

	defer lk.Release()

	switch _, err := os.Lstat(archive); {
	case errors.Is(err, fs.ErrNotExist):
		return Removal{Kept: "the archive is gone since it was verified; its sidecar and parquet are kept"}, nil

	case err != nil:
		return Removal{}, err
	}

	var remove []string

	want, err := ReadSidecar(ctx, sidecar, filepath.Base(archive))

	switch {
	case ctx.Err() != nil:
		return Removal{}, errkind.Interrupted(ctx, fmt.Errorf("cache: re-verifying %s: %w", archive, ctx.Err()))

	case errors.Is(err, fs.ErrNotExist):
		remove = []string{archive}

	case err != nil:
		return Removal{Kept: fmt.Sprintf("its sidecar cannot be read now: %v", err)}, nil

	default:
		got, err := HashFile(ctx, archive)

		switch {
		case ctx.Err() != nil:
			return Removal{}, errkind.Interrupted(ctx, fmt.Errorf("cache: re-verifying %s: %w", archive, ctx.Err()))

		case err != nil:
			return Removal{Kept: fmt.Sprintf("it cannot be read now: %v", err)}, nil

		case got == want:
			return Removal{Kept: "it matches its checksum now; it was replaced after it was verified"}, nil
		}

		remove = []string{archive, sidecar}
	}

	var out Removal

	for _, path := range remove {
		// Absent counts as removed: the lock is held, so nothing this
		// protocol coordinates with can have deleted it, and something that
		// does not take the lock deleting it first leaves the same result.
		//
		// Remove rather than os.Remove: on Windows it is the form whose
		// result survives a crash, which a later republication relies on.
		if err := Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return out, err
		}

		out.Removed = append(out.Removed, path)
	}

	return out, nil
}
