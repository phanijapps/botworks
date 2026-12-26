package server

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"zbot/daemon/chat"
	"zbot/daemon/connectorworker"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

func connectorAdmissionFixture(t *testing.T) (*Server, *submissionEngine, connectorworker.DispatchGoal, connectorworker.DispatchHooks) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "conversation.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	engine := &submissionEngine{db: db}
	s := &Server{db: db, chat: chat.New(db, nil, nil, nil, nil, nil, nil), engine: engine}
	return s, engine, connectorworker.DispatchGoal{Session: "connector-session", Agent: "lead", Ward: "fixture",
			Submission: "connector-acceptance", Text: "$other the provider's message"},
		connectorworker.DispatchHooks{
			Provisioned: func(string) error { return nil },
			Authorized:  func(commit func() error) error { return commit() },
		}
}

func TestConnectorAdmissionRecoversProvisioning(t *testing.T) {
	for _, attempt := range []string{"before marker", "after marker"} {
		t.Run(attempt, func(t *testing.T) {
			s, engine, goal, hooks := connectorAdmissionFixture(t)
			if attempt == "before marker" {
				hooks.Provisioned = func(string) error { return errors.New("ledger write interrupted") }
			} else {
				hooks.Provisioned = func(id string) error { goal.ProvisionedSession = id; return nil }
				engine.fail.Store(true)
			}
			result, err := s.AdmitConnectorGoal(t.Context(), goal, hooks)
			if result.Run != "" || engine.admissions.Load() != 0 {
				t.Fatalf("unexpected admission on failed startup: %+v %v", result, err)
			}
			if attempt == "before marker" && err == nil {
				t.Fatal("provisioning storage error was ignored")
			}
			sess, err := s.db.Session(goal.Session)
			if err != nil || sess == nil || !matchesConnectorSession(sess, goal.Agent, goal.Ward) {
				t.Fatalf("ordinary session shell missing or wrong: %+v %v", sess, err)
			}
			hooks.Provisioned = func(id string) error { goal.ProvisionedSession = id; return nil }
			result, err = s.AdmitConnectorGoal(t.Context(), goal, hooks)
			if err != nil || result.Run != "fixture-run" || engine.admissions.Load() != 1 {
				t.Fatalf("did not recover the provisioned session: %+v %v", result, err)
			}
			if err := s.db.FinishSubmittedExecution(t.Context(), "exec-root-"+goal.Session, result.Run, "completed", "", 0, 0); err != nil {
				t.Fatal(err)
			}
			hooks.Authorized = func(func() error) error { return connectorworker.ErrDispatchRevoked }
			if recovered, err := s.AdmitConnectorGoal(t.Context(), goal, hooks); err != nil || recovered.Run != result.Run || recovered.Status != "completed" {
				t.Fatalf("keyed recovery was gated by route changes: %+v %v", recovered, err)
			}
		})
	}
}

func TestConnectorAdmissionRejectsMismatchAndBusyLease(t *testing.T) {
	s, engine, goal, hooks := connectorAdmissionFixture(t)
	if err := s.db.CreateResearchSession(goal.Session, "", "other", goal.Ward); err != nil {
		t.Fatal(err)
	}
	release, ok := s.chat.TrySessionLease(goal.Session)
	if !ok {
		t.Fatal("could not take the ordinary chat lease")
	}
	result, err := s.AdmitConnectorGoal(t.Context(), goal, hooks)
	release()
	if err != nil || result.Status != "" {
		t.Fatalf("busy event should stay queued: %+v %v", result, err)
	}
	result, err = s.AdmitConnectorGoal(t.Context(), goal, hooks)
	if err != nil || result.Status != "cancelled" || result.Code != "route_revoked" || engine.admissions.Load() != 0 {
		t.Fatalf("assigned another agent's session: %+v %v", result, err)
	}
}

func TestConnectorAdmissionDoesNotRecreateDeletedWork(t *testing.T) {
	for _, scenario := range []struct {
		name, beforeDelete, want string
		recreate                 bool
	}{
		{name: "deleted before settlement", want: "cancelled"},
		{name: "replaced", want: "cancelled", recreate: true},
		{name: "completed", beforeDelete: "completed", want: "completed"},
		{name: "failed", beforeDelete: "failed", want: "failed"},
		{name: "interrupted", beforeDelete: "interrupted", want: "interrupted"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			s, engine, goal, hooks := connectorAdmissionFixture(t)
			hooks.Provisioned = func(id string) error { goal.ProvisionedSession = id; return nil }
			result, err := s.AdmitConnectorGoal(t.Context(), goal, hooks)
			if err != nil || result.Run == "" || goal.ProvisionedSession == "" {
				t.Fatalf("expected an admission and a durable session marker: %+v %v", result, err)
			}
			release := awaitConnectorSessionLease(t, s, goal.Session)
			if scenario.beforeDelete != "" {
				if scenario.beforeDelete == "completed" {
					if _, err := s.db.AppendSubmissionAnswer(result.Run, store.Message{
						ID: "answer", SessionID: goal.Session, ExecutionID: "exec-root-" + goal.Session,
						Role: "assistant", Content: "eligible answer before deletion", Agent: goal.Agent,
					}); err != nil {
						t.Fatal(err)
					}
				}
				if err := s.db.FinishSubmittedExecution(t.Context(), "exec-root-"+goal.Session, result.Run, scenario.beforeDelete, "", 0, 0); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.db.DeleteWardSession(goal.Session); err != nil {
				t.Fatal(err)
			}
			release()
			if scenario.recreate {
				if err := s.db.CreateResearchSession(goal.Session, "", goal.Agent, goal.Ward); err != nil {
					t.Fatal(err)
				}
			}
			row, err := s.db.ReadGoalSubmission(goal.Session, goal.Submission)
			if err != nil || row != nil {
				t.Fatalf("deletion did not erase the keyed receipt: %+v %v", row, err)
			}
			// The ledger never observed the run ID. The compact evidence
			// must survive deletion of the conversation and keyed receipt.
			result, err = s.AdmitConnectorGoal(t.Context(), goal, hooks)
			if err != nil || result.Status != scenario.want || result.Run != "fixture-run" || result.ReplyEligible || engine.admissions.Load() != 1 {
				t.Fatalf("deleted admission had the wrong outcome or was replayed: %+v %v", result, err)
			}
			if scenario.beforeDelete == "" && result.Code != "session_removed" {
				t.Fatalf("unsettled deleted admission lost its removal reason: %+v", result)
			}
			session, err := s.db.Session(goal.Session)
			if err != nil || (session != nil) != scenario.recreate {
				t.Fatalf("unexpected session after recovery: %+v %v", session, err)
			}
		})
	}
}

type connectorBarrierEngine struct {
	*submissionEngine
	beforeCommit func()
}

func (e connectorBarrierEngine) RunGoal(ctx context.Context, goal domain.GoalRequest) (<-chan domain.TimelineEvent, error) {
	e.beforeCommit()
	return e.submissionEngine.RunGoal(ctx, goal)
}

func TestConnectorAdmissionChecksAuthorityAtKeyedCommit(t *testing.T) {
	s, engine, goal, hooks := connectorAdmissionFixture(t)
	var revoked bool
	s.engine = connectorBarrierEngine{engine, func() { revoked = true }}
	hooks.Authorized = func(commit func() error) error {
		if revoked {
			return connectorworker.ErrDispatchRevoked
		}
		return commit()
	}
	result, err := s.AdmitConnectorGoal(t.Context(), goal, hooks)
	if err != nil || result.Status != "cancelled" || result.Code != "route_revoked" || engine.admissions.Load() != 0 {
		t.Fatalf("revoked work reached keyed admission: %+v %v", result, err)
	}
}

func awaitConnectorSessionLease(t *testing.T, s *Server, session string) func() {
	t.Helper()
	for end := time.Now().Add(time.Second); time.Now().Before(end); {
		if release, ok := s.chat.TrySessionLease(session); ok {
			return release
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("session lease did not drain")
	return nil
}

func TestConnectorAdmissionSettlesMissingTerminalWrite(t *testing.T) {
	s, engine, goal, hooks := connectorAdmissionFixture(t)
	result, err := s.AdmitConnectorGoal(t.Context(), goal, hooks)
	if err != nil || result.Status != "running" {
		t.Fatalf("initial keyed result: %+v %v", result, err)
	}
	// The fake admitted a real keyed row, then drained without persisting
	// its terminal write, as if the store was temporarily unavailable.
	release := awaitConnectorSessionLease(t, s, goal.Session)
	if running, err := s.AdmitConnectorGoal(t.Context(), goal, hooks); err != nil || running.Status != "running" {
		t.Fatalf("repair ran before the session lease was available: %+v %v", running, err)
	}
	release()
	repaired, err := s.AdmitConnectorGoal(t.Context(), goal, hooks)
	if err != nil || repaired.Status != "interrupted" || repaired.Run != result.Run || engine.admissions.Load() != 1 {
		t.Fatalf("missing terminal write was not repaired in place: %+v %v", repaired, err)
	}
}

func TestGoalAdmissionLocksAllowIndependentSessions(t *testing.T) {
	var locks goalSubmissionLocks
	// These IDs previously occupied the same striped admission lock.
	release := locks.acquire("session-8")
	defer release()
	independent := make(chan struct{})
	go func() {
		unlock := locks.acquire("session-24")
		unlock()
		close(independent)
	}()
	select {
	case <-independent:
	case <-time.After(time.Second):
		t.Fatal("an unrelated session waited for the first session's admission lock")
	}
}
