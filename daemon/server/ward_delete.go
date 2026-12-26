package server

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"time"

	"zbot/daemon/warddelete"
	"zbot/zh/domain"
)

type vaultDeletionGate interface {
	TryVaultDeletion() (func(), bool)
	EvictWard(string)
}

// DeleteWard permanently deletes one ward and its current session trees.
func (s *Server) DeleteWard(w http.ResponseWriter, r *http.Request, name string) {
	gate, ok := s.chat.(vaultDeletionGate)
	if s.wards == nil || s.db == nil || !ok || s.wardEvictor == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "ward deletion is not available")
		return
	}
	release, ok := gate.TryVaultDeletion()
	if !ok {
		writeError(w, http.StatusConflict, "vault_busy", "wait for running work to finish before deleting a ward")
		return
	}
	safeToRelease := true
	defer func() {
		if safeToRelease {
			release()
		}
	}()
	if locations, ok := s.wards.(interface {
		RegisteredWardLocation(string) *domain.WardLocation
	}); ok {
		location := locations.RegisteredWardLocation(name)
		if location != nil && location.Orphaned {
			writeError(w, http.StatusConflict, "ward_orphaned", "relink the ward before deleting it")
			return
		}
		if location != nil && location.Path != filepath.Join(s.wards.Root(), name) {
			writeError(w, http.StatusConflict, "external_ward", "move the ward back to the default vault before deleting it")
			return
		}
	}
	s.speechAdmission.Lock()
	defer s.speechAdmission.Unlock()
	c := warddelete.ForVault(s.db, s.wards)
	c.ForgetMemory = s.forgetWardMemory // the ward's memory realm goes with it (knowledge-graph R3)
	if err := c.Recover(r.Context()); err != nil {
		writeError(w, http.StatusConflict, "recovery_required", "a previous ward deletion needs recovery")
		return
	}
	ids, committed, err := c.Delete(r.Context(), name)
	if committed {
		s.detachArtifactSource("", name)
		gate.EvictWard(name)
		s.wardEvictor(name)
		for _, id := range ids {
			s.detachArtifactSource(id, "")
			s.clearAttachmentCopies(id)
			if s.speech != nil {
				s.speech.CancelSession(id)
			}
			if s.wardDropper != nil {
				s.wardDropper(id)
			}
		}
	}
	if errors.Is(err, warddelete.ErrMissing) {
		writeError(w, http.StatusNotFound, "not_found", "no such ward")
		return
	}
	if err != nil {
		// Recovery must not stop because the client disconnected.
		recoveryCtx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 30*time.Second)
		defer cancel()
		if recoveryErr := c.Recover(recoveryCtx); recoveryErr != nil {
			safeToRelease = false
			if s.shutdown != nil {
				go s.shutdown()
			}
			writeError(w, http.StatusInternalServerError, "recovery_required", "ward deletion was interrupted; recovery is required")
			return
		}
		if committed {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeError(w, http.StatusInternalServerError, "delete_failed", "ward deletion failed; the ward was restored")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
