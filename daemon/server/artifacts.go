package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"zbot/daemon/artifacts"
	"zbot/daemon/server/apigen"
)

// SetArtifacts binds the artifact catalog.
func (s *Server) SetArtifacts(service *artifacts.Service) { s.artifacts = service }

func (s *Server) artifactAvailable(w http.ResponseWriter) bool {
	w.Header().Set("Cache-Control", "no-store")
	if s.artifacts == nil {
		writeError(w, 503, "unavailable", "artifacts unavailable")
		return false
	}
	return true
}
func artifactError(w http.ResponseWriter, err error) {
	if errors.Is(err, artifacts.ErrDisabled) {
		writeError(w, 403, "feature_disabled", "artifacts are disabled")
		return
	}
	if errors.Is(err, artifacts.ErrMissing) {
		writeError(w, 404, "not_found", "artifact unavailable")
		return
	}
	writeError(w, 500, "artifact_error", "artifact operation failed")
}

// GetArtifactSettings reads artifact feature policy.
func (s *Server) GetArtifactSettings(w http.ResponseWriter, _ *http.Request) {
	if !s.artifactAvailable(w) {
		return
	}
	writeJSON(w, 200, artifactSettingsWire(s.artifacts.Settings()))
}

// PutArtifactSettings updates artifact feature policy.
func (s *Server) PutArtifactSettings(w http.ResponseWriter, r *http.Request) {
	if !s.artifactAvailable(w) {
		return
	}
	if !connectorLocalRequest(r) {
		writeError(w, 403, "loopback_required", "artifact settings require a local operator")
		return
	}
	var body apigen.ArtifactSettings
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeError(w, 400, "invalid", "invalid settings")
		return
	}
	policy := s.artifacts.Settings()
	policy.Enabled = body.Enabled
	policy.RichPreviews = body.RichPreviews
	policy.InteractiveHTML = body.InteractiveHtml
	policy.ExternalSharing = body.ExternalSharing
	if body.ShareAddress != nil {
		policy.ShareAddress = *body.ShareAddress
	}
	if body.ShareBaseUrl != nil {
		policy.ShareBaseURL = *body.ShareBaseUrl
	}
	out, err := s.artifacts.SetSettings(policy)
	if err != nil {
		artifactError(w, err)
		return
	}
	writeJSON(w, 200, artifactSettingsWire(out))
}

// ListArtifacts returns the global or session-specific catalog.
func (s *Server) ListArtifacts(w http.ResponseWriter, r *http.Request, p apigen.ListArtifactsParams) {
	if !s.artifactAvailable(w) {
		return
	}
	session := ""
	if p.SessionId != nil {
		session = *p.SessionId
	}
	list, err := s.artifacts.List(session)
	if err != nil {
		artifactError(w, err)
		return
	}
	if !connectorLocalRequest(r) {
		list = slices.DeleteFunc(list, func(a artifacts.Artifact) bool { return !a.Published })
	}
	writeJSON(w, 200, list)
}

// GetArtifact returns artifact metadata.
func (s *Server) GetArtifact(w http.ResponseWriter, r *http.Request, id string) {
	if !s.artifactAvailable(w) {
		return
	}
	a, err := s.artifacts.Get(id)
	if err != nil {
		artifactError(w, err)
		return
	}
	if !a.Published && !connectorLocalRequest(r) {
		artifactError(w, artifacts.ErrMissing)
		return
	}
	writeJSON(w, 200, a)
}

// DeleteArtifact removes an independently published artifact.
func (s *Server) DeleteArtifact(w http.ResponseWriter, r *http.Request, id string) {
	if !s.artifactAvailable(w) {
		return
	}
	if !connectorLocalRequest(r) {
		writeError(w, 403, "loopback_required", "artifact deletion requires a local operator")
		return
	}
	if err := s.artifacts.Delete(id); err != nil {
		artifactError(w, err)
		return
	}
	w.WriteHeader(204)
}

// SetArtifactPublication updates the current revision and visibility.
func (s *Server) SetArtifactPublication(w http.ResponseWriter, r *http.Request, id string) {
	if !s.artifactAvailable(w) {
		return
	}
	if !connectorLocalRequest(r) {
		writeError(w, 403, "loopback_required", "publication management requires a local operator")
		return
	}
	var body apigen.SetArtifactPublicationJSONBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeError(w, 400, "invalid", "invalid publication")
		return
	}
	a, err := s.artifacts.SetPublication(id, body.RevisionId, body.Published)
	if err != nil {
		artifactError(w, err)
		return
	}
	writeJSON(w, 200, a)
}

// GetCurrentArtifactContent redirects to the current immutable revision.
func (s *Server) GetCurrentArtifactContent(w http.ResponseWriter, r *http.Request, id string) {
	if !s.artifactAvailable(w) {
		return
	}
	a, err := s.artifacts.Get(id)
	if err != nil {
		artifactError(w, err)
		return
	}
	if !a.Published {
		artifactError(w, artifacts.ErrMissing)
		return
	}
	http.Redirect(w, r, "/api/artifacts/"+url.PathEscape(id)+"/revisions/"+url.PathEscape(a.CurrentRevision)+"/content", http.StatusTemporaryRedirect)
}

// GetArtifactContent serves exact immutable bytes with a safe disposition.
func (s *Server) GetArtifactContent(w http.ResponseWriter, r *http.Request, id, revision string, p apigen.GetArtifactContentParams) {
	if !s.artifactAvailable(w) {
		return
	}
	file, meta, err := s.artifacts.Open(id, revision, false)
	if err != nil {
		artifactError(w, err)
		return
	}
	defer file.Close()
	inline := p.Preview != nil && *p.Preview
	kind := strings.Split(meta.MIME, ";")[0]
	switch kind {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "application/pdf", "text/plain", "text/csv", "application/json", "audio/wav", "audio/mpeg", "video/mp4", "video/webm":
	default:
		inline = false
	}
	disposition := "attachment"
	if inline {
		disposition = "inline"
	} else {
		kind = "application/octet-stream"
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": meta.Filename}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("ETag", `"`+meta.Digest+`"`)
	created, _ := time.Parse(time.RFC3339Nano, meta.CreatedAt)
	http.ServeContent(w, r, meta.Filename, created, file)
}

// HeadCurrentArtifactContent returns the stable redirect headers.
func (s *Server) HeadCurrentArtifactContent(w http.ResponseWriter, r *http.Request, id string) {
	s.GetCurrentArtifactContent(w, r, id)
}

// HeadArtifactContent returns immutable content headers.
func (s *Server) HeadArtifactContent(w http.ResponseWriter, r *http.Request, id, revision string) {
	s.GetArtifactContent(w, r, id, revision, apigen.GetArtifactContentParams{})
}

func (s *Server) detachArtifactSource(session, ward string) {
	if s.artifacts != nil {
		if err := s.artifacts.DetachSource(session, ward); err != nil {
			log.Printf("artifact source detach failed: %v", err)
		}
	}
}

// GetArtifactOfficePreview renders an Office file as a safe PDF rendition.
func (s *Server) GetArtifactOfficePreview(w http.ResponseWriter, r *http.Request, id, revision string) {
	if !s.artifactAvailable(w) {
		return
	}
	data, err := s.artifacts.OfficePreview(r.Context(), id, revision)
	if errors.Is(err, artifacts.ErrPreviewUnavailable) {
		writeError(w, 503, "preview_unavailable", "Office preview unavailable; download the original")
		return
	}
	if err != nil {
		artifactError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	http.ServeContent(w, r, "preview.pdf", time.Time{}, bytes.NewReader(data))
}

func artifactSettingsWire(v artifacts.Settings) apigen.ArtifactSettings {
	return apigen.ArtifactSettings{Enabled: v.Enabled, RichPreviews: v.RichPreviews, InteractiveHtml: v.InteractiveHTML, ExternalSharing: v.ExternalSharing, ShareAddress: &v.ShareAddress, ShareBaseUrl: &v.ShareBaseURL, OfficeAvailable: &v.OfficeAvailable, InteractiveAvailable: &v.InteractiveAvailable}
}

// GetArtifactThumbnail returns a bounded local first-page image.
func (s *Server) GetArtifactThumbnail(w http.ResponseWriter, r *http.Request, id, revision string) {
	if !s.artifactAvailable(w) {
		return
	}
	data, err := s.artifacts.Thumbnail(r.Context(), id, revision)
	if errors.Is(err, artifacts.ErrPreviewUnavailable) {
		writeError(w, 503, "preview_unavailable", "Thumbnail unavailable")
		return
	}
	if err != nil {
		artifactError(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	http.ServeContent(w, r, "thumbnail.png", time.Time{}, bytes.NewReader(data))
}
