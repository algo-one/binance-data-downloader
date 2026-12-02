package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	binancedata "github.com/algo-one/binance-data-downloader"
)

// TestVerifyIsSilentAboutAHealthyCache: the failures are the output, so a clean
// cache produces no lines on stdout and a one-line summary on stderr. That is
// what makes `bmd verify` usable in a cron job without a mail filter.
func TestVerifyIsSilentAboutAHealthyCache(t *testing.T) {
	f := &fakeLoader{entries: []binancedata.CacheEntry{
		{Path: "/cache/BTCUSDT-1h-2024-01.zip", Size: 1 << 20},
		{Path: "/cache/BTCUSDT-1h-2024-02.zip", Size: 2 << 20},
	}}
	f.install(t)

	var stdout, stderr bytes.Buffer

	if err := run(t.Context(), []string{"verify"}, &stdout, &stderr); err != nil {
		t.Fatalf("run: %v", err)
	}

	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want nothing when every archive verified", stdout.String())
	}

	if want := "checked 2 archives (3.0 MB), 0 failed"; !strings.Contains(stderr.String(), want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr.String(), want)
	}
}

// TestVerifyReportsFailuresAndExitsNonZero covers the case the command exists
// for, and the two things a caller needs from it: the bad paths named on
// stdout, and an error so the process exits 1.
func TestVerifyReportsFailuresAndExitsNonZero(t *testing.T) {
	f := &fakeLoader{entries: []binancedata.CacheEntry{
		{Path: "/cache/good.zip", Size: 100},
		{
			Path: "/cache/rotten.zip",
			Size: 200,
			Err:  fmt.Errorf("cache: rotten.zip hashes to abc, sidecar says def: %w", binancedata.ErrChecksum),
		},
	}}
	f.install(t)

	var stdout, stderr bytes.Buffer

	err := run(t.Context(), []string{"verify"}, &stdout, &stderr)
	if err == nil {
		t.Fatal("run returned nil, want an error so the process exits non-zero")
	}

	if got := report(err, &bytes.Buffer{}); got != exitFailure {
		t.Errorf("exit status = %d, want %d", got, exitFailure)
	}

	if !strings.Contains(stdout.String(), "/cache/rotten.zip") {
		t.Errorf("stdout = %q, want it to name the failing archive", stdout.String())
	}

	if strings.Contains(stdout.String(), "/cache/good.zip") {
		t.Errorf("stdout = %q, want it to mention only the failures", stdout.String())
	}

	if !strings.Contains(err.Error(), "1 of 2") {
		t.Errorf("error = %v, want it to count the failures against the total", err)
	}
}

// TestVerifyKeepsGoingAfterAFailure is the property that separates a report
// from a check. Stopping at the first bad file would mean learning about a
// damaged cache one archive per run.
func TestVerifyKeepsGoingAfterAFailure(t *testing.T) {
	bad := func(name string) binancedata.CacheEntry {
		return binancedata.CacheEntry{
			Path: "/cache/" + name,
			Err:  fmt.Errorf("%s: %w", name, binancedata.ErrChecksum),
		}
	}

	f := &fakeLoader{entries: []binancedata.CacheEntry{bad("a.zip"), bad("b.zip"), bad("c.zip")}}
	f.install(t)

	var stdout, stderr bytes.Buffer

	if err := run(t.Context(), []string{"verify"}, &stdout, &stderr); err == nil {
		t.Fatal("run returned nil, want an error")
	}

	for _, name := range []string{"a.zip", "b.zip", "c.zip"} {
		if !strings.Contains(stdout.String(), name) {
			t.Errorf("stdout = %q, want it to name %s", stdout.String(), name)
		}
	}
}

// TestVerifyStopsOnAWalkFailure covers the other error channel. A cache
// directory that could not be read is not a bad archive: it means part of the
// cache was never looked at, and reporting "0 failed" for it would be a clean
// bill of health nobody earned.
func TestVerifyStopsOnAWalkFailure(t *testing.T) {
	f := &fakeLoader{
		entries:   []binancedata.CacheEntry{{Path: "/cache/one.zip"}},
		verifyErr: errors.New("permission denied"),
	}
	f.install(t)

	var stdout, stderr bytes.Buffer

	err := run(t.Context(), []string{"verify"}, &stdout, &stderr)
	if err == nil {
		t.Fatal("run returned nil, want the walk's error")
	}

	if !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("error = %v, want the walk's own message", err)
	}

	// The summary is not printed, because there is no total to report: the
	// walk did not finish, so "checked 1 archive" would be an undercount
	// presented as a fact.
	if strings.Contains(stderr.String(), "checked") {
		t.Errorf("stderr = %q, want no summary after an incomplete walk", stderr.String())
	}
}

// TestVerifyRemovesFailedArchives covers -rm, including the part that is easy
// to get half right: the sidecar goes with the archive, and the derived parquet
// stays. A parquet file carries the archive's published hash in its footer, so
// it is still valid data, and the cache is documented to serve from tier 2 when
// tier 1 has been pruned.
func TestVerifyRemovesFailedArchives(t *testing.T) {
	dir := t.TempDir()

	archive := filepath.Join(dir, "BTCUSDT-1h-2024-01-15.zip")
	sidecar := archive + ".CHECKSUM"
	derived := filepath.Join(dir, "BTCUSDT-1h-2024-01-15.parquet")

	for _, path := range []string{archive, derived} {
		if err := os.WriteFile(path, []byte("contents"), 0o644); err != nil {
			t.Fatalf("seeding %s: %v", path, err)
		}
	}

	// A well-formed sidecar naming a hash the archive does not have: -rm
	// re-verifies under the entry's lock before deleting, so the failure has
	// to be real on disk and not only in the fake's report.
	writeSidecar(t, sidecar, strings.Repeat("ab", 32))

	f := &fakeLoader{entries: []binancedata.CacheEntry{{
		Path:    archive,
		Sidecar: sidecar,
		Size:    8,
		Err:     fmt.Errorf("mismatch: %w", binancedata.ErrChecksum),
	}}}
	f.install(t)

	var stdout, stderr bytes.Buffer

	// -cache-dir names the root the entry sits under, which is where -rm finds
	// the entry's lock.
	if err := run(t.Context(), []string{"verify", "-cache-dir", dir, "-rm"}, &stdout, &stderr); err == nil {
		t.Fatal("run returned nil; -rm does not make a failed archive a success")
	}

	for _, path := range []string{archive, sidecar} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s still exists after -rm; err = %v", filepath.Base(path), err)
		}
	}

	if _, err := os.Stat(derived); err != nil {
		t.Errorf("the derived parquet was removed as well: %v", err)
	}

	if !strings.Contains(stdout.String(), "removed BTCUSDT-1h-2024-01-15.zip") {
		t.Errorf("stdout = %q, want it to say what was removed", stdout.String())
	}
}

// TestVerifyWithoutRmRemovesNothing is the other half of the same decision, and
// the more important one: a command that reads your cache must not write to it
// unless it was asked to.
func TestVerifyWithoutRmRemovesNothing(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "BTCUSDT-1h-2024-01-15.zip")

	if err := os.WriteFile(archive, []byte("contents"), 0o644); err != nil {
		t.Fatalf("seeding the archive: %v", err)
	}

	f := &fakeLoader{entries: []binancedata.CacheEntry{{
		Path: archive,
		Err:  fmt.Errorf("mismatch: %w", binancedata.ErrChecksum),
	}}}
	f.install(t)

	var stdout, stderr bytes.Buffer

	_ = run(t.Context(), []string{"verify"}, &stdout, &stderr)

	if _, err := os.Stat(archive); err != nil {
		t.Errorf("the archive was removed without -rm: %v", err)
	}
}

// TestVerifyKeepsAnArchiveItCouldNotRead is the one -rm must not get wrong.
//
// CacheEntry.Err carries three different outcomes, and only one of them means
// the data is bad. An archive the walk could not read — a flaky external volume
// answering EIO, a file left mode 0600 by another user — is very probably
// intact, and deleting it on that evidence throws away up to 93 MB over a
// transient failure. On a volume having a bad day it throws away the cache.
func TestVerifyKeepsAnArchiveItCouldNotRead(t *testing.T) {
	dir := t.TempDir()

	archive := filepath.Join(dir, "BTCUSDT-1h-2024-01-15.zip")
	sidecar := archive + ".CHECKSUM"

	for _, path := range []string{archive, sidecar} {
		if err := os.WriteFile(path, []byte("contents"), 0o644); err != nil {
			t.Fatalf("seeding %s: %v", path, err)
		}
	}

	// What hashFile returns when the io.Copy fails part-way through: an I/O
	// error, wrapping nothing this tool has a sentinel for.
	f := &fakeLoader{entries: []binancedata.CacheEntry{{
		Path:    archive,
		Sidecar: sidecar,
		Size:    8,
		Err:     &os.PathError{Op: "read", Path: archive, Err: syscall.EIO},
	}}}
	f.install(t)

	var stdout, stderr bytes.Buffer

	if err := run(t.Context(), []string{"verify", "-rm"}, &stdout, &stderr); err == nil {
		t.Fatal("run returned nil; a failed archive is still a failure")
	}

	for _, path := range []string{archive, sidecar} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s was removed on a read failure: %v", filepath.Base(path), err)
		}
	}

	if !strings.Contains(stdout.String(), "not removed: BTCUSDT-1h-2024-01-15.zip") {
		t.Errorf("stdout = %q, want it to say the archive was kept and why", stdout.String())
	}
}

// TestVerifyRemovesAHalfWrittenEntry covers the other removable case. The cache
// writes the archive first and the sidecar second, so a crash between the two
// leaves an archive nothing can ever verify. The read path already treats it as
// a miss, which makes deleting it free.
func TestVerifyRemovesAHalfWrittenEntry(t *testing.T) {
	dir := t.TempDir()

	archive := filepath.Join(dir, "BTCUSDT-1h-2024-01-15.zip")
	sidecar := archive + ".CHECKSUM"

	if err := os.WriteFile(archive, []byte("contents"), 0o644); err != nil {
		t.Fatalf("seeding the archive: %v", err)
	}

	// The sidecar is deliberately not written: this is what readSidecar returns
	// when it is not there.
	f := &fakeLoader{entries: []binancedata.CacheEntry{{
		Path:    archive,
		Sidecar: sidecar,
		Size:    8,
		Err:     &os.PathError{Op: "open", Path: sidecar, Err: os.ErrNotExist},
	}}}
	f.install(t)

	var stdout, stderr bytes.Buffer

	if err := run(t.Context(), []string{"verify", "-cache-dir", dir, "-rm"}, &stdout, &stderr); err == nil {
		t.Fatal("run returned nil; a failed archive is still a failure")
	}

	if _, err := os.Stat(archive); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the archive survived -rm; err = %v", err)
	}

	// The sidecar was already gone, and removeEntry says nothing about a file
	// that was not there — that absence is why the entry was reported at all.
	if strings.Contains(stdout.String(), "not removed") {
		t.Errorf("stdout = %q, want the half-written entry removed", stdout.String())
	}
}

// writeSidecar writes a sidecar in Binance's format naming sum, for the archive
// whose path is the sidecar's without its suffix.
func writeSidecar(t *testing.T, sidecar, sum string) {
	t.Helper()

	name := strings.TrimSuffix(filepath.Base(sidecar), ".CHECKSUM")
	if err := os.WriteFile(sidecar, []byte(sum+"  "+name), 0o644); err != nil {
		t.Fatalf("writing %s: %v", sidecar, err)
	}
}

// sha256Hex is the hash -rm re-verifies against.
func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)

	return hex.EncodeToString(sum[:])
}

// TestVerifyRmRechecksBeforeDeleting is the stale-report case. Verification
// releases each entry's lock before the result reaches the loop that acts on
// it, and a shared cache can change in between: another process repairs the
// archive, or prunes it. A -rm that deleted on the old verdict would remove a
// healthy archive in the first case and, in the second, the sidecar a pruned
// entry's parquet is validated against — turning a working cache entry into a
// download. Both must survive, and the command must say why it kept them.
func TestVerifyRmRechecksBeforeDeleting(t *testing.T) {
	tests := []struct {
		name string

		// seed builds what is on disk *now*, after the stale report.
		seed func(t *testing.T, archive, sidecar, parquet string)

		// survivors must all still exist afterwards.
		survivors func(archive, sidecar, parquet string) []string

		wantKept string
	}{
		{
			name: "replaced with a healthy archive since the report",
			seed: func(t *testing.T, archive, sidecar, parquet string) {
				t.Helper()

				body := []byte("healthy archive bytes")
				if err := os.WriteFile(archive, body, 0o644); err != nil {
					t.Fatal(err)
				}

				writeSidecar(t, sidecar, sha256Hex(body))
			},
			survivors: func(archive, sidecar, _ string) []string { return []string{archive, sidecar} },
			wantKept:  "matches its checksum now",
		},
		{
			name: "pruned since the report",
			seed: func(t *testing.T, _, sidecar, parquet string) {
				t.Helper()

				writeSidecar(t, sidecar, strings.Repeat("cd", 32))

				if err := os.WriteFile(parquet, []byte("tier two"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			survivors: func(_, sidecar, parquet string) []string { return []string{sidecar, parquet} },
			wantKept:  "archive is gone",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			leaf := filepath.Join(dir, "spot", "klines", "BTCUSDT", "1h", "daily")

			if err := os.MkdirAll(leaf, 0o755); err != nil {
				t.Fatal(err)
			}

			archive := filepath.Join(leaf, "BTCUSDT-1h-2024-01-15.zip")
			sidecar := archive + ".CHECKSUM"
			parquet := filepath.Join(leaf, "BTCUSDT-1h-2024-01-15.parquet")

			tt.seed(t, archive, sidecar, parquet)

			// The report is from before the change: a checksum failure.
			f := &fakeLoader{entries: []binancedata.CacheEntry{{
				Path:    archive,
				Sidecar: sidecar,
				Size:    8,
				Err:     fmt.Errorf("mismatch: %w", binancedata.ErrChecksum),
			}}}
			f.install(t)

			var stdout, stderr bytes.Buffer

			_ = run(t.Context(), []string{"verify", "-cache-dir", dir, "-rm"}, &stdout, &stderr)

			for _, path := range tt.survivors(archive, sidecar, parquet) {
				if _, err := os.Stat(path); err != nil {
					t.Errorf("%s was deleted on a stale report: %v", filepath.Base(path), err)
				}
			}

			if strings.Contains(stdout.String(), "removed ") {
				t.Errorf("stdout = %q, want nothing removed", stdout.String())
			}

			if !strings.Contains(stdout.String(), "not removed: BTCUSDT-1h-2024-01-15.zip") ||
				!strings.Contains(stdout.String(), tt.wantKept) {
				t.Errorf("stdout = %q, want it to say the entry was kept because %q", stdout.String(), tt.wantKept)
			}
		})
	}
}

// TestRemovable states the rule in one place, since it is the whole decision
// -rm makes and the failure mode for getting it wrong is deleting good data.
func TestRemovable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "a checksum mismatch is what -rm is for",
			err:  fmt.Errorf("cache: a.zip hashes to abc, sidecar says def: %w", binancedata.ErrChecksum),
			want: true,
		},
		{
			name: "a missing sidecar leaves an entry nothing can verify",
			err:  &os.PathError{Op: "open", Path: "/cache/a.zip.CHECKSUM", Err: os.ErrNotExist},
			want: true,
		},
		{
			name: "an I/O error says nothing about the data",
			err:  &os.PathError{Op: "read", Path: "/cache/a.zip", Err: syscall.EIO},
			want: false,
		},
		{
			name: "so does a permission error",
			err:  &os.PathError{Op: "open", Path: "/cache/a.zip", Err: os.ErrPermission},
			want: false,
		},
		{
			name: "a sidecar that will not parse leaves the archive unjudged",
			err:  errors.New("cache: a.zip.CHECKSUM: sidecar names b.zip"),
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := removable(tt.err); got != tt.want {
				t.Errorf("removable(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

// TestHumanBytes covers the scale boundaries, since an off-by-one in the loop
// reports gigabytes as megabytes and nobody notices for a year.
func TestHumanBytes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		n    int64
		want string
	}{
		{n: 0, want: "0 B"},
		{n: 512, want: "512 B"},
		{n: 1023, want: "1023 B"},
		{n: 1024, want: "1.0 KB"},
		{n: 1536, want: "1.5 KB"},
		{n: 1 << 20, want: "1.0 MB"},
		{n: 1 << 30, want: "1.0 GB"},
		{n: 1 << 40, want: "1.0 TB"},
		// Past the largest unit the loop knows, it keeps counting in that unit
		// rather than wrapping round to bytes.
		{n: 1 << 42, want: "4.0 TB"},
	}

	for _, tt := range tests {
		if got := humanBytes(tt.n); got != tt.want {
			t.Errorf("humanBytes(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

// TestPlural covers the two forms, because "1 archives" reads as a bug in
// everything around it.
func TestPlural(t *testing.T) {
	t.Parallel()

	tests := []struct {
		n    int
		want string
	}{
		{n: 0, want: "candles"},
		{n: 1, want: "candle"},
		{n: 2, want: "candles"},
	}

	for _, tt := range tests {
		if got := plural(tt.n, "candle"); got != tt.want {
			t.Errorf("plural(%d, candle) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

// TestVerifyOnACacheWithNoArchivesSaysSo separates two very different zeroes.
//
// "checked 0 archives, 0 failed" is the sentence a healthy cache prints with
// the count filled in, and on a pruned cache it is what this command says about
// a cache it did not look at: prune deletes every .zip, this walks only .zip
// files, and the exit status stays 0 because nothing failed. A cron job reading
// that sees a verified cache. What it actually has is 1.2 GB of tier 2 that
// this command has never been able to check.
func TestVerifyOnACacheWithNoArchivesSaysSo(t *testing.T) {
	f := &fakeLoader{}
	f.install(t)

	var stdout, stderr bytes.Buffer

	if err := run(t.Context(), []string{"verify"}, &stdout, &stderr); err != nil {
		t.Fatalf("run: %v", err)
	}

	if strings.Contains(stderr.String(), "0 failed") {
		t.Errorf("stderr = %q, want it not to read like a cache that was checked and passed", stderr.String())
	}

	if !strings.Contains(stderr.String(), "no cached archives to verify") {
		t.Errorf("stderr = %q, want it to say there was nothing to verify", stderr.String())
	}
}

// TestVerifyStaysQuietWithNoArchivesUnderQuiet: -quiet suppresses the
// reassurance line, and the sentence above is one.
func TestVerifyStaysQuietWithNoArchivesUnderQuiet(t *testing.T) {
	f := &fakeLoader{}
	f.install(t)

	var stdout, stderr bytes.Buffer

	if err := run(t.Context(), []string{"verify", "-quiet"}, &stdout, &stderr); err != nil {
		t.Fatalf("run: %v", err)
	}

	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want nothing under -quiet", stderr.String())
	}
}
