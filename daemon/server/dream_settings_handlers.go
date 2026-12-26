package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"

	"zbot/daemon/server/apigen"
	"zbot/shard/memory/alaya"
)

// Dream settings: the daemon-owned ~/.zbot/config/dream.json — when the
// dream worker may start a dream (enabled, idle, window). The worker reads
// it on every pass (alaya.FileDreamSettings), so a change applies within five
// minutes; written only here.

func (s *Server) dreamSettingsPath() string {
	return filepath.Join(s.homeDir(), "config", alaya.DreamSettingsFile)
}

func readDreamSettings(path string) (alaya.DreamSettingsDoc, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return alaya.DreamSettingsDoc{}, nil
	}
	if err != nil {
		return alaya.DreamSettingsDoc{}, err
	}
	var doc alaya.DreamSettingsDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return alaya.DreamSettingsDoc{}, err
	}
	return doc, nil
}

func wireDreamSettings(doc alaya.DreamSettingsDoc) apigen.DreamSettings {
	out := apigen.DreamSettings{Enabled: true, IdleMinutes: 15} // the defaults a missing file means
	if doc.Enabled != nil {
		out.Enabled = *doc.Enabled
	}
	if doc.IdleMinutes != nil {
		out.IdleMinutes = *doc.IdleMinutes
	}
	if doc.Window != nil {
		out.Window = &apigen.DreamWindow{Start: doc.Window.Start, End: doc.Window.End}
	}
	return out
}

// GetDreamSettings — GET /api/dream/settings.
func (s *Server) GetDreamSettings(w http.ResponseWriter, r *http.Request) {
	doc, err := readDreamSettings(s.dreamSettingsPath())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, wireDreamSettings(doc))
}

// PutDreamSettings — PUT /api/dream/settings: the whole schedule, validated,
// written atomically, and emitted.
func (s *Server) PutDreamSettings(w http.ResponseWriter, r *http.Request) {
	if !s.v1Authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing or wrong bearer token (server.api_token)")
		return
	}
	if remoteMutation(r) && s.apiToken == "" {
		writeError(w, http.StatusForbidden, "token_required", "an exposed daemon needs server.api_token before the dream schedule can be changed remotely")
		return
	}
	var body apigen.DreamSettings
	if err := decodeJSON(w, r, &body); err != nil {
		return
	}
	if body.IdleMinutes < 0 || body.IdleMinutes > 1440 {
		writeError(w, http.StatusBadRequest, "invalid_input", "idle_minutes is 0 to 1440")
		return
	}
	doc := alaya.DreamSettingsDoc{Enabled: &body.Enabled, IdleMinutes: new(int)}
	*doc.IdleMinutes = body.IdleMinutes
	if body.Window != nil {
		if _, err := alaya.ParseDreamWindow(body.Window.Start, body.Window.End); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_input", err.Error())
			return
		}
		doc.Window = &alaya.DreamWindowDoc{Start: body.Window.Start, End: body.Window.End}
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "marshal", err.Error())
		return
	}
	path := s.dreamSettingsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, "mkdir", err.Error())
		return
	}
	tmp := path + ".tmp" // atomic write (temp + rename — no torn reads by the worker)
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		writeError(w, http.StatusInternalServerError, "write", err.Error())
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		writeError(w, http.StatusInternalServerError, "rename", err.Error())
		return
	}
	if s.dreamer != nil {
		s.dreamer.EmitOperator(r.Context(), ToolDreamSchedule)
	}
	writeJSON(w, http.StatusOK, wireDreamSettings(doc))
}

// ToolDreamSchedule is the event a schedule change emits (rule 4).
const ToolDreamSchedule = "dream_schedule"
