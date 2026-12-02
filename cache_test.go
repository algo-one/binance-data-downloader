package binancedata

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/algo-one/binance-data-downloader/internal/errkind"
	"github.com/algo-one/binance-data-downloader/internal/vision"
)

// Every test here runs against t.TempDir() and an httptest.Server serving the
// committed fixtures — see newFixtureServer in download_test.go. Nothing
// touches Binance, and nothing touches a directory the suite did not create.

// testRef and testSpec name the fixture most of these tests use: one real day
// of hourly BTCUSDT candles, published 2024-01-15.
func testRef() archiveRef {
	return archiveRef{
		Market:   MarketSpot,
		Symbol:   "BTCUSDT",
		Interval: Interval1h,
		Agg:      aggDaily,
		Period:   utc(2024, 1, 15),
	}
}

func testSpec() decodeSpec {
	start, end := dayRange(2024, 1, 15)

	return decodeSpec{Interval: Interval1h, Start: start, End: end}
}

func newTestCache(t *testing.T, mutate func(name string, body []byte) ([]byte, int)) (*cache, *atomic.Int64) {
	t.Helper()

	dl, requests := newFixtureServer(t, mutate)

	c, err := newCache(t.TempDir(), dl)
	if err != nil {
		t.Fatalf("newCache: %v", err)
	}

	return c, requests
}

// warmCache fills the cache with the test fixture and returns it along with the
// candles that were loaded and where the three files landed.
func warmCache(t *testing.T) (*cache, *atomic.Int64, []Kline, cachePaths) {
	t.Helper()

	c, requests := newTestCache(t, nil)

	klines, err := c.klines(t.Context(), testRef(), testSpec())
	if err != nil {
		t.Fatalf("first load: %v", err)
	}

	p, err := c.paths(testRef())
	if err != nil {
		t.Fatalf("paths: %v", err)
	}

	// Two requests, not three or one: the sidecar and then the archive. The
	// sidecar is fetched first so that an unpublished month costs 91 bytes
	// rather than a large transfer that ends in a 404.
	if got := requests.Load(); got != 2 {
		t.Fatalf("filling the cache made %d requests, want 2", got)
	}

	for _, path := range []string{p.archive, p.sidecar, p.parquet} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("after the first load: %v", err)
		}
	}

	return c, requests, klines, p
}

func TestCachePaths(t *testing.T) {
	t.Parallel()

	root := filepath.Join("/tmp", "bmd-test")

	tests := []struct {
		name string
		ref  archiveRef

		wantDir     string
		wantArchive string
		wantErr     bool
	}{
		{
			// The layout docs/caching.md specifies, with the aggregation last:
			// spot/klines/BTCUSDT/1h/daily/.
			name:        "daily",
			ref:         testRef(),
			wantDir:     filepath.Join(root, "spot", "klines", "BTCUSDT", "1h", "daily"),
			wantArchive: "BTCUSDT-1h-2024-01-15.zip",
		},
		{
			name: "monthly",
			ref: archiveRef{
				Market: MarketSpot, Symbol: "BTCUSDT", Interval: Interval1mo,
				Agg: aggMonthly, Period: utc(2024, 1, 1),
			},
			wantDir:     filepath.Join(root, "spot", "klines", "BTCUSDT", "1mo", "monthly"),
			wantArchive: "BTCUSDT-1mo-2024-01.zip",
		},
		{
			// Each of the four validation cases below would otherwise create a
			// directory tree that no later run could ever hit again: an unset
			// interval renders through fmt.Stringer as "Interval(0)", which is
			// a perfectly legal directory name.
			name: "unset market",
			ref: archiveRef{
				Symbol: "BTCUSDT", Interval: Interval1h, Agg: aggDaily, Period: utc(2024, 1, 15),
			},
			wantErr: true,
		},
		{
			name: "unset aggregation",
			ref: archiveRef{
				Market: MarketSpot, Symbol: "BTCUSDT", Interval: Interval1h, Period: utc(2024, 1, 15),
			},
			wantErr: true,
		},
		{
			name: "unset interval",
			ref: archiveRef{
				Market: MarketSpot, Symbol: "BTCUSDT", Agg: aggDaily, Period: utc(2024, 1, 15),
			},
			wantErr: true,
		},
		{
			name: "unnormalised symbol",
			ref: archiveRef{
				Market: MarketSpot, Symbol: "BTC/USDT", Interval: Interval1h,
				Agg: aggDaily, Period: utc(2024, 1, 15),
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c := &cache{root: root}

			got, err := c.paths(tt.ref)

			if tt.wantErr {
				if !errors.Is(err, ErrInvalidRequest) {
					t.Fatalf("paths = %+v, %v; want an error wrapping ErrInvalidRequest", got, err)
				}

				return
			}

			if err != nil {
				t.Fatalf("paths: %v", err)
			}

			want := cachePaths{
				name:    tt.wantArchive,
				archive: filepath.Join(tt.wantDir, tt.wantArchive),
				sidecar: filepath.Join(tt.wantDir, tt.wantArchive+".CHECKSUM"),
				parquet: filepath.Join(tt.wantDir, strings.TrimSuffix(tt.wantArchive, ".zip")+".parquet"),
				// The lock mirrors the entry's place in the tree under the
				// root's .bmd-locks directory, outside the data directory.
				lock: filepath.Join(root, ".bmd-locks", mustRel(t, root, tt.wantDir),
					strings.TrimSuffix(tt.wantArchive, ".zip")+".lock"),
			}

			if got != want {
				t.Errorf("paths:\n got %+v\nwant %+v", got, want)
			}
		})
	}
}

// mustRel is filepath.Rel for a test that knows target is under base.
func mustRel(t *testing.T, base, target string) string {
	t.Helper()

	rel, err := filepath.Rel(base, target)
	if err != nil {
		t.Fatalf("filepath.Rel(%s, %s): %v", base, target, err)
	}

	return rel
}

// TestCacheSecondReadIsOffline is the property the library is built for: the
// same range on the second run costs nothing on the network.
func TestCacheSecondReadIsOffline(t *testing.T) {
	t.Parallel()

	c, requests, first, _ := warmCache(t)

	second, err := c.klines(t.Context(), testRef(), testSpec())
	if err != nil {
		t.Fatalf("second load: %v", err)
	}

	if got := requests.Load(); got != 2 {
		t.Errorf("the second load made %d requests in total, want the original 2", got)
	}

	assertSameKlines(t, second, first)

	if len(first) != 24 {
		t.Errorf("got %d candles, want 24 hourly candles in a day", len(first))
	}
}

// TestCacheWritesThePublishedSidecar checks that tier 1 on disk is the pair of
// files Binance served rather than the archive plus a hash in a format of this
// project's own invention. The comparison is against the real published
// sidecar, byte for byte.
func TestCacheWritesThePublishedSidecar(t *testing.T) {
	t.Parallel()

	_, _, _, p := warmCache(t)

	got, err := os.ReadFile(p.sidecar)
	if err != nil {
		t.Fatalf("reading the cached sidecar: %v", err)
	}

	want, err := os.ReadFile(filepath.Join("testdata", p.name+".CHECKSUM"))
	if err != nil {
		t.Fatalf("reading the published sidecar: %v", err)
	}

	if string(got) != string(want) {
		t.Errorf("cached sidecar:\n got %q\nwant %q", got, want)
	}
}

// TestCacheHitDoesNotReadTheArchive is the claim docs/caching.md makes about
// the cost of a hit, tested the only way it can be: by making the archive
// unusable and requiring the read to succeed anyway.
//
// Corrupting the file rather than removing its permissions is deliberate — it
// tests the same thing on every platform, and it also proves the archive is not
// being re-hashed, which a permission check alone would not.
func TestCacheHitDoesNotReadTheArchive(t *testing.T) {
	t.Parallel()

	c, requests, want, p := warmCache(t)

	if err := os.WriteFile(p.archive, []byte("this is not a zip file"), cacheFilePerm); err != nil {
		t.Fatalf("corrupting the archive: %v", err)
	}

	got, err := c.klines(t.Context(), testRef(), testSpec())
	if err != nil {
		t.Fatalf("reading with a corrupt archive on disk: %v", err)
	}

	assertSameKlines(t, got, want)

	if n := requests.Load(); n != 2 {
		t.Errorf("made %d requests in total, want the original 2", n)
	}
}

// TestCacheServesWithoutTheArchive covers the pruning case: tier 1 is only
// needed to build, so a cache whose archives were deleted to reclaim disk still
// answers every read that does not need a rebuild.
func TestCacheServesWithoutTheArchive(t *testing.T) {
	t.Parallel()

	c, requests, want, p := warmCache(t)

	if err := os.Remove(p.archive); err != nil {
		t.Fatalf("removing the archive: %v", err)
	}

	got, err := c.klines(t.Context(), testRef(), testSpec())
	if err != nil {
		t.Fatalf("reading with the archive pruned: %v", err)
	}

	assertSameKlines(t, got, want)

	if n := requests.Load(); n != 2 {
		t.Errorf("made %d requests in total, want the original 2", n)
	}
}

// TestCacheReportsAnUnreadableArchive covers the difference between "tier 1 is
// not there" and "tier 1 could not be looked at".
//
// Only the first is an empty cache slot. The second is a fault in the
// filesystem — a lost search permission, a network mount returning EIO, a stale
// handle — and treating it as the first would re-download and overwrite an
// archive that this cache's own contract calls immutable, on the strength of a
// question that was never answered.
//
// The unreadable state here is a symlink pointing at itself, which is the
// portable way to make os.Stat fail with something that is not fs.ErrNotExist.
func TestCacheReportsAnUnreadableArchive(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("creating a symlink on Windows needs a privilege the test runner may not have")
	}

	c, requests, _, p := warmCache(t)

	// Force the rebuild path, which is the only one that needs tier 1.
	if err := os.Remove(p.parquet); err != nil {
		t.Fatalf("removing the parquet: %v", err)
	}

	if err := os.Remove(p.archive); err != nil {
		t.Fatalf("removing the archive: %v", err)
	}

	if err := os.Symlink(p.archive, p.archive); err != nil {
		t.Fatalf("creating the symlink loop: %v", err)
	}

	// Confirm the premise: the stat fails, and not with "does not exist".
	if _, err := os.Stat(p.archive); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("os.Stat = %v; want an error that is not fs.ErrNotExist", err)
	}

	if _, err := c.klines(t.Context(), testRef(), testSpec()); err == nil {
		t.Fatal("klines succeeded with an unreadable archive; want the stat error reported")
	}

	// The sharper half of the assertion. Before the stat error was
	// distinguished, this path fell through and re-fetched tier 1.
	if n := requests.Load(); n != 2 {
		t.Errorf("made %d requests in total, want the original 2 — the archive was re-downloaded", n)
	}
}

// TestCacheRebuildsTierTwo covers all three of the rebuild triggers from
// docs/caching.md plus the corruption case, and asserts the property they share:
// a rebuild reads tier 1 from disk and never goes back to the network.
func TestCacheRebuildsTierTwo(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		break_ func(t *testing.T, p cachePaths, klines []Kline)
	}{
		{
			name: "the parquet does not exist",
			break_: func(t *testing.T, p cachePaths, _ []Kline) {
				t.Helper()

				if err := os.Remove(p.parquet); err != nil {
					t.Fatalf("removing the parquet: %v", err)
				}
			},
		},
		{
			// Binance republishing a corrected archive is the only thing that
			// makes this fire in practice, which is to say it never has.
			name: "it was built from a different archive",
			break_: func(t *testing.T, p cachePaths, klines []Kline) {
				t.Helper()

				b := rawParquet(t, klines, map[string]string{
					metaSourceFile:   p.name,
					metaSourceSHA256: strings.Repeat("ab", 32),
					metaCodecVersion: strconv.Itoa(CodecVersion),
					metaRows:         strconv.Itoa(len(klines)),
				})

				if err := os.WriteFile(p.parquet, b, cacheFilePerm); err != nil {
					t.Fatalf("writing a stale parquet: %v", err)
				}
			},
		},
		{
			// The upgrade case: the parser changed, so rows built by the old
			// one have to go however intact the archive beside them still is.
			name: "it was built by a different codec version",
			break_: func(t *testing.T, p cachePaths, klines []Kline) {
				t.Helper()

				sum, err := readSidecar(t.Context(), p.sidecar, p.name)
				if err != nil {
					t.Fatalf("reading the sidecar: %v", err)
				}

				b := rawParquet(t, klines, map[string]string{
					metaSourceFile:   p.name,
					metaSourceSHA256: sum,
					metaCodecVersion: strconv.Itoa(CodecVersion + 1),
					metaRows:         strconv.Itoa(len(klines)),
				})

				if err := os.WriteFile(p.parquet, b, cacheFilePerm); err != nil {
					t.Fatalf("writing a parquet from a newer codec: %v", err)
				}
			},
		},
		{
			name: "it is not a parquet file at all",
			break_: func(t *testing.T, p cachePaths, _ []Kline) {
				t.Helper()

				if err := os.WriteFile(p.parquet, []byte("torn write"), cacheFilePerm); err != nil {
					t.Fatalf("corrupting the parquet: %v", err)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, requests, want, p := warmCache(t)

			tt.break_(t, p, want)

			got, err := c.klines(t.Context(), testRef(), testSpec())
			if err != nil {
				t.Fatalf("rebuilding: %v", err)
			}

			assertSameKlines(t, got, want)

			if n := requests.Load(); n != 2 {
				t.Errorf("the rebuild made %d requests in total, want the original 2", n)
			}

			// The rebuilt file must itself be usable, or the next run rebuilds
			// again and the cache never converges.
			again, err := c.klines(t.Context(), testRef(), testSpec())
			if err != nil {
				t.Fatalf("reading the rebuilt parquet: %v", err)
			}

			assertSameKlines(t, again, want)
		})
	}
}

// TestCacheRebuildIsReproducible is what makes a cache diffable across
// machines: the same archive and the same codec version produce the same bytes.
func TestCacheRebuildIsReproducible(t *testing.T) {
	t.Parallel()

	_, _, _, p := warmCache(t)

	first, err := os.ReadFile(p.parquet)
	if err != nil {
		t.Fatalf("reading the parquet: %v", err)
	}

	// A second cache, with its own root and its own downloader, building the
	// same archive from scratch.
	c2, _ := newTestCache(t, nil)

	if _, err := c2.klines(t.Context(), testRef(), testSpec()); err != nil {
		t.Fatalf("second cache: %v", err)
	}

	p2, err := c2.paths(testRef())
	if err != nil {
		t.Fatalf("paths: %v", err)
	}

	second, err := os.ReadFile(p2.parquet)
	if err != nil {
		t.Fatalf("reading the second parquet: %v", err)
	}

	if string(first) != string(second) {
		t.Errorf("two caches built different files: %d and %d bytes", len(first), len(second))
	}
}

// TestCacheDeduplicatesConcurrentLoads pins correctness requirement 5: several
// goroutines asking for the same archive at once produce one download, not
// several.
//
// The server blocks on the first request so the overlap is arranged rather than
// hoped for — a test that merely starts goroutines and counts requests passes
// just as happily when the deduplication is missing.
func TestCacheDeduplicatesConcurrentLoads(t *testing.T) {
	t.Parallel()

	const callers = 8

	release := make(chan struct{})

	var arrivals atomic.Int64

	c, requests := newTestCache(t, func(name string, body []byte) ([]byte, int) {
		// Only the very first request waits. Everything after it — the archive
		// that follows the sidecar — proceeds normally.
		if arrivals.Add(1) == 1 {
			<-release
		}

		return body, http.StatusOK
	})

	results := make([][]Kline, callers)
	errs := make([]error, callers)

	var wg sync.WaitGroup

	for i := range callers {
		wg.Add(1)

		go func() {
			defer wg.Done()

			results[i], errs[i] = c.klines(t.Context(), testRef(), testSpec())
		}()
	}

	// Wait until the leader is inside the server and therefore holding the
	// singleflight entry, so the other seven are queued behind it rather than
	// racing to start their own work.
	waitFor(t, func() bool { return requests.Load() >= 1 })
	close(release)

	wg.Wait()

	for i := range callers {
		if errs[i] != nil {
			t.Fatalf("caller %d: %v", i, errs[i])
		}

		assertSameKlines(t, results[i], results[0])
	}

	if got := requests.Load(); got != 2 {
		t.Errorf("%d concurrent callers made %d requests, want 2", callers, got)
	}

	// Each caller must own its slice. Stage 7 merges and trims these in place,
	// so one caller's trim writing through into another's range would be a
	// silent, data-dependent bug.
	results[0][0].Trades = -1

	if results[1][0].Trades == -1 {
		t.Error("two callers share one backing array")
	}
}

// TestCacheReportsMissingArchives checks that a month Binance never published
// is a fact rather than a failure, and that it leaves nothing behind.
func TestCacheReportsMissingArchives(t *testing.T) {
	t.Parallel()

	c, _ := newTestCache(t, nil)

	// 2024-01-16 has no fixture, so the server answers 404 exactly as the
	// bucket does for an archive that was never published.
	ref := testRef()
	ref.Period = utc(2024, 1, 16)

	spec := testSpec()
	spec.Start, spec.End = dayRange(2024, 1, 16)

	_, err := c.klines(t.Context(), ref, spec)
	if !errors.Is(err, ErrNotAvailable) {
		t.Fatalf("klines = %v, want an error wrapping ErrNotAvailable", err)
	}

	p, err := c.paths(ref)
	if err != nil {
		t.Fatalf("paths: %v", err)
	}

	assertNoFiles(t, filepath.Dir(p.archive))
}

// TestCacheRejectsCorruptedDownloads checks that bytes which fail their
// checksum never become a cache entry.
func TestCacheRejectsCorruptedDownloads(t *testing.T) {
	t.Parallel()

	c, _ := newTestCache(t, func(name string, body []byte) ([]byte, int) {
		if strings.HasSuffix(name, ".zip") {
			// One byte, in the middle of a 20 KB archive. The sidecar is served
			// untouched, so the mismatch is discovered by hashing rather than
			// by anything about the transfer going visibly wrong.
			body = append([]byte(nil), body...)
			body[len(body)/2] ^= 0xff
		}

		return body, http.StatusOK
	})

	_, err := c.klines(t.Context(), testRef(), testSpec())
	if !errors.Is(err, ErrChecksum) {
		t.Fatalf("klines = %v, want an error wrapping ErrChecksum", err)
	}

	p, err := c.paths(testRef())
	if err != nil {
		t.Fatalf("paths: %v", err)
	}

	assertNoFiles(t, filepath.Dir(p.archive))
}

func TestCacheHonoursCancellation(t *testing.T) {
	t.Parallel()

	c, requests := newTestCache(t, nil)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := c.klines(ctx, testRef(), testSpec()); !errors.Is(err, context.Canceled) {
		t.Fatalf("klines = %v, want context.Canceled", err)
	}

	if got := requests.Load(); got != 0 {
		t.Errorf("a cancelled call made %d requests, want 0", got)
	}

	// Nothing may be left on disk either, and this half is the part that was
	// missing.
	//
	// klines hands its work to singleflight.DoChan, which runs it in a new
	// goroutine, and the cancellation path deliberately walks away rather than
	// stopping it — correct when other callers are waiting, wrong when the
	// caller was cancelled before it asked, because then there are none. That
	// goroutine reached writeAtomic's MkdirAll and CreateTemp, both of which
	// run *before* the callback where the cancelled download fails, so a call
	// that returned an error still created directories afterwards. MkdirAll's
	// are never cleaned up: only the temp file is.
	//
	// It showed up as flakiness rather than as a failure. t.TempDir removes the
	// cache root the moment the test returns, racing the abandoned goroutine
	// writing into it, and fails with "directory not empty" — reproducible at
	// -count=300, invisible at -count=1.
	//
	// Be clear about what the check below does and does not do. It is *not*
	// what catches that race: measured against the unfixed code over 200 runs,
	// the cleanup failed 169 times and this assertion fired zero, because the
	// goroutine has not reached MkdirAll yet at the instant the test body looks.
	// The detector is t.TempDir's own cleanup under -count. What this adds is
	// the invariant stated out loud — a cancelled call leaves the cache exactly
	// as it found it — which catches the version of this bug that is not a
	// race, such as klines creating its directories eagerly before checking the
	// context.
	entries, err := os.ReadDir(c.root)
	if err != nil {
		t.Fatalf("reading the cache root: %v", err)
	}

	if len(entries) != 0 {
		t.Errorf("a cancelled call left %s in the cache root, want it untouched", names(entries))
	}
}

// TestCachePreservesHTTPTimeout checks both phases of a real Client.Timeout.
// The body case holds cleanup open until the leader's own deadline expires,
// so the waiter sees the independent timeout after the leader has stopped.
func TestCachePreservesHTTPTimeout(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		body     bool
		requests int64
	}{
		{name: "headers with live caller", requests: 4},
		{name: "body with late leader deadline", body: true, requests: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var calls atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if tt.body {
					_, _ = io.WriteString(w, "partial checksum")
					_ = http.NewResponseController(w).Flush()
				}
				<-r.Context().Done()
			}))
			defer server.Close()

			client := server.Client()
			client.Timeout = 100 * time.Millisecond
			proceed := make(chan struct{})
			bodyClosing := make(chan struct{}, 1)
			if tt.body {
				client.Transport = &timeoutBodyTransport{next: client.Transport, closing: bodyClosing, proceed: proceed}
			}
			policy := fastPolicy()
			policy.MaxAttempts = 4
			c, err := newCache(t.TempDir(), vision.NewDownloader(server.URL, client, policy))
			if err != nil {
				t.Fatal(err)
			}

			if !tt.body {
				_, err = c.klines(ctx, testRef(), testSpec())
			} else {
				err = cacheTimeoutAfterLeaderDeadline(t, ctx, c, bodyClosing, proceed)
			}
			want := "Client.Timeout"
			if tt.body {
				// The transport and the client's timer can report the same
				// deadline in different words. The read diagnostic survives.
				want = "reading "
			}
			if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), want) {
				t.Fatalf("klines returned %v, want the original HTTP timeout", err)
			}
			if got := calls.Load(); got != tt.requests {
				t.Errorf("made %d requests, want %d from one flight", got, tt.requests)
			}
		})
	}
}

type timeoutBodyTransport struct {
	next    http.RoundTripper
	closing chan<- struct{}
	proceed <-chan struct{}
}

func (tr *timeoutBodyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := tr.next.RoundTrip(req)
	if err == nil {
		resp.Body = &timeoutClosingBody{ReadCloser: resp.Body, closing: tr.closing, proceed: tr.proceed}
	}
	return resp, err
}

type timeoutClosingBody struct {
	io.ReadCloser
	closing chan<- struct{}
	proceed <-chan struct{}
}

func (b *timeoutClosingBody) Close() error {
	select {
	case b.closing <- struct{}{}:
	default:
	}
	<-b.proceed
	return b.ReadCloser.Close()
}

func cacheTimeoutAfterLeaderDeadline(
	t *testing.T, ctx context.Context, c *cache, bodyClosing <-chan struct{}, proceed chan struct{},
) error {
	t.Helper()
	resumeCleanup := sync.OnceFunc(func() { close(proceed) })
	defer resumeCleanup()

	// Delay HTTP work until both callers have registered. The synthetic
	// retry delays come from fastPolicy; the real client enforces its timeout.
	admit := make(chan struct{})
	openAdmission := sync.OnceFunc(func() { close(admit) })
	defer openAdmission()
	c.limit = func(ctx context.Context) (func(), error) {
		select {
		case <-admit:
			return func() {}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	registered := make(chan struct{}, 8)
	c.testHookRegistered = func(string) { registered <- struct{}{} }

	leaderCtx, cancelLeader := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancelLeader()
	leader := make(chan error, 1)
	go func() { _, err := c.klines(leaderCtx, testRef(), testSpec()); leader <- err }()
	awaitCacheEvent(t, ctx, registered)
	waiter := make(chan error, 1)
	go func() { _, err := c.klines(ctx, testRef(), testSpec()); waiter <- err }()
	awaitCacheEvent(t, ctx, registered)

	openAdmission()
	awaitCacheEvent(t, ctx, bodyClosing)
	if err := leaderCtx.Err(); err != nil {
		t.Fatalf("client timeout did not reach body cleanup before leader deadline: %v", err)
	}
	awaitCacheEvent(t, ctx, leaderCtx.Done())
	if err := awaitCacheEvent(t, ctx, leader); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("leader returned %v, want its deadline error", err)
	}
	resumeCleanup()

	return awaitCacheEvent(t, ctx, waiter)
}

func awaitCacheEvent[T any](t *testing.T, ctx context.Context, ch <-chan T) T {
	t.Helper()
	select {
	case event := <-ch:
		return event
	case <-ctx.Done():
		t.Fatalf("waiting for cache test event: %v", ctx.Err())
		var zero T
		return zero
	}
}

type nonComparableError []string

func (e nonComparableError) Error() string { return strings.Join(e, ", ") }

func TestCacheRetriesHTTPInterruptedByLeader(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		cause error
		http2 bool
		body  bool
	}{
		{name: "HTTP2 request cancellation", http2: true},
		{name: "HTTP2 body cancellation", http2: true, body: true},
		{name: "ordinary cancellation"},
		{name: "custom cause", cause: errors.New("leader stopped early")},
		{name: "non-comparable cause", cause: nonComparableError{"leader stopped early"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var calls atomic.Int64
			requested := make(chan struct{}, 1)
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					if tt.body {
						w.WriteHeader(http.StatusOK)
						w.(http.Flusher).Flush()
					}
					requested <- struct{}{}
					<-r.Context().Done()
					return
				}
				http.NotFound(w, r)
			}))
			if tt.http2 {
				srv.EnableHTTP2 = true
				srv.StartTLS()
			} else {
				srv.Start()
			}
			defer srv.Close()
			c, err := newCache(t.TempDir(), vision.NewDownloader(srv.URL, srv.Client(), fastPolicy()))
			if err != nil {
				t.Fatal(err)
			}
			registered := make(chan struct{}, 8)
			c.testHookRegistered = func(string) { registered <- struct{}{} }

			leaderCtx, stopLeader := context.WithCancelCause(ctx)
			defer stopLeader(nil)
			leader := make(chan error, 1)
			go func() { _, err := c.klines(leaderCtx, testRef(), testSpec()); leader <- err }()
			awaitCacheEvent(t, ctx, requested)
			awaitCacheEvent(t, ctx, registered)

			waiter := make(chan error, 1)
			go func() { _, err := c.klines(ctx, testRef(), testSpec()); waiter <- err }()
			awaitCacheEvent(t, ctx, registered)
			stopLeader(tt.cause)

			if err := awaitCacheEvent(t, ctx, leader); !errors.Is(err, context.Canceled) {
				t.Errorf("leader returned %v, want its own cancellation", err)
			}
			waiterErr := awaitCacheEvent(t, ctx, waiter)
			if tt.http2 {
				// A caller-supplied client has ambiguous HTTP/2 cancellation origin.
				if !errors.Is(waiterErr, context.Canceled) {
					t.Errorf("waiter received %v, want original cancellation", waiterErr)
				}
				if got := calls.Load(); got != 1 {
					t.Errorf("made %d requests, want one shared flight", got)
				}
			} else {
				if !errors.Is(waiterErr, ErrNotAvailable) {
					t.Errorf("waiter received %v, want the retry's 404", waiterErr)
				}
				if got := calls.Load(); got != 2 {
					t.Errorf("made %d requests, want one per flight", got)
				}
			}
		})
	}
}

func TestCacheForeignCancellation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		leaders   int
		cancelOwn bool
	}{
		{name: "retry", leaders: 1},
		{name: "exhaustion", leaders: 3},
		{name: "caller cancelled", leaders: 1, cancelOwn: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				checkCacheCancellation(t, tt.leaders, tt.cancelOwn)
			})
		})
	}
}

func checkCacheCancellation(t *testing.T, leaders int, cancelOwn bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	// Stop each caller after registration so the next leader can register
	// before the waiter handles the previous result and joins its retry.
	registered := make(chan chan struct{})
	finish := make(chan struct{})
	terminal := errors.New("retry reached the next load")
	c := &cache{root: t.TempDir()}
	c.testHookRegistered = func(string) {
		proceed := make(chan struct{})
		select {
		case registered <- proceed:
		case <-ctx.Done():
			return
		}
		select {
		case <-proceed:
		case <-ctx.Done():
		}
	}
	c.limit = func(ctx context.Context) (func(), error) {
		select {
		case <-finish:
			return nil, terminal
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	start := func(ctx context.Context) (<-chan error, chan struct{}) {
		done := make(chan error, 1)
		go func() { _, err := c.klines(ctx, testRef(), testSpec()); done <- err }()
		return done, awaitCacheEvent(t, ctx, registered)
	}

	leaderCtx, stopLeader := context.WithCancel(ctx)
	defer stopLeader()
	leader, letLeaderRead := start(leaderCtx)
	close(letLeaderRead)

	var waitCtx context.Context
	var stopWaiter context.CancelFunc
	if cancelOwn {
		waitCtx, stopWaiter = context.WithTimeout(ctx, 10*time.Millisecond)
	} else {
		waitCtx, stopWaiter = context.WithCancel(ctx)
	}
	defer stopWaiter()
	waiter, letWaiterRead := start(waitCtx)

	stopLeader()
	if err := awaitCacheEvent(t, ctx, leader); !errors.Is(err, context.Canceled) {
		t.Fatalf("leader returned %v, want its own cancellation", err)
	}
	synctest.Wait() // The old flight has finished before any new registration.
	for range leaders - 1 {
		nextCtx, stopNext := context.WithCancel(ctx)
		defer stopNext()
		nextLeader, letNextRead := start(nextCtx)
		close(letNextRead)
		close(letWaiterRead)
		letWaiterRead = awaitCacheEvent(t, ctx, registered)
		stopNext()
		if err := awaitCacheEvent(t, ctx, nextLeader); !errors.Is(err, context.Canceled) {
			t.Fatalf("retry leader returned %v, want cancellation", err)
		}
		synctest.Wait()
	}

	if cancelOwn {
		awaitCacheEvent(t, ctx, waitCtx.Done())
	}
	if leaders == 1 && !cancelOwn {
		close(finish)
	}
	close(letWaiterRead)
	if leaders == 1 && !cancelOwn {
		close(awaitCacheEvent(t, ctx, registered))
	}
	err := awaitCacheEvent(t, ctx, waiter)
	switch {
	case cancelOwn:
		if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, errkind.ErrForeignCacheCancellation) {
			t.Errorf("cancelled waiter returned %v, want its own deadline", err)
		}
	case leaders > 1:
		if !errors.Is(err, context.Canceled) || !errors.Is(err, errkind.ErrForeignCacheCancellation) ||
			!strings.Contains(err.Error(), "abandoned 3 times") {
			t.Errorf("live waiter returned %v, want exhaustion wrapping context.Canceled", err)
		}
	default:
		if !errors.Is(err, terminal) {
			t.Errorf("live waiter returned %v, want the new flight's error", err)
		}
	}
}

func TestCacheValidatesItsArguments(t *testing.T) {
	t.Parallel()

	c, requests := newTestCache(t, nil)

	tests := []struct {
		name string
		ref  archiveRef
		spec decodeSpec
	}{
		{name: "bad ref", ref: archiveRef{Symbol: "BTCUSDT"}, spec: testSpec()},
		{name: "bad spec", ref: testRef(), spec: decodeSpec{Interval: Interval1h}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := c.klines(t.Context(), tt.ref, tt.spec); !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("klines = %v, want an error wrapping ErrInvalidRequest", err)
			}
		})
	}

	// Validation happens before any I/O, which is the point of doing it in the
	// cache rather than leaving it to the decoder.
	if got := requests.Load(); got != 0 {
		t.Errorf("an invalid request made %d requests, want 0", got)
	}
}

func TestNewCache(t *testing.T) {
	t.Parallel()

	dl, _ := newFixtureServer(t, nil)

	t.Run("a downloader is required", func(t *testing.T) {
		t.Parallel()

		if _, err := newCache(t.TempDir(), nil); !errors.Is(err, ErrInvalidRequest) {
			t.Fatalf("newCache = %v, want an error wrapping ErrInvalidRequest", err)
		}
	})

	t.Run("the root is made absolute", func(t *testing.T) {
		t.Parallel()

		c, err := newCache("relative/cache", dl)
		if err != nil {
			t.Fatalf("newCache: %v", err)
		}

		if !filepath.IsAbs(c.root) {
			t.Errorf("root is %q, want an absolute path", c.root)
		}
	})

	t.Run("an empty root means the platform cache directory", func(t *testing.T) {
		t.Parallel()

		c, err := newCache("", dl)
		if err != nil {
			t.Fatalf("newCache: %v", err)
		}

		want, err := defaultCacheDir()
		if err != nil {
			t.Fatalf("defaultCacheDir: %v", err)
		}

		if c.root != want {
			t.Errorf("root is %q, want %q", c.root, want)
		}
	})

	t.Run("nothing is created on disk", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		root := filepath.Join(dir, "cache")

		if _, err := newCache(root, dl); err != nil {
			t.Fatalf("newCache: %v", err)
		}

		if _, err := os.Stat(root); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("newCache created %s; constructing a cache should not touch the filesystem", root)
		}
	})
}

func TestWriteAtomic(t *testing.T) {
	t.Parallel()

	t.Run("creates the directory and the file", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "a", "b", "file.txt")

		if err := writeAtomic(t.Context(), path, func(w io.Writer) error {
			_, err := io.WriteString(w, "hello")

			return err
		}); err != nil {
			t.Fatalf("writeAtomic: %v", err)
		}

		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading: %v", err)
		}

		if string(got) != "hello" {
			t.Errorf("got %q, want %q", got, "hello")
		}

		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat: %v", err)
		}

		// CreateTemp makes a file only its owner can read, which is right for a
		// temporary file and wrong for a cache entry other tools should be able
		// to open.
		if perm := info.Mode().Perm(); perm != cacheFilePerm {
			t.Errorf("permissions are %v, want %v", perm, cacheFilePerm)
		}
	})

	t.Run("replaces an existing file", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		path := filepath.Join(dir, "file.txt")

		if err := os.WriteFile(path, []byte("old"), cacheFilePerm); err != nil {
			t.Fatalf("writing: %v", err)
		}

		if err := writeAtomic(t.Context(), path, func(w io.Writer) error {
			_, err := io.WriteString(w, "new")

			return err
		}); err != nil {
			t.Fatalf("writeAtomic: %v", err)
		}

		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading: %v", err)
		}

		if string(got) != "new" {
			t.Errorf("got %q, want %q", got, "new")
		}

		assertOnlyFiles(t, dir, "file.txt")
	})

	t.Run("a failed write leaves nothing behind", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		path := filepath.Join(dir, "file.txt")
		boom := errors.New("no")

		err := writeAtomic(t.Context(), path, func(w io.Writer) error {
			// Some bytes are written before the failure, which is the case
			// that matters: a write that fails immediately would leave an
			// empty file rather than a torn one.
			if _, err := io.WriteString(w, "half a file"); err != nil {
				return err
			}

			return boom
		})
		if !errors.Is(err, boom) {
			t.Fatalf("writeAtomic = %v, want the write's own error", err)
		}

		assertNoFiles(t, dir)
	})

	t.Run("a write that never starts creates nothing at all", func(t *testing.T) {
		t.Parallel()

		// The ordinary way to fetch a month Binance never published:
		// fetchArchive asks for the 91-byte sidecar first, it 404s, and the
		// callback returns without writing a byte. That is a routine answer
		// rather than a fault, and it used to leave the whole directory tree
		// and a temporary file behind — created before the callback ran, on
		// the way to discovering there was nothing to put in them.
		root := t.TempDir()
		path := filepath.Join(root, "spot", "daily", "klines", "FOOUSDT", "1h", "file.zip")
		boom := errors.New("404")

		err := writeAtomic(t.Context(), path, func(io.Writer) error { return boom })
		if !errors.Is(err, boom) {
			t.Fatalf("writeAtomic = %v, want the write's own error", err)
		}

		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatalf("reading the cache root: %v", err)
		}

		if len(entries) != 0 {
			t.Errorf("the cache root holds %d entries after a write that never began, want none", len(entries))
		}
	})

	t.Run("a write of nothing still produces a file", func(t *testing.T) {
		t.Parallel()

		// The other side of the same change. Deferring creation to the first
		// byte must not turn a successful write of zero bytes into a
		// successful call that left no file — the caller would be told the
		// entry is cached and find nothing there.
		dir := t.TempDir()
		path := filepath.Join(dir, "empty.txt")

		if err := writeAtomic(t.Context(), path, func(io.Writer) error { return nil }); err != nil {
			t.Fatalf("writeAtomic: %v", err)
		}

		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading: %v", err)
		}

		if len(got) != 0 {
			t.Errorf("got %q, want an empty file", got)
		}

		assertOnlyFiles(t, dir, "empty.txt")
	})

	t.Run("a failed write leaves an existing file alone", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		path := filepath.Join(dir, "file.txt")

		if err := os.WriteFile(path, []byte("old"), cacheFilePerm); err != nil {
			t.Fatalf("writing: %v", err)
		}

		if err := writeAtomic(t.Context(), path, func(w io.Writer) error {
			_, _ = io.WriteString(w, "new")

			return errors.New("no")
		}); err == nil {
			t.Fatal("writeAtomic returned nil for a failed write")
		}

		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading: %v", err)
		}

		if string(got) != "old" {
			t.Errorf("got %q, want the original %q", got, "old")
		}

		assertOnlyFiles(t, dir, "file.txt")
	})
}

func TestReadSidecar(t *testing.T) {
	t.Parallel()

	const (
		name = "BTCUSDT-1h-2024-01-15.zip"
		sum  = "ea666c96c3441451554ba118c469805b34455156c8f1da0234bd7f2546874d99"
	)

	tests := []struct {
		name     string
		contents string
		wantName string
		want     string
		wantErr  bool
	}{
		{
			name:     "the published format",
			contents: sum + "  " + name,
			wantName: name,
			want:     sum,
		},
		{
			// A sidecar describing a different archive means a hand-copied or
			// hand-edited cache directory. Accepting it would compare an
			// archive against another archive's hash, and the mismatch would
			// surface later as corruption that never happened.
			name:     "names a different archive",
			contents: sum + "  BTCUSDT-1h-2024-01-16.zip",
			wantName: name,
			wantErr:  true,
		},
		{
			name:     "not a hash",
			contents: "not-a-hash  " + name,
			wantName: name,
			wantErr:  true,
		},
		{
			name:     "empty",
			contents: "",
			wantName: name,
			wantErr:  true,
		},
		{
			name:     "far too large",
			contents: strings.Repeat("x", vision.MaxChecksumSize+1),
			wantName: name,
			wantErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), name+".CHECKSUM")

			if err := os.WriteFile(path, []byte(tt.contents), cacheFilePerm); err != nil {
				t.Fatalf("writing: %v", err)
			}

			got, err := readSidecar(t.Context(), path, tt.wantName)

			if tt.wantErr {
				if err == nil {
					t.Fatalf("readSidecar = %q, want an error", got)
				}

				return
			}

			if err != nil {
				t.Fatalf("readSidecar: %v", err)
			}

			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}

	t.Run("missing", func(t *testing.T) {
		t.Parallel()

		_, err := readSidecar(t.Context(), filepath.Join(t.TempDir(), "absent.CHECKSUM"), name)
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("readSidecar = %v, want an error wrapping fs.ErrNotExist", err)
		}
	})
}

// assertSameKlines compares two ranges candle by candle, using Kline.Equal
// rather than == for the reasons that method documents.
func assertSameKlines(t *testing.T, got, want []Kline) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("got %d candles, want %d", len(got), len(want))
	}

	for i := range want {
		if !got[i].Equal(want[i]) {
			t.Fatalf("candle %d:\n got %+v\nwant %+v", i, got[i], want[i])
		}
	}
}

// assertNoFiles requires dir to be absent or empty. It is how the tests state
// "the failure left nothing behind", including the temporary files an atomic
// write creates on its way to a rename.
func assertNoFiles(t *testing.T, dir string) {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}

	if err != nil {
		t.Fatalf("reading %s: %v", dir, err)
	}

	if len(entries) != 0 {
		t.Errorf("%s holds %s, want nothing", dir, names(entries))
	}
}

// assertOnlyFiles requires dir to hold exactly the named entries, which is what
// catches a temporary file that was never cleaned up.
func assertOnlyFiles(t *testing.T, dir string, want ...string) {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("reading %s: %v", dir, err)
	}

	got := names(entries)
	if got != fmt.Sprint(want) {
		t.Errorf("%s holds %s, want %v", dir, got, want)
	}
}

func names(entries []fs.DirEntry) string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Name())
	}

	return fmt.Sprint(out)
}

// waitFor blocks until cond is true, and fails the test if it never becomes so.
//
// Polling rather than a channel because the condition being waited on is a
// counter inside an httptest handler, and threading a signal out of it would
// change the thing under test. The deadline is generous: it exists to turn a
// hang into a failure, not to measure anything.
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)

	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for the condition")
		}

		time.Sleep(time.Millisecond)
	}
}

// ---------------------------------------------------------------------------
// Verification
// ---------------------------------------------------------------------------

// collectVerify drains the verification walk into its entries and its
// terminating error, so each test below can state only what makes it different.
func collectVerify(t *testing.T, c *cache) ([]CacheEntry, error) {
	t.Helper()

	var entries []CacheEntry

	for entry, err := range c.verify(t.Context()) {
		if err != nil {
			return entries, err
		}

		entries = append(entries, entry)
	}

	return entries, nil
}

// TestVerifyAcceptsAHealthyCache is the baseline: a cache filled by the normal
// path verifies clean, and the walk finds the archive rather than the two files
// sitting beside it.
func TestVerifyAcceptsAHealthyCache(t *testing.T) {
	t.Parallel()

	c, _, _, p := warmCache(t)

	entries, err := collectVerify(t, c)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	if len(entries) != 1 {
		t.Fatalf("verified %d entries, want 1 — the sidecar and the parquet are not archives", len(entries))
	}

	if entries[0].Path != p.archive {
		t.Errorf("verified %q, want %q", entries[0].Path, p.archive)
	}

	if entries[0].Err != nil {
		t.Errorf("a freshly written archive did not verify: %v", entries[0].Err)
	}

	// Size is what a progress display divides by, so a zero here would be a
	// silently useless report rather than a wrong one.
	if entries[0].Size <= 0 {
		t.Errorf("Size = %d, want the archive's real size", entries[0].Size)
	}
}

// TestVerifyDetectsRot is the reason the command exists. The bytes are damaged
// after they were written and verified, which is the one failure the read path
// cannot see: tier 2 answers from the parquet file and never opens the archive
// again.
//
// One byte is changed rather than the file being replaced, because that is what
// bit rot looks like and because a check that only catches wholesale
// replacement would pass on it.
func TestVerifyDetectsRot(t *testing.T) {
	t.Parallel()

	c, _, _, p := warmCache(t)

	body, err := os.ReadFile(p.archive)
	if err != nil {
		t.Fatalf("reading the archive: %v", err)
	}

	// Flip one bit in the middle of the file, keeping its length identical so
	// that nothing but the hash can notice.
	body[len(body)/2] ^= 0x01

	if err := os.WriteFile(p.archive, body, cacheFilePerm); err != nil {
		t.Fatalf("damaging the archive: %v", err)
	}

	entries, err := collectVerify(t, c)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	if len(entries) != 1 {
		t.Fatalf("verified %d entries, want 1", len(entries))
	}

	if !errors.Is(entries[0].Err, ErrChecksum) {
		t.Errorf("entry error = %v, want it to wrap ErrChecksum", entries[0].Err)
	}
}

// TestVerifyReportsAMissingSidecarAsSomethingElse keeps two conditions apart
// that a single "bad" flag would merge.
//
// The cache writes the archive first and its sidecar second, so a crash between
// the two leaves an archive with no sidecar — a cache entry that is incomplete,
// not corrupt, and that the read path already handles by fetching again. A
// report that called it a checksum mismatch would send someone looking for a
// failing disk.
func TestVerifyReportsAMissingSidecarAsSomethingElse(t *testing.T) {
	t.Parallel()

	c, _, _, p := warmCache(t)

	if err := os.Remove(p.sidecar); err != nil {
		t.Fatalf("removing the sidecar: %v", err)
	}

	entries, err := collectVerify(t, c)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	if len(entries) != 1 {
		t.Fatalf("verified %d entries, want 1", len(entries))
	}

	if entries[0].Err == nil {
		t.Fatal("an archive with no sidecar verified clean")
	}

	if errors.Is(entries[0].Err, ErrChecksum) {
		t.Errorf("error = %v, want something other than ErrChecksum: nothing mismatched, "+
			"the sidecar is absent", entries[0].Err)
	}

	if !errors.Is(entries[0].Err, fs.ErrNotExist) {
		t.Errorf("error = %v, want it to wrap fs.ErrNotExist so a caller can tell what is missing",
			entries[0].Err)
	}
}

// TestVerifyNamesBothHalvesOfAnEntry covers CacheEntry.Sidecar.
//
// It exists so that a caller acting on a failed entry — bmd verify -rm is the
// one in this repository — can name both files without knowing that Binance's
// sidecar suffix is ".CHECKSUM" and that it is appended to the whole file name
// rather than replacing the extension. A caller that derives the path instead
// has copied a rule it cannot see change, and the failure mode when the two
// disagree is silent: the archive is deleted and the orphan is left behind,
// because os.Remove on a name nothing matches returns ErrNotExist.
//
// The second case is the one worth having. The field has to be filled in before
// anything can fail, or the entry that most needs both names — the one whose
// sidecar could not be read — is the entry that does not carry them.
func TestVerifyNamesBothHalvesOfAnEntry(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		setup func(t *testing.T, p cachePaths)
	}{
		{
			name:  "a healthy entry",
			setup: func(*testing.T, cachePaths) {},
		},
		{
			name: "an entry whose sidecar is gone",
			setup: func(t *testing.T, p cachePaths) {
				t.Helper()

				if err := os.Remove(p.sidecar); err != nil {
					t.Fatalf("removing the sidecar: %v", err)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _, _, p := warmCache(t)
			tt.setup(t, p)

			entries, err := collectVerify(t, c)
			if err != nil {
				t.Fatalf("verify: %v", err)
			}

			if len(entries) != 1 {
				t.Fatalf("verified %d entries, want 1", len(entries))
			}

			if got := entries[0].Path; got != p.archive {
				t.Errorf("Path = %q, want %q", got, p.archive)
			}

			// Against the path the cache's own writer used, not against the
			// same expression recomputed here — that would agree with a wrong
			// answer.
			if got := entries[0].Sidecar; got != p.sidecar {
				t.Errorf("Sidecar = %q, want %q", got, p.sidecar)
			}
		})
	}
}

// TestVerifyKeepsGoingAfterABadArchive is the property that separates this from
// the read path. A reader stops at the first failure; a report that stopped
// would tell you about one bad file and leave you to discover the rest one run
// at a time.
func TestVerifyKeepsGoingAfterABadArchive(t *testing.T) {
	t.Parallel()

	c, _, _, p := warmCache(t)

	// A second and third archive beside the real one, in the same directory:
	// one whose sidecar lies about its contents, one that is fine.
	dir := filepath.Dir(p.archive)

	for _, a := range []struct {
		name string
		body string
		sum  string
	}{
		{name: "BTCUSDT-1h-2024-01-16.zip", body: "not a zip", sum: strings.Repeat("0", 64)},
		{name: "BTCUSDT-1h-2024-01-17.zip", body: "also not a zip", sum: ""},
	} {
		path := filepath.Join(dir, a.name)

		if err := os.WriteFile(path, []byte(a.body), cacheFilePerm); err != nil {
			t.Fatalf("writing %s: %v", a.name, err)
		}

		sum := a.sum
		if sum == "" {
			sum = fmt.Sprintf("%x", sha256.Sum256([]byte(a.body)))
		}

		sidecar := fmt.Sprintf("%s  %s", sum, a.name)
		if err := os.WriteFile(path+vision.ChecksumSuffix, []byte(sidecar), cacheFilePerm); err != nil {
			t.Fatalf("writing the sidecar for %s: %v", a.name, err)
		}
	}

	entries, err := collectVerify(t, c)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	if len(entries) != 3 {
		t.Fatalf("verified %d entries, want 3 — a bad archive must not end the walk", len(entries))
	}

	bad := 0

	for _, e := range entries {
		if e.Err != nil {
			bad++

			if !errors.Is(e.Err, ErrChecksum) {
				t.Errorf("%s: error = %v, want it to wrap ErrChecksum", filepath.Base(e.Path), e.Err)
			}
		}
	}

	if bad != 1 {
		t.Errorf("found %d bad archives, want exactly 1", bad)
	}
}

// TestVerifyOnAnEmptyCacheIsQuiet covers the two shapes of "nothing to report",
// which must both be silence rather than an error: a cache directory that has
// been created and holds nothing, and one that was never created at all.
func TestVerifyOnAnEmptyCacheIsQuiet(t *testing.T) {
	t.Parallel()

	dl, _ := newFixtureServer(t, nil)

	for _, tt := range []struct {
		name string
		root func(t *testing.T) string
	}{
		{
			name: "an empty directory",
			root: func(t *testing.T) string { return t.TempDir() },
		},
		{
			name: "a directory that does not exist",
			root: func(t *testing.T) string { return filepath.Join(t.TempDir(), "never-created") },
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, err := newCache(tt.root(t), dl)
			if err != nil {
				t.Fatalf("newCache: %v", err)
			}

			entries, err := collectVerify(t, c)
			if err != nil {
				t.Fatalf("verify: %v", err)
			}

			if len(entries) != 0 {
				t.Errorf("verified %d entries, want none", len(entries))
			}
		})
	}
}

// TestVerifyStopsOnBreak checks that a consumer leaving the range loop early
// ends the walk rather than being reported as a failure. fs.SkipAll is what
// makes that distinction, and getting it wrong turns "I have seen enough" into
// an error message.
func TestVerifyStopsOnBreak(t *testing.T) {
	t.Parallel()

	c, _, _, _ := warmCache(t)

	seen := 0

	for _, err := range c.verify(t.Context()) {
		if err != nil {
			t.Fatalf("verify: %v", err)
		}

		seen++

		break
	}

	if seen != 1 {
		t.Errorf("saw %d entries before breaking, want 1", seen)
	}
}

// ---------------------------------------------------------------------------
// Disk accounting and pruning
// ---------------------------------------------------------------------------

// collectPrune drains a prune into a slice, the way collectVerify does for the
// verification walk.
func collectPrune(t *testing.T, c *cache, opts PruneOptions) ([]PruneResult, error) {
	t.Helper()

	var results []PruneResult

	for result, err := range c.prune(t.Context(), opts) {
		if err != nil {
			return results, err
		}

		results = append(results, result)
	}

	return results, nil
}

// fileSize is the size of one file, or a fatal test failure.
func fileSize(t *testing.T, path string) int64 {
	t.Helper()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", filepath.Base(path), err)
	}

	return info.Size()
}

// TestCacheUsageCountsEveryTier is the baseline: a cache filled by the normal
// path is three files, and the report puts each in its own category.
//
// The sizes are compared against the files themselves rather than against
// constants. A hardcoded byte count would have to be updated whenever a fixture
// or a parquet writer option changed, and would then be asserting that somebody
// remembered to update it rather than that the walk added the right things up.
func TestCacheUsageCountsEveryTier(t *testing.T) {
	t.Parallel()

	c, _, _, p := warmCache(t)

	usage, err := c.usage(t.Context())
	if err != nil {
		t.Fatalf("usage: %v", err)
	}

	tests := []struct {
		name      string
		gotCount  int
		gotBytes  int64
		wantBytes int64
	}{
		{"archives", usage.ArchiveCount, usage.Archives, fileSize(t, p.archive)},
		{"sidecars", usage.SidecarCount, usage.Sidecars, fileSize(t, p.sidecar)},
		{"parquet", usage.ParquetCount, usage.Parquet, fileSize(t, p.parquet)},
	}

	for _, tt := range tests {
		if tt.gotCount != 1 {
			t.Errorf("%s: counted %d files, want 1", tt.name, tt.gotCount)
		}

		if tt.gotBytes != tt.wantBytes {
			t.Errorf("%s: counted %d bytes, want %d", tt.name, tt.gotBytes, tt.wantBytes)
		}
	}

	if usage.OtherCount != 0 {
		t.Errorf("counted %d unrecognised files in a healthy cache, want 0", usage.OtherCount)
	}

	// The property that makes the four categories worth having: they partition
	// the directory, so nothing is counted twice and nothing is missed.
	want := usage.Archives + usage.Sidecars + usage.Parquet
	if usage.Total() != want {
		t.Errorf("Total() is %d, want %d", usage.Total(), want)
	}

	if usage.Root != c.root {
		t.Errorf("Root is %q, want %q", usage.Root, c.root)
	}
}

// TestCacheUsageCountsAStrayFile pins the one category that exists to make a
// problem visible rather than to describe the design.
//
// A cache write goes to a temporary file in its destination directory and is
// renamed into place, so a process killed between the two leaves exactly this,
// and nothing ever collects it. Folding it into a total would hide it; leaving
// it out of one would make the total disagree with the disk.
func TestCacheUsageCountsAStrayFile(t *testing.T) {
	t.Parallel()

	c, _, _, p := warmCache(t)

	stray := filepath.Join(filepath.Dir(p.archive), "cache-1234567890.tmp")
	if err := os.WriteFile(stray, []byte("interrupted write"), cacheFilePerm); err != nil {
		t.Fatalf("writing a stray file: %v", err)
	}

	usage, err := c.usage(t.Context())
	if err != nil {
		t.Fatalf("usage: %v", err)
	}

	if usage.OtherCount != 1 {
		t.Fatalf("counted %d unrecognised files, want 1", usage.OtherCount)
	}

	if got, want := usage.Other, fileSize(t, stray); got != want {
		t.Errorf("counted %d unrecognised bytes, want %d", got, want)
	}

	if usage.ArchiveCount != 1 || usage.ParquetCount != 1 {
		t.Errorf("a stray file changed the tier counts: %d archives, %d parquet",
			usage.ArchiveCount, usage.ParquetCount)
	}
}

// TestCacheUsageOfAnEmptyCache: a cache directory that was never written to is
// an empty cache, not a fault. This is the first run on every machine.
func TestCacheUsageOfAnEmptyCache(t *testing.T) {
	t.Parallel()

	c, _ := newTestCache(t, nil)

	usage, err := c.usage(t.Context())
	if err != nil {
		t.Fatalf("usage of an unwritten cache: %v", err)
	}

	if usage.Total() != 0 {
		t.Errorf("an empty cache measures %d bytes, want 0", usage.Total())
	}

	if usage.Root == "" {
		t.Error("Root is empty; the report should name the directory it measured")
	}
}

// TestPruneRemovesOnlyTheArchive is the shape of the whole feature: of the three
// files in a cache entry, exactly one goes.
//
// The two that stay are not incidental. The parquet is what reads are served
// from, and the sidecar carries the hash that parquet is validated against — so
// deleting either would strand the entry as surely as deleting both.
func TestPruneRemovesOnlyTheArchive(t *testing.T) {
	t.Parallel()

	c, _, _, p := warmCache(t)

	size := fileSize(t, p.archive)

	results, err := collectPrune(t, c, PruneOptions{})
	if err != nil {
		t.Fatalf("prune: %v", err)
	}

	if len(results) != 1 {
		t.Fatalf("considered %d archives, want 1", len(results))
	}

	got := results[0]

	switch {
	case got.Kept != nil:
		t.Fatalf("kept an archive whose parquet is valid: %v", got.Kept)
	case got.Err != nil:
		t.Fatalf("removing the archive: %v", got.Err)
	case !got.Removed:
		t.Fatal("Removed is false after a prune that was not a dry run")
	case got.Path != p.archive:
		t.Errorf("Path is %q, want %q", got.Path, p.archive)
	case got.Size != size:
		t.Errorf("Size is %d, want %d", got.Size, size)
	}

	if _, err := os.Stat(p.archive); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the archive is still there: %v", err)
	}

	for _, path := range []string{p.sidecar, p.parquet} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("prune removed %s, which reads depend on: %v", filepath.Base(path), err)
		}
	}
}

// TestPrunedCacheStillServesReadsWithoutRequests is the invariant the feature
// rests on, and the only test here that would matter if the others were deleted:
// **every read that succeeds before a prune succeeds after it.**
//
// It is asserted by counting requests rather than by checking the candles alone.
// A prune that deleted something a read needed would still return the right
// answer — by downloading it again — so a test that only compared candles would
// pass on a cache that had silently started paying for the network on every hit.
func TestPrunedCacheStillServesReadsWithoutRequests(t *testing.T) {
	t.Parallel()

	c, requests, want, _ := warmCache(t)

	if _, err := collectPrune(t, c, PruneOptions{}); err != nil {
		t.Fatalf("prune: %v", err)
	}

	got, err := c.klines(t.Context(), testRef(), testSpec())
	if err != nil {
		t.Fatalf("reading from a pruned cache: %v", err)
	}

	assertSameKlines(t, got, want)

	if n := requests.Load(); n != 2 {
		t.Errorf("made %d requests in total, want the original 2 — the prune cost a download", n)
	}
}

// TestPruneDryRunDeletesNothing pins the flag that makes this command safe to
// try, including the trap in its result shape: a dry run reaches the verdict
// (Kept nil) but never acts on it (Removed false), so a caller totalling what
// would be freed has to count the verdict.
func TestPruneDryRunDeletesNothing(t *testing.T) {
	t.Parallel()

	c, _, _, p := warmCache(t)

	results, err := collectPrune(t, c, PruneOptions{DryRun: true})
	if err != nil {
		t.Fatalf("prune: %v", err)
	}

	if len(results) != 1 {
		t.Fatalf("considered %d archives, want 1", len(results))
	}

	got := results[0]

	if got.Kept != nil {
		t.Errorf("a dry run reached the wrong verdict: %v", got.Kept)
	}

	if got.Removed {
		t.Error("Removed is true after a dry run")
	}

	if got.Size != fileSize(t, p.archive) {
		t.Errorf("Size is %d, want the archive's %d", got.Size, fileSize(t, p.archive))
	}

	if _, err := os.Stat(p.archive); err != nil {
		t.Errorf("a dry run deleted the archive: %v", err)
	}
}

// TestPruneKeepsWhatTierTwoCannotReplace is the safety property, stated as its
// contrapositive: pruning is only allowed where the parquet can already answer
// reads, so every way of making the parquet unusable must keep the archive.
//
// The four cases are the four rebuild triggers from docs/caching.md, plus the
// sidecar — which belongs here because the hash in it is half of what the
// parquet is checked against, so losing it makes tier 2 unverifiable even though
// tier 2 itself is intact.
//
// Each case is also checked against the read path, and that pairing is the
// point. "Prune keeps it" and "a read would rebuild from it" have to be the same
// set: an archive the reader still needs and the pruner deletes is a silent
// download, which is the failure this whole design is arranged to avoid.
func TestPruneKeepsWhatTierTwoCannotReplace(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		break_ func(t *testing.T, p cachePaths, klines []Kline)
	}{
		{
			name: "the parquet does not exist",
			break_: func(t *testing.T, p cachePaths, _ []Kline) {
				t.Helper()

				if err := os.Remove(p.parquet); err != nil {
					t.Fatalf("removing the parquet: %v", err)
				}
			},
		},
		{
			name: "the parquet is not a parquet file at all",
			break_: func(t *testing.T, p cachePaths, _ []Kline) {
				t.Helper()

				if err := os.WriteFile(p.parquet, []byte("torn write"), cacheFilePerm); err != nil {
					t.Fatalf("corrupting the parquet: %v", err)
				}
			},
		},
		{
			name: "the parquet was built by a different codec version",
			break_: func(t *testing.T, p cachePaths, klines []Kline) {
				t.Helper()

				sum, err := readSidecar(t.Context(), p.sidecar, p.name)
				if err != nil {
					t.Fatalf("reading the sidecar: %v", err)
				}

				b := rawParquet(t, klines, map[string]string{
					metaSourceFile:   p.name,
					metaSourceSHA256: sum,
					metaCodecVersion: strconv.Itoa(CodecVersion + 1),
					metaRows:         strconv.Itoa(len(klines)),
				})

				if err := os.WriteFile(p.parquet, b, cacheFilePerm); err != nil {
					t.Fatalf("writing a parquet from a newer codec: %v", err)
				}
			},
		},
		{
			name: "the parquet was built from a different archive",
			break_: func(t *testing.T, p cachePaths, klines []Kline) {
				t.Helper()

				b := rawParquet(t, klines, map[string]string{
					metaSourceFile:   p.name,
					metaSourceSHA256: strings.Repeat("ab", 32),
					metaCodecVersion: strconv.Itoa(CodecVersion),
					metaRows:         strconv.Itoa(len(klines)),
				})

				if err := os.WriteFile(p.parquet, b, cacheFilePerm); err != nil {
					t.Fatalf("writing a stale parquet: %v", err)
				}
			},
		},
		{
			name: "the sidecar is gone, so the parquet cannot be validated",
			break_: func(t *testing.T, p cachePaths, _ []Kline) {
				t.Helper()

				if err := os.Remove(p.sidecar); err != nil {
					t.Fatalf("removing the sidecar: %v", err)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _, klines, p := warmCache(t)

			tt.break_(t, p, klines)

			results, err := collectPrune(t, c, PruneOptions{})
			if err != nil {
				t.Fatalf("prune: %v", err)
			}

			if len(results) != 1 {
				t.Fatalf("considered %d archives, want 1", len(results))
			}

			got := results[0]

			if got.Kept == nil {
				t.Fatal("pruned an archive that tier 2 cannot replace")
			}

			if got.Removed {
				t.Error("Removed is true on an archive that was kept")
			}

			// A keep must report what it is still occupying: a caller
			// explaining why a prune freed nothing needs that number.
			if got.Size == 0 {
				t.Error("Size is 0 on a kept archive")
			}

			if _, err := os.Stat(p.archive); err != nil {
				t.Errorf("the archive was deleted anyway: %v", err)
			}
		})
	}
}

// TestCacheUsageAgreesWithPrune closes the gap between the two commands.
//
// `bmd cache` reports what `bmd prune` would free, so the two have to answer
// from the same rule. They do — both call archivePrunable — and this is what
// stops that from being a comment rather than a fact.
func TestCacheUsageAgreesWithPrune(t *testing.T) {
	t.Parallel()

	c, _, _, _ := warmCache(t)

	usage, err := c.usage(t.Context())
	if err != nil {
		t.Fatalf("usage: %v", err)
	}

	results, err := collectPrune(t, c, PruneOptions{DryRun: true})
	if err != nil {
		t.Fatalf("prune: %v", err)
	}

	var (
		count int
		bytes int64
	)

	for _, r := range results {
		if r.Kept == nil {
			count++
			bytes += r.Size
		}
	}

	if usage.PrunableCount != count {
		t.Errorf("the report counts %d prunable archives, a dry run finds %d",
			usage.PrunableCount, count)
	}

	if usage.Prunable != bytes {
		t.Errorf("the report offers %d bytes, a dry run would free %d", usage.Prunable, bytes)
	}
}

// TestWalkCacheFilesReportsAMidWalkNotExist is the regression for the swallow.
//
// One fs.ErrNotExist means "the cache root has never been created", which is an
// empty cache; another means "a file went away while the walk was looking at
// it", which is a walk that saw part of the tree. Deciding between them from the
// error the walk finally returned cannot work, and getting it wrong is the
// quietest failure in this file: usage would return whatever it had counted so
// far with a nil error beside it, and the caller would print twelve entries of a
// four-hundred-entry cache as the whole cache.
//
// The callback stands in for the real source, which is not reproducible on
// demand: WalkDir hands back a DirEntry it has not stat'd, so a temporary file
// that writeAtomic renames away between ReadDir and d.Info() surfaces exactly
// here, as an ENOENT from inside the callback.
func TestWalkCacheFilesReportsAMidWalkNotExist(t *testing.T) {
	t.Parallel()

	root := t.TempDir()

	if err := os.WriteFile(filepath.Join(root, "BTCUSDT-1h-2024-01.zip"), []byte("x"), cacheFilePerm); err != nil {
		t.Fatalf("writing a file to walk: %v", err)
	}

	want := fmt.Errorf("stat of a file that went away: %w", fs.ErrNotExist)

	err := walkCacheFiles(t.Context(), root, func(string, fs.DirEntry) error {
		return want
	})
	if err == nil {
		t.Fatal("walkCacheFiles returned nil for a file that vanished mid-walk, want the error")
	}

	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("walkCacheFiles returned %v, want it to carry %v", err, fs.ErrNotExist)
	}
}

// TestWalkCacheFilesOnAMissingRoot is the case the swallow existed to serve, and
// it still holds: a cache directory nothing has written to yet holds no files.
func TestWalkCacheFilesOnAMissingRoot(t *testing.T) {
	t.Parallel()

	root := filepath.Join(t.TempDir(), "never-created")

	calls := 0

	err := walkCacheFiles(t.Context(), root, func(string, fs.DirEntry) error {
		calls++

		return nil
	})
	if err != nil {
		t.Fatalf("walkCacheFiles on an unwritten cache root: %v", err)
	}

	if calls != 0 {
		t.Errorf("the callback ran %d times on a root that does not exist, want 0", calls)
	}
}

// The leader may finish after a Parquet miss but before the rebuild decision.
// A waiter must rebuild the already verified archive in a new flight.
func TestCacheRetriesCanceledParquetMiss(t *testing.T) {
	for _, tc := range []struct{ name string }{{"missing parquet"}} {
		t.Run(tc.name, func(t *testing.T) {
			c, requests, want, p := warmCache(t)
			if err := os.Remove(p.parquet); err != nil {
				t.Fatal(err)
			}
			entered, release := make(chan struct{}), make(chan struct{})
			var calls atomic.Int64
			c.limit = func(context.Context) (func(), error) {
				if calls.Add(1) == 1 {
					close(entered)
					<-release
				}
				return func() {}, nil
			}
			unblock := sync.OnceFunc(func() { close(release) })
			defer unblock()
			registered := make(chan struct{}, 4)
			c.testHookRegistered = func(string) { registered <- struct{}{} }
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			leaderCtx, stop := context.WithCancel(ctx)
			leader := make(chan error, 1)
			go func() { _, err := c.klines(leaderCtx, testRef(), testSpec()); leader <- err }()
			awaitCacheEvent(t, ctx, entered)
			awaitCacheEvent(t, ctx, registered)
			type result struct {
				klines []Kline
				err    error
			}
			waiter := make(chan result, 1)
			go func() { k, err := c.klines(ctx, testRef(), testSpec()); waiter <- result{k, err} }()
			awaitCacheEvent(t, ctx, registered)
			stop()
			unblock()
			if err := awaitCacheEvent(t, ctx, leader); !errors.Is(err, context.Canceled) {
				t.Fatalf("leader: %v", err)
			}
			got := awaitCacheEvent(t, ctx, waiter)
			if got.err != nil || len(got.klines) != len(want) {
				t.Fatalf("waiter: %d candles, %v", len(got.klines), got.err)
			}
			if requests.Load() != 2 {
				t.Fatalf("unexpected network requests: %d", requests.Load())
			}
		})
	}
}

var errOriginDiagnostic = errors.New("independent transport diagnostic")

type originTransport struct {
	joined            bool
	independentJoined bool
	genericCanceled   bool
	cleanupRead       bool
	started           chan struct{}
	release           chan struct{}
	calls             atomic.Int64
}

func (tr *originTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if tr.calls.Add(1) > 1 {
		return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
	}
	close(tr.started)
	if tr.joined {
		<-req.Context().Done()
		return nil, errors.Join(context.Cause(req.Context()), errors.New("transport diagnostic"))
	}
	<-tr.release
	if tr.genericCanceled {
		if tr.cleanupRead {
			<-req.Context().Done()
			_ = req.Context().Err()
		}
		return nil, errors.Join(context.Canceled, errOriginDiagnostic)
	}
	if tr.independentJoined {
		if tr.cleanupRead {
			_ = req.Context().Err()
		}
		return nil, errors.Join(context.DeadlineExceeded, context.Canceled, errOriginDiagnostic)
	}
	return nil, fmt.Errorf("independent transport deadline: %w", context.DeadlineExceeded)
}

func TestCacheTransportCancellationOrigin(t *testing.T) {
	for _, tc := range []struct {
		name              string
		joined            bool
		independentJoined bool
		cleanupRead       bool
		genericCanceled   bool
		clientTimeout     bool
	}{{"joined leader cancellation", true, false, false, false, false}, {"joined cancellation with client timeout", true, false, false, false, true}, {"independent deadline", false, false, false, false, false}, {"independent canceled with diagnostic", false, false, false, true, false}, {"independent canceled cleanup with client timeout", false, false, true, true, true}, {"independent joined cancellation", false, true, false, false, false}, {"independent joined cancellation with cleanup read", false, true, true, false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			tr := &originTransport{joined: tc.joined, independentJoined: tc.independentJoined, cleanupRead: tc.cleanupRead, genericCanceled: tc.genericCanceled, started: make(chan struct{}), release: make(chan struct{})}
			unblock := sync.OnceFunc(func() { close(tr.release) })
			defer unblock()
			policy := fastPolicy()
			policy.MaxAttempts = 1
			client := &http.Client{Transport: tr}
			if tc.clientTimeout {
				client.Timeout = time.Minute
			}
			c, err := newCache(t.TempDir(), vision.NewDownloader("http://example.invalid", client, policy))
			if err != nil {
				t.Fatal(err)
			}
			registered := make(chan struct{}, 4)
			c.testHookRegistered = func(string) { registered <- struct{}{} }
			leaderCtx, stop := context.WithTimeout(ctx, 200*time.Millisecond)
			if tc.clientTimeout {
				stop()
				leaderCtx, stop = context.WithCancel(context.Background())
			}
			defer stop()
			leader := make(chan error, 1)
			go func() { _, err := c.klines(leaderCtx, testRef(), testSpec()); leader <- err }()
			awaitCacheEvent(t, ctx, tr.started)
			awaitCacheEvent(t, ctx, registered)
			waiter := make(chan error, 1)
			go func() { _, err := c.klines(ctx, testRef(), testSpec()); waiter <- err }()
			awaitCacheEvent(t, ctx, registered)
			if tc.joined || tc.clientTimeout {
				stop()
			} else {
				awaitCacheEvent(t, ctx, leaderCtx.Done())
			}
			if err := awaitCacheEvent(t, ctx, leader); err == nil {
				t.Fatal("leader unexpectedly succeeded")
			}
			if !tc.joined {
				unblock()
			}
			got := awaitCacheEvent(t, ctx, waiter)
			if tc.joined {
				if !errors.Is(got, ErrNotAvailable) || tr.calls.Load() != 2 {
					t.Fatalf("joined: %v, calls %d", got, tr.calls.Load())
				}
			} else if (!tc.genericCanceled && !errors.Is(got, context.DeadlineExceeded)) || ((tc.independentJoined || tc.genericCanceled) && !errors.Is(got, errOriginDiagnostic)) || tr.calls.Load() != 1 {
				t.Fatalf("independent: %v, calls %d", got, tr.calls.Load())
			}
		})
	}
}

func TestCacheRetriesCanceledPermitWithCause(t *testing.T) {
	for _, tc := range []struct{ name string }{{"distinct leader cause"}} {
		t.Run(tc.name, func(t *testing.T) {
			c, requests, want, _ := warmCache(t)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			entered := make(chan struct{})
			registered := make(chan struct{}, 4)
			var calls atomic.Int64
			c.limit = func(ctx context.Context) (func(), error) {
				if calls.Add(1) == 1 {
					close(entered)
					<-ctx.Done()
					return nil, ctx.Err()
				}
				return func() {}, nil
			}
			c.testHookRegistered = func(string) { registered <- struct{}{} }
			leaderCtx, stop := context.WithCancelCause(ctx)
			leader := make(chan error, 1)
			go func() { _, err := c.klines(leaderCtx, testRef(), testSpec()); leader <- err }()
			awaitCacheEvent(t, ctx, entered)
			awaitCacheEvent(t, ctx, registered)
			type result struct {
				rows []Kline
				err  error
			}
			waiter := make(chan result, 1)
			go func() { rows, err := c.klines(ctx, testRef(), testSpec()); waiter <- result{rows, err} }()
			awaitCacheEvent(t, ctx, registered)
			stop(errors.New("leader stopped"))
			if err := awaitCacheEvent(t, ctx, leader); !errors.Is(err, context.Canceled) {
				t.Fatalf("leader: %v", err)
			}
			got := awaitCacheEvent(t, ctx, waiter)
			if got.err != nil || len(got.rows) != len(want) || calls.Load() != 2 || requests.Load() != 2 {
				t.Fatalf("waiter: %d rows, %v, %d permits, %d requests", len(got.rows), got.err, calls.Load(), requests.Load())
			}
		})
	}
}
