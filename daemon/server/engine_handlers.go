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
	zbotstore "zbot/shard/engine/store"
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
		if strings.Contains(err.Error(), "no model selected") || strings.Contains(err.Error(), "invalid model") {
			writeError(w, http.StatusBadRequest, "model_required", err.Error())
			return
		}
		if strings.Contains(err.Error(), "unknown agent") {
			writeError(w, http.StatusBadRequest, "unknown_agent", err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, "engine_failure", err.Error())
		return
	}
	// Drain the run's channel daemon-side: the durable path is
	// persist+publish (inside the engine/wrapper), and an undrained
	// channel would backpressure the run's emit loop (its buffer
	// fills). The SSE endpoint reads from the store+bus, not here.
	go func() {
		defer release()
		for range events {
			// discard: durability happened upstream
		}
	}()

	writeJSON(w, http.StatusCreated, apigen.Session{
		Id: apigen.Id(sessionID), Status: apigen.SessionStatusRunning,
		IsWarden:  zbotstore.IsWardenID(sessionID),
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	})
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
			defer func() { _ = recover() }()                                                                                               //nolint:errcheck // the row stays 'running'; the next read retries
			_, _ = s.db.ReconcileGhostRuns(s.engine.IsLive, "interrupted: no live run in this daemon lifetime (reconciled by the roster)") //nolint:errcheck // best effort
		}()
	}
	runs, err := s.db.ActiveRuns()
	if err == nil {
		s.activeRuns = runs
		if s.synthesis != nil {
			for _, id := range s.synthesis.ActiveSessions() {
				s.activeRuns[id] = true
			}
		}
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
			Title:  nilStrPtr(info.Title), Ward: nilStrPtr(info.Ward),
			IsWarden:  zbotstore.IsWardenID(info.ID),
			UpdatedAt: parseTime(info.UpdatedAt),
		}
		if s.activeRuns != nil && s.activeRuns[info.ID] {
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
	if r.ContentLength > 0 {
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
	id := fmt.Sprintf("research-%d-%d", time.Now().UnixNano(), sessionCounter.Add(1))
	if _, err := s.db.EnsureSession(id, string(domain.SessionTypeResearch)); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	if title != "" {
		if err := s.db.SetSessionTitle(id, title); err != nil {
			writeError(w, http.StatusInternalServerError, "internal", err.Error())
			return
		}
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
		Title:  nilStrPtr(sess.Title), Ward: nilStrPtr(sess.Ward),
		IsWarden:  zbotstore.IsWardenID(sess.ID),
		CreatedAt: sess.CreatedAt, UpdatedAt: updatedAt,
	}
	if s.activeRuns != nil && s.activeRuns[sess.ID] {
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
	if err := s.db.SetSessionWard(sid, ""); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	if s.wardDropper != nil {
		s.wardDropper(sid)
	}
	w.WriteHeader(http.StatusNoContent)
}

// CancelSession stops a session's active run.
func (s *Server) CancelSession(w http.ResponseWriter, r *http.Request, sessionId apigen.SessionId) {
	if s.synthesis != nil {
		s.synthesis.Cancel(string(sessionId))
	}
	if err := s.engine.Cancel(r.Context(), string(sessionId)); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, apigen.Session{
		Id: sessionId, Status: apigen.SessionStatusCancelled,
		IsWarden:  zbotstore.IsWardenID(string(sessionId)),
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	})
}

// SteerSession queues a user message into the session's active run. The
// engine injects it as a user turn before the next model call; the
// response reports the queue depth. A blank message is a 400; an unknown
// session is the engine's typed error (404).
func (s *Server) SteerSession(w http.ResponseWriter, r *http.Request, sessionId apigen.SessionId) {
	var input apigen.UserInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "body must be a UserInput")
		return
	}
	queued, err := s.engine.Steer(r.Context(), string(sessionId), input.Text)
	if err != nil {
		// No live run is a CONFLICT with the client's belief, not a bad
		// request: the client falls back to a normal send.
		if errors.Is(err, domain.ErrNoLiveRun) {
			writeError(w, http.StatusConflict, "no_live_run", err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, apigen.SteerResult{Queued: queued})
}

// ResumeSession is typed not-yet.
func (s *Server) ResumeSession(w http.ResponseWriter, r *http.Request, sessionId apigen.SessionId) {
	writeError(w, http.StatusNotImplemented, "not_yet", "resume is not yet implemented — interactive goals arrive with the next engine change")
}

// legacyAnalysisKind picks the terminal analysis kind for a legacy
// intent_analysis row from its status (a missing status reads as
// completed — the row existed, so an analysis was recorded).
func legacyAnalysisKind(p *domain.IntentAnalysisPayload) string {
	if p == nil {
		return string(domain.EventAnalysisCompleted)
	}
	switch p.Status {
	case domain.IntentStatusBypassed:
		return string(domain.EventAnalysisBypassed)
	case domain.IntentStatusFailed:
		return string(domain.EventAnalysisFailed)
	default:
		return string(domain.EventAnalysisCompleted)
	}
}

// GetSessionState reads the session row plus its LATEST intent
// analysis (the state surface: the UI's Task Analysis card and the
// context panel render from this — never transcript parsing).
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
	// The three terminal kinds plus the legacy pre-upgrade kind: an
	// upgraded home's last pre-upgrade analysis still reads as state.
	if ev, err := s.db.LatestEventOfKind(sid, string(domain.EventAnalysisCompleted), string(domain.EventAnalysisBypassed), string(domain.EventAnalysisFailed), legacyIntentAnalysisKind); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	} else if ev != nil {
		var persisted struct {
			IntentAnalysis *apigen.IntentAnalysisPayload `json:"intent_analysis"`
		}
		if err := json.Unmarshal([]byte(ev.Payload), &persisted); err == nil && persisted.IntentAnalysis != nil {
			state.IntentAnalysis = persisted.IntentAnalysis
			// The decision's durable identity rides along (ui-preferences
			// D-P5): a client orders decisions by it — event id, the
			// analyst's execution, the event's own time — instead of by
			// arrival time. A row whose time does not parse yields no
			// identity (the client falls back to time ordering).
			if at, err := time.Parse(time.RFC3339Nano, ev.CreatedAt); err == nil {
				state.IntentAnalysisEvent = &apigen.IntentAnalysisEvent{
					Id: apigen.Id(ev.ID), ExecutionId: ev.ExecutionID, Timestamp: at,
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, state)
}
