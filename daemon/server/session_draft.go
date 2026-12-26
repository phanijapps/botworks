package server

import (
	"net/http"
	"unicode/utf8"

	"zbot/daemon/server/apigen"
)

// GetSessionDraft reads the daemon-owned unsent text.
func (s *Server) GetSessionDraft(w http.ResponseWriter, r *http.Request, sessionID apigen.SessionId) {
	if s.db == nil {
		writeError(w, http.StatusNotFound, "not_found", "session store unavailable")
		return
	}
	session, err := s.db.Session(sessionID)
	if err != nil || (session == nil && sessionID != "default") {
		writeError(w, http.StatusNotFound, "not_found", "session unavailable")
		return
	}
	text, revision, err := s.db.SessionDraft(r.Context(), sessionID)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "draft unavailable")
		return
	}
	writeJSON(w, http.StatusOK, apigen.SessionDraft{Text: text, Revision: revision})
}

// PutSessionDraft persists text without sending it to a model.
func (s *Server) PutSessionDraft(w http.ResponseWriter, r *http.Request, sessionID apigen.SessionId) {
	var input apigen.SessionDraft
	if err := decodeJSON(w, r, &input); err != nil {
		return
	}
	if input.Revision < 0 || !utf8.ValidString(input.Text) || utf8.RuneCountInString(input.Text) > 65536 {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid draft")
		return
	}
	if s.db == nil {
		writeError(w, http.StatusNotFound, "not_found", "session store unavailable")
		return
	}
	if sessionID == "default" {
		if err := s.db.EnsureSessionShell(sessionID, "chat"); err != nil {
			writeError(w, http.StatusConflict, "session_unavailable", "quick chat unavailable")
			return
		}
	}
	saved, err := s.db.PutSessionDraft(r.Context(), sessionID, input.Text, input.Revision)
	if err != nil || !saved {
		writeError(w, http.StatusConflict, "draft_conflict", "draft changed or conversation is unavailable")
		return
	}
	input.Revision++
	writeJSON(w, http.StatusOK, input)
}
