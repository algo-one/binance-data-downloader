package cachefs

import (
	"fmt"
	"os"
)

// This file and its two platform halves are the durability steps tier 1 is
// published with. "Durable" here means one specific thing: the change has
// reached stable storage, so a power cut after the call returns cannot undo it.
//
// # Why a rename is not enough on its own
//
// rename(2) is atomic — any observer sees the old name or the new one — but it
// is not durable. It changes the directory, and a directory is a file whose
// own contents sit in the page cache like any other until they are written
// back. After a crash the directory can come back as it was before the rename,
// or before an unlink, even though the call returned success. The fix on POSIX
// is to fsync the directory itself, which is what [SyncDir] does.
//
// # The functions the cache calls
//
//   - [Rename] moves a finished temporary file onto its final name.
//   - [SyncAfterRename] returns only once that rename is durable.
//   - [SyncBarrier] returns only once every earlier change to the directory —
//     in particular a sidecar unlink — is durable, before anything is renamed.
//   - [Remove] deletes a file; on Windows the deletion is itself durable, which
//     is how that platform satisfies the barrier.
//
// They are separate so that a test can fail each one on its own, and so that
// Windows, which reaches the same guarantees by a different route, can supply
// its own answer for each.

// SyncDir flushes a directory's own metadata to stable storage and reports
// whether it could.
//
// Unlike the best-effort flush the cache keeps for tier 2, every error here is
// returned. The callers are the steps of tier-1 publication where a silent
// failure would let a crash recover a sidecar vouching for a different archive
// than the one beside it, and a parquet stamped from it would then describe
// the wrong bytes. Failing the publication is the safe answer on a filesystem
// that cannot make the promise.
func SyncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("cache: opening %s to sync it: %w", dir, err)
	}

	if err := d.Sync(); err != nil {
		_ = d.Close()

		return fmt.Errorf("cache: syncing directory %s: %w", dir, err)
	}

	if err := d.Close(); err != nil {
		return fmt.Errorf("cache: closing directory %s: %w", dir, err)
	}

	return nil
}
