package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"zbot/daemon/server/apigen"
	"zbot/daemon/speech"
)

// SetSpeech binds the optional local speech service.
func (s *Server) SetSpeech(service *speech.Service) { s.speech = service }

func decodeSpeech(w http.ResponseWriter, r *http.Request, target any, optional bool) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(target)
	if optional && errors.Is(err, io.EOF) {
		return true
	}
	if err != nil || decoder.Decode(new(any)) != io.EOF {
		writeError(w, 400, "invalid_request", "invalid speech request")
		return false
	}
	return true
}
func (s *Server) speechReady(w http.ResponseWriter) bool {
	w.Header().Set("Cache-Control", "no-store")
	if s.speech == nil {
		writeError(w, 503, "unavailable", "local speech is unavailable")
		return false
	}
	return true
}
func (s *Server) speechOperator(w http.ResponseWriter, r *http.Request) bool {
	if !s.speechReady(w) {
		return false
	}
	if !connectorLocalRequest(r) {
		writeError(w, 403, "loopback_required", "speech setup requires a local operator")
		return false
	}
	return true
}
func speechError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, speech.ErrBusy):
		writeError(w, 429, "busy", err.Error())
	case errors.Is(err, speech.ErrNotFound):
		writeError(w, 404, "not_found", err.Error())
	case errors.Is(err, speech.ErrNotReady):
		writeError(w, 409, "not_ready", err.Error())
	default:
		writeError(w, 400, "invalid_speech", err.Error())
	}
}

// GetSpeechStatus lists available profile metadata.
func (s *Server) GetSpeechStatus(w http.ResponseWriter, r *http.Request) {
	if !s.speechReady(w) {
		return
	}
	writeJSON(w, 200, s.speech.Status())
}

// RegisterSpeechProfile imports a profile referencing a local installation.
func (s *Server) RegisterSpeechProfile(w http.ResponseWriter, r *http.Request) {
	if !s.speechOperator(w, r) {
		return
	}
	var p speech.Profile
	if !decodeSpeech(w, r, &p, false) {
		return
	}
	if err := s.speech.Register(r.Context(), p); err != nil {
		speechError(w, err)
		return
	}
	writeJSON(w, 200, s.speech.Status())
}

// SetSpeechDefault switches future playback jobs.
func (s *Server) SetSpeechDefault(w http.ResponseWriter, r *http.Request) {
	if !s.speechOperator(w, r) {
		return
	}
	var sel speech.Selection
	if !decodeSpeech(w, r, &sel, false) {
		return
	}
	if err := s.speech.Select(r.Context(), sel); err != nil {
		speechError(w, err)
		return
	}
	writeJSON(w, 200, s.speech.Status())
}

// PreviewSpeech synthesizes only fixed sample text.
func (s *Server) PreviewSpeech(w http.ResponseWriter, r *http.Request) {
	if !s.speechOperator(w, r) {
		return
	}
	var sel speech.Selection
	if !decodeSpeech(w, r, &sel, false) {
		return
	}
	job, err := s.speech.Start("Hello. This is your local Botworks voice. You can read any assistant response aloud.", &sel)
	if err != nil {
		speechError(w, err)
		return
	}
	writeJSON(w, 202, job)
}

// StartMessageSpeech reads a saved assistant response, never arbitrary client text.
func (s *Server) StartMessageSpeech(w http.ResponseWriter, r *http.Request, sessionID apigen.SessionId, messageID apigen.Id) {
	if !s.speechReady(w) {
		return
	}
	if s.db == nil {
		writeError(w, 503, "unavailable", "conversation storage unavailable")
		return
	}
	var sel *speech.Selection
	if !decodeSpeech(w, r, &sel, true) {
		return
	}
	s.speechAdmission.Lock()
	defer s.speechAdmission.Unlock()
	text, err := s.db.SavedSpeechText(r.Context(), sessionID, messageID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, 404, "not_found", "assistant reply not found")
		return
	}
	if err != nil {
		writeError(w, 503, "unavailable", "reply unavailable")
		return
	}
	job, err := s.speech.StartMessage(text, sel, sessionID, messageID)
	if err != nil {
		speechError(w, err)
		return
	}
	writeJSON(w, 202, job)
}
func (s *Server) authorizeSpeechJob(w http.ResponseWriter, r *http.Request, id, token string) bool {
	if !s.speechReady(w) {
		return false
	}
	session, msg, err := s.speech.Source(id, token)
	if err != nil {
		speechError(w, err)
		return false
	}
	if session != "" && s.db != nil {
		if _, err := s.db.SavedSpeechText(r.Context(), session, msg); err != nil {
			if cancelErr := s.speech.Cancel(id, token); cancelErr != nil && !errors.Is(cancelErr, speech.ErrNotFound) {
				writeError(w, 503, "unavailable", "speech job could not be released")
				return false
			}
			writeError(w, 404, "not_found", "assistant reply no longer available")
			return false
		}
	}
	return true
}

// GetSpeechJob reports progress for a capability-bound playback.
func (s *Server) GetSpeechJob(w http.ResponseWriter, r *http.Request, id string, p apigen.GetSpeechJobParams) {
	if !s.authorizeSpeechJob(w, r, id, p.XSpeechToken) {
		return
	}
	job, err := s.speech.Job(id, p.XSpeechToken)
	if err != nil {
		speechError(w, err)
		return
	}
	writeJSON(w, 200, job)
}

// GetSpeechSegment returns one generated WAV.
func (s *Server) GetSpeechSegment(w http.ResponseWriter, r *http.Request, id string, index int, p apigen.GetSpeechSegmentParams) {
	if !s.authorizeSpeechJob(w, r, id, p.XSpeechToken) {
		return
	}
	audio, err := s.speech.Segment(id, p.XSpeechToken, index)
	if err != nil {
		speechError(w, err)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(200)
	if _, err := w.Write(audio); err != nil {
		return
	}
}

// CancelSpeechJob stops generation and releases audio.
func (s *Server) CancelSpeechJob(w http.ResponseWriter, r *http.Request, id string, p apigen.CancelSpeechJobParams) {
	if !s.speechReady(w) {
		return
	}
	if err := s.speech.Cancel(id, p.XSpeechToken); err != nil {
		speechError(w, err)
		return
	}
	w.WriteHeader(204)
}
