// Package errkind shares cancellation classifications within this module.
package errkind

import (
	"context"
	"errors"
	"reflect"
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
}

func (e *contextInterruptionError) Unwrap() []error { return []error{e.error, e.status} }

// MarkContextInterruption records that err came from ctx ending. Call it
// where an operation fails, so later consumers can classify the error without
// consulting a context whose state may have changed.
func MarkContextInterruption(ctx context.Context, err error) error {
	status := ctx.Err()
	if status == nil {
		return err
	}
	// net/http can return a custom cause supplied through WithCancelCause.
	// Compare its identity without invoking an arbitrary Is method.
	cause := reflect.ValueOf(context.Cause(ctx))

	for current := err; current != nil; current = errors.Unwrap(current) {
		// Match from the context sentinel's side. An HTTP timeout can
		// advertise the same deadline sentinel via its Is method without
		// carrying it as a cause. The caller's deadline might even have
		// expired in the meantime, so its state alone cannot decide this.
		if errors.Is(status, current) || (cause.Comparable() && cause.Equal(reflect.ValueOf(current))) {
			return &contextInterruptionError{error: err, status: status}
		}
	}

	return err
}

// IsContextInterruption reports an error marked at the failing operation.
func IsContextInterruption(err error) bool {
	var interrupted *contextInterruptionError
	return errors.As(err, &interrupted)
}
