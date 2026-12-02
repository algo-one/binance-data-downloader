// Every platform neither lock_unix.go nor lock_windows.go builds for — AIX,
// Plan 9, js/wasm, WASI. The constraint is the negation of the other two.

//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris || windows)

package cachefs

import (
	"errors"
	"fmt"
	"os"
)

// tryLock reports that this platform has no lock the cache can rely on.
//
// An error rather than a lock that always succeeds: a no-op lock would let two
// writers publish into one entry at once while every caller believed the
// opposite. Readers of a cache that has no lock files still work (see
// [ReadShared]); anything that must take a lock fails, and says why.
func tryLock(f *os.File, _ bool) error {
	return fmt.Errorf("cache: locking %s: %w", f.Name(), errors.ErrUnsupported)
}
