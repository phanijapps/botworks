package eino

import (
	"context"
	"encoding/json"
	"runtime"
	"testing"
	"time"

	"zbot/zh/domain"
)

func TestSteerBlockedWriteDoesNotBlockOtherSession(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, nil)
	root, err := a.st.EnsureSession("blocked-steer", "research")
	if err != nil {
		t.Fatal(err)
	}
	gate := &goalAdmission{}
	a.registerSteerAdmission("blocked-steer", func() {}, gate, root, "root")
	cancelled := make(chan struct{})
	a.registerSteerAdmission("other-session", func() { close(cancelled) }, &goalAdmission{}, "other-root", "root")
	db := a.st.DB()
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	before := db.Stats().WaitCount
	done := make(chan error, 1)
	go func() { _, err := a.Steer(t.Context(), "blocked-steer", "finish sooner"); done <- err }()
	deadline := time.After(5 * time.Second)
	for db.Stats().WaitCount == before {
		select {
		case err := <-done:
			t.Fatalf("steer finished before write was blocked: %v", err)
		case <-deadline:
			t.Fatal("steer did not reach the blocked database write")
		default:
			runtime.Gosched()
		}
	}
	responsive := make(chan bool, 1)
	go func() {
		live := a.IsLive("other-session")
		_ = a.Cancel(t.Context(), "other-session")
		responsive <- live
	}()
	select {
	case live := <-responsive:
		if !live {
			t.Fatal("other run should be live")
		}
	case <-time.After(time.Second):
		t.Fatal("blocked steer delayed another session")
	}
	select {
	case <-cancelled:
	default:
		t.Fatal("other session was not cancelled")
	}
	// A new run can replace the old one while the old acceptance is pending.
	// Old cleanup must wait for acceptance and must not remove the new run.
	newGate := &goalAdmission{}
	a.registerSteerAdmission("blocked-steer", func() {}, newGate, root, "root")
	cleaned := make(chan struct{})
	go func() {
		a.releaseSteerAdmission(context.Background(), runInput{sessionID: "blocked-steer", execID: root, admission: gate}) // ctx-ok: test cleanup
		close(cleaned)
	}()
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	select {
	case <-cleaned:
	case <-time.After(5 * time.Second):
		t.Fatal("old run cleanup did not finish")
	}
	if !a.IsLive("blocked-steer") || a.steers.Len(steerQueueKey("blocked-steer", newGate)) != 0 {
		t.Fatal("old steering or cleanup affected the replacement run")
	}
	events, err := a.st.Events("blocked-steer", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	var queued, undelivered string
	for _, event := range events {
		var payload domain.TimelineEvent
		if err := json.Unmarshal([]byte(event.Payload), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Steering == nil {
			continue
		}
		switch payload.Steering.Status {
		case "queued":
			queued = payload.Steering.SubmissionID
		case "undelivered":
			undelivered = payload.Steering.SubmissionID
		}
	}
	if queued == "" || queued != undelivered {
		t.Fatalf("old steer outcomes are not correlated: queued=%q undelivered=%q", queued, undelivered)
	}
}
