package domain

import (
	"context"
	"sync"
)

// IndependentReader is an explicit host-side guarantee, never a model
// declaration. A plan must capture the authorized operation and its policy
// without performing it. Nil requires the ordinary ordered dispatch path.
type IndependentReader interface {
	Tool
	PrepareRead(argsJSON string) func(context.Context) Result
}

const maxParallelReads = 4

type readDecisionsKey struct{}

// PublishReadDecision preserves per-call hook event order. Only an admitted
// read with no active hooks defers its decision frames. Serial calls publish
// immediately. The worker owns its list until the join.
func PublishReadDecision(ctx context.Context, publish func()) {
	if queue, ok := ctx.Value(readDecisionsKey{}).(*[]func()); ok {
		*queue = append(*queue, publish)
		return
	}
	publish()
}

// RunToolBatch executes one model round. Only adjacent prepared reads can
// overlap. A barrier must finish and commit before the next plan is made.
// Admission and commit are ordered, including on cancellation. Workers own
// only their result slots and never touch the caller's history or budget.
func RunToolBatch[T any](ctx context.Context, count int, prepare func(int) func(context.Context) T, serial func(context.Context, int) T, commit func(context.Context, int, T) error) error {
	for first := 0; first < count; {
		if err := ctx.Err(); err != nil {
			return err
		}
		var plans [maxParallelReads]func(context.Context) T
		n := 0
		if first+1 < count {
			for n < len(plans) && first+n < count {
				if err := ctx.Err(); err != nil {
					return err
				}
				plans[n] = prepare(first + n)
				if plans[n] == nil {
					break
				}
				n++
			}
		}
		if n < 2 {
			if err := ctx.Err(); err != nil {
				return err
			}
			toolCtx := NextTool(ctx)
			if err := commit(toolCtx, first, serial(toolCtx, first)); err != nil {
				return err
			}
			first++
			continue
		}
		var calls [maxParallelReads]context.Context
		var decisions [maxParallelReads][]func()
		var results [maxParallelReads]T
		var wg sync.WaitGroup
		started := 0
		for i := range n {
			if ctx.Err() != nil {
				break
			}
			calls[i] = context.WithValue(NextTool(ctx), readDecisionsKey{}, &decisions[i])
			started++
			wg.Go(func() { results[i] = plans[i](calls[i]) })
		}
		wg.Wait()
		for i := range started {
			for _, publish := range decisions[i] {
				publish()
			}
			if err := commit(calls[i], first+i, results[i]); err != nil {
				return err
			}
		}
		first += started
	}
	return ctx.Err()
}
