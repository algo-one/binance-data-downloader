package errkind

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

type sliceError []string

func (s sliceError) Error() string { return fmt.Sprint([]string(s)) }

func TestRequestCancellationOrigin(t *testing.T) {
	for _, tc := range []struct {
		name        string
		cause       error
		independent bool
	}{
		{name: "joined cancellation", cause: sliceError{"leader"}},
		{name: "independent deadline", independent: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent, cancelParent := context.WithCancelCause(context.Background())
			ctx, cancel := RequestContext(parent)
			defer cancel()
			diagnostic := errors.New("transport diagnostic")
			cancelParent(tc.cause)
			<-ctx.Done()
			var failure error
			if tc.independent {
				failure = fmt.Errorf("transport: %w", context.DeadlineExceeded)
			} else {
				failure = errors.Join(ctx.Err(), diagnostic)
			}
			got := MarkContextInterruption(ctx, failure)
			if IsContextInterruption(got) == tc.independent {
				t.Fatalf("wrong origin: %v", got)
			}
			if !tc.independent && (!errors.Is(got, diagnostic) || !errors.Is(got, context.Canceled)) {
				t.Fatalf("lost causes: %v", got)
			}
		})
	}
}
