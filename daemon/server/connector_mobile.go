package server

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"net"
	"net/http"
	"sync"
	"time"

	"zbot/daemon/server/apigen"
)

const mobileConnectorHeader = "X-Karta-Connector-Mobile-Session"

// One browser at a time can request or hold activation access. The daemon
// keeps only a verifier, scoped to the browser's origin and peer address.
type connectorMobileAccess struct {
	mu                 sync.Mutex
	code, origin, peer string
	verifier           [sha256.Size]byte
	expires            time.Time
	approved           bool
}

func mobilePeer(r *http.Request) string {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || net.ParseIP(peer) == nil {
		return ""
	}
	return peer
}

func mobileOrigin(r *http.Request) string {
	scheme := "http://"
	if r.TLS != nil {
		scheme = "https://"
	}
	return scheme + r.Host
}

func (m *connectorMobileAccess) view(now time.Time) apigen.ConnectorMobileApproval {
	if m.code == "" || !now.Before(m.expires) {
		return apigen.ConnectorMobileApproval{State: "none"}
	}
	state := apigen.ConnectorMobileApprovalState("pending")
	if m.approved {
		state = "approved"
	}
	code := m.code
	return apigen.ConnectorMobileApproval{State: state, Code: &code}
}

func (m *connectorMobileAccess) browserView(r *http.Request) apigen.ConnectorMobileApproval {
	m.mu.Lock()
	defer m.mu.Unlock()
	none := apigen.ConnectorMobileApproval{State: "none"}
	values := r.Header.Values(mobileConnectorHeader)
	if len(values) != 1 || (len(values[0]) < 26 || len(values[0]) > 128) || m.peer != mobilePeer(r) || m.origin != mobileOrigin(r) {
		return none
	}
	digest := sha256.Sum256([]byte(values[0]))
	if subtle.ConstantTimeCompare(digest[:], m.verifier[:]) != 1 {
		return none
	}
	return m.view(time.Now())
}

// RequestConnectorMobileAccess creates a short-lived request for desktop approval.
func (s *Server) RequestConnectorMobileAccess(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !exposedBind || connectorLocalRequest(r) || !connectorSameOrigin(r) || mobilePeer(r) == "" {
		writeError(w, http.StatusForbidden, "mobile_access_unavailable", "a same-origin remote browser is required")
		return
	}
	if s.connectorLifecycle == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "connector runtime is unavailable")
		return
	}
	m := &s.connectorMobile
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	if m.view(now).State != "none" {
		writeError(w, http.StatusConflict, "mobile_access_busy", "a mobile browser already has a pending or approved request")
		return
	}
	credential := rand.Text()
	m.code, m.origin, m.peer = rand.Text()[:10], mobileOrigin(r), mobilePeer(r)
	m.verifier = sha256.Sum256([]byte(credential))
	m.expires, m.approved = now.Add(3*time.Minute), false
	writeJSON(w, http.StatusOK, apigen.ConnectorMobileRequest{Code: m.code, Credential: credential})
}

// GetConnectorMobileApproval returns the public matching code to a local operator.
func (s *Server) GetConnectorMobileApproval(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeConnectorOperator(w, r) {
		return
	}
	m := &s.connectorMobile
	m.mu.Lock()
	defer m.mu.Unlock()
	writeJSON(w, http.StatusOK, m.view(time.Now()))
}

// DecideConnectorMobileApproval approves or revokes the exact current request.
func (s *Server) DecideConnectorMobileApproval(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeConnectorOperator(w, r) {
		return
	}
	if !connectorSameOrigin(r) {
		writeError(w, http.StatusForbidden, "origin_forbidden", "same-origin desktop approval is required")
		return
	}
	var input apigen.ConnectorMobileDecision
	if !decodeConnectorLifecycle(w, r, &input) {
		return
	}
	m := &s.connectorMobile
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	if m.view(now).State == "none" || input.Code != m.code || (input.Approve && m.approved) {
		writeError(w, http.StatusConflict, "mobile_access_stale", "the mobile request changed or expired")
		return
	}
	if input.Approve {
		m.approved, m.expires = true, now.Add(8*time.Hour)
	} else {
		m.code, m.origin, m.peer, m.approved = "", "", "", false
		m.verifier, m.expires = [sha256.Size]byte{}, time.Time{}
	}
	writeJSON(w, http.StatusOK, m.view(now))
}

// GetConnectorMobileAccess exposes only eligible activation offers after approval.
func (s *Server) GetConnectorMobileAccess(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	approval := s.connectorMobile.browserView(r)
	if approval.State == "none" {
		writeError(w, http.StatusUnauthorized, "mobile_access_expired", "request desktop approval again")
		return
	}
	view := apigen.ConnectorMobileView{Approval: approval, Offers: []apigen.ConnectorMobileOffer{}}
	if approval.State == "approved" {
		if s.connectorLifecycle == nil {
			writeError(w, http.StatusServiceUnavailable, "unavailable", "connector runtime is unavailable")
			return
		}
		inventory, err := s.connectorLifecycle.Inventory(r.Context())
		if err != nil {
			writeConnectorLifecycle(w, view, err)
			return
		}
		for _, app := range inventory.Apps {
			for _, account := range app.Connections {
				if account.Activation != nil && (account.Resume == nil || !account.Resume.DesiredEnabled || !account.Resume.AutomaticStart) {
					view.Offers = append(view.Offers, apigen.ConnectorMobileOffer{Id: account.Id, AppId: app.Id, Enabled: account.Enabled, Activation: *account.Activation})
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, view)
}

// ActivateConnectorFromMobile accepts only the scoped desktop-approved browser.
func (s *Server) ActivateConnectorFromMobile(w http.ResponseWriter, r *http.Request, id apigen.ConnectorWorkerId) {
	w.Header().Set("Cache-Control", "no-store")
	if !connectorSameOrigin(r) || s.connectorMobile.browserView(r).State != "approved" {
		writeError(w, http.StatusForbidden, "mobile_access_required", "desktop approval is required")
		return
	}
	if s.connectorLifecycle == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "connector runtime is unavailable")
		return
	}
	var input apigen.ConnectorActivation
	if !decodeConnectorLifecycle(w, r, &input) {
		return
	}
	// Admission is the final approval check, after the entire request has
	// been decoded. Revocation blocks new admissions; admitted starts may finish.
	if s.connectorMobile.browserView(r).State != "approved" {
		writeError(w, http.StatusForbidden, "mobile_access_required", "desktop approval is required")
		return
	}
	s.writeActivation(w, s.connectorLifecycle.ActivateMobile(r.Context(), id, input))
}
