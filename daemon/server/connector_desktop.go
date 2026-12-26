package server

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"sync/atomic"

	"zbot/daemon/server/apigen"
)

const connectorDesktopHeader = "X-Karta-Connector-Session"

type connectorDesktopSession struct {
	ticket   [sha256.Size]byte
	session  atomic.Pointer[[sha256.Size]byte]
	consumed atomic.Bool
}

// SetConnectorDesktopTicket binds a single desktop launch to connector management.
func (s *Server) SetConnectorDesktopTicket(ticket string) {
	if len(ticket) >= 26 && len(ticket) <= 128 {
		s.connectorDesktop = &connectorDesktopSession{ticket: sha256.Sum256([]byte(ticket))}
	}
}

// OpenConnectorDesktopSession consumes the desktop launch ticket.
func (s *Server) OpenConnectorDesktopSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	desktop := s.connectorDesktop
	if desktop == nil || !connectorLocalRequest(r) || !connectorSameOrigin(r) {
		writeError(w, http.StatusForbidden, "desktop_session_unavailable", "a local desktop launch is required")
		return
	}
	var input apigen.ConnectorDesktopBootstrap
	if !decodeConnectorLifecycle(w, r, &input) {
		return
	}
	if input.Ticket == nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "a desktop launch ticket is required")
		return
	}
	digest := sha256.Sum256([]byte(*input.Ticket))
	if subtle.ConstantTimeCompare(digest[:], desktop.ticket[:]) != 1 || !desktop.consumed.CompareAndSwap(false, true) {
		writeError(w, http.StatusForbidden, "desktop_session_unavailable", "the desktop launch ticket is unavailable")
		return
	}
	value := rand.Text()
	sum := sha256.Sum256([]byte(value))
	desktop.session.Store(&sum)
	writeJSON(w, http.StatusOK, apigen.ConnectorDesktopSession{Session: &value})
}

func connectorSameOrigin(r *http.Request) bool {
	scheme := "http://"
	if r.TLS != nil {
		scheme = "https://"
	}
	return r.Header.Get("Origin") == scheme+r.Host
}

func (s *Server) connectorDesktopAuthorized(r *http.Request) bool {
	if s.connectorDesktop == nil || r.Method != http.MethodGet && !connectorSameOrigin(r) {
		return false
	}
	credentials := r.Header.Values(connectorDesktopHeader)
	sum := s.connectorDesktop.session.Load()
	if sum == nil || len(credentials) != 1 || len(credentials[0]) < 26 || len(credentials[0]) > 128 {
		return false
	}
	digest := sha256.Sum256([]byte(credentials[0]))
	return subtle.ConstantTimeCompare(digest[:], sum[:]) == 1
}

func (s *Server) writeDesktopLaunchProof(w http.ResponseWriter, r *http.Request) {
	if s.connectorDesktop != nil && connectorLocalRequest(r) {
		w.Header().Set("X-Karta-Desktop-Proof", hex.EncodeToString(s.connectorDesktop.ticket[:]))
	}
}
