package domain

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

func TestToolBatchOrderedReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const count = 11
		var started, finished, committed []int
		launch := make(chan int, count)
		done := make(chan int, count)
		var release [count]chan struct{}
		for i := range release {
			release[i] = make(chan struct{})
		}
		end := make(chan error, 1)
		go func() {
			end <- RunToolBatch(t.Context(), count, func(i int) func(context.Context) int {
				if i == 4 || i == 9 {
					return nil
				}
				return func(context.Context) int {
					launch <- i
					<-release[i]
					done <- i
					return i
				}
			}, func(_ context.Context, i int) int {
				if len(committed) != i {
					t.Errorf("barrier crossed at %d", i)
				}
				return i
			}, func(_ context.Context, i, value int) error {
				if i != value {
					t.Errorf("mismatched slot %d", i)
				}
				committed = append(committed, i)
				return nil
			})
		}()
		for _, first := range []int{0, 5} {
			synctest.Wait()
			if len(launch) != 4 {
				t.Fatal("overlap or cap", len(launch))
			}
			for range 4 {
				started = append(started, <-launch)
			}
			for i := first + 3; i >= first; i-- {
				close(release[i])
				finished = append(finished, <-done)
			}
		}
		if err := <-end; err != nil {
			t.Fatal(err)
		}
		slices.Sort(started)
		if !slices.Equal(started, []int{0, 1, 2, 3, 5, 6, 7, 8}) || !slices.Equal(finished, []int{3, 2, 1, 0, 8, 7, 6, 5}) || !slices.Equal(committed, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10}) {
			t.Fatal(started, finished, committed)
		}
	})
}

func TestToolBatchCancellationDuringAdmission(t *testing.T) {
	for _, first := range []bool{true, false} {
		ctx, cancel := context.WithCancel(t.Context())
		err := RunToolBatch(ctx, 3, func(i int) func(context.Context) int {
			if i == 0 && !first {
				return func(context.Context) int { t.Fatal("operation started"); return 0 }
			}
			cancel()
			return nil
		}, func(context.Context, int) int { t.Fatal("started after cancellation"); return 0 },
			func(context.Context, int, int) error { t.Fatal("unexpected commit"); return nil })
		cancel()
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
}

func TestToolBatchCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var started atomic.Int32
		var saved []int
		finished := make(chan error, 1)
		go func() {
			finished <- RunToolBatch(ctx, 8, func(i int) func(context.Context) int {
				return func(ctx context.Context) int {
					started.Add(1)
					<-ctx.Done()
					return i
				}
			}, func(context.Context, int) int { t.Error("unexpected serial call"); return -1 },
				func(_ context.Context, i, value int) error { saved = append(saved, value); return nil })
		}()
		synctest.Wait()
		cancel()
		if err := <-finished; !errors.Is(err, context.Canceled) || !slices.Equal(saved, []int{0, 1, 2, 3}) || started.Load() != 4 {
			t.Fatal(err, saved, started.Load())
		}
	})
}
