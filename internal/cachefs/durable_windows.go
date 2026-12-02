//go:build windows

package cachefs

import (
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// Rename moves oldpath onto newpath, atomically, replacing what was there, and
// does not return until the move is on disk.
//
// Windows has no way to fsync a directory — it will not open one for writing —
// so the POSIX route to a durable rename is closed. MoveFileEx with
// MOVEFILE_WRITE_THROUGH is the documented equivalent: "the function does not
// return until the file is actually moved on the disk". os.Rename uses
// MoveFileEx too, without that flag, which is why this does not call it.
func Rename(oldpath, newpath string) error {
	from, err := windows.UTF16PtrFromString(oldpath)
	if err != nil {
		return fmt.Errorf("cache: renaming %s: %w", oldpath, err)
	}

	to, err := windows.UTF16PtrFromString(newpath)
	if err != nil {
		return fmt.Errorf("cache: renaming to %s: %w", newpath, err)
	}

	if err := windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return fmt.Errorf("cache: renaming %s to %s: %w", oldpath, newpath, err)
	}

	return nil
}

// SyncAfterRename has nothing left to do: [Rename] already waited for the move
// to reach the disk.
func SyncAfterRename(string) error {
	return nil
}

// Remove deletes path so that the deletion is on disk when it returns.
//
// There is no directory flush and no write-through delete on Windows, but a
// rename can be made durable, so the removal is done as one: path is renamed to
// a sibling tombstone with [Rename], whose MOVEFILE_WRITE_THROUGH does not
// return until the move is on disk, and the tombstone is then deleted. Once
// Rename returns, the name path no longer exists even after a crash, which is
// the whole guarantee the cache needs from a removal. Deleting the tombstone
// afterwards is ordinary housekeeping: a crash before it finishes leaves a
// stray ".tmp-removed" file, which the cache already treats as the leftover of
// an interrupted write, and nothing can resurrect path itself.
//
// The tombstone's name is fixed rather than unique. Callers hold the entry's
// exclusive lock, so nobody else is removing the same path, and
// MOVEFILE_REPLACE_EXISTING overwrites a tombstone an earlier crash left.
//
// A path that does not exist returns an error matching [fs.ErrNotExist], as
// os.Remove does.
func Remove(path string) error {
	tomb := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".tmp-removed")

	if err := Rename(path, tomb); err != nil {
		return err
	}

	// The removal that matters is already durable. A tombstone that cannot be
	// deleted now is junk, not a stale generation, so the error is dropped on
	// purpose.
	_ = os.Remove(tomb)

	return nil
}

// SyncBarrier has nothing left to do on Windows. The barrier exists so that an
// earlier unlink cannot be undone by a crash; every removal this library makes
// of a cache file (publication, repair, eviction and pruning) goes through
// [Remove], which is durable by itself, so there is no pending change for a
// barrier to wait on.
//
// The residual assumption is a deletion made outside this library: by hand, or
// by an older version that used os.Remove. Windows offers no way to confirm
// such a deletion is durable. It is accepted because NTFS commits metadata
// through an ordered log, and the write-through rename that publishes the new
// archive cannot reach the disk ahead of an earlier unlink in that log.
func SyncBarrier(string) error {
	return nil
}
