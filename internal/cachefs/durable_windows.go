//go:build windows

package cachefs

import (
	"errors"
	"fmt"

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

// SyncBarrier reports that Windows cannot make an earlier unlink durable on
// demand.
//
// There is no directory flush and no write-through delete, so the guarantee the
// barrier exists for — an invalidated sidecar cannot reappear beside a new
// archive after a crash — is not one this platform can give. Returning an error
// makes the cache stop before it touches the old archive, which is the plan's
// "fail safely before unsupported changed-digest publication": the entry is
// left as it was, and a cold fill, which needs no barrier, still works.
func SyncBarrier(dir string) error {
	return fmt.Errorf("cache: making changes to %s durable: %w", dir, errors.ErrUnsupported)
}
