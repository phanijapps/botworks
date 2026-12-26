package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"zbot/zh/domain"

	"zbot/daemon/server/apigen"
)

// Distillation settings: daemon-managed ~/.zbot/config/distillation.json,
// read fresh each call (the distiller re-reads it each pass too).
// Provider is validated against the configured provider list.

func (s *Server) distillationPath() string {
	return filepath.Join(s.homeDir(), "config", "distillation.json")
}

// GetDistillation — GetDistillation serves the distillation settings (contract GET).
func (s *Server) GetDistillation(w http.ResponseWriter, r *http.Request) {
	settings := map[string]any{}
	if raw, err := os.ReadFile(s.distillationPath()); err == nil {
		_ = json.Unmarshal(raw, &settings)
	}
	// Seed the effective prompt when absent (the embedded default from
	// the distiller's own package is mirrored here for the settings
	// surface; provider/model stay empty until the user chooses).
	if _, ok := settings["prompt"]; !ok {
		settings["prompt"] = domain.DefaultDistillationPrompt
	}
	writeJSON(w, http.StatusOK, settings)
}

// PutDistillation — PutDistillation replaces the distillation settings (contract PUT).
func (s *Server) PutDistillation(w http.ResponseWriter, r *http.Request) {
	var body apigen.DistillationSettings
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	if body.Provider == nil || *body.Provider == "" {
		writeError(w, http.StatusBadRequest, "empty_provider", "provider must be set")
		return
	}
	// Validate provider against the configured set.
	known := false
	for _, p := range s.store.List() {
		if p.Name == *body.Provider {
			known = true
			break
		}
	}
	if !known {
		writeError(w, http.StatusBadRequest, "unknown_provider", "provider "+*body.Provider+" is not configured")
		return
	}
	if body.Model == nil || *body.Model == "" {
		writeError(w, http.StatusBadRequest, "empty_model", "model must be set")
		return
	}
	// Partial update: read-modify-write so omitted fields persist.
	settings := map[string]any{}
	if raw, err := os.ReadFile(s.distillationPath()); err == nil {
		_ = json.Unmarshal(raw, &settings)
	}
	settings["provider"] = *body.Provider
	settings["model"] = *body.Model
	if body.Prompt != nil && *body.Prompt != "" {
		settings["prompt"] = *body.Prompt
	}
	raw, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "marshal", err.Error())
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.distillationPath()), 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, "mkdir", err.Error())
		return
	}
	// Atomic write (temp + rename — no torn reads).
	tmp := s.distillationPath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		writeError(w, http.StatusInternalServerError, "write", err.Error())
		return
	}
	if err := os.Rename(tmp, s.distillationPath()); err != nil {
		writeError(w, http.StatusInternalServerError, "rename", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

// Distillation health and re-queue (A4): the operator surface over the
// distiller's bookkeeping. The server never touches alaya's markers or the
// worker directly — daemon/boot binds one DistillationAdmin over them; nil
// = both routes answer 503.

// DistillationAdmin is what the health and re-queue routes may do.
type DistillationAdmin interface {
	DistillationStatus(ctx context.Context) (DistillationHealth, error)
	RetryDistillation(ctx context.Context, sessions []string, all, dismissGone bool) (DistillationRetryResult, error)
}

// DistillationHealth is the markers' tally with every dead letter's reason.
type DistillationHealth struct {
	OK, Dead, Retry int
	DeadSessions    []DeadDistillation
	LastPass        *DistillationPassSummary // nil until a pass has run since boot
}

// DeadDistillation is one dead-lettered session and why it died.
type DeadDistillation struct {
	SessionID   string
	Attempts    int
	At          time.Time
	Reason      string
	ErrorCode   string
	SessionGone bool
}

// DistillationPassSummary is one worker cycle's tally (in memory only).
type DistillationPassSummary struct {
	At                time.Time
	Distilled, Failed int
	Dead              int
}

// DistillationRetryResult is what one re-queue did and refused.
type DistillationRetryResult struct {
	Requeued int
	Kicked   bool
	Refused  []RetryRefusal
	// Dismissed counts gone sessions whose markers `dismiss_gone` cleared —
	// nothing to retry, and they would sit on the health surface forever.
	Dismissed int
}

// RetryRefusal names a session a re-queue would not take, and the code why.
type RetryRefusal struct {
	SessionID string
	Code      string // already_distilled | unknown_session | session_gone
}

// SetDistillationAdmin binds the health and re-queue reads (nil = 503).
func (s *Server) SetDistillationAdmin(a DistillationAdmin) { s.distillation = a }

// GetDistillationStatus — GET /api/memory/distillation/status: the tally,
// every dead letter with why, the last pass.
func (s *Server) GetDistillationStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.distillation == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the distiller is not running")
		return
	}
	h, err := s.distillation.DistillationStatus(r.Context())
	if err != nil {
		writeAlayaError(w, err)
		return
	}
	body := apigen.DistillationStatus{Ok: h.OK, Dead: h.Dead, Retry: h.Retry, DeadSessions: make([]apigen.DistillationDeadSession, 0, len(h.DeadSessions))}
	for _, d := range h.DeadSessions {
		ds := apigen.DistillationDeadSession{SessionId: d.SessionID, Attempts: d.Attempts, At: d.At, SessionGone: d.SessionGone}
		if d.Reason != "" {
			ds.Reason = &d.Reason
		}
		if d.ErrorCode != "" {
			ds.ErrorCode = &d.ErrorCode
		}
		body.DeadSessions = append(body.DeadSessions, ds)
	}
	if h.LastPass != nil {
		body.LastPass = &apigen.DistillationPass{At: h.LastPass.At, Distilled: h.LastPass.Distilled, Failed: h.LastPass.Failed, Dead: h.LastPass.Dead}
	}
	writeJSON(w, http.StatusOK, body)
}

// RetryDistillation — POST /api/memory/distillation/retry: an operator
// action, guarded like every mutation (the bearer when one is set; an
// exposed bind without a token refuses outright).
func (s *Server) RetryDistillation(w http.ResponseWriter, r *http.Request) {
	if !s.v1Authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing or wrong bearer token (server.api_token)")
		return
	}
	if remoteMutation(r) && s.apiToken == "" {
		writeError(w, http.StatusForbidden, "token_required", "an exposed daemon needs server.api_token before sessions can be re-queued remotely")
		return
	}
	if s.distillation == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the distiller is not running")
		return
	}
	var req apigen.DistillationRetryRequest
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	var sessions []string
	if req.Sessions != nil {
		sessions = *req.Sessions
	}
	all := req.All != nil && *req.All
	dismissGone := req.DismissGone != nil && *req.DismissGone
	switch {
	case len(sessions) > 0 && all, dismissGone && (all || len(sessions) > 0):
		writeError(w, http.StatusBadRequest, "invalid_input", "sessions, all and dismiss_gone are mutually exclusive")
		return
	case len(sessions) == 0 && !all && !dismissGone:
		writeError(w, http.StatusBadRequest, "invalid_input", "name the sessions to re-queue, set all, or dismiss_gone")
		return
	}
	res, err := s.distillation.RetryDistillation(r.Context(), sessions, all, dismissGone)
	if err != nil {
		writeAlayaError(w, err)
		return
	}
	body := apigen.DistillationRetryResponse{Requeued: res.Requeued, Kicked: res.Kicked, Dismissed: res.Dismissed, Refused: make([]struct {
		Code      apigen.DistillationRetryResponseRefusedCode `json:"code"`
		SessionId string                                      `json:"session_id"`
	}, 0, len(res.Refused))}
	for _, f := range res.Refused {
		body.Refused = append(body.Refused, struct {
			Code      apigen.DistillationRetryResponseRefusedCode `json:"code"`
			SessionId string                                      `json:"session_id"`
		}{Code: apigen.DistillationRetryResponseRefusedCode(f.Code), SessionId: f.SessionID})
	}
	writeJSON(w, http.StatusOK, body)
}
