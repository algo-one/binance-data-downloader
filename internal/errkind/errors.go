// Package errkind shares cancellation classifications within this module.
package errkind

import (
	"context"
	"errors"
	"net"
	"reflect"
	"sync/atomic"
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
	status := ContextStatus(ctx)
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
	request, isRequest := ctx.(*requestContext)
	independentTimeout := errors.Is(err, context.DeadlineExceeded) || containsTimeout(err)
	// A private cause wins even when another timeout is joined to it. The
	// sentinel fallback is weaker: cleanup can read Err after an independent
	// timeout, so it cannot override a timeout in the returned error.
	if contains(err) || (isRequest && request.observed.Load() && !independentTimeout && errors.Is(status, context.Canceled) && containsStatus(err, status)) {
		if parent, ok := ctx.Value(requestParentKey{}).(context.Context); ok {
			return &contextInterruptionError{error: err, status: parent.Err(), cause: context.Cause(parent)}
		}
		return &contextInterruptionError{error: err, status: status, cause: cause}
	}

	return err
}

// containsTimeout inspects every branch: url.Error itself implements net.Error,
// so errors.As alone can hide a timeout nested in a joined transport error.
func containsTimeout(err error) bool {
	if err == nil {
		return false
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return true
	}
	if many, ok := err.(interface{ Unwrap() []error }); ok {
		for _, child := range many.Unwrap() {
			if containsTimeout(child) {
				return true
			}
		}
	}
	return containsTimeout(errors.Unwrap(err))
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
	parent   context.Context
	observed atomic.Bool
}

// Deadline exposes the parent deadline without letting it cancel the child directly.
func (c *requestContext) Deadline() (time.Time, bool) { return c.parent.Deadline() }

// Err records a canceled status actually read from this request by its consumer.
// The status remains the standard sentinel; only the observation is private.
func (c *requestContext) Err() error {
	err := c.Context.Err()
	if err != nil {
		c.observed.Store(true)
	}
	return err
}

// ContextStatus checks status without making the classifier its own evidence.
func ContextStatus(ctx context.Context) error {
	if request, ok := ctx.(*requestContext); ok {
		return request.Context.Err()
	}
	return ctx.Err()
}

// IsRequestContext reports whether archive request origin tracking is active.
func IsRequestContext(ctx context.Context) bool {
	_, ok := ctx.(*requestContext)
	return ok
}

// TransportContext tracks status reads on the context net/http actually gives
// the transport, which can be a child made for Client.Timeout.
func TransportContext(original, actual context.Context) context.Context {
	request, ok := original.(*requestContext)
	if !ok {
		return actual
	}
	return &transportContext{Context: actual, request: request}
}

type transportContext struct {
	context.Context
	request *requestContext
}

// Err records a transport read of an ended request context.
func (c *transportContext) Err() error {
	err := c.Context.Err()
	cause := reflect.ValueOf(context.Cause(c.Context))
	requestCause := reflect.ValueOf(context.Cause(c.request.Context))
	if err != nil && cause.IsValid() && requestCause.IsValid() && cause.Comparable() && requestCause.Comparable() && cause.Equal(requestCause) {
		c.request.observed.Store(true)
	}
	return err
}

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

func containsStatus(err, status error) bool {
	if err == nil {
		return false
	}
	if reflect.ValueOf(err).Comparable() && reflect.ValueOf(err).Equal(reflect.ValueOf(status)) {
		return true
	}
	if many, ok := err.(interface{ Unwrap() []error }); ok {
		for _, child := range many.Unwrap() {
			if containsStatus(child, status) {
				return true
			}
		}
	}
	return containsStatus(errors.Unwrap(err), status)
}

// Interrupted explicitly records a decision stopped by the context, retaining
// the preceding diagnostic as well as the cancellation status.
func Interrupted(ctx context.Context, err error) error {
	return &contextInterruptionError{error: err, status: ctx.Err(), cause: context.Cause(ctx)}
}
