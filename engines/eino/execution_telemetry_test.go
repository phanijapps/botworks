package eino

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/zh/domain"
)

type noUsageGenerator struct{}

func (noUsageGenerator) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func TestExecutionTelemetryReplayAndUsage(t *testing.T) {
	for _, tc := range []struct {
		name, usage string
		gen         chatGenerator
	}{
		{"reported", "available", &routingGenerator{scripts: map[string][]fakeGenStep{"*": {{content: "done"}}}}},
		{"unreported", "unknown", noUsageGenerator{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newADKDelegating(t, tc.gen, nil)
			live := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: tc.name, Goal: "goal", Model: "prov/m1"}))
			rows, err := a.st.Events(tc.name, "", 100)
			if err != nil {
				t.Fatal(err)
			}
			durable := make(map[string]domain.TimelineEvent)
			for _, row := range rows {
				if row.Kind != string(domain.EventExecutionTelemetry) {
					continue
				}
				var event domain.TimelineEvent
				if err := json.Unmarshal([]byte(row.Payload), &event); err != nil {
					t.Fatal(err)
				}
				durable[event.ID] = event
			}
			var last *domain.ExecutionTelemetry
			seenModel := false
			for _, event := range live {
				if event.Kind != domain.EventExecutionTelemetry {
					continue
				}
				stored, ok := durable[event.ID]
				if !ok || stored.ExecutionID != event.ExecutionID || stored.ExecutionTelemetry == nil || stored.ExecutionTelemetry.Phase != event.ExecutionTelemetry.Phase {
					t.Fatalf("live telemetry missing from durable replay: %+v", event)
				}
				if event.ExecutionTelemetry.Phase == "model" {
					seenModel = true
				}
				last = event.ExecutionTelemetry
			}
			if !seenModel || last == nil || last.Phase != "completed" || last.UsageStatus != tc.usage {
				t.Fatalf("unexpected final telemetry: model=%t last=%+v", seenModel, last)
			}
			if _, ok := last.PhaseDurationsMS["model"]; !ok || last.ElapsedMS == nil {
				t.Fatalf("model duration and elapsed time must be recorded: %+v", last)
			}
			var phaseSum int64
			for _, duration := range last.PhaseDurationsMS {
				if duration < 0 {
					t.Fatalf("negative phase duration: %+v", last.PhaseDurationsMS)
				}
				phaseSum += duration
			}
			if phaseSum > *last.ElapsedMS {
				t.Fatalf("phases must not exceed execution wall time: %d > %d", phaseSum, *last.ElapsedMS)
			}
			if tc.usage == "available" && (last.TokensIn == nil || *last.TokensIn != 100 || last.TokensOut == nil || *last.TokensOut != 10) {
				t.Fatalf("incorrect completed usage: %+v", last)
			}
			if tc.usage == "unknown" && (last.TokensIn != nil || last.TokensOut != nil) {
				t.Fatalf("unknown usage must not be represented as zero: %+v", last)
			}
		})
	}
}

func TestExecutionTelemetryCancellationIsDurable(t *testing.T) {
	gen := &gateGen{entered: make(chan struct{}), gate: make(chan struct{})}
	a := newADKDelegating(t, gen, nil)
	ch := mustRun(t, a, domain.GoalRequest{SessionID: "telemetry-cancel", Goal: "goal", Model: "prov/m1"})
	<-gen.entered
	if err := a.Cancel(context.Background(), "telemetry-cancel"); err != nil {
		t.Fatal(err)
	}
	close(gen.gate)
	drainEvents(t, ch)
	rows, err := a.st.LatestExecutionEvents("telemetry-cancel", string(domain.EventExecutionTelemetry))
	if err != nil || len(rows) != 1 {
		t.Fatalf("latest telemetry: %v %v", rows, err)
	}
	for _, payload := range rows {
		var event domain.TimelineEvent
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			t.Fatal(err)
		}
		if event.ExecutionTelemetry == nil || event.ExecutionTelemetry.Phase != "cancelled" {
			t.Fatalf("cancellation must survive replay: %+v", event.ExecutionTelemetry)
		}
	}
}

func TestLegacyExecutionTelemetry(t *testing.T) {
	g := &routingGenerator{scripts: map[string][]fakeGenStep{"*": {{content: "done"}}}}
	a := newADKDelegating(t, g, nil)
	if err := a.SetLoop(LoopLegacy); err != nil {
		t.Fatal(err)
	}
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "legacy-telemetry", Goal: "goal", Model: "prov/m1"}))
	var last *domain.ExecutionTelemetry
	for _, event := range events {
		if event.ExecutionTelemetry != nil {
			last = event.ExecutionTelemetry
		}
	}
	if last == nil || last.Phase != "completed" || last.UsageStatus != "available" || last.TokensIn == nil || *last.TokensIn != 100 {
		t.Fatalf("legacy telemetry: %+v", last)
	}
}

func TestExecutionTelemetryIndependentOverlappingClocks(t *testing.T) {
	a := newADKDelegating(t, noUsageGenerator{}, nil)
	root, err := a.st.EnsureSession("overlap-telemetry", "research")
	if err != nil {
		t.Fatal(err)
	}
	first, err := a.st.CreateChildExecution("overlap-telemetry", root, "first")
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.st.CreateChildExecution("overlap-telemetry", root, "second")
	if err != nil {
		t.Fatal(err)
	}
	base := time.Now()
	current := base
	events := make(chan domain.TimelineEvent, 16)
	makeTracker := func(id string) *executionTelemetry {
		tracker := newExecutionTelemetry(a, events, runInput{sessionID: "overlap-telemetry", execID: id}, newRunState(0))
		tracker.started, tracker.phaseStart = base, base
		tracker.now = func() time.Time { return current }
		return tracker
	}
	x, y := makeTracker(first), makeTracker(second)
	x.phase(t.Context(), "running")
	y.phase(t.Context(), "running")
	current = base.Add(10 * time.Millisecond)
	x.phase(t.Context(), "model")
	y.phase(t.Context(), "model")
	current = base.Add(60 * time.Millisecond)
	y.phase(t.Context(), "completed")
	x.phase(t.Context(), "tool")
	current = base.Add(100 * time.Millisecond)
	x.phase(t.Context(), "completed")
	var got = map[string]*domain.ExecutionTelemetry{}
	for len(events) > 0 {
		event := <-events
		got[event.ExecutionID] = event.ExecutionTelemetry
	}
	if *got[first].ElapsedMS != 100 || got[first].PhaseDurationsMS["model"] != 50 || got[first].PhaseDurationsMS["tool"] != 40 ||
		*got[second].ElapsedMS != 60 || got[second].PhaseDurationsMS["model"] != 50 {
		t.Fatalf("overlapping executions must keep independent clocks: %+v %+v", got[first], got[second])
	}
}
