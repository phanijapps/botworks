package eino

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/cloudwego/eino/schema"
)

// modelCallTimeout distinguishes an individual provider deadline from the
// enclosing run deadline; no tool or request is retried automatically.
type modelCallTimeout struct{ duration time.Duration }

func (e *modelCallTimeout) Error() string {
	return fmt.Sprintf("model request timed out after %s", e.duration)
}
func (e *modelCallTimeout) Unwrap() error { return context.DeadlineExceeded }

func boundedModelCall(ctx context.Context, timeoutMS int, call func(context.Context) (*schema.Message, error)) (*schema.Message, error) {
	if timeoutMS <= 0 {
		out, err := call(ctx)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return checkModelResult(out, err)
	}
	duration := time.Duration(timeoutMS) * time.Millisecond
	requestCtx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()
	out, err := call(requestCtx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if ctx.Err() == nil && errors.Is(requestCtx.Err(), context.DeadlineExceeded) {
		return nil, &modelCallTimeout{duration: duration}
	}
	return checkModelResult(out, err)
}

func checkModelResult(out *schema.Message, err error) (*schema.Message, error) {
	if out == nil && err == nil {
		return nil, errors.New("model returned an empty response")
	}
	return out, err
}
