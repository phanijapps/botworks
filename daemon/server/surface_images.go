package server

import (
	"bytes"
	"database/sql"
	"errors"
	"net/http"
	"time"
)

// GetSurfaceImage serves a normalized raster owned by an assistant reply.
func (s *Server) GetSurfaceImage(w http.ResponseWriter, r *http.Request, messageID, blockID string) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "images are unavailable")
		return
	}
	asset, err := s.db.SurfaceImage(messageID, blockID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "result image not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "result image could not be read")
		return
	}
	w.Header().Set("Content-Type", asset.MIME)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(asset.Data))
}
