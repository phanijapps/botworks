package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	apigen "zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/registry"
	zbotstore "zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

// CreateGoal starts a goal run (engine-backed).
func (s *Server) CreateGoal(w http.ResponseWriter, r *http.Request) {
	var req apigen.GoalRequest
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	if strings.TrimSpace(req.Goal) == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "goal must not be empty")
		return
	}
	budget, err := goalBudget(req.Budget)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}

	// Model precedence: request > agent spec > refuse.
	modelRef := ""
	if req.Model != nil && *req.Model != "" {
		modelRef = *req.Model
	}

	var sessionID string
	if req.SessionId != nil && *req.SessionId != "" {
		sessionID = *req.SessionId
	} else {
		// Allocate before admission, including for an unnamed goal that
		// may become ward-bound while it runs.
		sessionID = fmt.Sprintf("goal-%d-%d", time.Now().UnixNano(), sessionCounter.Add(1))
	}

	agent := ""
	if req.Agent != nil && *req.Agent != "" {
		agent = *req.Agent
	}

	release := func() {}
	if s.chat != nil {
		var ok bool
		release, ok = s.chat.TrySessionLease(sessionID)
		if !ok {
			writeError(w, http.StatusConflict, "session_busy", "the named session is busy")
			return
		}
	}
	events, err := s.engine.RunGoal(r.Context(), domain.GoalRequest{
		SessionID: sessionID, Goal: req.Goal, Agent: agent, Model: modelRef, Budget: budget,
	})
	if err != nil {
		release()
		writeGoalAdmissionError(w, err)
		return
	}
	// Drain the run's channel daemon-side: the durable path is
	// persist+publish (inside the engine/wrapper), and an undrained
	// channel would backpressure the run's emit loop (its buffer
	// fills). The SSE endpoint reads from the store+bus, not here.
	go drainGoal(events, release)

	writeJSON(w, http.StatusCreated, apigen.Session{
		Id: apigen.Id(sessionID), Status: apigen.SessionStatusRunning,
		IsWarden:  zbotstore.IsWardenID(sessionID),
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	})
}

func writeGoalAdmissionError(w http.ResponseWriter, err error) {
	switch msg := err.Error(); {
	case strings.Contains(msg, "no model selected"), strings.Contains(msg, "invalid model"):
		writeError(w, http.StatusBadRequest, "model_required", msg)
	case errors.Is(err, registry.ErrAgentAssignment):
		writeError(w, http.StatusBadRequest, "agent_assignment", msg)
	case strings.Contains(msg, "unknown agent"):
		writeError(w, http.StatusBadRequest, "unknown_agent", msg)
	case strings.Contains(msg, "agent command requires a prompt"):
		writeError(w, http.StatusBadRequest, "invalid_request", msg)
	default:
		writeError(w, http.StatusBadGateway, "engine_failure", msg)
	}
}

// sessionCounter stamps unique research-session ids.
var sessionCounter atomic.Uint64

// sessionStatus derives the contract status from the row: a session
// with no messages yet is `created` (a fresh shell); anything with a
// transcript is `completed` (live-run liveness arrives with run-state
// surfacing — the Continue endpoint already answers 409 when idle).
func sessionStatus(hasMessages bool, executionStatus string) apigen.SessionStatus {
	if executionStatus == "partial" {
		return apigen.SessionStatusPartial
	}
	if hasMessages {
		return apigen.SessionStatusCompleted
	}
	return apigen.SessionStatusCreated
}

// refreshActiveRuns re-reads the live-run set (call before listing).
// The durable row is reconciled against the engine's truth FIRST: a root
// execution still 'running' with no live run is a ghost (its run died or
// was abandoned before the engine owned it) and is closed here, so the
// run flag below never reports a dead session as working.
func (s *Server) refreshActiveRuns() {
	if s.db == nil {
		return
	}
	if s.engine != nil {
		// Best effort and panic-isolated: the roster is the most-read
		// endpoint and must never be taken down by the reconcile (an
		// engine whose IsLive is not usable must not break listing). The
		// next read retries; the boot sweep is the final backstop.
		func() {
			defer func() { _ = recover() }()                                             //nolint:errcheck // the row stays 'running'; the next read retries
			_, _ = s.db.ReconcileGhostRuns(s.engine.IsLive, zbotstore.RosterGhostReason) //nolint:errcheck // best effort
		}()
	}
	runs, err := s.db.ActiveRuns()
	if err == nil {
		s.activeRuns.Store(&runs)
	}
}

// ListSessions returns bounded, explicitly truncated results — the
// session model's roster (type + ward binding drive the sidebar's
// Chat / Ward Bots / Research groups), most recently active first.
func (s *Server) ListSessions(w http.ResponseWriter, r *http.Request, params apigen.ListSessionsParams) {
	limit := 50
	if params.Limit != nil {
		limit = int(*params.Limit)
	}
	if limit < 1 || limit > 200 {
		writeError(w, http.StatusBadRequest, "invalid_request", "limit must be 1-200")
		return
	}
	offset := 0
	if params.Cursor != nil && *params.Cursor != "" {
		o, err := strconv.Atoi(string(*params.Cursor))
		// Bounded to the 32-bit range: a huge value wraps offset+limit+1
		// negative and panics in the slice below (contract-parity).
		if err != nil || o < 0 || o > 1<<31-1 {
			writeError(w, http.StatusBadRequest, "invalid_request", "invalid cursor")
			return
		}
		offset = o
	}
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "session store not wired")
		return
	}
	s.refreshActiveRuns()
	// Fetch one extra row to detect truncation without a count query.
	infos, err := s.db.ListSessions(offset + limit + 1)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	truncated := len(infos) > offset+limit
	if offset+limit < len(infos) {
		infos = infos[:offset+limit]
	}
	if offset > len(infos) {
		infos = nil
	} else {
		infos = infos[offset:]
	}
	out := make([]apigen.SessionSummary, 0, len(infos))
	for _, info := range infos {
		summary := apigen.SessionSummary{
			Id: apigen.Id(info.ID), Type: apigen.SessionSummaryType(info.Type),
			Status: sessionStatus(info.HasMessages, info.ExecutionStatus),
			Title:  nilStrPtr(info.Title), Ward: nilStrPtr(info.Ward), Agent: nilStrPtr(info.Agent),
			IsWarden:  zbotstore.IsWardenID(info.ID),
			UpdatedAt: parseTime(info.UpdatedAt),
		}
		if s.runListed(info.ID) {
			r := apigen.SessionSummaryRun("running")
			summary.Run = &r
		}
		out = append(out, summary)
	}
	body := apigen.SessionList{Sessions: out, Truncated: truncated}
	if truncated {
		next := strconv.Itoa(offset + limit)
		body.NextCursor = &next
	}
	writeJSON(w, http.StatusOK, body)
}

// CreateSession creates a research session — a shell (type research,
// no ward binding) ready for its first exchange.
func (s *Server) CreateSession(w http.ResponseWriter, r *http.Request) {
	var req apigen.CreateSessionRequest
	if r.Body != nil && r.Body != http.NoBody {
		if err := decodeJSON(w, r, &req); err != nil {
			return
		}
	}
	title := ""
	if req.Title != nil {
		title = strings.TrimSpace(*req.Title)
		if len(title) > 256 {
			writeError(w, http.StatusBadRequest, "invalid_request", "title must be at most 256 characters")
			return
		}
	}
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "session store not wired")
		return
	}
	agent, ward := strings.TrimSpace(derefStr(req.Agent)), strings.TrimSpace(derefStr(req.Ward))
	if (req.Agent != nil && (agent == "" || len(agent) > 128)) || (req.Ward != nil && !domain.ValidWardName(ward)) {
		writeError(w, http.StatusBadRequest, "invalid_request", "Invalid agent or ward name.")
		return
	}
	if agent != "" || ward != "" {
		var snap registry.Snapshot
		if s.reg != nil {
			snap = s.reg.Snapshot()
		}
		var spec registry.AgentSpec
		var err error
		if agent != "" {
			if _, ok := snap.Agents[agent]; !ok {
				writeError(w, http.StatusNotFound, "not_found", "no such agent")
				return
			}
			spec, err = snap.RootAgent(agent, ward)
		} else {
			spec, err = snap.DefaultWardAgent(ward)
			if err == nil && spec.Name == "" {
				err = fmt.Errorf("ward %q has no default agent", ward)
			}
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, "agent_assignment", err.Error())
			return
		}
		if spec.Name != "" {
			agent, ward = spec.Name, spec.Ward
		}
		if !s.validateWardAssignment(w, r, ward) {
			return
		}
	}
	id := fmt.Sprintf("research-%d-%d", time.Now().UnixNano(), sessionCounter.Add(1))
	if err := s.db.CreateResearchSession(id, title, agent, ward); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	sess, err := s.db.Session(id)
	if err != nil || sess == nil {
		writeError(w, http.StatusInternalServerError, "internal", "session vanished after create")
		return
	}
	writeJSON(w, http.StatusCreated, s.sessionView(sess, false, time.Time{}))
}

// sessionView maps a store row to the contract Session shape.
// updatedAt carries the session's recency hint (latest message time,
// falling back to creation) when the caller has one.
func (s *Server) sessionView(sess *zbotstore.Session, hasMessages bool, updatedAt time.Time) apigen.Session {
	if updatedAt.IsZero() {
		updatedAt = sess.CreatedAt
	}
	view := apigen.Session{
		Id: apigen.Id(sess.ID), Type: apigen.SessionType(sess.Type),
		Status: s.sessionStatusForView(sess.ID, hasMessages),
		Title:  nilStrPtr(sess.Title), Ward: nilStrPtr(sess.Ward), Agent: nilStrPtr(sess.Agent),
		IsWarden:  zbotstore.IsWardenID(sess.ID),
		CreatedAt: sess.CreatedAt, UpdatedAt: updatedAt,
	}
	if s.runListed(sess.ID) {
		r := apigen.SessionRun("running")
		view.Run = &r
	}
	return view
}

// GetSession returns identity and status.
func (s *Server) GetSession(w http.ResponseWriter, r *http.Request, sessionId apigen.SessionId) {
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "session store not wired")
		return
	}
	sess, err := s.db.Session(string(sessionId))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	if sess == nil {
		writeError(w, http.StatusNotFound, "not_found", "no such session")
		return
	}
	latest, err := s.db.LatestSeq(string(sessionId))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	updatedRaw, err := s.db.SessionUpdated(string(sessionId))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.sessionView(sess, latest > 0, parseTime(updatedRaw)))
}

// LeaveWard clears the session's ward binding (the session becomes a
// research shell again; the engine host drops the ward).
func (s *Server) LeaveWard(w http.ResponseWriter, r *http.Request, sessionId apigen.SessionId) {
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "session store not wired")
		return
	}
	sid := string(sessionId)
	if sid == "default" {
		writeError(w, http.StatusConflict, "not_bound", "the quick chat has no ward binding")
		return
	}
	if s.chat != nil {
		release, ok := s.chat.TrySessionLease(sid)
		if !ok {
			writeError(w, http.StatusConflict, "session_busy", "wait for running work before leaving the ward")
			return
		}
		defer release()
	}
	sess, err := s.db.Session(sid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	if sess == nil {
		writeError(w, http.StatusNotFound, "not_found", "no such session")
		return
	}
	if sess.Agent != "" || zbotstore.IsWardenID(sid) {
		writeError(w, http.StatusConflict, "ward_assignment", "This conversation is assigned to its ward.")
		return
	}
	if err := s.db.SetSessionWard(sid, ""); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	if s.wardDropper != nil {
		s.wardDropper(sid)
	}
	w.WriteHeader(http.StatusNoContent)
}

// ResumeSession is typed not-yet.
func (s *Server) ResumeSession(w http.ResponseWriter, r *http.Request, sessionId apigen.SessionId) {
	writeError(w, http.StatusNotImplemented, "not_yet", "resume is not yet implemented — interactive goals arrive with the next engine change")
}

// GetSessionState reads the session row, a research session's original
// intent, its executions, the goal plan and progress (the state surface:
// the UI's run-details popover and the Work tab render from this — never
// transcript parsing).
func (s *Server) GetSessionState(w http.ResponseWriter, r *http.Request, sessionId apigen.SessionId) {
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "session store not wired")
		return
	}
	sid := string(sessionId)
	sess, err := s.db.Session(sid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	if sess == nil {
		writeError(w, http.StatusNotFound, "not_found", "no such session")
		return
	}
	latest, err := s.db.LatestSeq(sid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	state := apigen.SessionState{Session: s.sessionView(sess, latest > 0, time.Time{})}
	if sess.Type == "chat" {
		usage, err := s.db.ChatUsage(r.Context(), sid)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "could not read chat usage")
			return
		}
		state.ChatUsage = chatUsageView(usage)
	}
	if err := s.loadOriginalResearchIntent(sess, &state); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not read original research intent")
		return
	}
	if err := s.loadGoalState(r.Context(), sid, &state); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	telemetry, err := s.db.LatestExecutionEvents(sid, string(domain.EventExecutionTelemetry))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	// The run's shape and cost: every execution row (root, the analyst,
	// delegated children) with its token usage — run-legibility.
	if execs, err := s.db.SessionExecutions(sid); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	} else if len(execs) > 0 {
		state.Executions = &[]apigen.SessionExecution{}
		for _, e := range execs {
			view := apigen.SessionExecution{
				Id: apigen.Id(e.ID), Agent: e.Agent, Role: apigen.SessionExecutionRole(e.Role()),
				Status: e.Status, TokensIn: int(e.TokensIn), TokensOut: int(e.TokensOut), StartedAt: e.StartedAt,
			}
			if payload := telemetry[e.ID]; payload != "" {
				var event struct {
					Telemetry *apigen.ExecutionTelemetry `json:"execution_telemetry"`
				}
				if json.Unmarshal([]byte(payload), &event) == nil {
					view.Telemetry = event.Telemetry
				}
			}
			switch {
			case e.Delegation != "root" && e.Delegation != "":
				view.Agent = e.Delegation // the delegated agent's name
			case e.Agent == "" || e.Agent == "default":
				view.Agent = domain.AgentRoot // rows created before the agent column was written
			}
			if e.ParentID != "" {
				view.ParentId = (*apigen.Id)(&e.ParentID)
			}
			if !e.FinishedAt.IsZero() {
				view.FinishedAt = &e.FinishedAt
			}
			*state.Executions = append(*state.Executions, view)
		}
	}
	if owner, ok := s.engine.(runCancellation); ok {
		state.CancellableRunId = nilStrPtr(owner.CancellableRunID(sid))
	}
	busy := state.CancellableRunId != nil || (s.engine != nil && s.engine.IsLive(sid))
	if lease, ok := s.chat.(interface{ SessionBusy(string) bool }); ok {
		busy = busy || lease.SessionBusy(sid)
	}
	state.RunBusy = &busy
	writeJSON(w, http.StatusOK, state)
}
