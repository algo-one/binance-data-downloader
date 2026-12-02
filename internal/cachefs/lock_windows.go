//go:build windows

package cachefs

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// tryLock makes one non-blocking attempt to lock f, shared or exclusive.
//
// LockFileEx locks a byte range of the file through one handle. Locking one
// byte at offset 0 of an empty file is allowed — Windows permits locks past the
// end of a file — and nothing ever reads or writes the lock file, so the range
// is a token rather than a region of data. Like flock on Unix, the lock belongs
// to the handle, so two Loaders in one process exclude each other, and closing
// the handle (including at process exit) releases it.
func tryLock(f *os.File, exclusive bool) error {
	flags := uint32(windows.LOCKFILE_FAIL_IMMEDIATELY)
	if exclusive {
		flags |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}

	// The OVERLAPPED structure is where LockFileEx takes the range's starting
	// offset; its zero value is offset 0.
	var ol windows.Overlapped

	err := windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, &ol)

	switch {
	case err == nil:
		return nil

	case errors.Is(err, windows.ERROR_LOCK_VIOLATION):
		return errBusy

	default:
		return &os.PathError{Op: "LockFileEx", Path: f.Name(), Err: err}
	}
}
