package cachefs

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/algo-one/binance-data-downloader/internal/errkind"
)

// Every test here works in t.TempDir(). The lock-wait tests run inside a
// testing/synctest bubble, which gives the time package a fake clock: the
// polling timer in acquire advances only when every goroutine in the bubble is
// blocked, so a one-second timeout is asserted exactly and costs no real time.
// flock itself is a non-blocking system call here, which a bubble tolerates.
// The subprocess test is the exception, because a bubble's clock cannot cover
// another process.

func TestLockPath(t *testing.T) {
	t.Parallel()

	root := filepath.Join(string(filepath.Separator), "cache")

	tests := []struct {
		name    string
		dir     string
		want    string
		wantErr bool
	}{
		{
			name: "an entry in the layout",
			dir:  filepath.Join(root, "spot", "klines", "BTCUSDT", "1h", "daily"),
			want: filepath.Join(root, LockDir, "spot", "klines", "BTCUSDT", "1h", "daily", "BTCUSDT-1h-2024-01-15.lock"),
		},
		{
			// verify walks every .zip under the root, at any depth, so a stray
			// archive at the root itself still has a lock of its own.
			name: "a file at the root",
			dir:  root,
			want: filepath.Join(root, LockDir, "BTCUSDT-1h-2024-01-15.lock"),
		},
		{
			name:    "outside the root",
			dir:     filepath.Join(string(filepath.Separator), "elsewhere"),
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := LockPath(root, tt.dir, "BTCUSDT-1h-2024-01-15")
			if tt.wantErr {
				if err == nil {
					t.Fatalf("LockPath = %q, want an error", got)
				}

				return
			}

			if err != nil {
				t.Fatalf("LockPath: %v", err)
			}

			if got != tt.want {
				t.Errorf("LockPath = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestSharedNeverCreates is the read-only half of the protocol: a reader on a
// cache with no lock metadata must not create any, so a dry run works on a
// cache mounted read-only and leaves no trace on one that is not.
func TestSharedNeverCreates(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path := filepath.Join(root, LockDir, "spot", "x.lock")

	if _, err := Shared(t.Context(), path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Shared on a missing lock = %v, want fs.ErrNotExist", err)
	}

	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 0 {
		t.Errorf("Shared created %v", entries)
	}
}

// TestLocksExcludeWithinOneProcess: two Loaders in one program sharing a cache
// must exclude each other exactly as two processes do. This is the property
// flock has and fcntl locks do not, and it is the reason for the choice.
func TestLocksExcludeWithinOneProcess(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string

		// holdExclusive is what the first holder takes; secondExclusive what
		// the second asks for. blocked is whether the second must wait.
		holdExclusive   bool
		secondExclusive bool
		blocked         bool
	}{
		{name: "writer blocks writer", holdExclusive: true, secondExclusive: true, blocked: true},
		{name: "writer blocks reader", holdExclusive: true, secondExclusive: false, blocked: true},
		{name: "reader blocks writer", holdExclusive: false, secondExclusive: true, blocked: true},
		{name: "readers share", holdExclusive: false, secondExclusive: false, blocked: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), LockDir, "entry.lock")

				// The file must exist for a reader to lock it, so it is
				// created by an exclusive take that is released at once.
				first, err := Exclusive(t.Context(), path)
				if err != nil {
					t.Fatal(err)
				}

				if !tt.holdExclusive {
					first.Release()

					first, err = Shared(t.Context(), path)
					if err != nil {
						t.Fatal(err)
					}
				}

				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()

				start := time.Now()

				var second *Lock
				if tt.secondExclusive {
					second, err = Exclusive(ctx, path)
				} else {
					second, err = Shared(ctx, path)
				}

				if !tt.blocked {
					if err != nil {
						t.Fatalf("second holder: %v", err)
					}

					second.Release()
					first.Release()

					return
				}

				// The wait ends at the deadline exactly, with the context's
				// error, marked as an interruption so the cache's singleflight
				// retry classifies it correctly.
				if !errors.Is(err, context.DeadlineExceeded) || !errkind.IsContextInterruption(err) {
					t.Fatalf("second holder = %v, want a marked context.DeadlineExceeded", err)
				}

				if waited := time.Since(start); waited != time.Second {
					t.Errorf("waited %v, want exactly the 1s deadline", waited)
				}

				// Released, the lock is free at once.
				first.Release()

				again, err := Exclusive(t.Context(), path)
				if err != nil {
					t.Fatalf("after release: %v", err)
				}

				again.Release()
			})
		})
	}
}

// TestReadSharedLegacy covers the key with no lock file: read without a lock,
// keep the result only if the file is still absent afterwards, otherwise
// discard and read again under a shared lock.
func TestReadSharedLegacy(t *testing.T) {
	t.Parallel()

	t.Run("absent throughout", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		path := filepath.Join(root, LockDir, "entry.lock")
		runs := 0

		if err := ReadShared(t.Context(), path, func() error { runs++; return nil }); err != nil {
			t.Fatal(err)
		}

		if runs != 1 {
			t.Errorf("read ran %d times, want 1", runs)
		}

		if _, err := os.Stat(filepath.Join(root, LockDir)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("ReadShared created lock metadata: %v", err)
		}
	})

	t.Run("a lock appears during the read", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), LockDir, "entry.lock")
		runs := 0

		err := ReadShared(t.Context(), path, func() error {
			runs++

			if runs == 1 {
				// A writer of this version arrives mid-read: it creates the
				// lock file before it changes anything.
				lk, err := Exclusive(t.Context(), path)
				if err != nil {
					return err
				}

				lk.Release()
			}

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}

		if runs != 2 {
			t.Errorf("read ran %d times, want 2 — the unlocked result must be discarded", runs)
		}
	})
}

func TestHashFile(t *testing.T) {
	t.Parallel()

	// Larger than one chunk, so the loop runs more than once.
	body := []byte(strings.Repeat("binance ", hashChunk/4))
	path := filepath.Join(t.TempDir(), "a.zip")

	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}

	want := sha256.Sum256(body)

	got, err := HashFile(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}

	if got != hex.EncodeToString(want[:]) {
		t.Errorf("HashFile = %s, want %x", got, want)
	}

	// A cancelled hash is an error, never a digest: a partial digest compared
	// with the sidecar would be reported as corruption.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	got, err = HashFile(ctx, path)
	if !errors.Is(err, context.Canceled) || !errkind.IsContextInterruption(err) || got != "" {
		t.Errorf("HashFile on a cancelled context = %q, %v; want a marked context.Canceled and no digest", got, err)
	}
}

func TestRemoveFailed(t *testing.T) {
	t.Parallel()

	body := []byte("archive bytes")
	sum := sha256.Sum256(body)
	good := hex.EncodeToString(sum[:])

	tests := []struct {
		name string

		archive bool   // whether the archive is on disk now
		sidecar string // the sidecar's hash now; "" for no sidecar, "junk" for an unparseable one

		wantRemoved []string // base names, in order
		wantKept    string
	}{
		{name: "still mismatched", archive: true, sidecar: strings.Repeat("ab", 32),
			wantRemoved: []string{"e.zip", "e.zip.CHECKSUM"}},
		{name: "half an entry", archive: true, sidecar: "",
			wantRemoved: []string{"e.zip"}},
		{name: "replaced since", archive: true, sidecar: good,
			wantKept: "matches its checksum now"},
		{name: "pruned since", archive: false, sidecar: strings.Repeat("ab", 32),
			wantKept: "archive is gone"},
		{name: "unparseable sidecar", archive: true, sidecar: "junk",
			wantKept: "sidecar cannot be read"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			archive := filepath.Join(root, "e.zip")
			sidecar := archive + ".CHECKSUM"

			if tt.archive {
				if err := os.WriteFile(archive, body, 0o600); err != nil {
					t.Fatal(err)
				}
			}

			switch tt.sidecar {
			case "":
			case "junk":
				if err := os.WriteFile(sidecar, []byte("junk"), 0o600); err != nil {
					t.Fatal(err)
				}
			default:
				if err := os.WriteFile(sidecar, []byte(tt.sidecar+"  e.zip"), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			got, err := RemoveFailed(t.Context(), root, archive, sidecar)
			if err != nil {
				t.Fatal(err)
			}

			var removed []string
			for _, p := range got.Removed {
				removed = append(removed, filepath.Base(p))
			}

			if strings.Join(removed, ",") != strings.Join(tt.wantRemoved, ",") {
				t.Errorf("removed %v, want %v", removed, tt.wantRemoved)
			}

			if tt.wantKept != "" && !strings.Contains(got.Kept, tt.wantKept) {
				t.Errorf("Kept = %q, want it to mention %q", got.Kept, tt.wantKept)
			}

			if tt.wantKept != "" && tt.archive {
				if _, err := os.Stat(archive); err != nil {
					t.Errorf("a kept archive was deleted: %v", err)
				}
			}

			if tt.wantKept != "" && tt.sidecar != "" {
				if _, err := os.Stat(sidecar); err != nil {
					t.Errorf("a kept sidecar was deleted: %v", err)
				}
			}
		})
	}
}

func TestSyncDirReportsFailure(t *testing.T) {
	t.Parallel()

	if err := SyncDir(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Error("SyncDir on a missing directory returned nil; the strict sync must report it")
	}

	if err := SyncDir(t.TempDir()); err != nil {
		t.Errorf("SyncDir: %v", err)
	}
}

// helperEnv names the lock path a re-executed test binary should hold.
const helperEnv = "CACHEFS_HOLD_LOCK"

// TestHelperHoldsLock is not a test on its own. TestLockReleasedAtProcessExit
// runs this test binary again with helperEnv set, and in that child this takes
// the lock exclusively, says so on stdout and then waits to be killed.
func TestHelperHoldsLock(t *testing.T) {
	path := os.Getenv(helperEnv)
	if path == "" {
		t.Skip("helper process for TestLockReleasedAtProcessExit")
	}

	lk, err := Exclusive(context.Background(), path)
	if err != nil {
		t.Fatalf("helper: %v", err)
	}

	// The deferred Release never runs — the parent kills this process — and
	// that is not why it is here. It keeps lk reachable: an *os.File that
	// nothing refers to any more is closed by its finalizer at the next
	// garbage collection, and closing the descriptor drops the lock.
	defer lk.Release()

	_, _ = os.Stdout.WriteString("locked\n")

	// A sleep rather than select{}: with every goroutine blocked on nothing,
	// the runtime declares a deadlock and exits — which would release the
	// lock and make the parent's assertion meaningless. A sleeping timer is
	// not a deadlock.
	time.Sleep(time.Hour)
}

// TestLockReleasedAtProcessExit is the reason the lock is an OS lock rather than
// a marker file: another process holding it excludes this one, a wait for it
// can be cancelled, and a holder that is killed — the crash case, which never
// runs a deferred Release — frees it through the kernel.
func TestLockReleasedAtProcessExit(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("no subprocesses on this platform")
	}

	path := filepath.Join(t.TempDir(), LockDir, "entry.lock")

	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestHelperHoldsLock$", "-test.count=1")
	cmd.Env = append(os.Environ(), helperEnv+"="+path)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	// Wait for the child to say it holds the lock.
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "locked" {
		t.Fatalf("helper said %q, %v; want \"locked\"", line, err)
	}

	// Held by another process: a reader waits, and the wait can be abandoned.
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	if _, err := Shared(ctx, path); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shared while another process holds the lock = %v, want context.DeadlineExceeded", err)
	}

	// Killed, never released: the kernel drops the lock with the process.
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}

	_ = cmd.Wait()

	ctx, cancel = context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	lk, err := Exclusive(ctx, path)
	if err != nil {
		t.Fatalf("Exclusive after the holder was killed: %v", err)
	}

	lk.Release()
}
