package eino

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/zh/domain"
)

func TestSteeringDispatchRequiresExactMessageAndReportsErrorUnknown(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, nil)
	const sid = "steering-dispatch"
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	entries := testDispatchSteer(t, a, sid, root, "exact instruction")
	msg := entries[0].message
	tracker := &steeringDispatch{a: a, in: runInput{sessionID: sid, execID: root}, pending: make(map[*schema.Message]steeringEntry)}
	tracker.prepare(entries)
	// The real flow records dispatch only for the exact message object.
	tracker.dispatched(t.Context(), []*schema.Message{msg})
	tracker.observe(t.Context(), []*schema.Message{schema.UserMessage("exact instruction")}, true)
	msg.Content = "changed"
	tracker.observe(t.Context(), []*schema.Message{msg}, true)
	rows, err := a.st.Events(sid, "", 20)
	if err != nil || len(rows) != 2 {
		t.Fatalf("unproven request must not have a status: %+v, %v", rows, err)
	}
	msg.Content = "exact instruction"
	tracker.observe(t.Context(), []*schema.Message{msg}, false)
	rows, err = a.st.Events(sid, "", 20)
	if err != nil || len(rows) != 3 {
		t.Fatalf("expected unknown outcome after dispatch: %+v, %v", rows, err)
	}
	var event domain.TimelineEvent
	if err := json.Unmarshal([]byte(rows[2].Payload), &event); err != nil {
		t.Fatal(err)
	}
	if event.Steering == nil || event.Steering.SubmissionID != entries[0].id || event.Steering.Status != "unknown" {
		t.Fatalf("unexpected outcome: %+v", event.Steering)
	}
}

type failedSteeringModel struct{}

func (failedSteeringModel) Generate(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, errors.New("provider failure")
}

func (failedSteeringModel) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, errors.New("provider failure")
}

func TestSteeringDispatchModelOutcomes(t *testing.T) {
	for _, outcome := range []string{"stream-chunk", "stream-eof", "stream-error", "generate-error", "generate-cancel"} {
		t.Run(outcome, func(t *testing.T) {
			a := newADKDelegating(t, &routingGenerator{}, nil)
			root, err := a.st.EnsureSession("dispatch-"+outcome, "research")
			if err != nil {
				t.Fatal(err)
			}
			entries := testDispatchSteer(t, a, "dispatch-"+outcome, root, "instruction")
			msg := entries[0].message
			tracker := &steeringDispatch{a: a, in: runInput{sessionID: "dispatch-" + outcome, execID: root}, pending: make(map[*schema.Message]steeringEntry)}
			tracker.prepare(entries)
			u := usageModel{name: "fake/model", limit: 10000, st: newRunState(0), steering: tracker}
			if outcome == "generate-error" || outcome == "generate-cancel" {
				u.BaseModel = failedSteeringModel{}
				ctx := t.Context()
				if outcome == "generate-cancel" {
					var cancel context.CancelFunc
					ctx, cancel = context.WithCancel(ctx)
					cancel()
				}
				if _, err := u.Generate(ctx, []*schema.Message{msg}); err == nil {
					t.Fatal("expected model failure")
				}
			} else {
				reader, writer := schema.Pipe[*schema.Message](1)
				u.BaseModel = &slowStreamFixture{reader: reader}
				stream, err := u.Stream(t.Context(), []*schema.Message{msg})
				if err != nil {
					t.Fatal(err)
				}
				switch outcome {
				case "stream-chunk":
					writer.Send(&schema.Message{Role: schema.Assistant, Content: "response"}, nil)
				case "stream-error":
					writer.Send(nil, errors.New("stream failure"))
				}
				writer.Close()
				for {
					if _, err := stream.Recv(); err != nil {
						if outcome == "stream-eof" && !errors.Is(err, io.EOF) {
							t.Fatal(err)
						}
						break
					}
				}
			}
			rows, err := a.st.Events("dispatch-"+outcome, "", 10)
			if err != nil || len(rows) != 3 {
				t.Fatalf("outcomes: %+v, %v", rows, err)
			}
			// queued, then the in-flight record written as the request left, then
			// the terminal outcome once the provider answered or failed.
			statuses := make([]string, 0, 2)
			for _, row := range rows[1:] {
				var event domain.TimelineEvent
				if err := json.Unmarshal([]byte(row.Payload), &event); err != nil {
					t.Fatal(err)
				}
				if event.Steering == nil || event.Steering.SubmissionID != entries[0].id {
					t.Fatalf("unexpected outcome: %+v", event.Steering)
				}
				statuses = append(statuses, event.Steering.Status)
			}
			want := "unknown"
			if outcome == "stream-chunk" {
				want = "confirmed"
			}
			if statuses[0] != "dispatched" || statuses[1] != want {
				t.Fatalf("want [dispatched %s], got %v", want, statuses)
			}
		})
	}
}

func testDispatchSteer(t *testing.T, a *Adapter, session, root, text string) []steeringEntry {
	t.Helper()
	gate := &goalAdmission{}
	a.registerSteerAdmission(session, func() {}, gate, root, "root")
	if _, err := a.Steer(t.Context(), session, text); err != nil {
		t.Fatal(err)
	}
	entries := a.steers.Drain(steerQueueKey(session, gate))
	if len(entries) != 1 {
		t.Fatalf("expected one queued instruction: %+v", entries)
	}
	return entries
}
