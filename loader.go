package binancedata

// Loader is where the three phases of this library meet:
//
//	Request ──► PLAN ──────► []Chunk ──► EXECUTE ──────► []Kline ──► REDUCE ──► []Kline
//	            (pure)                   (bounded pool)              (merge,
//	            no I/O                   + singleflight               dedup, trim)
//
// Everything below this file already exists and is tested on its own: the
// planner turns a range into chunks without touching the network, the cache
// turns one archive into candles, the REST fetcher does the same for the tail,
// and internal/vision does every HTTP call. What is left — and what this file
// is — is the arrangement: probing what Binance actually published, deciding
// which chunk comes from where, running them without swamping anything, and
// joining the results back into one contiguous range.
//
// # Why the pool is flat
//
// One queue of uniform work units, one limit. The implementation this library
// replaces nested two semaphores — a month held a permit while merely *waiting*
// on the days it had been split into — which is a task occupying a slot while
// doing nothing, and deadlocks or starves as soon as the outer units outnumber
// the limit. Nothing here acquires a permit while holding one, and nothing holds
// one while waiting on anybody else: a permit is taken at a *source* boundary —
// one archive load, one REST range — and given back the moment that source
// answers. A chunk that turns out to be missing is expanded and its substitutes
// fetched one after another, each under a permit of its own and none under a
// parent's.
//
// # Two budgets, not one
//
// A permit bounds *work*: how many sources are being read at once. What it no
// longer bounds is *memory* — a finished chunk waiting for its consumer holds
// no permit, because a permit held by a result nobody has read yet is exactly
// what made a Loader call from inside a [Loader.Stream] loop hang. Memory has a
// budget of its own, the speculative allowance; see [Loader.stream].
//
// # Why substitution is rare enough for that to be fine
//
// The bucket listing is consulted before any chunk is fetched, so a month
// Binance never published is known to be missing *before* a request is spent
// discovering it — see [Loader.resolve]. What is left for the runtime ladder is
// an archive that vanished between the listing and the download, which is not a
// thing that happens.

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/algo-one/binance-data-downloader/internal/errkind"
	"github.com/algo-one/binance-data-downloader/internal/plan"
	"github.com/algo-one/binance-data-downloader/internal/vision"
)

const (
	// maxPipelinePauses is how many times one chunk may be retried after a
	// rate limit before its error is reported instead.
	//
	// By the time anything reaches here internal/vision has either made four
	// attempts with backoff, or handed the response straight back because the
	// server asked for longer than it will wait inside one request. Either way
	// the throttle is not a hiccup — it says the pipeline as a whole is going
	// too fast. Holding everybody back is the right response to that, and
	// doing it without bound is a hang: a server that answers 429 forever
	// would be waited on forever, and the caller would have no error to look
	// at.
	maxPipelinePauses = 2

	// minPipelinePause and maxPipelinePause bound what a Retry-After header
	// can talk this package into.
	//
	// The floor exists because the header is reported verbatim and can be
	// zero — Binance sending none, or an HTTP-date that a clock two seconds
	// fast reads as already elapsed. A zero pause is no pause, which would
	// have every worker re-fire immediately at a server that just said it was
	// overloaded. The ceiling exists because the value is somebody else's
	// number: a misconfigured proxy answering "retry after 24 hours" must not
	// be able to hang a backtest until tomorrow.
	//
	// These bound the pause for the bucket (archives and listings). The REST
	// endpoint has its own cooldown in internal/vision/throttle.go, which
	// shares both numbers: the floor is passed to it as its minimum, and the
	// ceiling is its [vision.MaxCooldownWait] — past which REST requests are
	// refused promptly for the server's full hint rather than paused for a
	// clamped one, because the REST endpoint is where an early retry earns a
	// ban.
	minPipelinePause = vision.DefaultMinCooldown
	maxPipelinePause = vision.MaxCooldownWait
)

// Loader fetches candles, caching everything it downloads.
//
// A Loader is safe for concurrent use and is meant to be long-lived: one per
// process, built once and shared. That is not merely convenient — the
// concurrency limit, the connection pool and the REST rate limiter are all
// per-Loader, and two Loaders each pacing themselves correctly still exceed
// Binance's per-IP quota together.
//
// The REST cooldown is per-Loader too, and that is the sharper edge. When
// Binance answers 429, 403 or 418, the Loader that heard it holds back its own
// REST requests until the server's Retry-After has passed. A second Loader in
// the same process has not heard it, and keeps sending from the same address —
// which is exactly what Binance escalates into an IP ban. Sharing one Loader
// avoids that; if you must run two, give each its own [WithRateLimit] share so
// a throttle is unlikely in the first place.
//
// The zero value is not usable; build one with [NewLoader].
type Loader struct {
	// cache is tier 1 + tier 2, and the only thing here that touches the disk.
	// Its singleflight is what stops two workers fetching the same archive.
	cache *cache

	// lister asks the S3 bucket what exists; rest fetches the tail that no
	// archive covers yet.
	lister *vision.Lister
	rest   restFetcher

	// sem is the concurrency limit, shared by every call on this Loader so
	// that FetchAll over twenty requests uses the same budget as one Fetch.
	//
	// A semaphore rather than errgroup.SetLimit, for one reason: SetLimit
	// bounds a single group, and the whole point is that the bound spans
	// calls. See [Loader.stream] for the ordering property that replaces the
	// one SetLimit would have given.
	//
	// It bounds active work only: the plan phase, Available, and each source a
	// chunk reads from. It is never held by a result waiting to be consumed.
	sem semaphore

	// spec is the speculative allowance: how many chunks every stream on this
	// Loader together may fetch *ahead* of what their consumers have asked for.
	// It is what bounds memory now that sem does not — see [Loader.stream]. It
	// is the same size as sem; each active iterator may also retain its current
	// or demanded chunk.
	spec semaphore

	// gate pauses every worker at once when the bucket says to slow down.
	// The REST endpoint's equivalent is the cooldown inside rest.api, which
	// holds back REST requests only — see [Loader.pause].
	gate gate

	// minPause and maxPause bound what a server's Retry-After can talk this
	// pipeline into waiting. See [minPipelinePause].
	minPause, maxPause time.Duration

	now      func() time.Time
	logger   *slog.Logger
	progress func(Progress)

	// progressMu serialises calls into progress, so a caller's callback need
	// not be safe for concurrent use. See [WithProgress].
	progressMu sync.Mutex
}

// NewLoader builds a Loader from the options given. See [Option] and the With*
// functions for what can be configured; the defaults are usable for everything
// except 1s data, where [WithConcurrency] wants turning down.
//
// It performs no I/O and creates no directories. A constructor that reached for
// the network would make every program that builds a Loader at startup fail to
// start when Binance is down, and one that created the cache directory would
// leave a tree behind for a program that then failed validation and fetched
// nothing.
//
// It does return an error, and that is the project's rule rather than this
// function's preference: validation that lives anywhere else is validation a
// caller can forget to run.
func NewLoader(opts ...Option) (*Loader, error) {
	cfg := defaultLoaderConfig()

	for i, opt := range opts {
		if opt == nil {
			// A nil Option is almost always a conditional that returned
			// nothing on one branch. Saying so beats a nil dereference.
			//
			// Option is an interface, so this compares the interface value
			// itself — nil only when the caller passed a literal nil or an
			// unset Option variable, which are exactly the two mistakes worth
			// naming. An interface holding a nil optionFunc would slip past
			// it, and cannot occur: optionFunc is unexported and every With*
			// function returns a live closure.
			return nil, fmt.Errorf("loader: option %d is nil: %w", i, ErrInvalidRequest)
		}

		if err := opt.apply(&cfg); err != nil {
			return nil, err
		}
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}

	// Three transports over two hosts plus the S3 endpoint, all sharing one
	// http.Client — which is the point of correctness requirement 8. A
	// Transport pools per host, so one client keeps three separate pools
	// rather than mixing them, and a nil client here means the process-wide
	// default rather than http.DefaultClient. See internal/vision/client.go.
	dl := vision.NewDownloader(cfg.downloadBaseURL, cfg.client, cfg.policy)

	c, err := newCache(cfg.cacheDir, dl)
	if err != nil {
		return nil, err
	}

	sem := newSemaphore(cfg.concurrency)

	// The cache takes a permit inside its singleflight call, not before it —
	// see the note on cache.limit for why that order is the one that keeps
	// requirement 5 and cannot deadlock. It is wired after the Loader exists
	// so it can also check the shared gate.
	l := &Loader{
		cache:  c,
		lister: vision.NewLister(cfg.listBaseURL, cfg.client, cfg.policy),
		// includePartial is left at its zero value: the candle currently
		// forming is dropped. There is no option for it, and no configuration
		// field either — one that nothing can set is an accepted-and-ignored
		// setting by another name. restapi.go keeps the field because
		// near-live use is a legitimate thing to want; the day it is wanted, a
		// public option and a line here are the whole change.
		rest: restFetcher{
			// The cooldown's floor is the loader's own pause floor, so
			// that a throttle with no usable hint means the same thing on
			// either host. Its clock is a test seam and nil in production.
			api: vision.NewAPI(cfg.apiBaseURL, cfg.client, cfg.policy, cfg.limiter, vision.Cooldown{
				MinPause: cfg.minPause,
				Now:      cfg.cooldownNow,
				After:    cfg.cooldownAfter,
			}),
			// The same logger the loader keeps, so the REST quota reading
			// appears in the same stream as the substitutions and pauses it
			// helps explain.
			logger: cfg.logger,
		},
		sem:      sem,
		spec:     newSemaphore(cfg.concurrency),
		minPause: cfg.minPause,
		maxPause: cfg.maxPause,
		now:      cfg.now,
		logger:   cfg.logger,
		progress: cfg.progress,
	}

	// Admission is checked again after the permit wait: another source may
	// have closed the bucket gate while this load was queued.
	c.limit = l.holdSource
	return l, nil
}

// holdSource checks the gate after acquiring capacity. A throttled load
// publishes its pause before releasing its permit, so queued sources see it.
func (l *Loader) holdSource(ctx context.Context) (func(), error) {
	for {
		if err := l.gate.wait(ctx); err != nil {
			return nil, err
		}
		release, err := l.sem.hold(ctx)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			release()
			return nil, err
		}
		// Check after the capacity wait. A closed gate must not occupy a
		// permit while it sleeps, or unrelated work can starve.
		l.gate.mu.Lock()
		open := time.Until(l.gate.until) <= 0
		l.gate.mu.Unlock()
		if open {
			return release, nil
		}
		release()
	}
}

// Fetch returns every candle in the requested range, in ascending order of open
// time, with no duplicates.
//
// The range is closed — both Start and End are included, so a candle is
// returned when Start <= OpenTime <= End. A full year of 2024 is Start
// 2024-01-01 and End 2024-12-31T23:59:59.999999999Z; see [Request] for why the
// nines are there and what writing 2025-01-01 instead would get you. A zero End
// means "now, as of this call".
//
// # What an error means
//
// Nothing is returned alongside one. If any part of the range has no data in
// any of the three sources, the whole call fails with an error wrapping
// [ErrNotAvailable] naming the empty span, rather than returning a shorter
// range than was asked for. Silently returning less than requested is the
// failure this library is built to avoid: a backtest cannot tell the difference
// between "the market was quiet" and "two months are missing".
//
// The one span exempt from that is the one that has not happened yet. A request
// ending now normally ends part-way through a candle that has not closed, and
// an unclosed candle is deliberately not returned — the candle currently
// forming is dropped rather than reported half-finished — so a tail with
// nothing settled in it is expected rather than missing.
//
// # How far that guarantee reaches
//
// To the chunk, which is the granularity Binance publishes at. A month, day or
// REST range that produced nothing is an error; a chunk that produced *some* of
// what its span could hold is not examined further.
//
// That line is deliberate rather than convenient. Archives are legitimately
// partial — SHIBUSDT's 2021-05 archive holds 22 rows for a 31-day month because
// the pair was listed on the 10th — so a rule that demanded a full chunk would
// reject real data, which is the same reason codec.go checks that every candle
// is inside its period but never that the period is full.
//
// In practice the case that matters is caught anyway, because an absent period
// is an absent *archive*. Asking for BTCUSDT from 2015 makes every month before
// 2017-08 a chunk of its own with nothing in it, and that is an error. What is
// not caught is a pair that began trading part-way through a month whose archive
// does exist: the range then starts at the first real candle rather than at
// Start, and no error is returned.
//
// # What an error leaves behind
//
// Possibly a warmer cache. A failing chunk cancels its siblings, but a download
// the cache has already started is not stopped: it finishes and populates the
// cache for the next run, which is the right trade for a directory that
// outlives the process. So this call can return an error while bytes are still
// being written under the cache directory, and a program that deletes that
// directory immediately after a failure is racing work it cannot see.
// Retrying, which is the ordinary response, is the case it is optimised for.
//
// # Memory
//
// The whole range is held at once, and that is intentional: the result is the
// slice returned, so it cannot be smaller than the range. A [Kline] is 312
// bytes, so five years of 1m candles is roughly 820 MB. Use [Loader.Stream] to
// consume a large range without materialising it.
//
// # Calling the Loader again
//
// Fetch is a loop over [Loader.Stream], so it may be called from inside
// another Stream's loop on the same Loader — see "Calling the Loader from the
// loop" there.
func (l *Loader) Fetch(ctx context.Context, req Request) ([]Kline, error) {
	// A capacity hint, not a promise. Ranges are routinely shorter than their
	// span — a pair listed mid-range, a market that halted — so this is the
	// same estimate the decoder uses for the same reason, capped well below
	// what a long range would need. Without it, appending five years of 1m
	// candles regrows and copies the slice about twenty times.
	out := make([]Kline, 0, l.sizeHint(req))

	for k, err := range l.Stream(ctx, req) {
		if err != nil {
			return nil, err
		}

		out = append(out, k)
	}

	return out, nil
}

// FetchAll runs several requests together and returns each one's candles.
//
// The map is keyed by the request *as given*, not as resolved, so a caller
// looks up exactly the value they passed in. That works because [Request] is
// comparable and because its Start and End are required to be UTC — see the
// note on that type for why time.Time is otherwise a trap as a map key.
//
// # One budget, not one per request
//
// Every request shares the Loader's concurrency limit, so twenty requests move
// as fast as the limit allows rather than twenty times faster than it. They
// also share the cache's deduplication: two overlapping ranges for one symbol
// download the months they have in common exactly once, which is what makes
// this a single call rather than the register-then-start API the Python
// implementation needed.
//
// # The first error stops everything
//
// A failure cancels the remaining requests and FetchAll returns a nil map with
// that error. Returning a half-filled map alongside an error would make every
// caller check two things, and the useful ones would check one.
//
// # Memory
//
// Every request's whole range is held at once, deliberately — the map is the
// result. Each request streams its chunks under the Loader's budgets while it
// is being assembled, but what has been assembled is kept until FetchAll
// returns it. See [Loader.Fetch].
func (l *Loader) FetchAll(ctx context.Context, reqs []Request) (map[Request][]Kline, error) {
	out := make(map[Request][]Kline, len(reqs))

	if len(reqs) == 0 {
		return out, nil
	}

	var mu sync.Mutex

	// No SetLimit on this group. The limit that matters is the Loader's
	// semaphore, which every request takes a permit from for its plan phase
	// and again for each source a chunk reads; limiting here as well would be
	// the nested-limit arrangement this package exists without. What this
	// costs is one goroutine per request, most of them blocked on that
	// semaphore, at a few kilobytes of stack each.
	//
	// Two requests for the same symbol and interval still list the bucket
	// twice: the index is built per call and not memoised on the Loader. That
	// is deliberate for now — an index is a snapshot of two different kinds of
	// fact, and a memoised "this month does not exist yet" is how a process
	// decides at 00:05 that today has no data and believes it until restarted.
	// Sharing it through singleflight would also inherit the foreign-
	// cancellation edge cache.klines has to retry around.
	g, gctx := errgroup.WithContext(ctx)

	for _, req := range reqs {
		g.Go(func() error {
			klines, err := l.Fetch(gctx, req)
			if err != nil {
				// The request is named because the error from below has no
				// idea which of twenty it belongs to.
				return fmt.Errorf("%s %s: %w", req.Symbol, req.Interval, err)
			}

			mu.Lock()
			defer mu.Unlock()

			out[req] = klines

			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}

	return out, nil
}

// Stream yields the requested candles one at a time, in ascending order of open
// time, without holding the whole range in memory.
//
// Ranging over it is the intended use, and `break` is honoured — the pipeline
// behind it is cancelled and every worker stops:
//
//	for k, err := range loader.Stream(ctx, req) {
//	    if err != nil {
//	        return err
//	    }
//	    ...
//	}
//
// # What it costs and what it saves
//
// Chunks are fetched concurrently and yielded in order. Memory is bounded by
// chunk count rather than by the length of the range: at most one chunk per
// active iterator — the one being yielded, or the one its loop is waiting for —
// plus a speculative allowance, shared by every stream on the Loader, for
// chunks fetched ahead of the loop. The allowance is the [WithConcurrency]
// setting, so with the default five years of 1m candles streams in
// about 126 MB for one iterator instead of 820 MB, before allocation overhead.
// Each additional active iterator can retain another current chunk.
//
// The floor is one chunk, and a chunk is a whole archive. A month of 1s candles
// decodes to roughly 810 MB whatever this function does, because the cache's
// unit is a file. Streaming bounds how many of those exist at once; it does not
// make one of them smaller.
//
// # Calling the Loader from the loop
//
// The loop body may call this Loader again — [Loader.Fetch], another Stream,
// [Loader.Available] — and the call makes progress. A chunk that is fetched and
// waiting for this loop holds none of the concurrency limit, and the chunk any
// stream's loop is waiting for is fetched on demand even when the speculative
// allowance is used up. What the body pauses is only this stream's
// read-ahead.
//
// That covers the body of the loop. A [WithProgress] callback is a different
// place: calls into it are serialised, so it must not wait on another call to
// the same Loader, which may need to report progress of its own.
//
// # Errors
//
// An error is yielded once, with the zero [Kline], and the iteration then ends.
// Unlike [Loader.Fetch] it may arrive *after* some candles have already been
// yielded — a stream cannot un-yield what the caller has already seen — so a
// consumer that needs all-or-nothing should use Fetch.
func (l *Loader) Stream(ctx context.Context, req Request) iter.Seq2[Kline, error] {
	return func(yield func(Kline, error) bool) {
		// One clock reading for the whole call. Every calendar decision below
		// — where the range ends, which candle is still forming, whether an
		// empty span should have had data in it — is made against this one
		// instant, so they cannot disagree with each other.
		now := l.now().UTC()

		resolved, chunks, err := l.resolveUnderLimit(ctx, req, now)
		if err != nil {
			yield(Kline{}, err)
			return
		}

		l.stream(ctx, resolved, chunks, now, yield)
	}
}

// resolveUnderLimit is [Loader.resolve] holding a pool permit.
//
// The plan phase does I/O — the bucket listing, two concurrent requests for
// most intervals — and it runs before any chunk is fetched, so without this it
// sits entirely outside the concurrency limit. FetchAll over N requests would
// open 2N simultaneous listings whatever WithConcurrency said, and it would do
// it at the one moment of the call when every request is at the same stage.
// That is the shape that earns a 429, and then the HTTP 418 that [Loader.pause]
// is deliberately written not to wait out.
//
// The permit is released before the chunks are fetched, so nothing here holds
// one while waiting for another — the property the flat pool exists to keep.
// One permit covers up to two listings rather than one, which is close enough:
// the bound that matters is that there is one.
func (l *Loader) resolveUnderLimit(ctx context.Context, req Request, now time.Time) (Request, []plan.Chunk, error) {
	if err := l.sem.acquire(ctx); err != nil {
		return Request{}, nil, err
	}
	defer l.sem.release()

	return l.resolve(ctx, req, now)
}

// resolve is the plan phase: validate the request, ask the bucket what exists,
// expand the range into chunks, and route each chunk to a source that is known
// to have it.
//
// It is the only phase that needs the network before any candle is fetched, and
// it is one or two requests: the S3 listing, seeking straight to the range with
// a marker so the cost is set by the range asked for rather than by how long
// the symbol has traded.
func (l *Loader) resolve(ctx context.Context, req Request, now time.Time) (Request, []plan.Chunk, error) {
	resolved, err := req.resolve(now)
	if err != nil {
		return Request{}, nil, err
	}

	// The listing is seeked from the 1st of the month the range starts in,
	// which is at or before every chunk [plan.Expand] can emit: monthly chunks
	// begin on the 1st, daily ones at a midnight inside the range. That is
	// what makes the index authoritative for every chunk below — a marker any
	// later would leave has() answering "not listed" for periods it was simply
	// never asked about, which is the failed-lookup-read-as-absent conflation
	// this package is arranged to prevent.
	since := monthStart(resolved.Start)

	index, err := fetchArchiveIndex(ctx, l.lister, resolved.Market, resolved.Symbol, resolved.Interval, since)
	if err != nil {
		return Request{}, nil, err
	}

	// endExclusive, not End: everything from here down is half-open. This is
	// the boundary between the two conventions, and it is the whole of it —
	// see [Request.endExclusive].
	chunks, err := plan.Expand(plan.Spec{
		Start:           resolved.Start,
		End:             resolved.endExclusive(),
		ArchivesThrough: index.through,
		HasDaily:        resolved.Interval.HasDailyArchives(),
		HasMonthly:      resolved.Interval.HasMonthlyArchives(),
	})
	if err != nil {
		return Request{}, nil, err
	}

	chunks = l.route(ctx, chunks, index, resolved)

	l.logger.DebugContext(ctx, "plan resolved",
		"symbol", resolved.Symbol, "interval", resolved.Interval.String(),
		"start", resolved.Start, "end", resolved.End,
		"archivesThrough", index.through, "chunks", len(chunks))

	return resolved, chunks, nil
}

// route settles every chunk against what the bucket listing actually holds.
//
// This is where [archiveIndex.has] earns its place, and it does two jobs that
// [plan.Expand] cannot, because Expand has no network to ask with.
//
// **Downgrade.** An archive the listing does not have is sent down the ladder
// before a request is spent discovering it. The real case is BTCUSDT's 1mo
// archive for March 2024, which does not exist while February and April both
// do: without this, that month costs a 404, a fan-out into thirty-one daily
// chunks that do not exist either, and sixty-two more 404s, before landing on
// the REST range it could have started at.
//
// **Upgrade.** A run of daily chunks is replaced by the month covering it when
// that month exists and enough of it is wanted — the threshold [plan.Chunk]
// documents. This runs *first*, and it has to: consolidating onto a month that
// turns out to be absent is strictly worse than never consolidating, because
// the downgrade then fans the whole month out rather than the days that were
// asked for. Doing both here, in that order, is what makes the trade-off sound;
// deciding it in the planner meant deciding it against Spec.ArchivesThrough,
// which answers a different question. See [plan.Consolidate].
//
// The recursion in [Loader.routeOne] is bounded by the ladder itself — monthly
// to daily to REST, and [plan.Substitute] refuses to go below REST — so it is
// at most two levels deep however carelessly it is called.
func (l *Loader) route(ctx context.Context, chunks []plan.Chunk, index archiveIndex, req Request) []plan.Chunk {
	// Upgrade before downgrading, so that nothing is consolidated onto a month
	// the next step would immediately have to take apart again.
	chunks = plan.Consolidate(chunks, func(t time.Time) bool { return index.has(aggMonthly, t) })

	out := make([]plan.Chunk, 0, len(chunks))

	for _, c := range chunks {
		out = l.routeOne(ctx, out, c, index, req)
	}

	return coalesceREST(out)
}

func (l *Loader) routeOne(
	ctx context.Context, dst []plan.Chunk, c plan.Chunk, index archiveIndex, req Request,
) []plan.Chunk {
	agg, isArchive := aggregationFor(c.Kind)
	if !isArchive || index.has(agg, c.Start) {
		return append(dst, c)
	}

	subs, err := plan.Substitute(c, req.Interval.HasDailyArchives())
	if err != nil {
		// Nothing left to try. Keep the chunk as planned rather than dropping
		// it: the execute phase reports an empty span as an error, and a chunk
		// silently removed here would become a range that came back short with
		// nothing to explain it.
		return append(dst, c)
	}

	l.logger.DebugContext(ctx, "archive not published, substituting",
		"symbol", req.Symbol, "interval", req.Interval.String(),
		"chunk", c.String(), "substitutes", len(subs))

	for _, s := range subs {
		dst = l.routeOne(ctx, dst, s, index, req)
	}

	return dst
}

// coalesceREST joins adjacent REST chunks into one.
//
// Substitution produces runs of them: a month that was never published expands
// into thirty-one days that were never published either, each of which falls
// through to its own REST range. Fetching those separately is thirty-one
// paginated calls against the one endpoint in this library with a quota, to
// discover thirty-one times over that Binance has nothing there. Joined, it is
// one call.
//
// Adjacent means End equals Start exactly, which is a property half-open ranges
// give for free — see [Request] on why the ranges are half-open in the first
// place. Nothing else about a REST chunk constrains its bounds, so joining two
// is exact rather than approximate.
func coalesceREST(chunks []plan.Chunk) []plan.Chunk {
	out := make([]plan.Chunk, 0, len(chunks))

	for _, c := range chunks {
		last := len(out) - 1

		if last >= 0 &&
			c.Kind == plan.KindRESTRange &&
			out[last].Kind == plan.KindRESTRange &&
			out[last].End.Equal(c.Start) {
			out[last].End = c.End

			continue
		}

		out = append(out, c)
	}

	return out
}

// aggregationFor maps a planner chunk kind onto the bucket granularity that
// serves it, and reports false for a kind that no archive covers.
func aggregationFor(k plan.Kind) (aggregation, bool) {
	switch k {
	case plan.KindMonthlyArchive:
		return aggMonthly, true
	case plan.KindDailyArchive:
		return aggDaily, true
	case plan.KindRESTRange:
		return 0, false
	default:
		return 0, false
	}
}

// sourceFor maps a planner chunk kind onto the public [Source] reported through
// [Progress]. The zero Source is returned for an unset kind, which no plan
// contains.
func sourceFor(k plan.Kind) Source {
	switch k {
	case plan.KindMonthlyArchive:
		return SourceMonthlyArchive
	case plan.KindDailyArchive:
		return SourceDailyArchive
	case plan.KindRESTRange:
		return SourceRESTAPI
	default:
		return 0
	}
}

// stream is the execute and reduce phases.
//
// It is [Loader.streamWith] with the real chunk fetcher, [Loader.work]. The
// split exists so that the scheduler — which is where every interesting
// property of this phase lives — can be driven in a test with a fake fetcher
// inside a testing/synctest bubble, where a deadlock is a reported failure
// rather than a hung test.
func (l *Loader) stream(
	ctx context.Context, req Request, chunks []plan.Chunk, now time.Time, yield func(Kline, error) bool,
) {
	l.streamWith(ctx, req, chunks, now, l.work, yield)
}

// chunkFetcher is the shape of [Loader.work]: fetch one planned chunk.
//
// Naming a function type is the Go way to say "anything with this signature".
// A method value such as l.work satisfies it with no adapter, and so does a
// closure written in a test.
type chunkFetcher func(ctx context.Context, req Request, c plan.Chunk, now time.Time) ([]Kline, error)

// sourceAdmission belongs to one chunk, including its fallback sources. Closing
// ready once tells the producer that this chunk reached actual source capacity.
type sourceAdmission struct {
	once  sync.Once
	ready chan struct{}
}
type sourceAdmissionKey struct{}

func signalSourceAdmission(ctx context.Context) {
	if a, ok := ctx.Value(sourceAdmissionKey{}).(*sourceAdmission); ok {
		a.once.Do(func() { close(a.ready) })
	}
}

// fetched is one chunk's candles on their way from a worker to the loop.
//
// speculative records whether the chunk was fetched ahead of demand, in which
// case it carries one slot of the Loader's speculative allowance with it, and
// whoever takes the value from the channel is the one who must give the slot
// back. Ownership travelling *with the value* is what makes "released exactly
// once" checkable by reading: there is one value, so there is one owner.
type fetched struct {
	klines      []Kline
	speculative bool
}

// streamWith runs chunks through fetch and yields their candles in order.
//
// # Who holds what
//
// Three kinds of chunk exist while a stream runs, and the design is which
// budget each one draws on.
//
//   - A chunk being *worked* — a source being read — holds a permit from
//     l.sem for exactly as long as the source takes. The permit is taken
//     inside [Loader.source] and the cache, never here, and a worker that has
//     finished holds none.
//   - A chunk fetched *ahead* of the loop holds a slot of l.spec, the
//     speculative allowance shared by every stream on the Loader. The producer
//     takes the slot before the work starts; the slot then travels with the
//     result, and is given back exactly once — by the loop when it takes the
//     result, by the worker if the work fails, or by the shutdown below if the
//     result is thrown away.
//   - The chunk the loop is *waiting for* — its demand — needs no slot.
//
// The third rule is what lets the loop body call the Loader again. By the time
// a body runs, every slot of the allowance may be held by finished results its
// own loop has not reached yet. If the inner call's first chunk needed a slot,
// it would wait for a loop that is waiting for it. Demand needs only a permit,
// and a permit is only ever held by work that finishes on its own.
//
// So the memory bound is: per active iterator, the one chunk its loop holds or
// waits for; across the Loader, the speculative allowance on top.
//
// # The producer
//
// One goroutine walks the chunks in order and, for each, waits for whichever
// comes first: a speculative slot, or the loop demanding that very chunk. It
// is the only goroutine that decides, so each chunk is scheduled exactly once
// however the two race — and when both are ready, demand wins; see
// [Loader.claim]. Walking in order is also what keeps the schedule
// chronological: chunk i is always launched before chunk i+1.
//
// Each worker sends into a channel with room for exactly one value, and only
// one value is ever sent on it, so the send cannot block. A finished worker
// therefore exits at once, holding nothing — which is the other half of the
// fix. The old shape was an unbuffered channel per chunk with the worker
// holding its permit until the loop took the candles, and that is precisely the
// permit a nested call starved on.
//
// # Reduce
//
// Merging is not a separate pass. Chunks are already sorted and arrive in
// order, so trimming to the requested range and dropping anything that does not
// strictly follow what was yielded last is enough — and doing it here means a
// duplicate is dropped before it is ever yielded rather than after the whole
// range has been assembled. Duplicates are real: substitution can overlap a
// chunk boundary, and archives overshoot the range they were fetched for.
func (l *Loader) streamWith(
	ctx context.Context, req Request, chunks []plan.Chunk, now time.Time,
	fetch chunkFetcher, yield func(Kline, error) bool,
) {
	// A cancel of our own, so that a consumer breaking out of the loop stops
	// the producer and the workers rather than leaving them to run for a loop
	// that has gone.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	g, gctx := errgroup.WithContext(ctx)

	// out carries each chunk's result; demand is closed by the loop the moment
	// it starts waiting for that chunk. Closing a channel is how Go broadcasts
	// "this has happened" to any number of receivers, now or later: a receive
	// from a closed channel never blocks.
	out := make([]chan fetched, len(chunks))
	demand := make([]chan struct{}, len(chunks))
	received := make([]chan struct{}, len(chunks))

	for i := range chunks {
		out[i] = make(chan fetched, 1)
		demand[i] = make(chan struct{})
		received[i] = make(chan struct{})
	}

	// The loop wants the first chunk before anything else can happen, so it
	// is demanded before the producer exists. Otherwise the producer could
	// reach it first and charge it to the speculative allowance, which would
	// make a cold stream's first chunk wait for a slot it has no need of.
	if len(chunks) > 0 {
		close(demand[0])
	}

	var done atomic.Int64

	producerDone := make(chan struct{})

	go func() {
		defer close(producerDone)

		for i, c := range chunks {
			// Keep the dispatch window in plan order. A later source cannot
			// displace an earlier one until the consumer has taken the result
			// at the beginning of the window. No work permit is held here.
			if i >= cap(l.sem) {
				select {
				case <-received[i-cap(l.sem)]:
				case <-gctx.Done():
					return
				}
			}

			speculative, err := l.claim(gctx, demand[i])
			if err != nil {
				return
			}

			admission := &sourceAdmission{ready: make(chan struct{})}
			workerCtx := context.WithValue(gctx, sourceAdmissionKey{}, admission)
			g.Go(func() error {
				klines, err := fetch(workerCtx, req, c, now)

				l.report(Progress{
					Request: req, Source: sourceFor(c.Kind),
					Start: c.Start, End: c.End,
					Klines: len(klines),
					Total:  len(chunks), Done: int(done.Add(1)),
					Err: err,
				})

				if err != nil {
					// No result will carry the slot, so the worker gives
					// it back itself.
					if speculative {
						l.spec.release()
					}

					return err
				}

				// Never blocks: capacity one, one send. See above.
				out[i] <- fetched{klines: klines, speculative: speculative}

				return nil
			})

			// Do not let a later worker race this one to the work permit.
			// Cancellation also covers a worker failing before admission.
			select {
			case <-admission.ready:
			case <-gctx.Done():
				return
			}
		}
	}()

	// Everything started above is wound down here, on every path out of this
	// function including a consumer that stopped early. Wait is safe to call
	// after the deferred cancel has already ended the group.
	//
	// The order matters. The producer is joined first, so no new worker can
	// start; then every worker, so no new result can arrive; and only then
	// are the results nobody took drained and their slots given back. Draining
	// any earlier could miss a result sent a moment later and leak its slot
	// for the life of the Loader.
	defer func() {
		cancel()
		<-producerDone
		_ = g.Wait()

		for i := range out {
			// A select with a default case is a non-blocking receive: it takes
			// a value if one is there and moves on if not.
			select {
			case r := <-out[i]:
				if r.speculative {
					l.spec.release()
				}
			default:
			}
		}
	}()

	// last is the open time most recently yielded, and the whole of the merge
	// step. haveLast rather than last.IsZero(): the zero time is a legal
	// instant, and a rule that treats it as "nothing yet" is a rule with a
	// value it silently mishandles.
	var (
		last     time.Time
		haveLast bool
	)

consume:
	for i := range chunks {
		// From here on this chunk is demanded: whatever the producer is
		// waiting on, it may now launch the chunk without a speculative slot.
		// The first was demanded before the producer started.
		if i > 0 {
			close(demand[i])
		}

		var r fetched

		// Prefer an earlier completed result to a later worker's error. Both
		// channels can be ready together; a single select chooses randomly.
		select {
		case r = <-out[i]:
		default:
			select {
			case r = <-out[i]:
			case <-gctx.Done():
				// Check once more: the result may have arrived between the
				// first check and cancellation by a later worker.
				select {
				case r = <-out[i]:
				default:
					break consume
				}
			}
		}

		// Taken, so it stops counting against the allowance: from here it is
		// this iterator's current chunk, the one per stream the bound allows
		// for.
		if r.speculative {
			l.spec.release()
		}

		// Acknowledge before calling user code so prefetch can proceed while
		// the loop body runs, without holding an active-work permit.
		close(received[i])

		for _, k := range r.klines {
			// A ready buffered result must not outlive the caller's cancellation.
			if ctx.Err() != nil {
				break consume
			}
			// The closed range spelt out directly: before Start or after End is
			// outside it. Written this way rather than against endExclusive
			// because this is the one place in the pipeline whose subject is the
			// caller's own range rather than a chunk of it, so the caller's own
			// convention is the one that belongs here.
			if k.OpenTime.Before(req.Start) || k.OpenTime.After(req.End) {
				continue // an archive overshooting the range it was fetched for
			}

			if haveLast && !k.OpenTime.After(last) {
				continue // an overlap between two chunks
			}

			last, haveLast = k.OpenTime, true

			if !yield(k, nil) {
				return
			}
		}
	}

	<-producerDone

	// g.Wait alone is not enough to decide whether this run succeeded.
	//
	// errgroup only ever records an error a function passed to g.Go returned,
	// and a cancellation of the *caller's* context sets none by itself. The
	// window where that matters is narrow and real: the producer blocked in
	// claim with no worker running, every worker launched so far already
	// finished and returned nil. Cancel then, and Wait reports nil while the
	// consumer has stopped part-way through the range — a short result with
	// nothing to explain it, which is the one failure this package's whole
	// error contract exists to prevent.
	//
	// ctx here is this function's own derived context; the deferred cancel
	// above has not run yet, so a non-nil error on it means the caller went
	// away rather than that we are shutting down.
	err := g.Wait()
	if err == nil {
		err = ctx.Err()
	}

	if err != nil {
		yield(Kline{}, err)
	}
}

// claim decides how the next chunk may start: on demand, or on a slot of the
// speculative allowance. It reports which, and fails only when ctx has ended.
//
// Demand has priority, for the chunk the loop is waiting for must never wait
// for a slot. A select statement with several ready cases picks one at random
// — Go does that on purpose, so no case can starve another — which means a
// single select over both would sometimes hand a demanded chunk a slot it then
// holds for nothing. So demand is checked on its own first, and checked again
// after a slot is won: a slot that tied with demand is given straight back.
//
// Either way exactly one of the two is claimed, because only the producer
// calls this and it calls it once per chunk.
func (l *Loader) claim(ctx context.Context, demanded <-chan struct{}) (speculative bool, err error) {
	select {
	case <-demanded:
		return false, ctx.Err()
	default:
	}

	select {
	case <-demanded:
		return false, ctx.Err()
	case <-ctx.Done():
		return false, ctx.Err()
	case l.spec <- struct{}{}:
		// A send on the semaphore's channel is an acquire, spelt out here
		// rather than through acquire because it is one case of three.
	}

	select {
	case <-demanded:
		l.spec.release()

		return false, ctx.Err()
	default:
	}

	if err := ctx.Err(); err != nil {
		l.spec.release()

		return false, err
	}

	return true, nil
}

// work fetches one planned chunk, holding the pipeline back if Binance says
// everyone is going too fast.
//
// For the bucket the pause is this layer's business and nowhere else's.
// internal/vision has already retried the request four times with backoff by
// the time an error reaches here, and a 429 that outlived that is not a
// statement about one request — it says the pool is too wide or the range too
// large, and only the layer holding the pool can act on it.
//
// For the REST endpoint the holding back is already done: internal/vision
// published a cooldown the moment the throttle arrived, and every REST request
// on this Loader waits for it or is refused by it. What is left here is whether
// to try the chunk again — see [Loader.pause].
//
// A ban is the exception on both: HTTP 418 means the address is barred for
// anything from two minutes to three days, so waiting is not a strategy and
// retrying earns the next, longer one.
//
// work itself holds no permit. Waiting at the gate therefore occupies none of
// the concurrency limit. Sources take permits further down and recheck the
// gate after acquiring one, in case a pause began while they were queued.
func (l *Loader) work(ctx context.Context, req Request, c plan.Chunk, now time.Time) ([]Kline, error) {
	for pauses := 0; ; pauses++ {
		if err := l.gate.wait(ctx); err != nil {
			return nil, err
		}

		klines, err := l.ladder(ctx, req, c, now, pauses < maxPipelinePauses)
		if err == nil {
			if err := checkGap(klines, req, c, now); err != nil {
				return nil, err
			}

			return klines, nil
		}

		if pauses >= maxPipelinePauses || !l.pause(ctx, err) {
			return nil, err
		}
	}
}

// ladder fetches a chunk, falling back down monthly → daily → REST if the
// source it names turns out not to exist.
//
// In practice this never runs past its first line. [Loader.route] has already
// asked the bucket listing what exists and rerouted anything it does not have,
// so reaching here with an [ErrNotAvailable] means an archive that was listed
// and then 404'd — a race with Binance publishing, or a mirror out of step.
// It exists because "never" is a claim about somebody else's server.
//
// The fallbacks run sequentially, and the ladder holds no permit of its own
// while they do. Each rung's [Loader.source] takes a permit for that one read
// and gives it back before the next rung asks for one, so nothing here ever
// holds a permit while waiting for another — a parent permit held across its
// substitutes would be the nested-semaphore deadlock in a new costume.
func (l *Loader) ladder(ctx context.Context, req Request, c plan.Chunk, now time.Time, retry bool) ([]Kline, error) {
	klines, err := l.source(ctx, req, c, now, retry)
	if err == nil || errkind.IsContextInterruption(err) || errors.Is(err, errkind.ErrForeignCacheCancellation) || !errors.Is(err, ErrNotAvailable) {
		return klines, err
	}

	subs, subErr := plan.Substitute(c, req.Interval.HasDailyArchives())
	if subErr != nil {
		return nil, err // bottom of the ladder: report what actually failed
	}

	l.logger.DebugContext(ctx, "listed archive was missing when fetched, falling back",
		"symbol", req.Symbol, "interval", req.Interval.String(),
		"chunk", c.String(), "substitutes", len(subs), "err", err)

	var out []Kline

	for _, s := range subs {
		part, err := l.ladder(ctx, req, s, now, retry)
		if err != nil {
			return nil, err
		}

		out = append(out, part...)
	}

	return out, nil
}

// source fetches exactly what the chunk names, with no fallback, under one
// permit of the Loader's concurrency limit.
//
// Where the permit is taken differs between the two kinds, and the archive
// case is the subtle one. Taking it here, before cache.klines, would park a
// caller on the limit *before* it had registered its key with the cache's
// singleflight — so a second caller for the same archive could not join the
// first one's download while the pool was full, and a joiner would hold a
// permit for work somebody else was doing. The cache instead registers or joins
// first and takes the permit inside the one shared load, for exactly that
// load's lifetime; see cache.limit. A caller who joins holds nothing, and one
// who walks away cannot give back a permit that was never its own.
//
// A REST range has no singleflight in front of it, so its permit is taken
// here. It is held across the whole paginated read, including any wait the
// REST cooldown imposes on its way in — see docs/architecture.md on why that
// wait is bounded.
func (l *Loader) source(ctx context.Context, req Request, c plan.Chunk, now time.Time, retry bool) ([]Kline, error) {
	if agg, isArchive := aggregationFor(c.Kind); isArchive {
		return l.cache.klinesWithCompletion(ctx, l, retry,
			archiveRef{
				Market:   req.Market,
				Symbol:   req.Symbol,
				Interval: req.Interval,
				Agg:      agg,
				Period:   c.Start,
			},
			decodeSpec{Interval: req.Interval, Start: c.Start, End: c.End})
	}

	if c.Kind == plan.KindRESTRange {
		release, err := l.holdSource(ctx)
		if err != nil {
			return nil, err
		}
		defer release()
		signalSourceAdmission(ctx)

		return l.rest.klines(ctx,
			restRef{
				Market:   req.Market,
				Symbol:   req.Symbol,
				Interval: req.Interval,
				Start:    c.Start,
				End:      c.End,
			}, now)
	}

	return nil, fmt.Errorf("chunk %s: unknown kind: %w", c, ErrInvalidRequest)
}

// completeSource publishes an eligible participant's bucket pause before the
// shared load releases its permit. It does not log while registration is locked;
// the participant reports the pause after receiving the result.
func (l *Loader) completeSource(err error, retry bool) error {
	if errkind.IsContextInterruption(err) || errors.Is(err, errkind.ErrForeignCacheCancellation) || !retry || !errors.Is(err, ErrRateLimited) || errors.Is(err, ErrIPBanned) {
		return err
	}
	var rl *vision.RateLimitError
	var after time.Duration
	if errors.As(err, &rl) {
		if rl.Cooldown {
			return err // REST cooldown is handled by the REST admission gate.
		}
		after = rl.RetryAfter
	}
	l.gate.pause(min(max(after, l.minPause), l.maxPause))
	return &publishedPauseError{err}
}

// publishedPauseError preserves the original error while preventing its leader from
// extending the same pause again after releasing the source permit.
type publishedPauseError struct{ error }

func (e *publishedPauseError) Unwrap() error { return e.error }

// pause decides whether err is worth slowing the whole pipeline for, and does
// it. It reports whether the chunk should be tried again.
func (l *Loader) pause(ctx context.Context, err error) bool {
	if errkind.IsContextInterruption(err) || errors.Is(err, errkind.ErrForeignCacheCancellation) {
		return false
	}
	var published *publishedPauseError
	if errors.As(err, &published) {
		l.logger.WarnContext(ctx, "rate limited, pausing the pipeline", "err", err)
		return true
	}
	if !errors.Is(err, ErrRateLimited) || errors.Is(err, ErrIPBanned) {
		return false
	}

	// The server's own number, when it gave one. errors.As walks the chain, so
	// this reaches the internal type through the two %w verbs that translated
	// it — without the caller of this library ever needing to know the type
	// exists.
	var rl *vision.RateLimitError

	var after time.Duration
	if errors.As(err, &rl) {
		after = rl.RetryAfter

		// A REST throttle. Its cooldown is already published, for the
		// server's full number, and it governs REST requests only — so this
		// gate, which would also stop archive downloads that are not part of
		// the quota at all, stays open.
		//
		// What remains is whether retrying the chunk can help. When the
		// cooldown is one that refuses — a hint past MaxCooldownWait, or one
		// too large to represent — a retry would be refused at once, so the
		// error is reported now instead. That is the prompt failure the owner
		// chose for long hints: the caller hears about a ten-minute cooldown
		// immediately, rather than after a pipeline that looked hung.
		if rl.Cooldown {
			if rl.FailFast {
				return false
			}

			l.logger.WarnContext(ctx, "rate limited; REST requests are held for the server's cooldown",
				"retry_after", after, "err", err)

			return true
		}
	}

	after = min(max(after, l.minPause), l.maxPause)

	l.gate.pause(after)
	l.logger.WarnContext(ctx, "rate limited, pausing the pipeline", "pause", after, "err", err)

	return true
}

// report delivers one progress event, one at a time.
func (l *Loader) report(p Progress) {
	if l.progress == nil {
		return
	}

	l.progressMu.Lock()
	defer l.progressMu.Unlock()

	l.progress(p)
}

// sizeHint estimates how many candles a request will produce, for use as a
// slice capacity and nothing else.
//
// It validates first so that a request which is about to be rejected does not
// buy a 20 MB slice on its way to an error — estimateRows caps its answer, but
// the cap is still 65,536 candles.
func (l *Loader) sizeHint(req Request) int {
	if req.Validate() != nil {
		return 0
	}

	// The request has not been resolved yet — this runs before Fetch commits to
	// any work — so the zero End is filled in here rather than by resolve.
	//
	// Then the *resolved copy* is what endExclusive is asked for, rather than
	// this function adding a nanosecond of its own. There is one place in this
	// library that knows how wide the step between the two range conventions is,
	// and a second one here would be a second thing to remember to change.
	// Value receivers make the copy free of consequence: assigning to req cannot
	// be seen by the caller.
	if req.End.IsZero() {
		req.End = l.now().UTC()
	}

	if req.End.Before(req.Start) {
		return 0
	}

	spec := decodeSpec{Interval: req.Interval, Start: req.Start, End: req.endExclusive()}

	return spec.estimateRows()
}

// minTime and maxTime are the time.Time spellings of the min and max builtins,
// which are constrained to ordered types and so do not accept a struct.
func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}

	return b
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}

	return b
}

// checkGap decides whether a chunk that came back short is a hole in Binance's
// data, and says so.
//
// # The question is asked about the intersection, not the chunk
//
// A chunk routinely covers more than the request: an archive is a whole month
// or a whole day, and [plan.Consolidate] deliberately widens a plan further.
// Judging emptiness on the chunk's own extent gets both directions wrong.
//
// Too lenient: a delisted pair whose final monthly archive holds the first ten
// days of the month is *not* empty, so a request for the second half of that
// month passes the check, has every candle trimmed away by the reduce step, and
// returns an empty slice with a nil error. That is exactly the silent short
// range the error contract exists to prevent, and widening plans made it the
// normal shape rather than an exotic one.
//
// Too strict: a monthly chunk substituted into days produces daily chunks that
// lie entirely *before* the request, which have no data because the pair had not
// listed yet — and failing the call for them fails a request whose own range is
// completely available. The same arithmetic also produced a message naming a
// span whose end preceded its start.
//
// So the intersection is computed first. An empty one means the chunk cannot
// contribute to this request at all, and nothing about it is worth reporting.
func checkGap(klines []Kline, req Request, c plan.Chunk, now time.Time) error {
	// Both operands of the min must be exclusive ends or the intersection is
	// one nanosecond short at the tail, which would let a missing final candle
	// pass as "outside the request".
	from, to := maxTime(c.Start, req.Start), minTime(c.End, req.endExclusive())
	if !from.Before(to) {
		return nil // the chunk lies outside the request entirely
	}

	for _, k := range klines {
		// Sorted ascending, so the first candle inside the intersection ends
		// the question. Consolidation can put a great many candles in front of
		// it, which is why this stops rather than counting.
		if !k.OpenTime.Before(from) && k.OpenTime.Before(to) {
			return nil
		}
	}

	if !expectsCandles(from, to, req.Interval, now) {
		return nil
	}

	// RFC3339Nano rather than RFC3339, and the reason is a message this once
	// got wrong. The intersection is half-open and its end can now sit one
	// nanosecond past a whole instant — a caller whose End is 2025-01-02T00:00
	// is asking for the single candle that opens there, so the span checked is
	// [2025-01-02T00:00:00Z, 2025-01-02T00:00:00.000000001Z). Formatted with
	// RFC3339 both bounds print identically and the message reads as an empty
	// range that somehow failed. RFC3339Nano omits trailing zeros, so every
	// span that lands on a whole second still prints exactly as before.
	return fmt.Errorf(
		"%s %s [%s,%s): no candles from any source: %w",
		req.Symbol, req.Interval,
		from.Format(time.RFC3339Nano), to.Format(time.RFC3339Nano),
		ErrNotAvailable)
}

// expectsCandles reports whether a span that produced nothing is a hole in
// Binance's data rather than one that simply has not finished happening.
//
// The distinction is the whole of [Loader.Fetch]'s error contract. An empty
// month in 2024 means data is missing and the caller must be told; an empty
// half-hour at the end of a range means the current candle has not closed yet,
// which is the ordinary state of every request that ends at "now" and must not
// be an error.
//
// So the question asked is precise: could a candle have both opened and closed
// inside [start, end) by now? [alignUp] finds the first open time on the grid at
// or after start, and it counts only if it falls inside the span and its
// interval has already elapsed. Anything else legitimately holds nothing.
//
// Note what is *not* checked: whether the span is full. Archives are routinely
// partial — SHIBUSDT's 2021-05 daily archive holds 22 rows for a 31-day month,
// because the pair was listed on the 10th — and a completeness test here would
// reject real data. The one-directional rule is the same one codec.go applies
// to rows.
func expectsCandles(start, end time.Time, iv Interval, now time.Time) bool {
	open, ok := alignUp(start, iv)
	if !ok {
		return false
	}

	if !open.Before(end) {
		return false // no candle opens inside this span at all
	}

	return !intervalEnd(open, iv).After(now)
}

// monthStart returns midnight UTC on the 1st of t's month.
//
// internal/plan has one of these too, and duplicating four lines is the price
// of that package importing nothing but errors, fmt and time. See its package
// comment for what that buys.
func monthStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// semaphore is a counting semaphore built from a buffered channel, which is the
// idiomatic Go spelling: a send takes a permit, a receive returns one, and the
// channel's capacity is the limit. It needs no mutex and no condition variable
// because a channel already is both.
//
// It is a named type over a channel rather than a struct so that the zero value
// is unusable — a nil channel blocks forever on send — which is what makes
// forgetting [newSemaphore] a hang at the first acquire rather than an
// unlimited pool that looks like it works.
type semaphore chan struct{}

func newSemaphore(n int) semaphore {
	return make(semaphore, n)
}

// acquire takes a permit, or returns the context's error if the wait is
// cancelled first.
func (s semaphore) acquire(ctx context.Context) error {
	select {
	case s <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// release returns a permit. It must be called exactly once per successful
// acquire; a deferred call right after the acquire is how that is kept true
// along every path out, including a panic.
func (s semaphore) release() {
	<-s
}

// hold is acquire that hands back its own release, for a caller that is given
// the semaphore as a function rather than as a value — the cache, which is told
// how to take a permit without being told what a Loader is.
//
// s.release is a method value: the method bound to this particular s, usable
// as an ordinary func(). The caller defers it, and calling it exactly once is
// then the same promise acquire and release already make.
func (s semaphore) hold(ctx context.Context) (func(), error) {
	if err := s.acquire(ctx); err != nil {
		return nil, err
	}

	return s.release, nil
}

// gate holds every worker back until an instant, and is how one chunk's rate
// limit from the bucket becomes the whole pipeline's problem.
//
// The REST endpoint does not use it. Its throttles publish a cooldown inside
// internal/vision that holds back REST requests only — archive downloads are
// not part of the REST quota and have no reason to stop — and that cooldown is
// published the moment the response arrives rather than when a chunk gives
// up. See internal/vision/throttle.go.
//
// The alternative — each worker backing off on its own — is what earns an IP
// ban: forty workers that each ride out a 429 privately are still forty workers
// hitting a quota that is counted per address, and the endpoint escalates a
// client that keeps ignoring it into an HTTP 418. One shared deadline means one
// pause.
//
// The zero value is an open gate.
type gate struct {
	mu    sync.Mutex
	until time.Time
}

// pause closes the gate for d, or leaves it as it is if it is already closed
// for longer. Never shortening an existing pause is what stops two workers
// hitting the same 429 from talking each other down to the smaller of the two
// delays.
//
// # Which clock this uses, and why it is not the injected one
//
// time.Now, deliberately, where every calendar decision in this file goes
// through the Loader's injected clock. The project's rule draws the line there:
// time is injected into *logic* so that a rule about the 1st of the month can
// be tested without waiting for one, and *timing* — delays, backoff, pacing —
// is tested inside a testing/synctest bubble, which gives the whole time
// package a fake clock and costs no real time. A pause is timing. Reading the
// injected clock here would also be wrong rather than merely unconventional: a
// test that freezes it to a fixed instant would produce a deadline that never
// arrives.
func (g *gate) pause(d time.Duration) {
	until := time.Now().Add(d)

	g.mu.Lock()
	defer g.mu.Unlock()

	if until.After(g.until) {
		g.until = until
	}
}

// wait blocks until the gate is open, or the context ends.
//
// The loop re-reads the deadline after every sleep rather than sleeping once:
// another worker may have extended the pause while this one was waiting, and a
// single sleep would let it through early — precisely into the server that is
// already refusing everybody.
func (g *gate) wait(ctx context.Context) error {
	for {
		g.mu.Lock()
		until := g.until
		g.mu.Unlock()

		d := time.Until(until)
		if d <= 0 {
			// Checked even when there is nothing to wait for, so that a
			// cancelled context cannot buy one more chunk's worth of work.
			return ctx.Err()
		}

		t := time.NewTimer(d)

		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		}
	}
}

// VerifyCache re-hashes every archive in this Loader's cache against the
// .CHECKSUM sidecar Binance published with it, yielding one [CacheEntry] per
// archive:
//
//	for entry, err := range loader.VerifyCache(ctx) {
//	    if err != nil {
//	        return err // the cache directory could not be walked
//	    }
//	    if entry.Err != nil {
//	        fmt.Println(entry.Path, entry.Err)
//	    }
//	}
//
// It is the on-demand half of the library's integrity guarantee. Archives are
// verified once, when they are downloaded, and never again: re-hashing a 93 MB
// file on every read would cost more than the CSV parse the second cache tier
// exists to avoid. That leaves one gap — a file that was correct when written
// and was damaged afterwards — and this is how it is closed, whenever a caller
// decides to spend the I/O.
//
// # Two error channels, two meanings
//
// The yielded error ends the iteration: the cache directory could not be
// walked, an entry's lock could not be taken, or ctx was cancelled. A bad
// *archive* is not that and does not stop
// anything, because reporting every bad file is the whole job — it arrives in
// [CacheEntry.Err] with a nil error beside it. This is the same split
// [Loader.Stream] uses, and the loop above is the shape both want.
//
// Nothing is deleted, downloaded or repaired here. What to do about a mismatch
// is the caller's decision, and the cache heals itself either way: an archive
// that is removed is downloaded again on the next request for it, and one that
// a later rebuild finds no longer decodes and no longer matches its sidecar is
// replaced from a verified download then (see docs/caching.md).
//
// # Sharing the cache
//
// Each archive is read under its entry's shared lock, so it is never hashed
// while another Loader or process of this version is replacing it, and the lock
// is released before the entry is yielded. A verdict can therefore be out of
// date by the time the loop body sees it — the cache may be shared — and a
// caller deleting on it should take the entry's lock and verify again first,
// which is what `bmd verify -rm` does. A cancelled hash ends the iteration with
// ctx's error; it is never reported as a [CacheEntry.Err].
//
// A cache directory that does not exist yet yields nothing and no error, since
// that is indistinguishable from a cache with no files in it.
func (l *Loader) VerifyCache(ctx context.Context) iter.Seq2[CacheEntry, error] {
	return l.cache.verify(ctx)
}

// CacheUsage measures what this Loader's cache directory holds: bytes and file
// counts for each tier, and how much of tier 1 a prune would reclaim.
//
//	usage, err := loader.CacheUsage(ctx)
//	if err != nil {
//	    return err
//	}
//	fmt.Printf("%d bytes, %d reclaimable\n", usage.Total(), usage.Prunable)
//
// # What it costs
//
// One pass over the cache directory, plus one open and one seek per archive to
// read the footer of the parquet beside it — which is what decides
// [CacheUsage.Prunable]. Nothing is hashed, nothing is decoded and nothing is
// downloaded, so this is orders of magnitude cheaper than [Loader.VerifyCache],
// which reads every archive end to end.
//
// The empty lock files in the cache root's .bmd-locks directory, which
// coordinate Loaders and processes sharing the cache, are not counted in any
// total or file count. Each entry is measured under its own shared lock, so an
// entry changing while it is measured is counted wholly before or wholly after
// the change; see [CacheUsage]. If ctx ends — including while waiting for an
// entry another Loader is writing — the error is returned with no totals.
//
// A cache directory that does not exist yet measures zero, with no error: that
// is indistinguishable from a cache nothing has been written to.
func (l *Loader) CacheUsage(ctx context.Context) (CacheUsage, error) {
	return l.cache.usage(ctx)
}

// PruneArchives deletes cached archives that the parquet tier no longer needs,
// yielding one [PruneResult] per archive considered:
//
//	for result, err := range loader.PruneArchives(ctx, binancedata.PruneOptions{}) {
//	    if err != nil {
//	        return err // the cache directory could not be walked
//	    }
//	    if result.Removed {
//	        freed += result.Size
//	    }
//	}
//
// Pass [PruneOptions] with DryRun set to reach every verdict and delete nothing.
//
// # What is safe to delete, and why
//
// Reads are served from the parquet tier: a hit reads the .CHECKSUM sidecar and
// the parquet's footer, and opens the archive neither to decode nor to re-hash
// it. An archive is therefore deletable exactly when the parquet beside it would
// be accepted by that read — same source hash, same [CodecVersion], same schema
// — and this checks precisely that, with the same code the read path uses.
//
// The guarantee that follows is worth stating plainly: **every read that
// succeeds before a prune succeeds after it.** Only the .zip is removed. The
// sidecar stays, because the hash in it is what validates the parquet, and the
// parquet stays because it is what answers reads.
//
// # What it costs
//
// A download later, in the one case tier 1 is still needed: rebuilding. That
// happens when [CodecVersion] moves — the parser changed, so every cached
// parquet has to be built again — or when a parquet fails one of parquet's
// per-page checksums. Both would have been a local decode with the archive on
// disk and become a fetch without it.
//
// This is why pruning is something a caller asks for and never something the
// cache does on its own. It is also worth knowing what there is to gain before
// spending that future download: tier 1 is about 40% of a cache, not most of it
// — measured on BTCUSDT 1m for 2024-01, 2,169,570 bytes of archive against
// 3,226,820 of parquet — because the tier that is read is deliberately the
// larger one. See [CacheUsage] and docs/caching.md.
//
// # Two error channels, two meanings
//
// The yielded error ends the iteration: the cache directory could not be walked,
// an entry's lock could not be taken, or ctx was cancelled — including part-way
// through a verdict, which is never reported as a Kept reason. An archive that
// was *kept* is not that and stops
// nothing — it arrives in [PruneResult.Kept] with a nil error beside it, because
// reporting on every archive is the whole job. A keep is not a failure either:
// the ordinary reason is a parquet that has not been built yet, and the archive
// is then the only copy of that data on the machine.
//
// # Running beside other users of the cache
//
// Every cache entry has a lock, shared by every Loader and every process of
// this version that uses the directory. A prune takes each entry's lock
// exclusively, looks at the archive, sidecar and parquet as they are then,
// decides, deletes, and releases the lock before yielding — so it cannot remove
// an archive a load is rebuilding from, or decide from a parquet a load is
// about to replace. A dry run decides under a shared lock and writes nothing,
// not even a lock file, so it works on a cache mounted read-only.
//
// The convention is unchanged, though: prune is maintenance, and the expected
// way to run it is while the cache is idle. The locks make an overlap safe for
// this version's Loaders and processes; they do not reach an older binary, or
// any other program writing into the directory, which take no locks.
//
// A cache directory that does not exist yet yields nothing and no error.
func (l *Loader) PruneArchives(ctx context.Context, opts PruneOptions) iter.Seq2[PruneResult, error] {
	return l.cache.prune(ctx, opts)
}

// EvictCache deletes whole cache entries — archive, sidecar and parquet —
// selected by [EvictOptions], yielding one [EvictResult] per entry considered:
//
//	opts := binancedata.EvictOptions{
//	    Symbols: []string{"BTC/USDT"},
//	    Before:  time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC),
//	}
//
//	for result, err := range loader.EvictCache(ctx, opts) {
//	    if err != nil {
//	        return err
//	    }
//	    freed += result.Size
//	}
//
// Pass DryRun to reach every verdict and delete nothing.
//
// # How this differs from PruneArchives, and why they are separate
//
// [Loader.PruneArchives] cannot cost you data. It removes only archives whose
// parquet can already serve reads on its own, so every read that succeeded
// before a prune succeeds after it, and the worst case is a download the day
// [CodecVersion] moves. This is the opposite operation: it removes the data
// itself, and every read of an evicted entry goes back to Binance.
//
// They are two methods rather than one with more options for exactly that
// reason. A caller reaching for the safe one should not be one typo away from
// the destructive one, and a guarantee that holds for half a function's
// behaviour is not a guarantee anybody can rely on.
//
// # There is no automatic policy, and that is deliberate
//
// The cache never evicts on its own — no size cap, no expiry. [EvictOptions]
// carries the measurements behind that: expiry by file age would key on when an
// entry was downloaded rather than when it was used, and a least-recently-used
// size cap needs a recency signal the filesystem does not reliably provide,
// which the library could only supply by writing on every cache hit. What a
// caller does have is knowledge of its own window — "the backtest starts at
// 2023 now" — and that is what this takes.
//
// # An entry is the unit, and a pruned entry is still an entry
//
// The three files of an entry share a stem and are removed together, however
// many of them are on disk. This matters more than it sounds: an entry that
// `bmd prune` has already been over has no .zip left, and an implementation
// looking for archives would walk straight past exactly the entries a cache
// accumulates over time.
//
// Files this library did not write are never touched, at any level — a stray
// file in a data directory, a directory that is not part of the layout. The
// name has to be one [archiveName] would have produced for the symbol,
// interval and granularity of the directory it sits in.
//
// # Empty directories go with the entries
//
// A data directory emptied by an eviction is removed, and so are the parents
// that leaves empty, up to but not including the cache root. Nothing else
// collects them, and a tree of empty directories is what makes `bmd cache`
// report an empty cache while the layout is still visible in a file browser.
//
// # Two error channels, two meanings
//
// The yielded error ends the iteration: the options did not validate, the cache
// directory could not be walked, an entry's lock could not be taken, or ctx was
// cancelled. A file that could not be
// deleted is not that and stops nothing — it arrives in [EvictResult.Err] with
// a nil error beside it, since reporting on every entry is the job.
//
// # Running beside other users of the cache
//
// The same per-entry locks [Loader.PruneArchives] takes. The walk only finds
// entries; each one is then locked exclusively, its files listed and measured
// as they are at that moment — including a file published after the walk found
// the entry — removed, and unlocked before it is yielded. A dry run lists under
// a shared lock and writes nothing. The lock files themselves, in the cache
// root's .bmd-locks directory, are never evicted, and an emptied data directory
// is still removed. As with a prune, the expected way to run this is while the
// cache is idle, and nothing coordinates with an older binary or another
// program writing into the directory.
//
// A cache directory that does not exist yet yields nothing and no error.
func (l *Loader) EvictCache(ctx context.Context, opts EvictOptions) iter.Seq2[EvictResult, error] {
	return l.cache.evict(ctx, opts)
}
