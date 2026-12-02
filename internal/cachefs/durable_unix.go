//go:build !windows

package cachefs

import "os"

// Rename moves oldpath onto newpath, atomically, replacing what was there.
//
// On POSIX this is rename(2) and nothing more; durability is the separate
// [SyncAfterRename] step, so that the two can fail — and be tested — apart.
func Rename(oldpath, newpath string) error {
	return os.Rename(oldpath, newpath)
}

// SyncAfterRename makes a rename into dir durable by syncing dir.
func SyncAfterRename(dir string) error {
	return SyncDir(dir)
}

// SyncBarrier makes every change already made to dir durable — an unlink in
// particular — by syncing dir. The cache calls it before renaming a new archive
// into a directory whose sidecar it removed, or found absent, so that no crash
// can bring an old sidecar back beside the new archive.
func SyncBarrier(dir string) error {
	return SyncDir(dir)
}
