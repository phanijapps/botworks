package server

import (
	"context"
	"errors"
	"net/http"

	"zbot/daemon/chat"
)

// admitChatStream makes the guarded recheck before the status line is
// committed. A disconnected client must not kill the admitted exchange.
func (s *Server) admitChatStream(w http.ResponseWriter, r *http.Request, sessionID string) (context.Context, func(), bool) {
	ctx, release, err := s.chat.AdmitStream(context.WithoutCancel(r.Context()), sessionID)
	if err == nil {
		return ctx, release, true
	}
	switch {
	case errors.Is(err, chat.ErrUnknownSession):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, chat.ErrSessionBusy):
		writeError(w, http.StatusConflict, "session_busy", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "internal", "could not admit session")
	}
	return ctx, nil, false
}
