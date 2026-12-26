package synthesis

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// observeSlowModel reports a pending provider call without cancelling it.
// Stop joins the observer before the terminal event can be written.
func (s *Service) observeSlowModel(ctx context.Context, events chan domain.TimelineEvent, sessionID, execID, model string) func() {
	ms := s.SlowObservationMS
	if ms <= 0 {
		ms = 60_000
	}
	observerCtx, cancel := context.WithCancel(ctx)
	started := time.Now()
	done := make(chan struct{})
	go func() {
		defer close(done)
		timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-observerCtx.Done():
			return
		case <-timer.C:
		}
		now := time.Now().UTC()
		event := domain.TimelineEvent{ID: fmt.Sprintf("evt-synthesis-wait-%d", now.UnixNano()), SessionID: sessionID, ExecutionID: execID, Agent: "root", Kind: domain.EventAgentStep, Text: fmt.Sprintf("Synthesis is still waiting for model %s (%s elapsed); the request remains in flight.", model, time.Since(started).Round(time.Millisecond)), Timestamp: now}
		payload, err := json.Marshal(event)
		if err != nil {
			return
		}
		writeCtx, stop := context.WithTimeout(observerCtx, 200*time.Millisecond)
		defer stop()
		if err = s.Store.AppendEventContext(writeCtx, store.Event{ID: event.ID, SessionID: sessionID, ExecutionID: execID, Kind: string(event.Kind), Payload: string(payload), CreatedAt: now.Format(time.RFC3339Nano)}); err != nil {
			return
		}
		if s.Bus != nil {
			_ = s.Bus.Publish(observerCtx, event) //nolint:errcheck // event is durable
		}
		select {
		case events <- event:
		default:
		}
	}()
	return func() { cancel(); <-done }
}
