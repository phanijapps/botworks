package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"zbot/daemon/artifacts"
	"zbot/daemon/server/apigen"
)

func renderFrame(w http.ResponseWriter, data []byte, err error) {
	if err != nil {
		writeError(w, 404, "preview_unavailable", "interactive preview unavailable")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(200)
	if _, err := w.Write(data); err != nil {
		log.Print("artifact frame response interrupted")
	}
}

// StartArtifactInteractive opens an isolated preview.
func (s *Server) StartArtifactInteractive(w http.ResponseWriter, r *http.Request, id, revision string) {
	if !s.artifactAvailable(w) {
		return
	}
	var viewport apigen.ArtifactViewport
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&viewport); err != nil {
		writeError(w, 400, "invalid", "invalid viewport")
		return
	}
	session, err := s.artifacts.StartInteractive(r.Context(), id, revision, viewport.Width, viewport.Height)
	if errors.Is(err, artifacts.ErrPreviewUnavailable) {
		writeError(w, 503, "preview_unavailable", "isolated browser unavailable")
		return
	}
	if err != nil {
		artifactError(w, err)
		return
	}
	writeJSON(w, 201, session)
}

// GetArtifactInteractiveFrame reads an authorized preview frame.
func (s *Server) GetArtifactInteractiveFrame(w http.ResponseWriter, _ *http.Request, id string, p apigen.GetArtifactInteractiveFrameParams) {
	if !s.artifactAvailable(w) {
		return
	}
	data, err := s.artifacts.InteractiveFrame(id, p.XArtifactToken, nil)
	renderFrame(w, data, err)
}

// InputArtifactInteractive sends input to one isolated preview.
func (s *Server) InputArtifactInteractive(w http.ResponseWriter, r *http.Request, id string, p apigen.InputArtifactInteractiveParams) {
	if !s.artifactAvailable(w) {
		return
	}
	var body apigen.ArtifactInteractiveInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeError(w, 400, "invalid", "invalid preview input")
		return
	}
	input := artifacts.InteractiveInput{Kind: string(body.Kind)}
	if body.X != nil {
		input.X = *body.X
	}
	if body.Y != nil {
		input.Y = *body.Y
	}
	if body.Delta != nil {
		input.Delta = *body.Delta
	}
	if body.Key != nil {
		input.Key = *body.Key
	}
	if body.Text != nil {
		input.Text = *body.Text
	}
	data, err := s.artifacts.InteractiveFrame(id, p.XArtifactToken, &input)
	renderFrame(w, data, err)
}

// CloseArtifactInteractive releases an isolated preview.
func (s *Server) CloseArtifactInteractive(w http.ResponseWriter, _ *http.Request, id string, p apigen.CloseArtifactInteractiveParams) {
	if !s.artifactAvailable(w) {
		return
	}
	if err := s.artifacts.CloseInteractive(id, p.XArtifactToken); err != nil {
		artifactError(w, err)
		return
	}
	w.WriteHeader(204)
}
