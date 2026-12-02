package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	binancedata "github.com/algo-one/binance-data-downloader"
	"github.com/algo-one/binance-data-downloader/internal/cachefs"
)

// verify re-hashes every cached archive against its .CHECKSUM sidecar.
//
// The read path does not do this, on purpose: verification is paid once, at
// download, because re-hashing a 93 MB archive on every read would cost more
// than the parse the second cache tier exists to avoid. That leaves one gap —
// a file that was correct when written and was damaged afterwards — and this
// command is how it is closed.
func verify(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("bmd verify", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		remove = fs.Bool("rm", false, "delete archives that fail, so the next download replaces them")

		common commonFlags
	)

	common.registerCacheDir(fs)
	common.registerQuiet(fs)
	common.registerVerbose(fs)

	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, `bmd verify - re-hash cached archives against their checksums

Usage:
  bmd verify [-cache-dir DIR] [-rm]

Every archive in the cache is read and hashed, and the result is compared with
the SHA-256 Binance published in the .CHECKSUM file beside it. Nothing is
downloaded, and nothing is deleted unless -rm is given.

The exit status is 1 if any archive failed, so this is usable in a cron job.

Flags:
`)
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		return err
	}

	if fs.NArg() > 0 {
		return usagef("unexpected argument %q; every value is given with a flag", fs.Arg(0))
	}

	opts, err := common.options(fs, stderr)
	if err != nil {
		return err
	}

	l, err := newLoader(opts...)
	if err != nil {
		return err
	}

	// -rm deletes through the cache's own per-entry locks, and a lock file's
	// path is computed from the cache root — so the command needs the root
	// the library will use, settled the same way: flag, then environment,
	// then the default. Only -rm needs it; a read-only verify leaves this "".
	root := ""

	if *remove {
		root, err = verifyRoot(&common, fs)
		if err != nil {
			return err
		}
	}

	return runVerify(ctx, l, root, stdout, stderr, *remove, common.quiet, common.verbose)
}

// verifyRoot is the absolute cache root this command's loader uses.
//
// The default comes from internal/cachefs, the same function the library calls,
// so the two cannot drift into naming different directories — which here would
// mean taking locks nobody else takes.
func verifyRoot(common *commonFlags, fs *flag.FlagSet) (string, error) {
	dir, err := common.resolveCacheDir(fs)
	if err != nil {
		return "", err
	}

	if dir == "" {
		dir, err = cachefs.DefaultDir()
		if err != nil {
			return "", err
		}
	}

	return filepath.Abs(dir)
}

// runVerify walks the cache and reports. It is separate from flag parsing so a
// test can drive it with a cache it built itself. root is the cache root, used
// only by -rm.
func runVerify(ctx context.Context, l loader, root string, stdout, stderr io.Writer, remove, quiet, verbose bool) error {
	var (
		checked int
		bytes   int64
		bad     int
	)

	// Re-hashing every archive is the slowest thing this tool does — minutes on
	// a cache measured in gigabytes — and it prints nothing but failures, which
	// a healthy cache has none of. The spinner is the sign of life, and its
	// label carries the running count; there is no total to make a bar from,
	// because VerifyCache does not say how many archives it will find.
	//
	// sp is reassigned when a failure interrupts the walk (stop, print, start a
	// fresh one), so the defer reads the variable rather than binding today's
	// value of it.
	sp := newSpinner(stderr, quiet, verbose, "verifying cached archives")
	defer func() { sp.stop() }()

	for entry, err := range l.VerifyCache(ctx) {
		// The iterator's own error is the one that ends the walk: the cache
		// directory could not be read, or the context was cancelled. It is a
		// different thing from an archive that failed, and merging the two
		// would let one unreadable directory be reported as clean.
		if err != nil {
			return err
		}

		checked++
		bytes += entry.Size

		// Only build the label when a spinner is showing it. Off a terminal, or
		// under -quiet or -verbose, sp is nil for the whole walk, and on a
		// cache of hundreds of thousands of archives this fmt.Sprintf plus
		// humanBytes per archive is a lot of allocation nothing reads. label
		// stays "" on that path and is handed on unused below.
		label := ""
		if sp != nil {
			label = fmt.Sprintf("verifying cached archives — %d checked (%s)", checked, humanBytes(bytes))
			sp.setLabel(label)
		}

		if entry.Err == nil {
			continue
		}

		bad++

		// Failures go to stdout, not stderr. They are this command's output —
		// the answer it was run to produce — and a caller piping it into a
		// file wants them in the file. The spinner is stopped around the print
		// rather than written past: it holds a line on stderr, the failure
		// takes a line on stdout, and on a shared terminal the two would
		// otherwise collide.
		sp.stop()

		_, _ = fmt.Fprintf(stdout, "%s: %v\n", entry.Path, entry.Err)

		if remove {
			if removable(entry.Err) {
				removeEntry(ctx, root, stdout, stderr, entry)
			} else {
				// Said out loud, and on stdout beside the failure it belongs
				// to. A -rm that silently declines to remove something looks
				// from the outside exactly like a -rm that failed to.
				_, _ = fmt.Fprintf(stdout,
					"not removed: %s (not a checksum failure — the archive may be intact)\n",
					filepath.Base(entry.Path))
			}
		}

		// label is "" when sp was nil; newSpinner returns nil again regardless,
		// so the fresh spinner picks up the running text only on a terminal.
		sp = newSpinner(stderr, quiet, verbose, label)
	}

	// Release the spinner line before the summary, so the summary starts on a
	// clean one. The deferred stop above is for the early return on an iterator
	// error; here the walk finished, so it is done explicitly.
	sp.stop()

	// The failures themselves are stdout and are printed either way; this is
	// the reassurance line, which is exactly what -quiet is for.
	if !quiet {
		if checked == 0 {
			// Said differently on purpose, because "checked 0 archives, 0
			// failed" is the same sentence a healthy cache prints and would be
			// read as one — by a person, and by the cron job this command's
			// help text advertises. It is not: a pruned cache has no tier 1
			// left, so this command has nothing to hash and its exit status
			// stops carrying any information about the data reads are actually
			// served from. Naming that is the whole of the fix; see the note
			// in docs/cli.md for what does still cover tier 2.
			_, _ = fmt.Fprintln(stderr,
				"no cached archives to verify (a pruned cache keeps only sidecars and parquet)")
		} else {
			_, _ = fmt.Fprintf(stderr, "checked %d %s (%s), %d failed\n",
				checked, plural(checked, "archive"), humanBytes(bytes), bad)
		}
	}

	if bad > 0 {
		// An error rather than a bare message, so the process exits non-zero
		// and a cron job notices. The count is the message; the failures
		// themselves have already been printed one per line.
		return fmt.Errorf("%d of %d cached archives failed verification", bad, checked)
	}

	return nil
}

// removable reports whether a failed entry is one that -rm should delete.
//
// Not every failure is a reason to delete 93 MB, and CacheEntry.Err documents
// which are. Two are:
//
//   - ErrChecksum. The bytes on disk are not what Binance published, so they
//     are worthless by definition and the next download replaces them. This is
//     the case -rm exists for.
//   - os.ErrNotExist. Half the entry is already gone — the sidecar the cache
//     writes second, most often, after a crash between the two writes. What is
//     left can never be verified and the read path already ignores it, so
//     removing it costs nothing and reclaims the space.
//
// Everything else is kept, and that is the whole point of this function. An
// EIO from a flaky external volume, an EACCES on a file that belongs to another
// user, a sidecar whose contents will not parse: in every one of those the
// archive may be perfectly good, and the failure is a fact about the disk or
// about the sidecar rather than about the data. Deleting on those turns a
// transient read error into a re-download of a file that was never damaged —
// and on a cache that lives on the volume having the bad day, into a great many
// of them at once.
func removable(err error) bool {
	// os.ErrNotExist rather than fs.ErrNotExist, which is the same value: this
	// file names its FlagSets fs, so importing io/fs here would shadow the
	// package inside every command in it.
	return errors.Is(err, binancedata.ErrChecksum) || errors.Is(err, os.ErrNotExist)
}

// removeEntry deletes a failed archive and the sidecar naming it — if they
// still fail.
//
// Both, because they are one cache entry: an archive with no sidecar and a
// sidecar with no archive are each treated as a miss by the read path, so
// leaving half behind achieves nothing and leaves a file that outlives its
// purpose. The derived parquet is deliberately left alone — it carries the
// archive's published hash in its footer, so it is still valid data built from
// the bytes Binance served, and the cache is documented to keep serving from
// tier 2 when tier 1 has been pruned.
//
// # Why it verifies again before deleting
//
// The verdict in entry was reached under a shared lock that was released before
// the entry reached this loop, and the cache may be shared — another Loader or
// another bmd can have repaired, refetched or pruned the entry since. Deleting
// on the old verdict could remove a healthy archive, or the sidecar a pruned
// entry's parquet still depends on. cachefs.RemoveFailed takes the entry's lock
// exclusively, re-verifies what is on disk now, and deletes only what still
// fails. When it declines, that is said on stdout, beside the failure line, for
// the same reason as the "not removed" line in runVerify.
//
// The sidecar's path comes from the entry rather than from ".CHECKSUM" spelled
// out here. The suffix is Binance's naming rule, the library already knows it,
// and a second copy of it in the CLI could go wrong silently if the two ever
// disagreed.
func removeEntry(ctx context.Context, root string, stdout, stderr io.Writer, entry binancedata.CacheEntry) {
	res, err := cachefs.RemoveFailed(ctx, root, entry.Path, entry.Sidecar)

	for _, path := range res.Removed {
		_, _ = fmt.Fprintf(stdout, "removed %s\n", filepath.Base(path))
	}

	if err != nil {
		_, _ = fmt.Fprintf(stderr, "could not remove %s: %v\n", entry.Path, err)

		return
	}

	if res.Kept != "" {
		_, _ = fmt.Fprintf(stdout, "not removed: %s (%s)\n", filepath.Base(entry.Path), res.Kept)
	}
}

// humanBytes renders a byte count at a scale a person can read.
//
// Powers of 1024 with the SI-ish short names, which is what every disk tool
// prints and what a cache measured in gigabytes wants. Exact byte counts are
// not useful here: the number exists to tell you whether the walk did a little
// work or a lot.
func humanBytes(n int64) string {
	const unit = 1024

	if n < unit {
		return fmt.Sprintf("%d B", n)
	}

	div, exp := int64(unit), 0

	for n/div >= unit && exp < 3 {
		div *= unit
		exp++
	}

	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGT"[exp])
}

// plural picks the singular or plural form of a word for a count.
//
// Only the regular -s case, because the only words this tool counts are
// "archive" and "candle". A message that says "1 archives" reads as a bug in
// everything around it.
func plural(n int, word string) string {
	if n == 1 {
		return word
	}

	// The one irregular form this tool needs: "entry" is what `bmd evict`
	// counts, and "entrys" reads as a bug in the program rather than a slip in
	// its grammar. The rule is the real one rather than a special case for that
	// word — a consonant before the y takes "ies", a vowel keeps "s" — so
	// "day" would still pluralise correctly if a caller ever passed it.
	if before, ok := strings.CutSuffix(word, "y"); ok && before != "" &&
		!strings.ContainsRune("aeiou", rune(before[len(before)-1])) {
		return before + "ies"
	}

	return word + "s"
}
