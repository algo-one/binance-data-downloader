package vision

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/time/rate"
)

// This file tests the REST cooldown in throttle.go, in two halves.
//
// The tests with no network run inside a testing/synctest bubble, which gives
// the whole time package a fake clock: the throttle's real time.Now and
// time.After are virtual there, so a 50 s cooldown is asserted to the
// nanosecond and costs nothing. That is where the interleavings live — a
// waiter held at the limiter while a cooldown is published, a pacing deadline
// reached at the same instant as a refusal.
//
// The tests that drive an httptest.Server cannot use a bubble: a goroutine
// blocked on a real socket is never durably blocked, so the fake clock would
// not move. They inject a jumpClock instead.

// jumpClock is a clock that moves only when something waits on it, by exactly
// the length of the wait, and then fires at once.
//
// It is the injected clock CLAUDE.md asks for in tests that drive an
// httptest.Server. A cooldown of 50 s becomes one recorded wait of 50 s and an
// immediate return, so a test asserts the exact delay without spending it — and
// the clock really has moved afterwards, so whatever the cooldown compares
// against it next sees the time the wait was meant to pass.
//
// It suits one flow of control at a time, which is every test that uses it.
// Interleavings are tested in a bubble instead.
type jumpClock struct {
	mu    sync.Mutex
	now   time.Time
	waits []time.Duration
}

// newJumpClock starts on a whole second, so an HTTP date — which has one-second
// resolution — names an instant this clock can hit exactly.
func newJumpClock() *jumpClock {
	return &jumpClock{now: time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)}
}

func (c *jumpClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.now
}

func (c *jumpClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.now = c.now.Add(d)
	c.waits = append(c.waits, d)

	ch := make(chan time.Time, 1)
	ch <- c.now

	return ch
}

// advance moves the clock without anyone waiting: time passing between calls.
func (c *jumpClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.now = c.now.Add(d)
}

// recorded returns a copy of every wait so far.
func (c *jumpClock) recorded() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()

	return append([]time.Duration(nil), c.waits...)
}

// cooldown is the production cooldown on this clock.
func (c *jumpClock) cooldown() Cooldown {
	return Cooldown{Now: c.Now, After: c.After}
}

// observeStatus shows th a response with the given status and Retry-After, and
// an empty body: observe must never need one.
func observeStatus(th *throttle, status int, retryAfter string) {
	h := http.Header{}
	if retryAfter != "" {
		h.Set("Retry-After", retryAfter)
	}

	resp := &http.Response{StatusCode: status, Header: h, Body: http.NoBody}

	th.observe(resp)

	_ = resp.Body.Close()
}

// seconds renders a delta-seconds Retry-After.
func seconds(d time.Duration) string { return strconv.FormatInt(int64(d/time.Second), 10) }

// ---------------------------------------------------------------------------
// Parsing
// ---------------------------------------------------------------------------

// TestParseRetryAfter pins the four answers a Retry-After can give, and above
// all the overflow: "Retry-After: 10000000000" used to wrap around int64
// nanoseconds into a negative delay, so a server asking for centuries got the
// shortest wait there is.
func TestParseRetryAfter(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.August, 18, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name   string
		header string
		kind   hintKind
		delay  time.Duration
	}{
		{"absent", "", hintAbsent, 0},
		{"not a number or a date", "soon please", hintInvalid, 0},
		{"negative seconds", "-5", hintInvalid, 0},
		{"a negative number too long for int64", "-99999999999999999999", hintInvalid, 0},
		{"zero seconds", "0", hintValid, 0},
		{"delta seconds", "50", hintValid, 50 * time.Second},
		{"an explicit plus sign", "+5", hintValid, 5 * time.Second},
		{"the largest representable delta", seconds(maxDuration), hintValid, maxDuration / time.Second * time.Second},
		{"one second past what a Duration holds", strconv.FormatInt(int64(maxDuration/time.Second)+1, 10), hintUnbounded, 0},
		{"a delta that used to wrap negative", "10000000000", hintUnbounded, 0},
		{"a delta too long for int64 itself", "99999999999999999999999", hintUnbounded, 0},
		{"an http date in the future", "Tue, 18 Aug 2026 12:00:50 GMT", hintValid, 50 * time.Second},
		{"an http date in the past", "Tue, 18 Aug 2026 11:59:00 GMT", hintValid, 0},
		{"an http date further away than a Duration reaches", "Fri, 31 Dec 9999 23:59:59 GMT", hintUnbounded, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := parseRetryAfter(tt.header, now)

			if h.kind != tt.kind {
				t.Fatalf("kind = %d, want %d", h.kind, tt.kind)
			}

			if h.delay != tt.delay {
				t.Errorf("delay = %v, want %v", h.delay, tt.delay)
			}

			if h.raw != tt.header {
				t.Errorf("raw = %q, want the header verbatim", h.raw)
			}
		})
	}
}

// TestRetryAfterKeepsTheBucketsCap: the bucket's callers want a number, and an
// unbounded hint is reported as the largest one — which they clamp, exactly as
// they always clamped "86400" — rather than wrapping into a short one.
func TestRetryAfterKeepsTheBucketsCap(t *testing.T) {
	t.Parallel()

	d, ok := retryAfter("10000000000", time.Now())
	if !ok || d != maxDuration {
		t.Errorf("retryAfter = (%v, %v), want (%v, true)", d, ok, maxDuration)
	}
}

func TestTokenDelay(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)

	// An empty bucket: AllowN spends the whole burst at now.
	empty := func(r rate.Limit, burst int) *rate.Limiter {
		lim := rate.NewLimiter(r, burst)
		if !lim.AllowN(now, burst) {
			panic("a fresh bucket refused its own burst")
		}

		return lim
	}

	tests := []struct {
		name    string
		lim     *rate.Limiter
		want    time.Duration
		bounded bool
	}{
		{"an ordinary refill", empty(40, 20), 50 * time.Millisecond, true},
		{"a slow one", empty(1, 2), 2 * time.Second, true},
		// The advisory case: 1e-10 weight per second needs about 634 years
		// for two tokens, past what a Duration holds. Unchecked, that
		// conversion went negative — a timer that fires at once, and an
		// admission loop that spins on an empty bucket.
		{"a rate too slow to represent", empty(1e-10, 2), 0, false},
		{"a zero rate never refills", empty(0, 2), 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, bounded := tokenDelay(tt.lim, now, KlinesWeight)

			if bounded != tt.bounded {
				t.Fatalf("bounded = %v, want %v", bounded, tt.bounded)
			}

			if bounded && got != tt.want {
				t.Errorf("delay = %v, want %v", got, tt.want)
			}

			if bounded && got <= 0 {
				t.Errorf("delay = %v; a non-positive timer fires at once", got)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Admission, in a bubble
// ---------------------------------------------------------------------------

// admitAt runs admit in its own goroutine and reports when it returned and
// with what, so a test can publish while it waits.
func admitAt(ctx context.Context, th *throttle) <-chan admitted {
	out := make(chan admitted, 1)

	go func() {
		err := th.admit(ctx)
		out <- admitted{at: time.Now(), err: err}
	}()

	return out
}

type admitted struct {
	at  time.Time
	err error
}

// TestAdmissionHoldsAWaiterForACooldownPublishedWhileItWaits is the
// interleaving the reservation-free admission exists for. One request is
// waiting at the limiter for its tokens when another request's throttle
// response arrives. With WaitN the waiter already held a reservation and would
// have sent the moment it matured — into the cooldown. Here it is woken by the
// publication, waits the cooldown out, and sends at the earliest instant both
// the cooldown and the bucket allow.
func TestAdmissionHoldsAWaiterForACooldownPublishedWhileItWaits(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		hint   string
		// wantAt is when the waiter is admitted, measured from the start. The
		// cooldown is published at 500 ms, while the waiter still needs
		// another 500 ms of refill.
		wantAt time.Duration
	}{
		{
			// A short 429 — the kind the HTTP loop retries itself. It still
			// publishes, so a waiter elsewhere does not slip in first.
			name: "a short 429 handled inside the HTTP loop", status: http.StatusTooManyRequests, hint: "5",
			wantAt: 500*time.Millisecond + 5*time.Second,
		},
		{
			name: "a 50-second 429", status: http.StatusTooManyRequests, hint: "50",
			wantAt: 500*time.Millisecond + 50*time.Second,
		},
		{
			name: "a 50-second 403", status: http.StatusForbidden, hint: "50",
			wantAt: 500*time.Millisecond + 50*time.Second,
		},
		{
			// No hint at all: the floor, which is still a pause.
			name: "a 403 with no hint", status: http.StatusForbidden, hint: "",
			wantAt: 500*time.Millisecond + DefaultMinCooldown,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				// Two weight a second and a bucket of exactly one request: the
				// first is admitted at once and the second must wait 1 s.
				lim := rate.NewLimiter(2, KlinesWeight)
				th := newThrottle(lim, Cooldown{})
				start := time.Now()

				if err := th.admit(t.Context()); err != nil {
					t.Fatalf("first admit: %v", err)
				}

				waiter := admitAt(t.Context(), th)

				time.Sleep(500 * time.Millisecond)
				observeStatus(th, tt.status, tt.hint)

				got := <-waiter
				if got.err != nil {
					t.Fatalf("waiter: %v", got.err)
				}

				if at := got.at.Sub(start); at != tt.wantAt {
					t.Errorf("admitted at %v, want %v — the earliest instant after the cooldown", at, tt.wantAt)
				}
			})
		})
	}
}

// TestAdmissionRefusesPromptlyAndSpendsNothing covers a cooldown too long to
// wait for. A waiter already queued at the limiter is refused the moment it is
// published — not when its tokens arrive — and a refused request has spent no
// weight.
func TestAdmissionRefusesPromptlyAndSpendsNothing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		status     int
		hint       string
		wantBanned bool
		wantServer bool
	}{
		{name: "a 429 longer than MaxCooldownWait", status: http.StatusTooManyRequests, hint: "90"},
		{name: "a 403 longer than MaxCooldownWait", status: http.StatusForbidden, hint: "61"},
		{name: "a ban", status: http.StatusTeapot, hint: "120", wantBanned: true},
		// A 503 keeps its own classification: still Binance's failure.
		{name: "a 503 asking for ten minutes", status: http.StatusServiceUnavailable, hint: "600", wantServer: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				lim := rate.NewLimiter(2, KlinesWeight)
				th := newThrottle(lim, Cooldown{})

				if err := th.admit(t.Context()); err != nil {
					t.Fatalf("first admit: %v", err)
				}

				waiter := admitAt(t.Context(), th)

				time.Sleep(200 * time.Millisecond)

				published := time.Now()
				before := lim.TokensAt(published)

				observeStatus(th, tt.status, tt.hint)

				got := <-waiter

				if got.at != published {
					t.Errorf("refused %v after the cooldown was published, want at once", got.at.Sub(published))
				}

				if after := lim.TokensAt(published); after != before {
					t.Errorf("tokens went from %v to %v; a refused request spent weight", before, after)
				}

				switch {
				case tt.wantServer:
					if !errors.Is(got.err, ErrServerError) || errors.Is(got.err, ErrRateLimited) {
						t.Errorf("err = %v, want ErrServerError and not ErrRateLimited", got.err)
					}

				default:
					var rl *RateLimitError
					if !errors.As(got.err, &rl) {
						t.Fatalf("err = %v, want a *RateLimitError", got.err)
					}

					if !rl.Refused || !rl.FailFast || !rl.Cooldown {
						t.Errorf("Refused=%v FailFast=%v Cooldown=%v, want all true", rl.Refused, rl.FailFast, rl.Cooldown)
					}

					if rl.Banned != tt.wantBanned {
						t.Errorf("Banned = %v, want %v", rl.Banned, tt.wantBanned)
					}
				}
			})
		})
	}
}

// TestAdmissionStaysCancellable: a request waiting out a cooldown, or a slow
// bucket, stops the moment its context does, and has spent nothing.
func TestAdmissionStaysCancellable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		rate  rate.Limit
		setup func(*testing.T, *throttle)
		// sleep is how long the waiter is left waiting before the cancel:
		// well inside the cooldown, or an hour at the slow bucket.
		sleep time.Duration
	}{
		{
			name: "waiting out a cooldown", rate: 1e6, sleep: 30 * time.Second,
			setup: func(_ *testing.T, th *throttle) {
				observeStatus(th, http.StatusTooManyRequests, "50")
			},
		},
		{
			// The advisory case: centuries to refill, so the wait is too long
			// for any timer. It must block, not spin, and stay cancellable.
			// A spinning waiter would never let the bubble's clock move at
			// all, so reaching the cancel is itself the assertion that it
			// blocked.
			name: "waiting at a depleted, very slow private bucket", rate: 1e-10, sleep: time.Hour,
			setup: func(t *testing.T, th *throttle) {
				if err := th.admit(t.Context()); err != nil {
					t.Fatalf("first admit: %v", err)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				lim := rate.NewLimiter(tt.rate, KlinesWeight)
				th := newThrottle(lim, Cooldown{})
				tt.setup(t, th)

				ctx, cancel := context.WithCancel(t.Context())
				waiter := admitAt(ctx, th)

				time.Sleep(tt.sleep)

				before := lim.TokensAt(time.Now())
				cancelled := time.Now()

				cancel()

				got := <-waiter
				if !errors.Is(got.err, context.Canceled) {
					t.Fatalf("err = %v, want context.Canceled", got.err)
				}

				if got.at != cancelled {
					t.Errorf("returned %v after the cancel, want at once", got.at.Sub(cancelled))
				}

				if after := lim.TokensAt(time.Now()); after != before {
					t.Errorf("tokens went from %v to %v on a cancelled wait", before, after)
				}
			})
		})
	}
}

// TestAdmissionRefusesAWaitPastTheDeadline keeps the courtesy WaitN extended: a
// wait that cannot end before the context's deadline is refused now, rather
// than slept through to the same failure.
func TestAdmissionRefusesAWaitPastTheDeadline(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		lim := rate.NewLimiter(1e-10, KlinesWeight)
		th := newThrottle(lim, Cooldown{})

		if err := th.admit(t.Context()); err != nil {
			t.Fatalf("first admit: %v", err)
		}

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		start := time.Now()

		if err := th.admit(ctx); err == nil {
			t.Fatal("a wait of centuries was admitted inside a one-second deadline")
		}

		if elapsed := time.Since(start); elapsed != 0 {
			t.Errorf("took %v to refuse, want at once", elapsed)
		}
	})
}

// TestAdmissionAtThePacingDeadlineAsACooldownArrives is the race the lock
// exists for. A waiter's tokens become available at exactly the instant a
// refusing cooldown is published. Either may win — both timers fire together
// — but the outcome must be one of exactly two consistent states: admitted
// and charged, or refused and not charged. Anything else is a request that
// either went out uncounted or was counted without going out.
func TestAdmissionAtThePacingDeadlineAsACooldownArrives(t *testing.T) {
	t.Parallel()

	for range 20 {
		synctest.Test(t, func(t *testing.T) {
			lim := rate.NewLimiter(1, KlinesWeight)
			th := newThrottle(lim, Cooldown{})

			if err := th.admit(t.Context()); err != nil {
				t.Fatalf("first admit: %v", err)
			}

			waiter := admitAt(t.Context(), th)

			// Two seconds is exactly when the bucket next holds a request.
			time.Sleep(2 * time.Second)
			observeStatus(th, http.StatusTooManyRequests, "90")

			got := <-waiter
			tokens := lim.TokensAt(time.Now())

			if got.err == nil {
				if math.Abs(tokens) > 1e-9 {
					t.Errorf("admitted but the bucket holds %v; the weight was not spent", tokens)
				}
			} else {
				var rl *RateLimitError
				if !errors.As(got.err, &rl) || !rl.Refused {
					t.Fatalf("err = %v, want a refusal", got.err)
				}

				if math.Abs(tokens-KlinesWeight) > 1e-9 {
					t.Errorf("refused but the bucket holds %v; a refused request was charged", tokens)
				}
			}

			if time.Until(got.at) != 0 {
				t.Errorf("the waiter returned at a different instant from the race")
			}
		})
	}
}

// TestCooldownNeverShortens: a shorter hint arriving after a longer one —
// a late response, or a second worker hearing a smaller number — moves
// nothing, and a short hint never turns a refusing cooldown into a wait.
func TestCooldownNeverShortens(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		hints []string
		// wantAt is when a request is next admitted; refuseFor is how long
		// requests are refused before that, zero when they wait instead.
		wantAt    time.Duration
		refuseFor time.Duration
	}{
		{name: "a later, shorter wait", hints: []string{"50", "10"}, wantAt: 50 * time.Second},
		{name: "a later, shorter refusal", hints: []string{"120", "90"}, wantAt: 120 * time.Second, refuseFor: 120 * time.Second},
		{name: "a short wait after a refusal", hints: []string{"90", "10"}, wantAt: 90 * time.Second, refuseFor: 90 * time.Second},
		{name: "a refusal after a wait", hints: []string{"10", "90"}, wantAt: 90 * time.Second, refuseFor: 90 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				th := newThrottle(rate.NewLimiter(rate.Inf, 0), Cooldown{})
				start := time.Now()

				for _, h := range tt.hints {
					observeStatus(th, http.StatusTooManyRequests, h)
				}

				if tt.refuseFor > 0 {
					if err := th.admit(t.Context()); err == nil {
						t.Fatal("admitted during a refusing cooldown")
					}

					time.Sleep(tt.refuseFor)
				}

				if err := th.admit(t.Context()); err != nil {
					t.Fatalf("admit: %v", err)
				}

				if at := time.Since(start); at != tt.wantAt {
					t.Errorf("admitted at %v, want %v", at, tt.wantAt)
				}
			})
		})
	}
}

// TestBanCooldown: a 418 that names its length refuses every later request,
// as a ban, for all of it; one that does not names nothing, and no duration is
// invented for it. An unbounded hint never expires.
func TestBanCooldown(t *testing.T) {
	t.Parallel()

	t.Run("a ban with a hint", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			th := newThrottle(rate.NewLimiter(rate.Inf, 0), Cooldown{})
			observeStatus(th, http.StatusTeapot, "120")

			// A throttle arriving during the ban does not make refusals
			// stop saying "banned".
			observeStatus(th, http.StatusTooManyRequests, "300")

			time.Sleep(119 * time.Second)

			if err := th.admit(t.Context()); !errors.Is(err, ErrIPBanned) {
				t.Fatalf("err = %v during the ban, want ErrIPBanned", err)
			}

			// Past the ban the 429's own longer refusal still holds.
			time.Sleep(2 * time.Second)

			err := th.admit(t.Context())
			if !errors.Is(err, ErrRateLimited) || errors.Is(err, ErrIPBanned) {
				t.Fatalf("err = %v after the ban, want the 429's refusal", err)
			}
		})
	})

	t.Run("a ban with no hint publishes nothing", func(t *testing.T) {
		t.Parallel()

		th := newThrottle(rate.NewLimiter(rate.Inf, 0), Cooldown{})
		observeStatus(th, http.StatusTeapot, "")

		if got := th.state(); got != (CooldownState{}) {
			t.Errorf("state = %+v, want none", got)
		}
	})

	t.Run("an unbounded hint never expires", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			th := newThrottle(rate.NewLimiter(rate.Inf, 0), Cooldown{})
			observeStatus(th, http.StatusTooManyRequests, "10000000000")

			time.Sleep(100 * 365 * 24 * time.Hour)

			var rl *RateLimitError
			if err := th.admit(t.Context()); !errors.As(err, &rl) || !rl.Unbounded {
				t.Fatalf("err = %v a century later, want an unbounded refusal", err)
			}

			if rl.Hint != "10000000000" {
				t.Errorf("Hint = %q, want the header as received", rl.Hint)
			}
		})
	})
}

// TestRefusalReportsTheMostSeriousCause: when a server failure and a throttle
// both refuse requests at once, a refused request reports the throttle for as
// long as the throttle lasts, then the server failure for the rest of its own
// window — whichever response arrived first.
//
// This is the case one shared deadline got wrong: a 503 asking for ten minutes,
// then a 429 asking for two. The 429 could not extend the deadline, so it could
// not change the reason either, and every refusal said "server error" while the
// address was in fact being throttled.
func TestRefusalReportsTheMostSeriousCause(t *testing.T) {
	t.Parallel()

	const (
		server   = http.StatusServiceUnavailable
		throttle = http.StatusTooManyRequests
	)

	type response struct {
		status     int
		retryAfter string
	}

	// A step sleeps until `at` from the start, then asks for admission and
	// checks which sentinel the refusal wraps — nil when it must be admitted.
	type step struct {
		at   time.Duration
		want error
	}

	tests := []struct {
		name      string
		responses []response
		steps     []step
	}{
		{
			name:      "a shorter 429 after a longer 503",
			responses: []response{{server, "600"}, {throttle, "120"}},
			steps: []step{
				{at: 1 * time.Second, want: ErrRateLimited},
				{at: 119 * time.Second, want: ErrRateLimited},
				// The throttle is over; the 503's own window is not.
				{at: 121 * time.Second, want: ErrServerError},
				{at: 599 * time.Second, want: ErrServerError},
				{at: 601 * time.Second, want: nil},
			},
		},
		{
			name:      "a shorter 503 after a longer 429",
			responses: []response{{throttle, "600"}, {server, "120"}},
			steps: []step{
				{at: 1 * time.Second, want: ErrRateLimited},
				{at: 121 * time.Second, want: ErrRateLimited},
				{at: 601 * time.Second, want: nil},
			},
		},
		{
			name:      "a 429 after an unbounded 503",
			responses: []response{{server, "10000000000"}, {throttle, "120"}},
			steps: []step{
				{at: 1 * time.Second, want: ErrRateLimited},
				{at: 121 * time.Second, want: ErrServerError},
			},
		},
		{
			name:      "an unbounded 429 after an unbounded 503",
			responses: []response{{server, "10000000000"}, {throttle, "10000000000"}},
			steps: []step{
				{at: 1 * time.Second, want: ErrRateLimited},
				{at: 100 * 365 * 24 * time.Hour, want: ErrRateLimited},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				th := newThrottle(rate.NewLimiter(rate.Inf, 0), Cooldown{})
				start := time.Now()

				for _, r := range tt.responses {
					observeStatus(th, r.status, r.retryAfter)
				}

				for _, s := range tt.steps {
					time.Sleep(s.at - time.Since(start))

					err := th.admit(t.Context())

					switch {
					case s.want == nil && err != nil:
						t.Errorf("at %v: admit = %v, want admitted", s.at, err)
					case s.want != nil && !errors.Is(err, s.want):
						t.Errorf("at %v: admit = %v, want an error wrapping %v", s.at, err, s.want)
					}
				}
			})
		})
	}
}

// TestAdmissionRefusesAnUnsatisfiableWeight: a bucket smaller than one request
// can never admit it, which WaitN refused outright and so must this.
func TestAdmissionRefusesAnUnsatisfiableWeight(t *testing.T) {
	t.Parallel()

	th := newThrottle(rate.NewLimiter(1, KlinesWeight-1), Cooldown{})

	if err := th.admit(t.Context()); err == nil {
		t.Fatal("admitted a request larger than the bucket")
	}
}

// TestAdmissionRefusesAnEndedContextWithoutSpending: nothing is spent on
// behalf of a caller who has gone away.
func TestAdmissionRefusesAnEndedContextWithoutSpending(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		lim := rate.NewLimiter(1, KlinesWeight)
		th := newThrottle(lim, Cooldown{})

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		if err := th.admit(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}

		if got := lim.TokensAt(time.Now()); got != KlinesWeight {
			t.Errorf("bucket holds %v, want the untouched %d", got, KlinesWeight)
		}
	})
}

// ---------------------------------------------------------------------------
// Through the REST API, against a local server
// ---------------------------------------------------------------------------

// sequenceHandler answers with the given responses in turn and then with an
// empty page forever, counting requests.
type sequenceHandler struct {
	calls     atomic.Int32
	responses []func(w http.ResponseWriter)
}

func (s *sequenceHandler) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	n := int(s.calls.Add(1))
	if n <= len(s.responses) {
		s.responses[n-1](w)

		return
	}

	_, _ = w.Write([]byte("[]"))
}

func respond(status int, retryAfter, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		if retryAfter != "" {
			w.Header().Set("Retry-After", retryAfter)
		}

		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

// TestRESTRetryAfterAdmission is finding 1 of the 2026-12-01 review, at every
// boundary the fix draws, in both forms the header takes.
//
//   - Up to 30 s the HTTP loop still retries the request itself.
//   - Past 30 s the request goes back on the first response; the full hint
//     becomes the cooldown, and a later request waits all of it.
//   - Past 60 s the later request is refused at once, spending nothing, for
//     the full length of the hint.
//   - A hint too large to represent refuses for good.
//
// Before the fix a 50 s hint was clamped to 30 s and retried three more times
// inside the window Binance had said was closed.
func TestRESTRetryAfterAdmission(t *testing.T) {
	t.Parallel()

	type outcome uint8

	const (
		retriedInLoop outcome = iota
		waitsForCooldown
		refused
		refusedForever
	)

	tests := []struct {
		name string
		// header builds the Retry-After from the cooldown clock's start.
		header func(start time.Time) string
		hint   time.Duration
		want   outcome
	}{
		{"30 s as seconds", func(time.Time) string { return "30" }, 30 * time.Second, retriedInLoop},
		{"50 s as seconds", func(time.Time) string { return "50" }, 50 * time.Second, waitsForCooldown},
		{"60 s as seconds", func(time.Time) string { return "60" }, 60 * time.Second, waitsForCooldown},
		{"61 s as seconds", func(time.Time) string { return "61" }, 61 * time.Second, refused},
		{"10 minutes as seconds", func(time.Time) string { return "600" }, 600 * time.Second, refused},
		{"overflowing seconds", func(time.Time) string { return "10000000000" }, 0, refusedForever},
		{"30 s as a date", dateIn(30 * time.Second), 30 * time.Second, retriedInLoop},
		{"50 s as a date", dateIn(50 * time.Second), 50 * time.Second, waitsForCooldown},
		{"60 s as a date", dateIn(60 * time.Second), 60 * time.Second, waitsForCooldown},
		{"90 s as a date", dateIn(90 * time.Second), 90 * time.Second, refused},
		{"a date past any Duration", func(time.Time) string { return "Fri, 31 Dec 9999 23:59:59 GMT" }, 0, refusedForever},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			clk := newJumpClock()
			header := tt.header(clk.Now())

			h := &sequenceHandler{responses: []func(http.ResponseWriter){
				respond(http.StatusTooManyRequests, header, `{"code":-1003,"msg":"Too much request weight used"}`),
			}}

			srv := httptest.NewServer(h)
			t.Cleanup(srv.Close)

			// The loop reads a date-form hint against the same clock the
			// cooldown uses, so both see the same 30 s.
			p, loopWaits := recordingPolicy()
			p.Now = clk.Now

			// A bucket of two requests that effectively never refills, so the
			// level afterwards says exactly how many requests were charged.
			lim := NewLimiter(1e-9, 2*KlinesWeight)
			api := NewAPI(srv.URL, srv.Client(), p, lim, clk.cooldown())
			q := KlineQuery{Symbol: "BTCUSDT", Interval: "1h"}

			_, first := api.Klines(t.Context(), q)

			if tt.want == retriedInLoop {
				if first != nil {
					t.Fatalf("first call: %v, want the loop's retry to succeed", first)
				}

				if got := h.calls.Load(); got != 2 {
					t.Errorf("server saw %d requests, want 2: the 429 and its retry", got)
				}

				if got := *loopWaits; len(got) != 1 || got[0] < tt.hint {
					t.Errorf("loop waited %v, want one wait of at least %v", got, tt.hint)
				}

				return
			}

			// Every other case hands the response straight back.
			var rl *RateLimitError
			if !errors.As(first, &rl) {
				t.Fatalf("first call: %v, want a *RateLimitError", first)
			}

			if got := h.calls.Load(); got != 1 {
				t.Errorf("server saw %d requests, want 1 — the hint was over the loop's limit", got)
			}

			if len(*loopWaits) != 0 || len(clk.recorded()) != 0 {
				t.Errorf("waited %v in the loop and %v at the cooldown, want no wait at all",
					*loopWaits, clk.recorded())
			}

			if rl.Refused {
				t.Error("the first call's error says it was not sent, but it was")
			}

			if wantFast := tt.want != waitsForCooldown; rl.FailFast != wantFast {
				t.Errorf("FailFast = %v, want %v", rl.FailFast, wantFast)
			}

			_, second := api.Klines(t.Context(), q)

			switch tt.want {
			case waitsForCooldown:
				if second != nil {
					t.Fatalf("second call: %v, want it to wait and succeed", second)
				}

				if got := clk.recorded(); len(got) != 1 || got[0] != tt.hint {
					t.Errorf("the second call waited %v, want exactly the full %v", got, tt.hint)
				}

			case refused, refusedForever:
				var refusal *RateLimitError
				if !errors.As(second, &refusal) || !refusal.Refused {
					t.Fatalf("second call: %v, want a refusal", second)
				}

				if got := h.calls.Load(); got != 1 {
					t.Errorf("server saw %d requests, want the refused one never sent", got)
				}

				if got := lim.TokensAt(clk.Now()); got < KlinesWeight-1e-6 {
					t.Errorf("bucket holds %v after a refusal, want one request's worth left", got)
				}

				if tt.want == refusedForever {
					clk.advance(100 * 365 * 24 * time.Hour)

					if _, err := api.Klines(t.Context(), q); err == nil {
						t.Error("an unbounded cooldown expired")
					}

					return
				}

				// It lasts the full hint, and no longer.
				clk.advance(tt.hint - time.Second)

				if _, err := api.Klines(t.Context(), q); err == nil {
					t.Error("admitted a second before the cooldown ended")
				}

				clk.advance(time.Second)

				if _, err := api.Klines(t.Context(), q); err != nil {
					t.Errorf("refused after the full cooldown: %v", err)
				}

			case retriedInLoop:
			}
		})
	}
}

// dateIn renders an HTTP-date Retry-After d after start.
func dateIn(d time.Duration) func(time.Time) string {
	return func(start time.Time) string { return start.Add(d).UTC().Format(http.TimeFormat) }
}

// TestREST403PublishesTheHintItCarries is the advisory's case: a 403 that
// names its own delay waits that delay, not the floor reserved for one that
// does not.
func TestREST403PublishesTheHintItCarries(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		hint string
		want time.Duration
	}{
		{"with a usable hint", "20", 20 * time.Second},
		{"with no hint", "", DefaultMinCooldown},
		{"with a hint that will not parse", "later", DefaultMinCooldown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := &sequenceHandler{responses: []func(http.ResponseWriter){
				respond(http.StatusForbidden, tt.hint, "<html>Access denied</html>"),
			}}

			api, clk := newClockedTestAPI(t, h.ServeHTTP)
			q := KlineQuery{Symbol: "BTCUSDT", Interval: "1h"}

			_, err := api.Klines(t.Context(), q)

			var rl *RateLimitError
			if !errors.As(err, &rl) || rl.Status != http.StatusForbidden {
				t.Fatalf("err = %v, want a *RateLimitError for a 403", err)
			}

			if errors.Is(err, ErrBadRequest) {
				t.Error("a 403 is still reported as the caller's malformed request")
			}

			if rl.FailFast {
				t.Error("a short 403 was reported as fail-fast, so the chunk would not be retried")
			}

			if got := h.calls.Load(); got != 1 {
				t.Errorf("server saw %d requests; a 403 is not retried inside the loop", got)
			}

			if _, err := api.Klines(t.Context(), q); err != nil {
				t.Fatalf("second call: %v", err)
			}

			if got := clk.recorded(); len(got) != 1 || got[0] != tt.want {
				t.Errorf("the next request waited %v, want %v", got, tt.want)
			}
		})
	}
}

// TestRESTBanBarsLaterRequests: a 418 is reported at once, and when it names
// its length every later REST request is refused — as a ban, without being
// sent — for all of it.
func TestRESTBanBarsLaterRequests(t *testing.T) {
	t.Parallel()

	h := &sequenceHandler{responses: []func(http.ResponseWriter){
		respond(http.StatusTeapot, "120", `{"code":-1003,"msg":"Way too much request weight used; IP banned"}`),
	}}

	api, clk := newClockedTestAPI(t, h.ServeHTTP)
	q := KlineQuery{Symbol: "BTCUSDT", Interval: "1h"}

	if _, err := api.Klines(t.Context(), q); !errors.Is(err, ErrIPBanned) {
		t.Fatalf("first call: %v, want ErrIPBanned", err)
	}

	if got := h.calls.Load(); got != 1 {
		t.Fatalf("server saw %d requests; a ban is never retried", got)
	}

	clk.advance(119 * time.Second)

	if _, err := api.Klines(t.Context(), q); !errors.Is(err, ErrIPBanned) {
		t.Fatalf("a call during the ban: %v, want ErrIPBanned", err)
	}

	if got := h.calls.Load(); got != 1 {
		t.Errorf("server saw %d requests; a request during the ban was sent", got)
	}

	clk.advance(time.Second)

	if _, err := api.Klines(t.Context(), q); err != nil {
		t.Errorf("a call after the ban: %v", err)
	}
}

// TestRESTServerCooldownKeepsItsClassification: a 503 asking for longer than
// the loop waits is still Binance's failure, not a throttle — but its hint
// holds back the *next* caller the same way a throttle's does, waiting out a
// bounded one and refusing an over-budget one.
func TestRESTServerCooldownKeepsItsClassification(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		hint       time.Duration
		wantRefuse bool
	}{
		{"a bounded hint", 45 * time.Second, false},
		{"an over-budget hint", 10 * time.Minute, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := &sequenceHandler{responses: []func(http.ResponseWriter){
				respond(http.StatusServiceUnavailable, seconds(tt.hint),
					`{"code":-1001,"msg":"Internal error; unable to process your request."}`),
			}}

			api, clk := newClockedTestAPI(t, h.ServeHTTP)
			q := KlineQuery{Symbol: "BTCUSDT", Interval: "1h"}

			_, err := api.Klines(t.Context(), q)
			if !errors.Is(err, ErrServerError) || errors.Is(err, ErrRateLimited) {
				t.Fatalf("first caller: %v, want ErrServerError and not ErrRateLimited", err)
			}

			if got := h.calls.Load(); got != 1 {
				t.Errorf("server saw %d requests, want the over-cap 503 handed back at once", got)
			}

			// A second REST caller on the same API.
			_, err = api.Klines(t.Context(), q)

			if tt.wantRefuse {
				if !errors.Is(err, ErrServerError) || errors.Is(err, ErrRateLimited) {
					t.Fatalf("second caller: %v, want a refusal still classed as ErrServerError", err)
				}

				if got := h.calls.Load(); got != 1 {
					t.Errorf("server saw %d requests; the refused one was sent", got)
				}

				return
			}

			if err != nil {
				t.Fatalf("second caller: %v, want it to wait and succeed", err)
			}

			if got := clk.recorded(); len(got) != 1 || got[0] != tt.hint {
				t.Errorf("second caller waited %v, want exactly %v", got, tt.hint)
			}
		})
	}
}

// TestRESTThrottleIsReportedWithoutItsBody: a throttle response that sends its
// headers and then withholds its body must still be reported at once, with its
// cooldown in force. The body is closed unread — waiting for it would let a
// stalled WAF page hold a caller with no client timeout indefinitely.
func TestRESTThrottleIsReportedWithoutItsBody(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		hint   string
		want   error
		check  func(CooldownState) bool
	}{
		{
			name: "a 403", status: http.StatusForbidden, hint: "", want: ErrRateLimited,
			check: func(s CooldownState) bool { return !s.WaitUntil.IsZero() },
		},
		{
			name: "a 418 with a hint", status: http.StatusTeapot, hint: "120", want: ErrIPBanned,
			check: func(s CooldownState) bool { return !s.BanUntil.IsZero() },
		},
		{
			name: "a 429 asking for 90 s", status: http.StatusTooManyRequests, hint: "90", want: ErrRateLimited,
			check: func(s CooldownState) bool { return !s.RefuseUntil.IsZero() },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			release := make(chan struct{})

			api, _ := newClockedTestAPI(t, func(w http.ResponseWriter, r *http.Request) {
				if tt.hint != "" {
					w.Header().Set("Retry-After", tt.hint)
				}

				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte("<html>"))

				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}

				// The rest of the body never comes — until the test is over.
				select {
				case <-release:
				case <-r.Context().Done():
				}
			})

			// Registered after the server's own Close, so it runs first: the
			// handler must be released before Close waits for it.
			t.Cleanup(func() { close(release) })

			// A failure bound, not a measurement: a correct implementation
			// returns as soon as the headers are in.
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()

			_, err := api.Klines(ctx, KlineQuery{Symbol: "BTCUSDT", Interval: "1h"})

			if ctx.Err() != nil {
				t.Fatal("the call waited for a body that never came")
			}

			if !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}

			if got := api.Cooldown(); !tt.check(got) {
				t.Errorf("cooldown = %+v, want it in force", got)
			}
		})
	}
}

// TestRateLimitErrorMessages: the three things a REST throttle error can say
// that a bucket one never does.
func TestRateLimitErrorMessages(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  *RateLimitError
		want string
	}{
		{
			name: "a bucket 429 is unchanged",
			err:  &RateLimitError{Key: "k", RetryAfter: 5 * time.Second},
			want: `"k": rate limited, retry after 5s`,
		},
		{
			name: "a 403 names the firewall",
			err:  &RateLimitError{Key: "k", Status: http.StatusForbidden},
			want: `"k": HTTP 403 (web application firewall): rate limited`,
		},
		{
			name: "a refusal says it was not sent",
			err:  &RateLimitError{Refused: true, RetryAfter: 42 * time.Second},
			want: "rate limited: request not sent; cooldown has 42s left",
		},
		{
			name: "an unbounded hint is quoted rather than rounded",
			err:  &RateLimitError{Key: "k", Unbounded: true, Hint: "10000000000"},
			want: `"k": rate limited: Retry-After "10000000000" is longer than any delay this process can represent; ` +
				"no further REST request will be sent",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.err.Error(); got != tt.want {
				t.Errorf("Error() = %q\nwant      %q", got, tt.want)
			}
		})
	}
}
