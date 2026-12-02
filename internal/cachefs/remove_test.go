package cachefs_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/algo-one/binance-data-downloader/internal/cachefs"
)

// TestRemove runs on every platform, so on Windows it exercises the
// write-through rename route and on Unix plain os.Remove: both must delete the
// file, leave no tombstone, and report a missing file as fs.ErrNotExist.
func TestRemove(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		exists  bool
		stale   bool // a tombstone left by a crashed Remove already exists
		wantErr error
	}{
		{name: "an existing file is removed", exists: true},
		// On Windows this is the MOVEFILE_REPLACE_EXISTING case: the fixed
		// tombstone name must be overwritten, not collide. Elsewhere there is
		// no tombstone, so the stray file is simply left alone and cleaned up
		// below.
		{name: "a stale tombstone is overwritten", exists: true, stale: true},
		{name: "a missing file reports ErrNotExist", wantErr: fs.ErrNotExist},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			path := filepath.Join(dir, "x.CHECKSUM")

			if tt.exists {
				if err := os.WriteFile(path, []byte("sum"), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			if tt.stale {
				tomb := filepath.Join(dir, ".x.CHECKSUM.tmp-removed")
				if err := os.WriteFile(tomb, []byte("old"), 0o600); err != nil {
					t.Fatal(err)
				}

				// Only Windows' Remove consumes the tombstone; remove it by
				// hand elsewhere so the empty-directory check below holds.
				t.Cleanup(func() { _ = os.Remove(tomb) })
			}

			err := cachefs.Remove(path)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Remove = %v, want %v", err, tt.wantErr)
			}

			if err := cachefs.SyncBarrier(dir); err != nil {
				t.Fatalf("SyncBarrier after Remove = %v, want nil", err)
			}

			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}

			if tt.stale && runtime.GOOS != "windows" {
				entries = nil // the stray file is the test's own
			}

			if len(entries) != 0 {
				t.Fatalf("directory still holds %d entries after Remove", len(entries))
			}
		})
	}
}
