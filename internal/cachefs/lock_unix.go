// The build constraint below is Go's way of compiling a file only for some
// platforms. It names every system for which golang.org/x/sys/unix provides
// Flock — Linux and macOS, which bmd is packaged for, plus the BSDs and
// Solaris (illumos satisfies "solaris" too). lock_other.go covers everything
// else with an error rather than a silent no-op lock.

//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package cachefs

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// tryLock makes one non-blocking attempt to lock f, shared or exclusive.
//
// # Why flock and not fcntl
//
// POSIX record locks (fcntl F_SETLK) belong to the *process*: a second lock on
// the same file from the same process silently succeeds, and closing any
// descriptor for the file drops every lock the process holds on it. Two Loaders
// in one program sharing a cache would not exclude each other at all. flock(2)
// locks belong to the open file description, so each Lock in this package
// excludes every other — in this process or any other — which is the guarantee
// the cache needs.
//
// The cost is network filesystems: Linux emulates flock on NFS with POSIX
// locks, which reintroduces the per-process behaviour. docs/caching.md asks for
// a local filesystem for that reason.
func tryLock(f *os.File, exclusive bool) error {
	how := unix.LOCK_SH
	if exclusive {
		how = unix.LOCK_EX
	}

	for {
		// Fd hands over the raw descriptor number. It is only valid while f
		// is open, which it is for the whole of this call.
		err := unix.Flock(int(f.Fd()), how|unix.LOCK_NB)

		switch {
		case err == nil:
			return nil

		case errors.Is(err, unix.EINTR):
			// A signal arrived during the call. Nothing happened; ask again.
			continue

		case errors.Is(err, unix.EWOULDBLOCK):
			// EWOULDBLOCK is EAGAIN on every platform this file builds for:
			// the lock is held by somebody else.
			return errBusy

		default:
			return &os.PathError{Op: "flock", Path: f.Name(), Err: err}
		}
	}
}
