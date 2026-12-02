// Package errkind shares cancellation classifications within this module.
package errkind

import (
	"context"
	"errors"
	"reflect"
	"time"
)

// ErrForeignCacheCancellation marks a cache load that ran out of retries
// because its leaders' contexts ended. The last leader's error is also
// wrapped, so the CLI needs this sentinel to distinguish it from Ctrl-C.
var ErrForeignCacheCancellation = errors.New("other callers' cancellations")

type contextInterruptionError struct {
	error
	// Preserve the standard context status when the operation returned a
	// custom cause, so callers can still check Canceled or DeadlineExceeded.
	status error
	cause  error
}

func (e *contextInterruptionError) Unwrap() []error {
	var out []error
	for _, err := range []error{e.error, e.status, e.cause} {
		if err != nil {
			out = append(out, err)
		}
	}
	return out
}

// MarkContextInterruption records that err came from ctx ending. Call it
// where an operation fails, so later consumers can classify the error without
// consulting a context whose state may have changed.
func MarkContextInterruption(ctx context.Context, err error) error {
	if IsContextInterruption(err) {
		return err
	}
	status := ctx.Err()
	if status == nil {
		return err
	}
	// Walk both ordinary and joined errors. Do not invoke an arbitrary Is
	// method: a timeout can match a context sentinel without originating there.
	causeContext := ctx
	if request, ok := ctx.(*requestContext); ok {
		causeContext = request.Context
	}
	cause := context.Cause(causeContext)
	var contains func(error) bool
	contains = func(current error) bool {
		if current == nil {
			return false
		}
		v := reflect.ValueOf(current)
		c := reflect.ValueOf(cause)
		if v.IsValid() && c.IsValid() && v.Comparable() && c.Comparable() && v.Equal(c) {
			return true
		}
		if many, ok := current.(interface{ Unwrap() []error }); ok {
			for _, child := range many.Unwrap() {
				if contains(child) {
					return true
				}
			}
		}
		return contains(errors.Unwrap(current))
	}
	// Only the private cause establishes that the transport failed because of
	// this request. Reading Err during cleanup is not evidence of origin.
	if contains(err) {
		if parent, ok := ctx.Value(requestParentKey{}).(context.Context); ok {
			return &contextInterruptionError{error: err, status: parent.Err(), cause: context.Cause(parent)}
		}
		return &contextInterruptionError{error: err, status: status, cause: cause}
	}

	return err
}

// IsRequestContext reports whether private archive cancellation tracking is active.
func IsRequestContext(ctx context.Context) bool {
	_, ok := ctx.(*requestContext)
	return ok
}

// MarkHTTP2Cancellation handles the standard HTTP/2 transport's canonical
// cancellation error, which loses the request's private cancellation cause.
// Callers must first establish that the error came from that transport.
func MarkHTTP2Cancellation(ctx context.Context, err error) error {
	request, ok := ctx.(*requestContext)
	if !ok || err != context.Canceled { //nolint:errorlint // Only the exact standard transport sentinel establishes origin.
		return err
	}
	if _, ok := context.Cause(request.Context).(*requestCancellationError); !ok { //nolint:errorlint // The private cause itself must be present.
		return err
	}
	return Interrupted(ctx, err)
}

// IsContextInterruption reports an error marked at the failing operation.
func IsContextInterruption(err error) bool {
	var interrupted *contextInterruptionError
	return errors.As(err, &interrupted)
}

// requestParentKey keeps the original status and cause outside the transport's
// private cancellation token.
type requestParentKey struct{}
type requestCancellationError struct{ status error }
type requestContext struct {
	context.Context
	parent context.Context
}

// Deadline exposes the parent deadline without letting it cancel the child directly.
func (c *requestContext) Deadline() (time.Time, bool) { return c.parent.Deadline() }

func (e *requestCancellationError) Error() string {
	return e.status.Error()
}

// RequestContext forwards cancellation with a unique cause while retaining the parent
// deadline for transports. A transport's independent deadline therefore cannot be mistaken
// for the parent's deadline, even if its result arrives after the parent ends.
func RequestContext(parent context.Context) (context.Context, func()) {
	base := context.WithValue(context.WithoutCancel(parent), requestParentKey{}, parent)
	ctx, cancel := context.WithCancelCause(base)
	stop := context.AfterFunc(parent, func() { cancel(&requestCancellationError{status: parent.Err()}) })
	if parent.Err() != nil {
		cancel(&requestCancellationError{status: parent.Err()})
	}
	return &requestContext{Context: ctx, parent: parent}, func() { stop(); cancel(nil) }
}

// Interrupted explicitly records a decision stopped by the context, retaining
// the preceding diagnostic as well as the cancellation status.
func Interrupted(ctx context.Context, err error) error {
	if parent, ok := ctx.Value(requestParentKey{}).(context.Context); ok {
		return &contextInterruptionError{error: err, status: parent.Err(), cause: context.Cause(parent)}
	}
	return &contextInterruptionError{error: err, status: ctx.Err(), cause: context.Cause(ctx)}
}
