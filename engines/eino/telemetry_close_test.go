package eino

import (
	"strings"
	"sync"
	"testing"
	"time"

	"zbot/zh/domain"
)

// The stream pump may finish after its run has closed the event channel.
// Writers that race the close, and writers that arrive after it, must never
// send on the closed channel (a panic in the daemon); they still record.
func TestTelemetryNeverSendsAfterTheRunClosesItsStream(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, nil)
	root, err := a.st.EnsureSession("telemetry-close", "research")
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan domain.TimelineEvent, 1)
	tracker := newExecutionTelemetry(a, events, runInput{sessionID: "telemetry-close", execID: root}, newRunState(0))
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				tracker.phase(t.Context(), "model")
				tracker.emitSlow(t.Context(), "racing the close")
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		time.Sleep(time.Millisecond)
		tracker.markClosed()
		close(events)
	}()
	for range events {
	}
	wg.Wait()
	// Late writers: recorded durably, never sent.
	tracker.phase(t.Context(), "running")
	tracker.emitSlow(t.Context(), "after the close")
	rows, err := a.st.Events("telemetry-close", "", 2000)
	if err != nil {
		t.Fatal(err)
	}
	var after bool
	for _, row := range rows {
		if row.ID != "" && strings.Contains(row.Payload, "after the close") {
			after = true
		}
	}
	if !after {
		t.Fatal("a late observation must still be recorded durably")
	}
}
