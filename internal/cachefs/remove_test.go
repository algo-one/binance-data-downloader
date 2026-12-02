package cachefs_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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
		wantErr error
	}{
		{name: "an existing file is removed", exists: true},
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

			if len(entries) != 0 {
				t.Fatalf("directory still holds %d entries after Remove", len(entries))
			}
		})
	}
}
