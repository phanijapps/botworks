package server

import (
	"net/http"

	"zbot/daemon/chat"
	apigen "zbot/daemon/server/apigen"
)

// ClearChat wipes the transcript and revokes cached sources while idle.
func (s *Server) ClearChat(w http.ResponseWriter, _ *http.Request, params apigen.ClearChatParams) {
	sessionID := sessionIDOf(params.SessionId)
	if s.chat != nil {
		release, ok := s.chat.TrySessionLease(sessionID)
		if !ok {
			writeError(w, http.StatusConflict, "session_busy", "wait for the session's run to finish before clearing it")
			return
		}
		defer release()
	}
	cleared := false
	if gate, ok := s.chat.(interface{ TryLeanClear() (func(bool), bool) }); ok {
		release, admitted := gate.TryLeanClear()
		if !admitted {
			writeError(w, http.StatusConflict, "session_busy", "wait for the exchange before clearing it")
			return
		}
		defer func() { release(cleared) }()
	}
	if sessionID != chat.DefaultSessionID {
		sess, err := s.db.Session(sessionID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal", err.Error())
			return
		}
		if sess == nil {
			writeError(w, http.StatusNotFound, "not_found", "no such session")
			return
		}
	}
	if err := s.db.ClearSession(sessionID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	if s.sourceIndexDropper != nil {
		s.sourceIndexDropper(sessionID)
	}
	cleared = true
	w.WriteHeader(http.StatusNoContent)
}
