package vision

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// This file holds the REST cooldown: the one place that decides whether a
// request to the REST endpoint may be sent *now*.
//
// # Why it exists
//
// Two findings of the 2026-12-01 review met here. A 429 asking for 50 s was
// clamped to 30 s and retried inside the window Binance had just said was
// closed, and a 403 — which Binance documents as its web application firewall
// refusing the address — was reported as the caller's malformed request and
// never slowed anything down. Binance's documented answer to a client that keeps
// sending after either is an IP ban of two minutes to three days, and the ban is
// on the address, so it also locks out any trading process on the same machine.
//
// The fix is a deadline shared by every REST request on one Loader, published
// the moment a throttle response *arrives* and consulted before every request
// is *sent*.
//
// # The rules, in one table
//
//	response                         cooldown published            this request
//	429, hint ≤ 30 s                 max(hint, MinPause)          retried by the loop
//	403, hint ≤ 30 s                 max(hint, MinPause)          handed back at once; the
//	                                                              Loader retries the chunk
//	429 or 403, hint 30–60 s         the full hint, as a wait       handed back, no retry
//	429 or 403, hint > 60 s          the full hint, refusing        handed back, no retry
//	429 or 403, no usable hint       MinPause                       as the status says
//	418 with a hint                  the full hint, refusing        handed back
//	418 without one                  nothing — no invented ban      handed back
//	other retryable, hint > 30 s     the full hint, wait or refuse  handed back
//	any of the above, hint too big   refusing, with no expiry       handed back
//
// "As a wait" means a later request blocks, cancellably, until the deadline.
// "Refusing" means a later request fails at once with a typed error for as long
// as the interval lasts: a minute is about as long as a backtest should sit
// silent, and a caller told promptly can decide for itself whether to wait.
//
// # What a deadline never does
//
// It never moves earlier. A short hint arriving after a long one — a response
// that was already in flight, or a second worker hearing a smaller number — is
// ignored, because taking it would talk everybody down into the window the
// first response said was closed. For the same reason a short hint never turns
// an interval that is refusing into one that waits.
//
// # Why there is no reservation any more
//
// The limiter was consulted with rate.Limiter.WaitN, which takes its tokens
// first and then sleeps. That is a promise to send at a future instant, made
// before anyone knows whether a cooldown will be published in between — and
// when one is, the matured reservation either sends into the cooldown or has to
// be handed back. So admission no longer reserves anything. A waiter computes
// when the bucket will next hold enough weight, sleeps until then, and claims
// the weight with the non-blocking AllowN only at the moment of sending, under
// the same lock that publishes deadlines. A request refused by a cooldown, or
// whose context ended, has therefore spent nothing; one admitted a moment before
// a deadline was published was already on its way, and counts as in flight.
//
// The bucket and its settings are unchanged — the same process-wide limiter for
// every Loader without WithRateLimit, the same private one for each that has
// it. The limiter's own lock arbitrates between Loaders sharing it; the lock
// here only orders one Loader's cooldown against its own sends.

// DefaultMinCooldown is the cooldown a throttle response publishes when it
// carries no usable Retry-After: Binance sending none, or an HTTP date a clock
// running fast reads as already past.
//
// A zero cooldown is no cooldown, which would have every worker re-fire at a
// server that just refused them. The value is the pipeline pause floor the
// loader has always used, so the REST cooldown and the archive pause agree on
// what "the server said slow down and nothing more" means.
const DefaultMinCooldown = 1 * time.Second

// MaxCooldownWait is the longest a REST request will wait for a cooldown to end.
// A cooldown longer than this refuses requests outright for its whole length.
//
// Sixty seconds is the pipeline pause ceiling the loader has always used: long
// enough to ride out Binance's one-minute weight window, short enough that a
// backtest does not appear to hang.
const MaxCooldownWait = 60 * time.Second

// Cooldown configures the REST cooldown. The zero value is the production
// configuration.
type Cooldown struct {
	// MinPause is the cooldown published for a 429 or 403 with no usable
	// Retry-After, and the floor under one that has a hint. Zero means
	// [DefaultMinCooldown].
	MinPause time.Duration

	// MaxWait is the longest a request waits for a cooldown; a cooldown longer
	// than this refuses requests instead. Zero means [MaxCooldownWait].
	MaxWait time.Duration

	// Now and After are the clock and the timer. Nil means the real ones.
	//
	// They exist for tests that drive an httptest.Server, which cannot run
	// inside a testing/synctest bubble — a goroutine blocked on a real socket
	// never counts as durably blocked, so the bubble's clock would not move.
	// Those tests inject a clock that advances by exactly what it is asked to
	// wait, and assert on the waits it recorded. Tests with no network use a
	// bubble and leave these nil.
	Now   func() time.Time
	After func(time.Duration) <-chan time.Time
}

// withDefaults fills every zero field, in the same style as
// [Policy.withDefaults].
func (c Cooldown) withDefaults() Cooldown {
	if c.MinPause <= 0 {
		c.MinPause = DefaultMinCooldown
	}

	if c.MaxWait <= 0 {
		c.MaxWait = MaxCooldownWait
	}

	if c.Now == nil {
		c.Now = time.Now
	}

	if c.After == nil {
		c.After = time.After
	}

	return c
}

// CooldownState is a snapshot of the REST cooldown, for diagnostics and tests.
type CooldownState struct {
	// WaitUntil is the end of a cooldown that requests wait out.
	WaitUntil time.Time

	// RefuseUntil is the end of a cooldown that refuses requests outright, and
	// BanUntil the same for an HTTP 418 that named its length.
	RefuseUntil time.Time
	BanUntil    time.Time

	// Forever reports a Retry-After too large to represent: REST requests are
	// refused for the life of this Loader.
	Forever bool
}

// origin is what published a refusing cooldown, kept so that a request refused
// later reports the condition the server actually signalled.
type origin struct {
	// status is the HTTP status of the response that published it.
	status int

	// hint is the Retry-After header exactly as received.
	hint string
}

// rateLimited reports whether the status is one of the two that say "this
// address is sending too much": 429, and the WAF's 403. A 418 is handled as a
// ban, and anything else keeps the classification its status implies.
func rateLimited(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusForbidden
}

// throttle is one Loader's REST cooldown and the admission check in front of
// its limiter.
type throttle struct {
	lim    *rate.Limiter
	weight int
	cfg    Cooldown

	// mu orders deadline publication against admission. It is held only for
	// arithmetic and the non-blocking AllowN — never across a timer, a body
	// read or any HTTP I/O.
	mu sync.Mutex

	// waitUntil is the end of a cooldown that requests wait out.
	waitUntil time.Time

	// A cooldown too long to wait for refuses requests instead. There are
	// three, kept apart because each says something different, and a refused
	// request must report the most serious one still in force:
	//
	//   - banUntil: an HTTP 418. While it lasts every refusal says "banned".
	//   - throttledUntil: a 429 or 403. The address is sending too much.
	//   - refuseUntil: anything else, such as a 503 asking for ten minutes.
	//     That is Binance's failure, not a throttle.
	//
	// One shared deadline with one origin would get this wrong. If a 503 asks
	// for ten minutes and a 429 then asks for two, the 429 cannot extend the
	// deadline, so it could not replace the origin either — every refusal
	// would say "server error" while the address is in fact throttled. And
	// replacing the origin anyway would keep saying "rate limited" for eight
	// minutes after the throttle ended. Separate windows get both halves right.
	banUntil        time.Time
	banOrigin       origin
	throttledUntil  time.Time
	throttledOrigin origin
	refuseUntil     time.Time
	refuseOrigin    origin

	// forever is set by a Retry-After too large to represent, and is never
	// cleared: there is no instant at which it expires.
	forever *origin

	// changed is closed, and replaced, whenever a deadline moves. A waiter
	// selects on the one it saw, so a cooldown published while it sleeps
	// wakes it to look again instead of letting it send when its old timer
	// fires.
	changed chan struct{}
}

// newThrottle returns the cooldown for one API, spending [KlinesWeight] from
// lim per admitted request. The weight is a field rather than a constant at the
// use site so that a second endpoint with a different cost would change one
// line here, not the admission arithmetic.
func newThrottle(lim *rate.Limiter, c Cooldown) *throttle {
	return &throttle{lim: lim, weight: KlinesWeight, cfg: c.withDefaults(), changed: make(chan struct{})}
}

// state returns a snapshot of the deadlines.
func (t *throttle) state() CooldownState {
	t.mu.Lock()
	defer t.mu.Unlock()

	return CooldownState{
		WaitUntil:   t.waitUntil,
		RefuseUntil: latest(t.throttledUntil, t.refuseUntil),
		BanUntil:    t.banUntil,
		Forever:     t.forever != nil,
	}
}

// observe is [Policy.Observe] for the REST endpoint: it publishes whatever
// cooldown resp calls for, and reports whether resp must go back to its caller
// without another attempt. See the table at the top of this file.
//
// It reads only the status and the headers. The body is not touched, so a
// response whose body never arrives cannot delay the cooldown it carries.
func (t *throttle) observe(resp *http.Response) bool {
	code := resp.StatusCode
	h := parseRetryAfter(resp.Header.Get("Retry-After"), t.cfg.Now())
	o := origin{status: code, hint: h.raw}

	switch {
	case rateLimited(code):
		switch {
		case h.kind == hintUnbounded:
			t.publishForever(o)

			return true

		case h.usable():
			t.publish(max(h.delay, t.cfg.MinPause), o)

			// Past the loop's own limit the request goes back for
			// classification on this response, not after three more
			// refusals.
			return h.delay > maxRetryAfter

		default:
			t.publish(t.cfg.MinPause, o)

			return false
		}

	case code == http.StatusTeapot:
		// A ban. Its length is published when the server named one, and only
		// then: a ban of unknown length is reported at once rather than given
		// a duration this package made up.
		switch {
		case h.kind == hintUnbounded:
			t.publishForever(o)
		case h.usable() && h.delay > 0:
			t.publishBan(h.delay, o)
		}

		return true

	case retryableStatus(code):
		// A 503 or similar. It keeps its own classification — it is still
		// Binance's failure, not a throttle — but a hint longer than the loop
		// will wait is still the server's word about when to come back, so it
		// gates every REST request the same way.
		switch {
		case h.kind == hintUnbounded:
			t.publishForever(o)

			return true

		case h.usable() && h.delay > maxRetryAfter:
			t.publish(h.delay, o)

			return true
		}

		return false
	}

	return false
}

// publish extends the cooldown to d from now: a wait when d is within MaxWait,
// a refusal when it is not. Neither ever moves earlier.
func (t *throttle) publish(d time.Duration, o origin) {
	t.mu.Lock()
	defer t.mu.Unlock()

	until := t.cfg.Now().Add(d)

	if d > t.cfg.MaxWait {
		// Pick the window this origin belongs to. Taking the address of a
		// struct field (&t.throttledUntil) gives a pointer into t itself, so
		// the code below updates whichever window was picked without having
		// to be written twice.
		untilp, originp := &t.refuseUntil, &t.refuseOrigin
		if rateLimited(o.status) {
			untilp, originp = &t.throttledUntil, &t.throttledOrigin
		}

		if until.After(*untilp) {
			*untilp, *originp = until, o
			t.signalLocked()
		}

		return
	}

	if until.After(t.waitUntil) {
		t.waitUntil = until
		t.signalLocked()
	}
}

// publishBan refuses every request for the length of a ban.
func (t *throttle) publishBan(d time.Duration, o origin) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if until := t.cfg.Now().Add(d); until.After(t.banUntil) {
		t.banUntil, t.banOrigin = until, o
		t.signalLocked()
	}
}

// publishForever refuses every request from now on. A ban outranks a throttle
// here too, so an unbounded 418 is never overwritten by a later 429.
func (t *throttle) publishForever(o origin) {
	t.mu.Lock()
	defer t.mu.Unlock()

	switch {
	case t.forever == nil:
		t.forever = &o
		t.signalLocked()

	case o.outranks(*t.forever):
		// Already refusing forever, so no waiter has anything new to see;
		// only the classification of later refusals changes.
		t.forever = &o
	}
}

// outranks reports whether a refusal caused by o should be reported instead of
// one caused by cur, when both apply. Severity runs ban, then throttle, then
// server failure:
//
//   - A 418 outranks anything that is not itself a 418.
//   - A 429 or 403 outranks a server failure such as a 503, because "this
//     address is sending too much" is the more specific diagnosis: it is the
//     one that tells the caller to slow down, and the one Binance escalates
//     into a ban if ignored.
//
// It never says an origin outranks one of equal severity, so the first
// response to explain a deadline keeps explaining it.
func (o origin) outranks(cur origin) bool {
	switch {
	case cur.status == http.StatusTeapot:
		return false
	case o.status == http.StatusTeapot:
		return true
	}

	return rateLimited(o.status) && !rateLimited(cur.status)
}

// latest returns the later of two instants. The zero time.Time is earlier than
// any real one, so an unset window never wins.
func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}

	return b
}

// signalLocked wakes every waiter. The caller holds mu.
func (t *throttle) signalLocked() {
	close(t.changed)
	t.changed = make(chan struct{})
}

// refusalLocked returns the error a request is refused with now, or nil. The
// caller holds mu.
//
// The order is severity — ban, then throttle, then server failure — and within
// each, an unbounded hint before an interval, because it never ends. So a 503
// that refuses forever still reports a 429's two-minute refusal while that
// lasts: "slow down" is the thing the caller can act on.
func (t *throttle) refusalLocked(now time.Time) error {
	foreverIs := func(rateLimitedOnly bool) bool {
		return t.forever != nil && rateLimited(t.forever.status) == rateLimitedOnly &&
			t.forever.status != http.StatusTeapot
	}

	switch {
	case t.forever != nil && t.forever.status == http.StatusTeapot:
		return t.forever.refusal(0, true)
	case now.Before(t.banUntil):
		return t.banOrigin.refusal(t.banUntil.Sub(now), false)
	case foreverIs(true):
		return t.forever.refusal(0, true)
	case now.Before(t.throttledUntil):
		return t.throttledOrigin.refusal(t.throttledUntil.Sub(now), false)
	case foreverIs(false):
		return t.forever.refusal(0, true)
	case now.Before(t.refuseUntil):
		return t.refuseOrigin.refusal(t.refuseUntil.Sub(now), false)
	}

	return nil
}

// refusal builds the error for a request refused by a cooldown this origin
// published.
//
// It carries the classification of the response that caused it, which is the
// point of keeping the origin at all: a request refused because of a 429 is
// rate limited, one refused because of a 418 is banned, and one refused
// because a 503 asked for ten minutes is still a server failure rather than a
// throttle the caller did anything to earn.
func (o origin) refusal(remaining time.Duration, unbounded bool) error {
	if o.status == http.StatusTeapot || rateLimited(o.status) {
		rl := &RateLimitError{
			Status:     o.status,
			Banned:     o.status == http.StatusTeapot,
			Cooldown:   true,
			FailFast:   true,
			Refused:    true,
			Unbounded:  unbounded,
			Hint:       o.hint,
			RetryAfter: remaining,
		}
		if unbounded {
			rl.RetryAfter = maxDuration
		}

		return rl
	}

	if unbounded {
		return fmt.Errorf("REST request refused: HTTP %d asked for Retry-After %q, longer than any delay "+
			"this process can represent, so no REST request will be sent by this loader again: %w",
			o.status, o.hint, ErrServerError)
	}

	return fmt.Errorf("REST request refused for another %s: HTTP %d asked for Retry-After %q: %w",
		remaining.Round(time.Second), o.status, o.hint, ErrServerError)
}

// failFast reports whether a response's own cooldown is one that refuses
// rather than waits, so that the error built from it can say so.
func (t *throttle) failFast(code int, h retryHint) bool {
	switch {
	case h.kind == hintUnbounded:
		return true
	case code == http.StatusTeapot:
		return true
	case h.usable():
		return max(h.delay, t.cfg.MinPause) > t.cfg.MaxWait
	}

	return t.cfg.MinPause > t.cfg.MaxWait
}

// admit returns once this request may be sent and its weight has been spent,
// or with the reason it may not.
//
// Each pass of the loop takes the lock, decides, and lets go before sleeping:
//
//  1. a context that has ended is refused, before any weight is spent;
//  2. a refusing cooldown is refused at once, before any pacing — a request
//     waiting hours for a slow private bucket must not sit out that wait only
//     to be refused at the end of it;
//  3. a waiting cooldown is slept out;
//  4. otherwise the weight is claimed with AllowN, and on success the request
//     is admitted, still inside the lock, so no deadline can be published
//     between the check and the claim;
//  5. failing that, the waiter sleeps until the bucket will next hold enough.
//
// Every sleep also ends when a deadline moves or the context ends, and every
// wake-up starts again at step 1.
func (t *throttle) admit(ctx context.Context) error {
	for {
		t.mu.Lock()

		if err := ctx.Err(); err != nil {
			t.mu.Unlock()

			return err
		}

		now := t.cfg.Now()

		if err := t.refusalLocked(now); err != nil {
			t.mu.Unlock()

			return err
		}

		changed := t.changed

		var (
			d       time.Duration
			bounded bool
		)

		if now.Before(t.waitUntil) {
			d, bounded = t.waitUntil.Sub(now), true
		} else {
			if t.lim.AllowN(now, t.weight) {
				t.mu.Unlock()

				return nil
			}

			// A bucket smaller than one request can never admit it. WaitN
			// refused that case outright, and so does this: waiting for a
			// refill that cannot happen is a hang.
			if t.lim.Limit() != rate.Inf && t.lim.Burst() < t.weight {
				t.mu.Unlock()

				return fmt.Errorf("rate limiter: weight %d exceeds the limiter's burst of %d", t.weight, t.lim.Burst())
			}

			d, bounded = tokenDelay(t.lim, now, t.weight)

			// The same courtesy WaitN extended: a wait that cannot finish
			// before the context's deadline is refused now rather than slept
			// through to the same failure.
			if dl, ok := ctx.Deadline(); ok && (!bounded || now.Add(d).After(dl)) {
				t.mu.Unlock()

				return fmt.Errorf("rate limiter: waiting for %d weight would exceed the context deadline", t.weight)
			}
		}

		t.mu.Unlock()

		// A nil channel never receives, so an unbounded wait is one that only
		// a cooldown change or the context can end — never a timer that fires
		// at once because its duration overflowed.
		var timer <-chan time.Time
		if bounded {
			timer = t.cfg.After(d)
		}

		select {
		case <-timer:
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// tokenDelay is how long until lim next holds weight tokens, computed from its
// current level and rate without reserving anything.
//
// The second result is false when the wait is too long to represent — a
// positive but tiny private rate, say 1e-10 weight per second, needs centuries
// to refill an empty two-token bucket. Converting that to a time.Duration
// unchecked overflows, and an overflowed duration is negative: a timer that
// fires at once, and an admission loop that spins on an empty bucket. The
// limiter's own durationFromTokens guards the same edge.
func tokenDelay(lim *rate.Limiter, now time.Time, weight int) (time.Duration, bool) {
	need := float64(weight) - lim.TokensAt(now)
	if need <= 0 {
		// AllowN just refused, so this is float rounding at the boundary.
		// The shortest real wait settles it.
		return time.Nanosecond, true
	}

	r := float64(lim.Limit())
	if r <= 0 {
		return 0, false
	}

	// Rounded up, so the waiter wakes at or after the instant the tokens are
	// there rather than a hair before it and has to go round again.
	ns := math.Ceil(need / r * float64(time.Second))
	if ns >= float64(math.MaxInt64) {
		return 0, false
	}

	return max(time.Duration(ns), time.Nanosecond), true
}
