package server

import (
	"log"
	"net/http"
	"time"

	"zbot/daemon/server/apigen"
)

// ShutdownDaemon — POST /api/admin/shutdown (daemon-parity-2 D-N3): 202
// `stopping`, then the SIGTERM path through the stop func the composition
// root registered. Layers, in order: the mutation guard (a trusted Host on
// a loopback bind, a JSON content type, a same-origin Origin — so a
// cross-site page cannot forge it); the bearer when server.api_token is
// set; and — because the guard skips the Host check on an EXPOSED bind —
// no remote stop without a token at all.
func (s *Server) ShutdownDaemon(w http.ResponseWriter, r *http.Request) {
	if !s.v1Authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing or wrong bearer token (server.api_token)")
		return
	}
	if remoteMutation(r) && s.apiToken == "" {
		writeError(w, http.StatusForbidden, "token_required", "an exposed daemon needs server.api_token before it can be stopped remotely")
		return
	}
	if s.shutdown == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "no stop path is configured")
		return
	}
	writeJSON(w, http.StatusAccepted, apigen.ShutdownAccepted{Status: "stopping"})
	// Flush the acknowledgement before the listener closes — guaranteed, not
	// left to handler-return timing. A flush failure (the client went away)
	// must not stop the stop.
	if err := http.NewResponseController(w).Flush(); err != nil {
		log.Printf("zbotd: shutdown acknowledgement flush: %v", err)
	}
	stop := s.shutdown
	time.AfterFunc(50*time.Millisecond, stop)
}

// SetShutdown registers the daemon's stop (the composition root: the root
// context's cancel — the same path SIGTERM takes).
func (s *Server) SetShutdown(stop func()) { s.shutdown = stop }
