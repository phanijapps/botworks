package server

import (
	"errors"
	"net/http"

	apigen "zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/store"
)

// DeleteWardSession deletes an idle ward research session, not its ward.
func (s *Server) DeleteWardSession(w http.ResponseWriter, _ *http.Request, id apigen.SessionId) {
	if s.db == nil || s.chat == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "session service not wired")
		return
	}
	release, ok := s.chat.TrySessionLease(id)
	if !ok {
		writeError(w, http.StatusConflict, "session_busy", "wait for the session's run to finish before deleting it")
		return
	}
	defer release()
	s.speechAdmission.Lock()
	defer s.speechAdmission.Unlock()
	err := s.db.DeleteWardSession(id)
	switch {
	case errors.Is(err, store.ErrSessionMissing):
		writeError(w, http.StatusNotFound, "not_found", "no such session")
	case errors.Is(err, store.ErrSessionProtected):
		writeError(w, http.StatusConflict, "session_protected", err.Error())
	case err != nil:
		writeError(w, http.StatusInternalServerError, "internal", "could not delete session")
	default:
		s.clearAttachmentCopies(id)
		s.detachArtifactSource(id, "")
		if s.speech != nil {
			s.speech.CancelSession(id)
		}
		if s.wardDropper != nil {
			s.wardDropper(id)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
