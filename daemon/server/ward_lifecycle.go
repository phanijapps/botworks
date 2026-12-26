package server

import (
	"errors"
	"net/http"
	"os"

	apigen "zbot/daemon/server/apigen"
	"zbot/zh/domain"
)

// RegisterWard creates or adopts a user-chosen local folder.
func (s *Server) RegisterWard(w http.ResponseWriter, r *http.Request) {
	var req apigen.WardRegistration
	if !decodeBoundedJSON(w, r, 32<<10, &req) {
		return
	}
	life, release := s.wardMutation(w)
	if life == nil {
		return
	}
	defer release()
	info, err := life.RegisterWard(r.Context(), req.Name, derefStr(req.Path), string(req.Mode))
	if err != nil {
		writeWardLocationError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, wardSummaryView(info))
}

// RelocateWard moves an idle ward or relinks its original folder.
func (s *Server) RelocateWard(w http.ResponseWriter, r *http.Request, name string) {
	var req apigen.WardRelocation
	if !decodeBoundedJSON(w, r, 32<<10, &req) {
		return
	}
	life, release := s.wardMutation(w)
	if life == nil {
		return
	}
	defer release()
	info, err := life.RelocateWard(r.Context(), name, req.Path, string(req.Mode))
	if err != nil {
		writeWardLocationError(w, err)
		return
	}
	s.evictWardHosts(name)
	writeJSON(w, http.StatusOK, wardSummaryView(info))
}

func (s *Server) wardMutation(w http.ResponseWriter) (domain.WardLifecycle, func()) {
	life, ok := s.wards.(domain.WardLifecycle)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "wards_unavailable", "ward management is not available")
		return nil, nil
	}
	if gate, ok := s.chat.(vaultDeletionGate); ok {
		if release, admitted := gate.TryVaultDeletion(); admitted {
			return life, release
		}
		writeError(w, http.StatusConflict, "vault_busy", "wait for running work before changing ward folders")
		return nil, nil
	}
	return life, func() {}
}

func writeWardLocationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrUnknownWard):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, domain.ErrWardOrphaned), errors.Is(err, domain.ErrWardLocationConflict), errors.Is(err, os.ErrExist):
		writeError(w, http.StatusConflict, "ward_location_conflict", err.Error())
	default:
		writeError(w, http.StatusBadRequest, "ward_location", err.Error())
	}
}

func wardLocationView(location *domain.WardLocation) *apigen.WardLocation {
	if location == nil {
		return nil
	}
	return &apigen.WardLocation{Id: location.ID, Path: location.Path, Orphaned: location.Orphaned}
}
