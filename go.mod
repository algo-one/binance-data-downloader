// go.mod declares this directory to be the root of a Go *module*: a unit of
// versioning and dependency management. It is deliberately small, because Go
// resolves dependencies from the import paths in the source files rather than
// from a hand-maintained list.
//
// Run `mise run tidy` (i.e. `go mod tidy`) after adding or removing an import
// and Go will rewrite the require block below to match reality.

// The module path is the string other people will `import`. It must match the
// repository URL, because that is literally how `go get` finds the code — there
// is no central package registry to publish to, only version-control hosts.
module github.com/algo-one/binance-data-downloader

// The `go` directive is the MINIMUM Go version required to build this module,
// not the version we develop with. Those are deliberately different:
//
//   - This line (1.25.0) is a promise to consumers: anyone on Go 1.25 or newer
//     can import the library. Setting it to the newest release would lock out
//     users for no benefit, and a published library should be generous here.
//   - mise.toml pins the *development* toolchain to a specific patch release
//     so every machine and CI runner compiles with identical bits.
//
// The compiler enforces this: language features newer than 1.25 are rejected
// even when a newer toolchain is doing the compiling. That is the point — it
// stops us accidentally breaking the promise. CI has a job pinned to the floor
// for the same reason.
//
// # Why it moved, twice
//
// It said 1.24.0 until Stage 5, when parquet-go — which declares `go 1.24.9`
// from v0.26.0 — pushed it to 1.24.9. A module's floor cannot sit below any of
// its dependencies', so `go get` rewrote the line. That one was a patch bump
// inside 1.24 and excluded nobody who keeps their toolchain current.
//
// It moved to 1.25.0 in Stage 6, and that one is a real break for anyone still
// on 1.24. It was taken deliberately, for `testing/synctest`, which entered the
// stable API in 1.25 (it was `synctest.Run` behind GOEXPERIMENT in 1.24).
//
// The reasoning is worth recording, because a floor bump for a *test* facility
// looks like a poor trade until the knock-on effects are counted:
//
//   - synctest gives a test a private fake clock for the entire time package.
//     That let internal/vision/limiter.go drop a hand-rolled token bucket in
//     favour of golang.org/x/time/rate. The bucket existed only because this
//     package injects its clock so that tests assert on delays rather than
//     spending them, and rate.Limiter reads time.Now() internally — an
//     objection a bubble removes completely.
//   - x/sync could come off its v0.18.0 pin, which existed solely because
//     v0.20.0 onward requires 1.25.
//   - x/sys could move to v0.47.0, closing GO-2026-5024. It had been left
//     outstanding because the fix requires 1.25.
//
// So the bump bought a dependency we no longer maintain ourselves, two pins
// released, and an open advisory closed. The cost is consumers on 1.24, and Go
// supports only the two newest minor releases in any case.
go 1.25.0

// `go mod tidy` writes these blocks from the imports in the source, so they are
// a report rather than a wish list — the way to add a dependency is to import
// it and re-run tidy.
//
// Dependencies are a liability for a published library — every one of them
// becomes a constraint on everybody who imports us — so this list is meant to
// stay short. Everything not named here is the standard library.
require (
	// fortio.org/progressbar draws the indeterminate spinner in cmd/bmd
	// (spinner.go) — list, verify, cache, prune, evict, and the planning phase
	// of a download. Not the download bar in progress.go: that one is
	// hand-rolled, because this library's redraw does not erase to end of line
	// and a narrowing frame smears. The spinner keeps the library: its glyph is
	// one column wide and never narrows, and the running label some commands
	// add — a byte total that shrinks from "1023.9 MB" to "1.0 GB" — spinner.go
	// pads back to its widest, the same fix progress.go uses for the bar.
	//
	// It is the one dependency here that is not load-bearing for the library:
	// nothing under the root imports it, and `bmd` works without a spinner. It
	// cleared the "dependencies are a liability" bar on two facts — it has no
	// dependencies of its own, so it adds a single line to the module graph,
	// and it declares `go 1.18`, so it cannot move the floor above. Owning the
	// animation loop and the glyph cycle by hand was the larger thing to avoid.
	fortio.org/progressbar v1.2.0

	// parquet-go writes and reads tier 2 of the cache: the columnar form of an
	// archive, which is what a backtest's repeat reads actually hit. It is pure
	// Go, so the library still cross-compiles and links statically — DuckDB was
	// ruled out for needing cgo, which would have forfeited both.
	//
	// It is the dependency that owns this project's on-disk format, which is
	// why it is on the newest release rather than pinned back: see the note on
	// the `go` directive above for the floor it brought with it, and
	// parquet.go for the writer settings that are pinned so an upgrade cannot
	// silently change what is written.
	github.com/parquet-go/parquet-go v0.32.0

	// udecimal carries the prices and volumes in binancedata.Kline. Binance
	// quote volumes reach 20 significant digits, which float64 cannot hold and
	// no int64 fixed-point scale covers; udecimal keeps a 128-bit coefficient
	// inline in the value, so it is exact without allocating. See kline.go for
	// the measurements and docs/numbers.md for the comparison against the
	// alternatives.
	github.com/quagmt/udecimal v1.10.1

	// x/sync is the Go team's own module, versioned separately from the
	// standard library. errgroup is a WaitGroup that also propagates the first
	// error and cancels a shared context; availability.go uses it to run two
	// listings at once, and Stage 7 uses its SetLimit as the bounded worker
	// pool. singleflight, in the same module, collapses duplicate in-flight
	// requests in Stage 5.
	//
	// It was pinned to v0.18.0 from Stage 4 until Stage 6, because v0.20.0
	// onward requires Go 1.25 and `go get golang.org/x/sync@latest` would have
	// dragged this module's floor up with it, with nothing but a line of output
	// to say so. Moving the floor to 1.25 deliberately made the pin pointless,
	// so it is gone.
	golang.org/x/sync v0.22.0

	// x/sys gives internal/cachefs the operating system's file locks — flock(2)
	// on Linux and macOS, LockFileEx on Windows — and, on Windows, the
	// write-through rename that tier-1 publication needs. The standard library
	// exposes neither portably. It was already in the graph as a dependency of
	// parquet-go; Stage 4 of the December 2026 review fixes made it
	// direct at the same version, so taking it on moved neither the floor nor
	// anything else in the module graph.
	golang.org/x/sys v0.47.0

	// x/time/rate is the token bucket that paces calls to
	// data-api.binance.vision. That endpoint — unlike the archive bucket — has a
	// published quota of 6000 request-weight per minute per IP, and exceeding it
	// earns an HTTP 418 IP ban of two minutes to three days that punishes every
	// process on the address. See internal/vision/limiter.go.
	//
	// Stage 6 shipped a hand-rolled bucket first and replaced it in the same
	// stage. The only argument for owning the code was that this package injects
	// its clock so tests can assert on delays without spending them, and
	// rate.Limiter reads time.Now() itself; testing/synctest answers that
	// completely, and the library's cancellation path is more careful than the
	// hand-rolled one — it restores only tokens that later reservations have not
	// already claimed.
	golang.org/x/time v0.15.0
)

// Dependencies of dependencies. `go mod tidy` maintains this block; nothing
// here is imported by this module's own code.
//
// klauspost/compress and andybalholm/brotli are both ahead of what parquet-go
// asks for, deliberately. Go resolves a dependency to the highest version
// anyone in the graph requires, so raising them here is enough.
//   - klauspost/compress: v1.18.7 closed GO-2026-5841 (parquet-go asks for
//     v1.17.9); v1.20.2 closes GO-2026-6865, which govulncheck found called
//     through parquet-go's gzip codec.
//   - andybalholm/brotli: v1.2.7 closes GO-2026-6888, found called through
//     parquet-go's brotli codec (parquet-go asks for v1.1.1).
// Both landed after v0.2.0 was built with the scan red; see the Releases
// section of docs/architecture.md.
//
// golang.org/x/sys used to sit here, on v0.47.0, which closes GO-2026-5024. It
// sat at v0.38.0 with that advisory open through Stage 5, because the fix
// declares `go 1.25.0` and the floor was still 1.24 — govulncheck confirmed
// nothing here called it, so the trade was to wait. Stage 6 moved the floor for
// other reasons and this came along for free. It is a direct dependency now; see
// the require block above.
require (
	github.com/andybalholm/brotli v1.2.7 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/klauspost/compress v1.20.2 // indirect
	github.com/parquet-go/bitpack v1.0.0 // indirect
	github.com/parquet-go/jsonlite v1.0.0 // indirect
	github.com/pierrec/lz4/v4 v4.1.21 // indirect
	github.com/twpayne/go-geom v1.6.1 // indirect
	google.golang.org/protobuf v1.34.2 // indirect
)
