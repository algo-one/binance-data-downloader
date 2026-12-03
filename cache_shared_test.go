package binancedata

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/algo-one/binance-data-downloader/internal/cachefs"
	"github.com/algo-one/binance-data-downloader/internal/vision"
)

// These tests cover the cache as a shared directory: the per-entry lock, the
// repair of a damaged archive, the tier-1 publication order and its failure
// states, and the walks (usage, verify, prune, evict) that must see one
// coherent generation of each entry. docs/caching.md, "Sharing a cache
// directory", is the design they check.
//
// Two cache values on one root stand in for two processes. The lock is an OS
// lock on a file descriptor, so two values in one process exclude each other
// exactly as two processes would — internal/cachefs proves that, including a
// real second process. Interleavings are made exact with cache.testHookStep,
// which pauses or fails an operation at a named step; network paths use the
// committed fixtures through newFixtureServer, never Binance.

const fixtureArchive = "BTCUSDT-1h-2024-01-15.zip"

// sumOf is the lowercase hex SHA-256 the cache stamps and sidecars carry.
func sumOf(b []byte) string {
	s := sha256.Sum256(b)

	return hex.EncodeToString(s[:])
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}

	return b
}

func writeFile(t *testing.T, path string, b []byte) {
	t.Helper()

	if err := os.WriteFile(path, b, cacheFilePerm); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

func assertAbsent(t *testing.T, path string) {
	t.Helper()

	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s exists (err = %v), want it absent", filepath.Base(path), err)
	}
}

// assertNoTemporaries requires that no temporary file was left in dir: every
// failure in these tests has to clean up what it staged.
func assertNoTemporaries(t *testing.T, dir string) {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("reading %s: %v", dir, err)
	}

	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("%s left behind in %s", e.Name(), dir)
		}
	}
}

// republished returns the fixture archive rebuilt with a ZIP comment: the same
// candles in different bytes, which is what a corrected re-upload by Binance
// looks like to the cache — a valid archive under a new published checksum.
func republished(t *testing.T) []byte {
	t.Helper()

	orig := readFile(t, filepath.Join("testdata", fixtureArchive))

	zr, err := zip.NewReader(bytes.NewReader(orig), int64(len(orig)))
	if err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer

	zw := zip.NewWriter(&buf)

	for _, f := range zr.File {
		hdr := f.FileHeader

		w, err := zw.CreateHeader(&hdr)
		if err != nil {
			t.Fatal(err)
		}

		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}

		if _, err := io.Copy(w, rc); err != nil {
			t.Fatal(err)
		}

		_ = rc.Close()
	}

	if err := zw.SetComment("republished"); err != nil {
		t.Fatal(err)
	}

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

// server is what one fixture server serves for the test archive, switchable
// mid-test. The zero value serves the committed fixture.
type server struct {
	mu sync.Mutex

	// archive and sum, when set, replace the fixture archive and the hash its
	// sidecar publishes. sum alone set with archive nil serves the fixture
	// under a wrong published checksum — a download that cannot verify.
	archive []byte
	sum     string

	// archiveStatus, when non-zero, is the status the archive is served with.
	archiveStatus int
}

func (s *server) set(archive []byte, sum string, status int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.archive, s.sum, s.archiveStatus = archive, sum, status
}

func (s *server) mutate(name string, body []byte) ([]byte, int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	switch name {
	case fixtureArchive:
		if s.archiveStatus != 0 {
			return nil, s.archiveStatus
		}

		if s.archive != nil {
			return s.archive, 200
		}

	case fixtureArchive + vision.ChecksumSuffix:
		if s.sum != "" {
			return []byte(vision.FormatChecksum(s.sum, fixtureArchive)), 200
		}
	}

	return body, 200
}

// sharedCache is one cache value on root with a fixture server of its own, so
// two of them on one root behave as two processes sharing a directory.
func sharedCache(t *testing.T, root string) (*cache, *server, *atomic.Int64) {
	t.Helper()

	srv := &server{}
	dl, requests := newFixtureServer(t, srv.mutate)

	c, err := newCache(root, dl)
	if err != nil {
		t.Fatalf("newCache: %v", err)
	}

	return c, srv, requests
}

// filled returns a cache on a fresh root holding the test entry, built from the
// committed fixture, with the candles and the entry's paths.
func filled(t *testing.T) (*cache, *server, *atomic.Int64, []Kline, cachePaths) {
	t.Helper()

	c, srv, requests := sharedCache(t, t.TempDir())

	want, err := c.klines(t.Context(), testRef(), testSpec())
	if err != nil {
		t.Fatalf("filling the cache: %v", err)
	}

	p, err := c.paths(testRef())
	if err != nil {
		t.Fatal(err)
	}

	requests.Store(0)

	return c, srv, requests, want, p
}

// staleParquet replaces the entry's parquet with one a newer codec would have
// written, which forces a rebuild while the sidecar still matches.
func staleParquet(t *testing.T, p cachePaths, klines []Kline) []byte {
	t.Helper()

	sum, err := readSidecar(t.Context(), p.sidecar, p.name)
	if err != nil {
		t.Fatal(err)
	}

	b := rawParquet(t, klines, map[string]string{
		metaSourceFile:   p.name,
		metaSourceSHA256: sum,
		metaCodecVersion: strconv.Itoa(CodecVersion + 1),
		metaRows:         strconv.Itoa(len(klines)),
	})
	writeFile(t, p.parquet, b)

	return b
}

// damaged is what bit rot or a truncated copy leaves: bytes that are neither
// the published archive nor a ZIP.
var damaged = []byte("bit rot: this is not the archive Binance published")

// assertGeneration checks that the entry on disk is one coherent generation:
// the archive hashes to wantSum, the sidecar names it, and the parquet is
// stamped with it and holds want.
func assertGeneration(t *testing.T, p cachePaths, wantSum string, want []Kline) {
	t.Helper()

	if got := sumOf(readFile(t, p.archive)); got != wantSum {
		t.Errorf("archive hashes to %s, want %s", got, wantSum)
	}

	sum, err := readSidecar(t.Context(), p.sidecar, p.name)
	if err != nil || sum != wantSum {
		t.Errorf("sidecar = %q, %v; want %s", sum, err, wantSum)
	}

	got, err := readParquetFile(t.Context(), p.parquet, parquetStamp{SourceFile: p.name, SourceSHA256: wantSum})
	if err != nil {
		t.Fatalf("the parquet is not stamped with %s: %v", wantSum, err)
	}

	assertSameKlines(t, got, want)
}

// TestCacheRepairsADamagedArchive is finding 5 of the December 2026 review: a
// damaged archive behind a parquet that must be rebuilt used to fail every
// read with ErrCorruptArchive until somebody ran `bmd verify -rm`. Now the load
// that finds it re-hashes it, sees it no longer matches its sidecar, and
// replaces it once from a verified download — for every waiter at once.
//
// Both publication branches: Binance still serving the same bytes (the sidecar
// is right and stays byte for byte), and Binance having republished the month
// (the sidecar names the old hash and must be replaced after the archive).
func TestCacheRepairsADamagedArchive(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		republish   bool
		keepSidecar bool
	}{
		{name: "same published bytes", keepSidecar: true},
		{name: "republished with a new checksum", republish: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, srv, requests, want, p := filled(t)
			sidecarBefore := readFile(t, p.sidecar)
			wantSum := sumOf(readFile(t, p.archive))

			if tt.republish {
				body := republished(t)
				wantSum = sumOf(body)
				srv.set(body, wantSum, 0)
			}

			writeFile(t, p.archive, damaged)

			if err := os.Remove(p.parquet); err != nil {
				t.Fatal(err)
			}

			var sidecarRemovals atomic.Int64

			c.testOps = &publishOps{remove: func(path string) error {
				if path == p.sidecar {
					sidecarRemovals.Add(1)
				}

				return os.Remove(path)
			}}

			// Several callers at once: singleflight collapses them onto one
			// load, and that one load repairs once.
			const callers = 4

			var wg sync.WaitGroup

			errs := make([]error, callers)
			results := make([][]Kline, callers)

			for i := range callers {
				wg.Go(func() {
					results[i], errs[i] = c.klines(t.Context(), testRef(), testSpec())
				})
			}

			wg.Wait()

			for i := range callers {
				if errs[i] != nil {
					t.Fatalf("caller %d: %v", i, errs[i])
				}

				assertSameKlines(t, results[i], want)
			}

			// The sidecar and the archive, once, for everybody.
			if n := requests.Load(); n != 2 {
				t.Errorf("the repair made %d requests, want 2", n)
			}

			assertGeneration(t, p, wantSum, want)

			if tt.keepSidecar {
				if got := readFile(t, p.sidecar); !bytes.Equal(got, sidecarBefore) {
					t.Errorf("the matching sidecar was rewritten: %q, was %q", got, sidecarBefore)
				}

				if n := sidecarRemovals.Load(); n != 0 {
					t.Errorf("the matching sidecar was removed %d times, want never", n)
				}
			}

			assertNoTemporaries(t, filepath.Dir(p.archive))
		})
	}
}

// TestCacheRepairsOnlyConfirmedDamage is the other side of the repair: it is
// eligible only when a local archive fails to decode *and* no longer hashes to
// its sidecar. Everything else keeps its existing behaviour.
func TestCacheRepairsOnlyConfirmedDamage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string

		// setup breaks the filled entry and the server.
		setup func(t *testing.T, p cachePaths, srv *server)

		wantErr  error  // nil for a successful read
		wantText string // a fragment the error must carry
		requests int64

		// archive is what must be on disk afterwards.
		archive []byte
	}{
		{
			// Exactly the published bytes, which do not decode. Downloading
			// them again would produce the same bytes, so this stays a decode
			// error for a person to look at.
			name: "a checksum-valid malformed archive",
			setup: func(t *testing.T, p cachePaths, _ *server) {
				t.Helper()
				writeFile(t, p.archive, damaged)
				writeFile(t, p.sidecar, []byte(vision.FormatChecksum(sumOf(damaged), p.name)))
				mustRemove(t, p.parquet)
			},
			wantErr: ErrCorruptArchive,
			archive: damaged,
		},
		{
			// The archive is damaged but nothing needs it: a hit never opens
			// tier 1, so there is nothing to repair.
			name: "a good tier-2 hit",
			setup: func(t *testing.T, p cachePaths, _ *server) {
				t.Helper()
				writeFile(t, p.archive, damaged)
			},
			archive: damaged,
		},
		{
			name: "a download that does not match its checksum",
			setup: func(t *testing.T, p cachePaths, srv *server) {
				t.Helper()
				writeFile(t, p.archive, damaged)
				mustRemove(t, p.parquet)
				srv.set(nil, strings.Repeat("ab", 32), 0)
			},
			wantErr:  ErrChecksum,
			wantText: "repairing after",
			requests: 2,
			archive:  damaged,
		},
		{
			name: "a failed download",
			setup: func(t *testing.T, p cachePaths, srv *server) {
				t.Helper()
				writeFile(t, p.archive, damaged)
				mustRemove(t, p.parquet)
				srv.set(nil, "", 404)
			},
			wantErr:  ErrNotAvailable,
			wantText: "repairing after",
			requests: 2,
			archive:  damaged,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, srv, requests, want, p := filled(t)
			tt.setup(t, p, srv)
			sidecarBefore := readFile(t, p.sidecar)

			got, err := c.klines(t.Context(), testRef(), testSpec())

			switch {
			case tt.wantErr == nil && err != nil:
				t.Fatalf("klines: %v", err)

			case tt.wantErr == nil:
				assertSameKlines(t, got, want)

			case !errors.Is(err, tt.wantErr):
				t.Fatalf("klines = %v, want an error wrapping %v", err, tt.wantErr)

			case !strings.Contains(err.Error(), tt.wantText):
				t.Errorf("klines = %v, want it to carry %q", err, tt.wantText)
			}

			if n := requests.Load(); n != tt.requests {
				t.Errorf("made %d requests, want %d", n, tt.requests)
			}

			// A failed or refused repair leaves the entry exactly as it was:
			// the old archive and its sidecar, untouched.
			if b := readFile(t, p.archive); !bytes.Equal(b, tt.archive) {
				t.Errorf("the archive changed to %d bytes", len(b))
			}

			if b := readFile(t, p.sidecar); !bytes.Equal(b, sidecarBefore) {
				t.Errorf("the sidecar changed to %q", b)
			}

			assertNoTemporaries(t, filepath.Dir(p.archive))
		})
	}
}

func mustRemove(t *testing.T, path string) {
	t.Helper()

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

// TestCacheRefetchAfterPruneKeepsTheSidecar: a pruned entry whose parquet goes
// stale has to download its archive again. The sidecar it kept names the same
// published hash, so it is left byte for byte — never removed, never rewritten
// — and the rebuilt parquet is stamped with it.
func TestCacheRefetchAfterPruneKeepsTheSidecar(t *testing.T) {
	t.Parallel()

	c, _, requests, want, p := filled(t)
	sum := sumOf(readFile(t, p.archive))
	sidecarBefore := readFile(t, p.sidecar)

	mustRemove(t, p.archive)
	staleParquet(t, p, want)

	var removals atomic.Int64

	c.testOps = &publishOps{remove: func(path string) error {
		removals.Add(1)

		return os.Remove(path)
	}}

	got, err := c.klines(t.Context(), testRef(), testSpec())
	if err != nil {
		t.Fatalf("klines: %v", err)
	}

	assertSameKlines(t, got, want)
	assertGeneration(t, p, sum, want)

	if b := readFile(t, p.sidecar); !bytes.Equal(b, sidecarBefore) {
		t.Errorf("the retained sidecar was rewritten: %q", b)
	}

	if n := removals.Load(); n != 0 {
		t.Errorf("%d removals during the refetch, want none", n)
	}

	if n := requests.Load(); n != 2 {
		t.Errorf("made %d requests, want 2", n)
	}
}

// opLog records the order of the publication steps a test observes.
type opLog struct {
	mu  sync.Mutex
	ops []string
}

func (l *opLog) add(op string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.ops = append(l.ops, op)
}

func (l *opLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return strings.Join(l.ops, " ")
}

// TestCachePublicationFailuresInvalidateFirst covers the branch where the
// sidecar on disk names a different hash than the replacement — Binance
// republished the month while the local archive rotted. The old sidecar must
// be gone, durably, before the archive changes; every failure must stop the
// sequence; and a later load must recover from whatever state it stopped in.
func TestCachePublicationFailuresInvalidateFirst(t *testing.T) {
	t.Parallel()

	injected := errors.New("injected failure")

	// setup is the shared starting point: a damaged archive, no parquet, and a
	// server that now publishes a different archive.
	setup := func(t *testing.T) (*cache, *atomic.Int64, []Kline, cachePaths, string) {
		t.Helper()

		c, srv, requests, want, p := filled(t)
		body := republished(t)
		srv.set(body, sumOf(body), 0)
		writeFile(t, p.archive, damaged)
		mustRemove(t, p.parquet)

		return c, requests, want, p, sumOf(body)
	}

	t.Run("the barrier fails, and fails again on the retry", func(t *testing.T) {
		t.Parallel()

		c, _, want, p, newSum := setup(t)

		var (
			fail     atomic.Bool
			barriers atomic.Int64
			log      opLog
		)

		fail.Store(true)

		c.testOps = &publishOps{
			barrier: func(dir string) error {
				barriers.Add(1)
				log.add("barrier")

				if fail.Load() {
					return injected
				}

				return cachefs.SyncBarrier(dir)
			},
			rename: func(oldpath, newpath string) error {
				log.add("rename:" + filepath.Base(newpath))

				return cachefs.Rename(oldpath, newpath)
			},
		}

		// First attempt: the sidecar is unlinked, its removal cannot be made
		// durable, and the sequence stops before the old archive is touched.
		if _, err := c.klines(t.Context(), testRef(), testSpec()); !errors.Is(err, injected) {
			t.Fatalf("klines = %v, want the injected barrier failure", err)
		}

		if b := readFile(t, p.archive); !bytes.Equal(b, damaged) {
			t.Error("the old archive was replaced although the invalidation was not durable")
		}

		assertAbsent(t, p.sidecar)
		assertAbsent(t, p.parquet)

		// Second attempt sees the sidecar already absent — but that absence
		// may not survive a crash, so the barrier runs again, fails again,
		// and the old archive still stays.
		if _, err := c.klines(t.Context(), testRef(), testSpec()); !errors.Is(err, injected) {
			t.Fatalf("retry = %v, want the injected barrier failure again", err)
		}

		if n := barriers.Load(); n != 2 {
			t.Errorf("the barrier ran %d times, want once per attempt", n)
		}

		if b := readFile(t, p.archive); !bytes.Equal(b, damaged) {
			t.Error("the retry replaced the old archive without a durable barrier")
		}

		// Allowed through, the same load recovers, in order: barrier, the
		// archive's rename, the sidecar's rename. The parquet is published
		// last by its own writer, from the archive just renamed.
		fail.Store(false)

		got, err := c.klines(t.Context(), testRef(), testSpec())
		if err != nil {
			t.Fatalf("recovery: %v", err)
		}

		assertSameKlines(t, got, want)
		assertGeneration(t, p, newSum, want)

		if got, want := log.String(), "barrier barrier barrier rename:"+p.name+" rename:"+p.name+vision.ChecksumSuffix; got != want {
			t.Errorf("steps = %q, want %q", got, want)
		}

		assertNoTemporaries(t, filepath.Dir(p.archive))
	})

	t.Run("the archive rename fails after the invalidation", func(t *testing.T) {
		t.Parallel()

		c, _, want, p, newSum := setup(t)

		var fail atomic.Bool

		fail.Store(true)

		c.testOps = &publishOps{rename: func(oldpath, newpath string) error {
			if fail.Load() && newpath == p.archive {
				return injected
			}

			return cachefs.Rename(oldpath, newpath)
		}}

		if _, err := c.klines(t.Context(), testRef(), testSpec()); !errors.Is(err, injected) {
			t.Fatalf("klines = %v, want the injected rename failure", err)
		}

		if b := readFile(t, p.archive); !bytes.Equal(b, damaged) {
			t.Error("the archive changed although its rename failed")
		}

		// Left absent: the next load reads that as half an entry.
		assertAbsent(t, p.sidecar)
		assertAbsent(t, p.parquet)
		assertNoTemporaries(t, filepath.Dir(p.archive))

		fail.Store(false)

		if _, err := c.klines(t.Context(), testRef(), testSpec()); err != nil {
			t.Fatalf("recovery: %v", err)
		}

		assertGeneration(t, p, newSum, want)
	})

	t.Run("interrupted before the sidecar is published", func(t *testing.T) {
		t.Parallel()

		c, requests, want, p, newSum := setup(t)

		c.testHookStep = func(step, _ string) error {
			if step == stepBeforeSidecar {
				return injected
			}

			return nil
		}

		if _, err := c.klines(t.Context(), testRef(), testSpec()); !errors.Is(err, injected) {
			t.Fatalf("klines = %v, want the injected interruption", err)
		}

		// The new archive is durable and has no sidecar: half an entry, which
		// no reader uses and no parquet was built from.
		if got := sumOf(readFile(t, p.archive)); got != newSum {
			t.Errorf("archive hashes to %s, want the new %s", got, newSum)
		}

		assertAbsent(t, p.sidecar)
		assertAbsent(t, p.parquet)

		c.testHookStep = nil

		got, err := c.klines(t.Context(), testRef(), testSpec())
		if err != nil {
			t.Fatalf("recovery: %v", err)
		}

		assertSameKlines(t, got, want)
		assertGeneration(t, p, newSum, want)

		// Two downloads: the interrupted one and the recovery's, since an
		// archive without a sidecar is never trusted.
		if n := requests.Load(); n != 4 {
			t.Errorf("made %d requests, want 4", n)
		}
	})
}

// TestCachePublicationFailuresKeepAMatchingSidecar covers the other branch: a
// pruned entry whose retained sidecar already names the archive being fetched.
// A failure at the rename or at its durability check is returned, the sidecar
// stays byte for byte, and the stale parquet is never replaced — nothing is
// published after a step that did not complete.
func TestCachePublicationFailuresKeepAMatchingSidecar(t *testing.T) {
	t.Parallel()

	injected := errors.New("injected failure")

	tests := []struct {
		name string
		ops  func(p cachePaths) *publishOps

		// archivePresent is whether the archive is at its final path after the
		// failure: a failed rename leaves it absent, a failed durability check
		// after a rename leaves it there.
		archivePresent bool
	}{
		{
			name: "the rename fails",
			ops: func(p cachePaths) *publishOps {
				return &publishOps{rename: func(oldpath, newpath string) error {
					if newpath == p.archive {
						return injected
					}

					return cachefs.Rename(oldpath, newpath)
				}}
			},
		},
		{
			name: "the rename is not durable",
			ops: func(cachePaths) *publishOps {
				return &publishOps{afterRename: func(string) error { return injected }}
			},
			archivePresent: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _, want, p := func() (*cache, *atomic.Int64, []Kline, cachePaths) {
				c, _, requests, want, p := filled(t)

				return c, requests, want, p
			}()
			sum := sumOf(readFile(t, p.archive))

			mustRemove(t, p.archive)
			stale := staleParquet(t, p, want)
			sidecarBefore := readFile(t, p.sidecar)

			c.testOps = tt.ops(p)

			if _, err := c.klines(t.Context(), testRef(), testSpec()); !errors.Is(err, injected) {
				t.Fatalf("klines = %v, want the injected failure", err)
			}

			if b := readFile(t, p.sidecar); !bytes.Equal(b, sidecarBefore) {
				t.Errorf("the matching sidecar changed to %q", b)
			}

			if b := readFile(t, p.parquet); !bytes.Equal(b, stale) {
				t.Error("the parquet was replaced after a publication step failed")
			}

			if ok, _ := present(p.archive); ok != tt.archivePresent {
				t.Errorf("archive present = %v, want %v", ok, tt.archivePresent)
			}

			assertNoTemporaries(t, filepath.Dir(p.archive))

			// Nothing is wrong any more; the next load completes the entry.
			c.testOps = nil

			if _, err := c.klines(t.Context(), testRef(), testSpec()); err != nil {
				t.Fatalf("recovery: %v", err)
			}

			assertGeneration(t, p, sum, want)
		})
	}
}

// TestCacheInstancesShareOneGeneration: two caches on one directory — two
// processes, in effect. A reader arriving while the other is half-way through
// a publication waits rather than reading the half-published entry, and a
// Loader that queued behind a writer reuses the generation the writer
// published instead of downloading its own.
func TestCacheInstancesShareOneGeneration(t *testing.T) {
	t.Parallel()

	t.Run("a reader at the archive and sidecar boundary waits", func(t *testing.T) {
		t.Parallel()

		writer, srv, _, want, p := filled(t)
		reader, _, readerRequests := sharedCache(t, writer.root)

		body := republished(t)
		srv.set(body, sumOf(body), 0)
		writeFile(t, p.archive, damaged)
		mustRemove(t, p.parquet)

		paused, resume := make(chan struct{}), make(chan struct{})

		writer.testHookStep = func(step, _ string) error {
			if step == stepArchiveRenamed {
				close(paused)
				<-resume
			}

			return nil
		}

		done := make(chan error, 1)

		go func() {
			_, err := writer.klines(t.Context(), testRef(), testSpec())
			done <- err
		}()

		<-paused

		// The new archive is in place and its sidecar is not: the exact state
		// a reader must never decode or stamp from. It waits on the lock.
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()

		if _, err := reader.klines(ctx, testRef(), testSpec()); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("a read during the publication = %v, want it to wait out its deadline", err)
		}

		close(resume)

		if err := <-done; err != nil {
			t.Fatalf("writer: %v", err)
		}

		got, err := reader.klines(t.Context(), testRef(), testSpec())
		if err != nil {
			t.Fatalf("reader after the publication: %v", err)
		}

		assertSameKlines(t, got, want)
		assertGeneration(t, p, sumOf(body), want)

		if n := readerRequests.Load(); n != 0 {
			t.Errorf("the reader made %d requests, want 0 — it should reuse the writer's generation", n)
		}
	})

	t.Run("a queued filler reuses the winning generation", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		first, _, _ := sharedCache(t, root)
		second, _, secondRequests := sharedCache(t, root)

		paused, resume := make(chan struct{}), make(chan struct{})

		first.testHookStep = func(step, _ string) error {
			if step == stepExclusive {
				close(paused)
				<-resume
			}

			return nil
		}

		done := make(chan error, 1)

		go func() {
			_, err := first.klines(t.Context(), testRef(), testSpec())
			done <- err
		}()

		<-paused

		secondDone := make(chan error, 1)

		var got []Kline

		go func() {
			var err error

			got, err = second.klines(t.Context(), testRef(), testSpec())
			secondDone <- err
		}()

		// Let the second load reach the lock and queue behind the first.
		select {
		case err := <-secondDone:
			t.Fatalf("the second load finished while the first held the entry: %v", err)
		case <-time.After(50 * time.Millisecond):
		}

		close(resume)

		if err := <-done; err != nil {
			t.Fatalf("first: %v", err)
		}

		if err := <-secondDone; err != nil {
			t.Fatalf("second: %v", err)
		}

		if len(got) == 0 {
			t.Error("the second load returned no candles")
		}

		if n := secondRequests.Load(); n != 0 {
			t.Errorf("the second load made %d requests, want 0", n)
		}
	})
}

// TestCacheUsageSamplesEachEntryOnce: CacheUsage discovers keys with a walk and
// measures each one under its lock, so a change between discovery and the read
// is seen whole — the new archive's size, or no archive at all — and an entry
// is never counted twice or half-and-half.
func TestCacheUsageSamplesEachEntryOnce(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string

		// change runs between the walk finding the entry and the read of it.
		change func(t *testing.T, c *cache, p cachePaths)

		wantArchives      func(p cachePaths) int64
		wantArchiveCount  int
		wantPrunableCount int
	}{
		{
			name: "the archive is pruned",
			change: func(t *testing.T, c *cache, _ cachePaths) {
				t.Helper()

				for r, err := range c.prune(t.Context(), PruneOptions{}) {
					if err != nil || !r.Removed {
						t.Fatalf("prune: %+v, %v", r, err)
					}
				}
			},
			wantArchives: func(cachePaths) int64 { return 0 },
		},
		{
			name: "the archive is replaced",
			change: func(t *testing.T, c *cache, p cachePaths) {
				t.Helper()

				lk, err := cachefs.Exclusive(t.Context(), p.lock)
				if err != nil {
					t.Fatal(err)
				}

				defer lk.Release()

				body := republished(t)
				writeFile(t, p.archive, body)
				writeFile(t, p.sidecar, []byte(vision.FormatChecksum(sumOf(body), p.name)))
			},
			wantArchives:     func(cachePaths) int64 { return int64(len(republished(t))) },
			wantArchiveCount: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _, _, _, p := filled(t)

			// A second instance makes the change, as another process would.
			other, _, _ := sharedCache(t, c.root)

			var once sync.Once

			c.testHookStep = func(step, _ string) error {
				if step == stepUsageKey {
					once.Do(func() { tt.change(t, other, p) })
				}

				return nil
			}

			usage, err := c.usage(t.Context())
			if err != nil {
				t.Fatalf("usage: %v", err)
			}

			if want := tt.wantArchives(p); usage.Archives != want || usage.ArchiveCount != tt.wantArchiveCount {
				t.Errorf("archives = %d bytes in %d files, want %d in %d",
					usage.Archives, usage.ArchiveCount, want, tt.wantArchiveCount)
			}

			if usage.PrunableCount != tt.wantPrunableCount || usage.Prunable != 0 {
				t.Errorf("prunable = %d bytes in %d files, want none", usage.Prunable, usage.PrunableCount)
			}

			if usage.SidecarCount != 1 || usage.ParquetCount != 1 || usage.OtherCount != 0 {
				t.Errorf("counts = %d sidecars, %d parquet, %d other; want 1, 1, 0",
					usage.SidecarCount, usage.ParquetCount, usage.OtherCount)
			}

			if usage.Sidecars != fileSize(t, p.sidecar) || usage.Parquet != fileSize(t, p.parquet) {
				t.Errorf("companion bytes = %d and %d, want what is on disk", usage.Sidecars, usage.Parquet)
			}
		})
	}
}

// TestCacheUsageCancellation: a measurement that cannot finish reports the
// context's error and no totals, whether it was waiting for a publisher or in
// the middle of deciding Prunable.
func TestCacheUsageCancellation(t *testing.T) {
	t.Parallel()

	t.Run("while a publisher holds the entry", func(t *testing.T) {
		t.Parallel()

		c, _, _, _, p := filled(t)

		lk, err := cachefs.Exclusive(t.Context(), p.lock)
		if err != nil {
			t.Fatal(err)
		}

		defer lk.Release()

		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()

		usage, err := c.usage(ctx)
		if !errors.Is(err, context.DeadlineExceeded) || usage != (CacheUsage{}) {
			t.Errorf("usage = %+v, %v; want no totals and context.DeadlineExceeded", usage, err)
		}
	})

	t.Run("during the prunability check", func(t *testing.T) {
		t.Parallel()

		c, _, _, _, _ := filled(t)
		ctx, cancel := context.WithCancel(t.Context())

		c.testHookStep = func(step, _ string) error {
			if step == stepUsagePrunable {
				cancel()
			}

			return nil
		}

		usage, err := c.usage(ctx)
		if !errors.Is(err, context.Canceled) || usage != (CacheUsage{}) {
			t.Errorf("usage = %+v, %v; want no totals and context.Canceled", usage, err)
		}
	})
}

// legacyCache copies a filled entry into a fresh root without its lock file:
// a cache written by a version of this library that never took locks.
func legacyCache(t *testing.T) (*cache, cachePaths) {
	t.Helper()

	src, _, _, _, sp := filled(t)
	c, _, _ := sharedCache(t, t.TempDir())

	p, err := c.paths(testRef())
	if err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Dir(p.archive), cacheDirPerm); err != nil {
		t.Fatal(err)
	}

	for from, to := range map[string]string{sp.archive: p.archive, sp.sidecar: p.sidecar, sp.parquet: p.parquet} {
		writeFile(t, to, readFile(t, from))
	}

	_ = src

	return c, p
}

// snapshot is every path under root with its size and modification time: what
// a "zero filesystem writes" assertion compares.
func snapshot(t *testing.T, root string) string {
	t.Helper()

	var b strings.Builder

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		fmt.Fprintf(&b, "%s %d %d %v\n", path, info.Size(), info.ModTime().UnixNano(), info.Mode())

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return b.String()
}

// TestDryRunsOnALegacyReadOnlyCache: every read-only operation — usage, verify,
// a dry-run prune, a dry-run eviction — works on a cache that has no lock
// metadata and is mounted read-only, reaches the right verdict, and writes
// nothing at all.
func TestDryRunsOnALegacyReadOnlyCache(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("directory permission bits do not make a directory read-only on Windows")
	}

	if os.Geteuid() == 0 {
		t.Skip("root ignores the permission bits this test relies on")
	}

	c, p := legacyCache(t)

	// Read-only from the root down, and writable again before t.TempDir's
	// cleanup tries to remove it.
	var dirs []string

	_ = filepath.WalkDir(c.root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, path)
		}

		return err
	})

	for _, dir := range dirs {
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatal(err)
		}
	}

	t.Cleanup(func() {
		for _, dir := range dirs {
			_ = os.Chmod(dir, 0o755)
		}
	})

	before := snapshot(t, c.root)

	usage, err := c.usage(t.Context())
	if err != nil || usage.PrunableCount != 1 || usage.ArchiveCount != 1 {
		t.Errorf("usage = %+v, %v; want one prunable archive", usage, err)
	}

	entries, err := collectVerify(t, c)
	if err != nil || len(entries) != 1 || entries[0].Err != nil {
		t.Errorf("verify = %+v, %v; want one healthy archive", entries, err)
	}

	pruned, err := collectPrune(t, c, PruneOptions{DryRun: true})
	if err != nil || len(pruned) != 1 || pruned[0].Kept != nil || pruned[0].Removed {
		t.Errorf("prune dry run = %+v, %v; want one prunable archive, not removed", pruned, err)
	}

	evicted, err := collectEvict(t, c, EvictOptions{All: true, DryRun: true})
	if err != nil || len(evicted) != 1 || len(evicted[0].Files) != 3 || evicted[0].Removed {
		t.Errorf("evict dry run = %+v, %v; want one entry of three files, not removed", evicted, err)
	}

	if after := snapshot(t, c.root); after != before {
		t.Errorf("a read-only operation wrote to the cache:\nbefore:\n%s\nafter:\n%s", before, after)
	}

	assertAbsent(t, filepath.Join(c.root, cachefs.LockDir))
	_ = p
}

// TestDryRunsRetryWhenALockAppears: a read of a legacy key that a writer of this
// version starts changing mid-read must be thrown away. The writer here creates
// the lock file and removes the parquet; the dry run's first, unlocked verdict
// ("prunable", "three files") would be stale, and the result must reflect the
// entry after the change instead.
func TestDryRunsRetryWhenALockAppears(t *testing.T) {
	t.Parallel()

	// change is what a participating writer does mid-read: create the lock
	// file first, then change the entry.
	change := func(t *testing.T, p cachePaths) {
		t.Helper()

		lk, err := cachefs.Exclusive(t.Context(), p.lock)
		if err != nil {
			t.Fatal(err)
		}

		defer lk.Release()

		mustRemove(t, p.parquet)
	}

	t.Run("prune", func(t *testing.T) {
		t.Parallel()

		c, p := legacyCache(t)

		var calls atomic.Int64

		c.testHookStep = func(step, _ string) error {
			if step == stepLegacyRead && calls.Add(1) == 1 {
				change(t, p)
			}

			return nil
		}

		pruned, err := collectPrune(t, c, PruneOptions{DryRun: true})
		if err != nil || len(pruned) != 1 {
			t.Fatalf("prune dry run = %+v, %v", pruned, err)
		}

		if pruned[0].Kept == nil {
			t.Error("the dry run kept its unlocked verdict after a writer changed the entry")
		}

		if n := calls.Load(); n != 1 {
			t.Errorf("legacy reads = %d, want 1 — the retry runs under the lock", n)
		}
	})

	t.Run("evict", func(t *testing.T) {
		t.Parallel()

		c, p := legacyCache(t)

		var once sync.Once

		c.testHookStep = func(step, _ string) error {
			if step == stepLegacyRead {
				once.Do(func() { change(t, p) })
			}

			return nil
		}

		evicted, err := collectEvict(t, c, EvictOptions{All: true, DryRun: true})
		if err != nil || len(evicted) != 1 {
			t.Fatalf("evict dry run = %+v, %v", evicted, err)
		}

		if n := len(evicted[0].Files); n != 2 {
			t.Errorf("the dry run listed %d files, want the 2 left after the change", n)
		}
	})
}

// TestEvictMeasuresTheEntryWhenItHoldsTheLock: eviction discovers a pruned entry
// by listing its directory, and before it takes the entry's lock another Loader
// refetches the archive. The eviction must remove and count that archive too —
// the entry as it is under the lock, not as it was listed.
func TestEvictMeasuresTheEntryWhenItHoldsTheLock(t *testing.T) {
	t.Parallel()

	c, _, _, want, p := filled(t)
	other, _, _ := sharedCache(t, c.root)

	mustRemove(t, p.archive)
	staleParquet(t, p, want)

	var (
		once sync.Once
		size int64
	)

	c.testHookStep = func(step, _ string) error {
		if step == stepEvictKey {
			once.Do(func() {
				if _, err := other.klines(t.Context(), testRef(), testSpec()); err != nil {
					t.Errorf("refetch: %v", err)
				}

				size = fileSize(t, p.archive) + fileSize(t, p.sidecar) + fileSize(t, p.parquet)
			})
		}

		return nil
	}

	results, err := collectEvict(t, c, EvictOptions{All: true})
	if err != nil || len(results) != 1 {
		t.Fatalf("evict = %+v, %v", results, err)
	}

	r := results[0]

	if len(r.Files) != 3 || r.Size != size || !r.Removed {
		t.Errorf("evicted %v (%d bytes, removed %v), want all three files and %d bytes", r.Files, r.Size, r.Removed, size)
	}

	for _, path := range []string{p.archive, p.sidecar, p.parquet} {
		assertAbsent(t, path)
	}
}

// TestVerifyReleasesTheLockBeforeYielding: `bmd verify -rm` acts on a result
// inside the loop body, by taking the same entry's lock exclusively. If verify
// still held its shared lock there, that would wait forever.
func TestVerifyReleasesTheLockBeforeYielding(t *testing.T) {
	t.Parallel()

	c, _, _, _, p := filled(t)

	for entry, err := range c.verify(t.Context()) {
		if err != nil {
			t.Fatalf("verify: %v", err)
		}

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

		lk, err := cachefs.Exclusive(ctx, p.lock)
		if err != nil {
			t.Errorf("taking %s exclusively during the yield: %v", entry.Path, err)
		}

		lk.Release()
		cancel()
	}
}

// TestCancellationIsNeverAVerdict: a hash or a prunability check stopped by the
// caller is not evidence about the archive. It must end the iteration with the
// context's error — never appear as CacheEntry.Err, which `verify -rm` would
// act on, and never delete anything.
func TestCancellationIsNeverAVerdict(t *testing.T) {
	t.Parallel()

	t.Run("verify", func(t *testing.T) {
		t.Parallel()

		c, _, _, _, _ := filled(t)
		ctx, cancel := context.WithCancel(t.Context())

		c.testHookStep = func(step, _ string) error {
			if step == stepVerifyDiscovery {
				cancel()
			}

			return nil
		}

		var errs []error

		for entry, err := range c.verify(ctx) {
			if err == nil {
				t.Errorf("verify yielded %+v for a cancelled hash", entry)

				continue
			}

			errs = append(errs, err)
		}

		if len(errs) != 1 || !errors.Is(errs[0], context.Canceled) {
			t.Errorf("verify ended with %v, want one context.Canceled", errs)
		}
	})

	t.Run("prune", func(t *testing.T) {
		t.Parallel()

		c, _, _, _, p := filled(t)
		ctx, cancel := context.WithCancel(t.Context())

		c.testHookStep = func(step, _ string) error {
			if step == stepPruneKey {
				cancel()
			}

			return nil
		}

		var errs []error

		for result, err := range c.prune(ctx, PruneOptions{}) {
			if err == nil {
				t.Errorf("prune yielded %+v for a cancelled verdict", result)

				continue
			}

			errs = append(errs, err)
		}

		if len(errs) != 1 || !errors.Is(errs[0], context.Canceled) {
			t.Errorf("prune ended with %v, want one context.Canceled", errs)
		}

		if _, err := os.Stat(p.archive); err != nil {
			t.Errorf("a cancelled prune deleted the archive: %v", err)
		}
	})

	t.Run("a load waiting for the lock", func(t *testing.T) {
		t.Parallel()

		c, _, _, want, p := filled(t)

		lk, err := cachefs.Exclusive(t.Context(), p.lock)
		if err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()

		if _, err := c.klines(ctx, testRef(), testSpec()); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("klines while the entry is held = %v, want context.DeadlineExceeded", err)
		}

		lk.Release()

		got, err := c.klines(t.Context(), testRef(), testSpec())
		if err != nil {
			t.Fatalf("after release: %v", err)
		}

		assertSameKlines(t, got, want)
	})
}

// TestCachePublicationBarrierOnAColdLookingEntry: an entry with nothing on
// disk still runs the barrier before its archive is renamed in.
//
// "Nothing on disk now" does not mean "nothing a crash can bring back". On
// POSIX an eviction or `bmd verify -rm` deletes with a plain unlink and no
// directory sync, so an evicted and refilled entry can look cold while its old
// sidecar's removal is still only in the page cache. Without the barrier, a
// crash could leave that old sidecar beside the new archive — the one state
// tier-1 publication exists to prevent.
func TestCachePublicationBarrierOnAColdLookingEntry(t *testing.T) {
	t.Parallel()

	injected := errors.New("injected failure")

	tests := []struct {
		name string
		// setup returns a cache whose entry has nothing on disk.
		setup func(t *testing.T) (*cache, cachePaths)
	}{
		{
			name: "never filled",
			setup: func(t *testing.T) (*cache, cachePaths) {
				t.Helper()

				c, _, _ := sharedCache(t, t.TempDir())

				p, err := c.paths(testRef())
				if err != nil {
					t.Fatal(err)
				}

				return c, p
			},
		},
		{
			name: "evicted, then refilled",
			setup: func(t *testing.T) (*cache, cachePaths) {
				t.Helper()

				c, _, _, _, p := filled(t)

				// What evictEntry does on POSIX: plain unlinks, no sync.
				for _, path := range []string{p.archive, p.sidecar, p.parquet} {
					mustRemove(t, path)
				}

				return c, p
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, p := tt.setup(t)

			var (
				fail atomic.Bool
				log  opLog
			)

			fail.Store(true)

			c.testOps = &publishOps{
				barrier: func(dir string) error {
					log.add("barrier")

					if fail.Load() {
						return injected
					}

					return cachefs.SyncBarrier(dir)
				},
				rename: func(oldpath, newpath string) error {
					log.add("rename:" + filepath.Base(newpath))

					return cachefs.Rename(oldpath, newpath)
				},
			}

			// A barrier that fails stops the publication before the archive
			// is renamed in: nothing is published on an unconfirmed absence.
			if _, err := c.klines(t.Context(), testRef(), testSpec()); !errors.Is(err, injected) {
				t.Fatalf("klines = %v, want the injected barrier failure", err)
			}

			assertAbsent(t, p.archive)
			assertAbsent(t, p.sidecar)
			assertAbsent(t, p.parquet)

			// Allowed through, the barrier comes first, then the archive's
			// rename, then the sidecar's.
			fail.Store(false)

			if _, err := c.klines(t.Context(), testRef(), testSpec()); err != nil {
				t.Fatalf("klines: %v", err)
			}

			want := "barrier barrier rename:" + p.name + " rename:" + p.name + vision.ChecksumSuffix
			if got := log.String(); got != want {
				t.Errorf("steps = %q, want %q", got, want)
			}

			assertNoTemporaries(t, filepath.Dir(p.archive))
		})
	}
}
