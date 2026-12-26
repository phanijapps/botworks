package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"zbot/zh/domain"
)

func jobFixture(t *testing.T, s *Store) JobReceipt {
	t.Helper()
	id, err := s.EnsureSession("session", "research")
	if err != nil {
		t.Fatal(err)
	}
	return JobReceipt{ManagedJob: domain.ManagedJob{ID: "job-1", ExecutionID: id}, SessionID: "session", AttemptID: "attempt", CallID: "call", Fingerprint: "same"}
}

func TestJobConcurrentReceipt(t *testing.T) {
	s := openMem(t)
	seed := jobFixture(t, s)
	var wg sync.WaitGroup
	var launches atomic.Int32
	ids := make(chan string, 20)
	for i := range 20 {
		wg.Go(func() {
			j := seed
			j.ID = fmt.Sprintf("job-%d", i)
			receipt, first, err := s.AdmitJob(j)
			if err != nil {
				t.Error(err)
				return
			}
			if first {
				launches.Add(1)
			}
			ids <- receipt.ID
		})
	}
	wg.Wait()
	close(ids)
	if launches.Load() != 1 {
		t.Fatal(launches.Load())
	}
	var id string
	for got := range ids {
		if id != "" && got != id {
			t.Fatal("conflicting IDs")
		}
		id = got
	}
	seed.ID = "new"
	seed.Fingerprint = "other"
	if _, _, err := s.AdmitJob(seed); !errors.Is(err, domain.ErrJobUnavailable) {
		t.Fatal(err)
	}
	seed.CallID = "second"
	if _, fresh, err := s.AdmitJob(seed); err != nil || !fresh {
		t.Fatal(err)
	}
	if _, err := s.ReadJob("another", id); !errors.Is(err, domain.ErrJobUnavailable) {
		t.Fatal(err)
	}
	if err := s.DeleteWardSession(seed.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadJob(seed.SessionID, id); !errors.Is(err, domain.ErrJobUnavailable) {
		t.Fatal(err)
	}
}

func TestJobCrashRecovery(t *testing.T) {
	old := daemonID
	t.Cleanup(func() { SetDaemonID(old) })
	SetDaemonID("original")
	path := filepath.Join(t.TempDir(), "db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	seed := jobFixture(t, s)
	for i, state := range []string{domain.JobAccepted, domain.JobRunning, domain.JobCancelling, domain.JobSucceeded} {
		seed.ID = fmt.Sprintf("job-%d", i)
		seed.CallID = seed.ID
		j, ok, err := s.AdmitJob(seed)
		if !ok || err != nil {
			t.Fatal(err)
		}
		if state != domain.JobAccepted {
			j, err = s.AdvanceJob(j, domain.JobRunning, 1, 0)
			if err != nil {
				t.Fatal(err)
			}
		}
		if state == domain.JobCancelling || state == domain.JobSucceeded {
			if _, err = s.AdvanceJob(j, state, 5, 1); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	SetDaemonID("restart")
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	for range 2 {
		if _, err := s.SweepOrphans("restart"); err != nil {
			t.Fatal(err)
		}
	}
	for i, state := range []string{domain.JobInterrupted, domain.JobInterrupted, domain.JobInterrupted, domain.JobSucceeded} {
		j, err := s.ReadJob(seed.SessionID, fmt.Sprintf("job-%d", i))
		if err != nil || j.Status != state {
			t.Fatal(j, err)
		}
		if _, err := s.AdvanceJob(j, domain.JobFailed, 10, 0); !errors.Is(err, domain.ErrJobUnavailable) {
			t.Fatal(err)
		}
	}
	events, err := s.Events(seed.SessionID, "", 50)
	if err != nil || len(events) != 12 {
		t.Fatal(len(events), err)
	}
}

func TestJobEventRollback(t *testing.T) {
	s := openMem(t)
	seed := jobFixture(t, s)
	j, _, err := s.AdmitJob(seed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER fail_event BEFORE INSERT ON timeline_events BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdvanceJob(j, domain.JobRunning, 1, 0); err == nil {
		t.Fatal("expected failure")
	}
	got, err := s.ReadJob(j.SessionID, j.ID)
	if err != nil || got != j {
		t.Fatal(got, err)
	}
	seed.CallID, seed.ID = "other", "job-2"
	if _, _, err := s.AdmitJob(seed); err == nil {
		t.Fatal("accepted without event")
	}
	if _, err := s.ReadJob(seed.SessionID, seed.ID); !errors.Is(err, domain.ErrJobUnavailable) {
		t.Fatal(err)
	}
}

func TestJobClearRemovesReceipt(t *testing.T) {
	s := openMem(t)
	seed := jobFixture(t, s)
	j, _, err := s.AdmitJob(seed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdvanceJob(j, domain.JobFailed, 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearSession(seed.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadJob(seed.SessionID, j.ID); !errors.Is(err, domain.ErrJobUnavailable) {
		t.Fatal(err)
	}
	// A subscriber that stayed connected across a clear must still
	// receive the next job, even if its last event's row disappeared.
	seed.CallID, seed.ID = "next", "job-2"
	next, accepted, err := s.AdmitJob(seed)
	if err != nil || !accepted {
		t.Fatal(err)
	}
	events, err := s.Events(seed.SessionID, j.JobEvent().ID, 10)
	if err != nil || len(events) != 1 || events[0].ID != next.JobEvent().ID {
		t.Fatal("missing next job after clear", err)
	}
}
