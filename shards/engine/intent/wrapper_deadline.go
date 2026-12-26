package intent

import (
	"context"
	"time"
)

// deadlineContext returns ownership of cancellation to the run stream.
func deadlineContext(ctx context.Context, deadline time.Time) (context.Context, context.CancelFunc) {
	return context.WithDeadline(ctx, deadline)
}
