package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"zbot/engine/einohand/lib/modelaccounts"
	"zbot/engine/einohand/lib/modelaccounts/oauth"
	accountruntime "zbot/engine/einohand/lib/modelaccounts/runtime"
	"zbot/engine/einohand/lib/providers"

	"zbot/daemon/server/apigen"
)

const chatGPTAccountPath = "/api/model-accounts/chatgpt"

// authorizeChatGPTOperator restricts account management to the local daemon
// host, even when ordinary chat and model settings are exposed on the LAN.
func (s *Server) authorizeChatGPTOperator(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	for _, header := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-IP"} {
		if len(r.Header.Values(header)) != 0 {
			writeError(w, http.StatusForbidden, "loopback_required", "ChatGPT account management requires a direct local connection")
			return false
		}
	}
	if !connectorLocalRequest(r) || (r.Header.Get("Origin") != "" && !connectorSameOrigin(r)) {
		writeError(w, http.StatusForbidden, "loopback_required", "ChatGPT account management requires a direct local connection")
		return false
	}
	if s.apiToken != "" && (len(r.Header.Values("Authorization")) != 1 || !s.v1Authorized(r)) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="karta-operator"`)
		writeError(w, http.StatusUnauthorized, "unauthorized", "a current operator token is required")
		return false
	}
	return true
}

// SetChatGPTRuntime attaches the fully wired account runtime before serving.
func (s *Server) SetChatGPTRuntime(broker *accountruntime.Broker, authorization *oauth.Service) {
	s.chatGPTBroker = broker
	s.chatGPTAuth = authorization
}
func (s *Server) chatGPTReady() bool { return s.chatGPTBroker != nil && s.chatGPTAuth != nil }

// GetChatGPTAccountStatus reads sanitized local account metadata.
func (s *Server) GetChatGPTAccountStatus(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeChatGPTOperator(w, r) {
		return
	}
	view := apigen.ChatGPTAccountStatus{Available: s.chatGPTReady(), Accounts: []apigen.ChatGPTAccount{}}
	if !view.Available {
		reason := apigen.RuntimeNotReady
		view.Reason = &reason
	} else {
		for _, account := range s.chatGPTBroker.Accounts() {
			view.Accounts = append(view.Accounts, accountView(account))
		}
	}
	writeJSON(w, http.StatusOK, view)
}
func accountView(r modelaccounts.Registration) apigen.ChatGPTAccount {
	state := apigen.ChatGPTAccountStateConnected
	switch {
	case r.RevocationUnconfirmed:
		state = apigen.ChatGPTAccountStateRevocationUnconfirmed
	case r.QuotaPaused:
		state = apigen.ChatGPTAccountStateQuotaPaused
	case r.ReauthorizationRequired:
		state = apigen.ChatGPTAccountStateReauthorizationRequired
	case !r.HasCredentials:
		state = apigen.ChatGPTAccountStateDisconnected
	case !r.PlanGranted:
		state = apigen.ChatGPTAccountStatePlanDisabled
	case !r.Enabled:
		state = apigen.ChatGPTAccountStateDisabled
	}
	return apigen.ChatGPTAccount{Id: apigen.Id(r.ID), Provider: apigen.Id(r.Provider), Label: r.Label, Generation: r.Generation, Enabled: r.Enabled, State: state}
}
func (s *Server) admitChatGPT(w http.ResponseWriter, r *http.Request) bool {
	if !s.authorizeChatGPTOperator(w, r) {
		return false
	}
	if !s.chatGPTReady() {
		writeError(w, http.StatusServiceUnavailable, "chatgpt_provider_not_ready", "ChatGPT account connections are not available yet")
		return false
	}
	return true
}
func decodeChatGPT(w http.ResponseWriter, r *http.Request, value any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	dec.DisallowUnknownFields()
	if dec.Decode(value) != nil || dec.Decode(new(any)) != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid_request", "Invalid ChatGPT account request")
		return false
	}
	return true
}
func attemptView(attempt oauth.Status) apigen.ChatGPTAuthorizationAttempt {
	view := apigen.ChatGPTAuthorizationAttempt{Id: apigen.Id(attempt.ID), State: apigen.ChatGPTAuthorizationAttemptState(attempt.State), ExpiresAt: attempt.ExpiresAt}
	if a := attempt.Account; a != nil {
		account := accountView(modelaccounts.Registration{ID: a.ID, Provider: a.Provider, Label: a.Label, Generation: a.Generation, Enabled: a.Enabled, PlanGranted: a.PlanGranted, HasCredentials: true})
		view.Account = &account
	}
	return view
}
func accountError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, oauth.ErrRequest):
		writeError(w, http.StatusBadRequest, "invalid_request", "Invalid account or provider name")
	case errors.Is(err, oauth.ErrAttemptNotFound), errors.Is(err, modelaccounts.ErrRegistrationNotFound):
		writeError(w, http.StatusNotFound, "not_found", "Account or authorization attempt was not found")
	case errors.Is(err, oauth.ErrBusy), errors.Is(err, modelaccounts.ErrGenerationChanged), errors.Is(err, modelaccounts.ErrNoCredentials), errors.Is(err, providers.ErrNameExists), errors.Is(err, providers.ErrCapacity):
		writeError(w, http.StatusConflict, "account_conflict", "Account changed or an authorization is pending")
	default:
		writeError(w, http.StatusServiceUnavailable, "chatgpt_unavailable", "ChatGPT account management is temporarily unavailable")
	}
}

// BeginChatGPTAuthorization opens the host's system browser for explicit consent.
func (s *Server) BeginChatGPTAuthorization(w http.ResponseWriter, r *http.Request) {
	if !s.admitChatGPT(w, r) {
		return
	}
	var body apigen.ChatGPTAuthorizationStart
	if !decodeChatGPT(w, r, &body) {
		return
	}
	request := oauth.Request{Mode: oauth.Mode(body.Mode)}
	if body.ProviderName != nil {
		request.Provider = *body.ProviderName
	}
	if body.AccountId != nil {
		request.AccountID = string(*body.AccountId)
	}
	if body.ExpectedGeneration != nil {
		request.Generation = *body.ExpectedGeneration
	}
	attempt, err := s.chatGPTAuth.Begin(request)
	if err != nil {
		accountError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, attemptView(attempt))
}

// GetChatGPTAuthorization polls the current host-local attempt.
func (s *Server) GetChatGPTAuthorization(w http.ResponseWriter, r *http.Request, id apigen.ChatGPTAttemptID) {
	if !s.admitChatGPT(w, r) {
		return
	}
	attempt, err := s.chatGPTAuth.Poll(string(id))
	if err != nil {
		accountError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, attemptView(attempt))
}

// CancelChatGPTAuthorization cancels a pending host-local attempt.
func (s *Server) CancelChatGPTAuthorization(w http.ResponseWriter, r *http.Request, id apigen.ChatGPTAttemptID) {
	if !s.admitChatGPT(w, r) {
		return
	}
	status, err := s.chatGPTAuth.Cancel(string(id))
	if err != nil {
		accountError(w, err)
		return
	}
	if status.State != oauth.Canceled {
		accountError(w, oauth.ErrBusy)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetChatGPTAccountEnabled changes durable account admission.
func (s *Server) SetChatGPTAccountEnabled(w http.ResponseWriter, r *http.Request, id apigen.ChatGPTAccountID) {
	if !s.admitChatGPT(w, r) {
		return
	}
	var body apigen.ChatGPTAccountEnable
	if !decodeChatGPT(w, r, &body) {
		return
	}
	if body.ExpectedGeneration < 1 {
		writeError(w, http.StatusBadRequest, "invalid_request", "Expected account generation is required")
		return
	}
	account, err := s.chatGPTBroker.SetEnabled(string(id), body.ExpectedGeneration, body.Enabled)
	if err != nil {
		accountError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, accountView(account))
}

// DisconnectChatGPTAccount revokes and removes this registration's credentials.
func (s *Server) DisconnectChatGPTAccount(w http.ResponseWriter, r *http.Request, id apigen.ChatGPTAccountID) {
	if !s.admitChatGPT(w, r) {
		return
	}
	var body apigen.ChatGPTAccountGeneration
	if !decodeChatGPT(w, r, &body) {
		return
	}
	if body.ExpectedGeneration < 1 {
		writeError(w, http.StatusBadRequest, "invalid_request", "Expected account generation is required")
		return
	}
	account, err := s.chatGPTBroker.Disconnect(r.Context(), string(id), body.ExpectedGeneration)
	if err != nil {
		accountError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, accountView(account))
}
