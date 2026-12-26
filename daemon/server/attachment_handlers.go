package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/store"
)

// SetAttachmentConfig sets the upload limits before the daemon serves requests.
func (s *Server) SetAttachmentConfig(cfg config.AttachmentConfig) {
	s.attachmentLimits = apigen.ChatAttachmentLimits{
		MaxFileBytes: cfg.MaxFileMiB << 20, MaxMessageBytes: cfg.MaxMessageMiB << 20, MaxFiles: store.MaxChatAttachments,
	}
	if s.db != nil {
		reapAttachmentSpool(s.attachmentSpool())
	}
}

// SetAttachmentCleanup wires deletion of engine-owned disposable copies.
func (s *Server) SetAttachmentCleanup(cleanup func(string)) { s.attachmentCleanup = cleanup }

func (s *Server) clearAttachmentCopies(session string) {
	if s.attachmentCleanup != nil {
		s.attachmentCleanup(session)
	}
}

func (s *Server) attachmentSpool() string {
	return filepath.Join(filepath.Dir(s.db.Path()), "attachment-spool")
}

func reapAttachmentSpool(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasPrefix(entry.Name(), "upload-") {
			info, err := entry.Info()
			if err == nil && time.Since(info.ModTime()) > 10*time.Minute {
				if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
					log.Printf("could not remove an expired chat upload: %v", err)
				}
			}
		}
	}
}

func (s *Server) chatAttachmentLimits() apigen.ChatAttachmentLimits {
	if s.attachmentLimits.MaxFiles == 0 {
		cfg := config.DefaultAttachmentConfig()
		return apigen.ChatAttachmentLimits{MaxFileBytes: cfg.MaxFileMiB << 20, MaxMessageBytes: cfg.MaxMessageMiB << 20, MaxFiles: store.MaxChatAttachments}
	}
	return s.attachmentLimits
}

// GetChatAttachmentLimits reports the daemon's effective limits to the composer.
func (s *Server) GetChatAttachmentLimits(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.chatAttachmentLimits())
}

func attachmentLabel(name string) string {
	name = strings.TrimSpace(path.Base(strings.ReplaceAll(name, "\\", "/")))
	name = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, name)
	runes := []rune(name)
	if len(runes) > 255 {
		name = string(runes[:255])
	}
	if name == "" || name == "." || name == ".." || name == "/" {
		return "attachment"
	}
	return name
}

func chatAttachmentView(file store.Attachment) apigen.ChatAttachment {
	return apigen.ChatAttachment{Id: file.ID, Name: file.Name, Size: file.Size}
}

func attachmentViews(files []store.Attachment) []apigen.ChatAttachment {
	out := make([]apigen.ChatAttachment, 0, len(files))
	for _, file := range files {
		out = append(out, chatAttachmentView(file))
	}
	return out
}

// StageChatAttachment copies a bounded upload before taking a store write lock.
func (s *Server) StageChatAttachment(w http.ResponseWriter, r *http.Request, sessionId apigen.SessionId, params apigen.StageChatAttachmentParams) {
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "attachment store not wired")
		return
	}
	if kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || kind != "application/octet-stream" {
		writeError(w, http.StatusBadRequest, "invalid_request", "expected an application/octet-stream upload")
		return
	}
	ctx := r.Context()
	id := string(sessionId)
	epoch, err := s.db.AttachmentEpoch(ctx, id)
	if err != nil {
		s.writeAttachmentError(w, err)
		return
	}
	limits := s.chatAttachmentLimits()
	if r.ContentLength > limits.MaxFileBytes {
		s.writeAttachmentError(w, store.ErrAttachmentLimit)
		return
	}
	if s.attachmentUploads.Add(1) > 4 {
		s.attachmentUploads.Add(-1)
		s.writeAttachmentError(w, store.ErrAttachmentLimit)
		return
	}
	defer s.attachmentUploads.Add(-1)

	dir := s.attachmentSpool()
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		s.writeAttachmentError(w, err)
		return
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		s.writeAttachmentError(w, errors.New("upload spool is unavailable"))
		return
	}
	reapAttachmentSpool(dir)
	tmp, err := os.CreateTemp(dir, "upload-")
	if err != nil {
		s.writeAttachmentError(w, err)
		return
	}
	// Unix can unlink an open spool. Platforms that cannot do so remove
	// it on close, with startup cleanup for files from interrupted processes.
	unlinked := os.Remove(tmp.Name()) == nil
	defer func() {
		_ = tmp.Close()
		if !unlinked {
			if err := os.Remove(tmp.Name()); err != nil && !errors.Is(err, os.ErrNotExist) {
				log.Printf("could not remove a temporary chat upload: %v", err)
			}
		}
	}()
	controller := http.NewResponseController(w)
	if controller.SetReadDeadline(time.Now().Add(10*time.Minute)) == nil {
		defer func() {
			if err := controller.SetReadDeadline(time.Time{}); err != nil {
				log.Printf("could not reset chat upload deadline: %v", err)
			}
		}()
	}
	count, err := io.Copy(tmp, http.MaxBytesReader(w, r.Body, limits.MaxFileBytes))
	if err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			s.writeAttachmentError(w, store.ErrAttachmentLimit)
		} else {
			writeError(w, http.StatusBadRequest, "upload_interrupted", "could not finish reading the uploaded file")
		}
		return
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		s.writeAttachmentError(w, err)
		return
	}
	file, err := s.db.StageAttachment(ctx, id, epoch, attachmentLabel(params.Name), count, limits.MaxMessageBytes, tmp)
	if err != nil {
		s.writeAttachmentError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, chatAttachmentView(file))
}

// DownloadChatAttachment serves a saved file from its owning conversation.
func (s *Server) DownloadChatAttachment(w http.ResponseWriter, r *http.Request, sessionId apigen.SessionId, attachmentId string) {
	if s.db == nil {
		writeError(w, http.StatusNotFound, "not_found", "attachment unavailable")
		return
	}
	file, err := s.db.ChatAttachment(r.Context(), string(sessionId), attachmentId)
	if err != nil {
		s.writeAttachmentError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Name}))
	w.Header().Set("Content-Length", fmt.Sprint(file.Size))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	if err := s.db.CopyChatAttachment(r.Context(), string(sessionId), attachmentId, w); err != nil && r.Context().Err() == nil {
		log.Printf("chat attachment download was interrupted: %v", err)
	}
}

// GetAttachmentSubmission reconciles lost responses and steers awaiting recovery.
func (s *Server) GetAttachmentSubmission(w http.ResponseWriter, r *http.Request, sessionId apigen.SessionId, submissionId string) {
	if s.db == nil {
		writeError(w, http.StatusNotFound, "not_found", "submission unavailable")
		return
	}
	id, status, saved, files, err := s.db.AttachmentSubmission(r.Context(), string(sessionId), submissionId)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "submission unavailable")
		return
	}
	writeJSON(w, http.StatusOK, apigen.AttachmentSubmission{Id: id, Status: apigen.AttachmentSubmissionStatus(status), SavedMessage: &saved, Attachments: attachmentViews(files)})
}

var submissionIDPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
var attachmentIDPattern = regexp.MustCompile(`^att-[a-f0-9]{32}$`)

func (s *Server) attachmentSend(w http.ResponseWriter, ctx context.Context, text string, refs *[]string, id *string) (context.Context, bool) {
	if refs == nil || len(*refs) == 0 {
		if strings.TrimSpace(text) == "" || id != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "send a message or attach at least one file")
			return ctx, false
		}
		return ctx, true
	}
	if id == nil || !submissionIDPattern.MatchString(*id) || len(*refs) > store.MaxChatAttachments || s.db == nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid attachment submission")
		return ctx, false
	}
	for _, ref := range *refs {
		if !attachmentIDPattern.MatchString(ref) {
			writeError(w, http.StatusBadRequest, "invalid_request", "invalid attachment reference")
			return ctx, false
		}
	}
	limits := s.chatAttachmentLimits()
	return store.WithAttachmentSend(ctx, store.AttachmentSend{ID: *id, Text: text, Files: *refs, MaxFile: limits.MaxFileBytes, MaxMessage: limits.MaxMessageBytes}), true
}

func (s *Server) writeAttachmentError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrAttachmentLimit):
		limits := s.chatAttachmentLimits()
		writeError(w, http.StatusRequestEntityTooLarge, "attachment_limit",
			fmt.Sprintf("attachment size or staging quota exceeded (%d MiB per file, %d MiB per message)", limits.MaxFileBytes>>20, limits.MaxMessageBytes>>20))
	case errors.Is(err, store.ErrAttachmentMissing), errors.Is(err, store.ErrSessionMissing):
		writeError(w, http.StatusNotFound, "attachment_unavailable", err.Error())
	case errors.Is(err, store.ErrAttachmentConflict):
		writeError(w, http.StatusConflict, "attachment_conflict", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "attachment_error", "could not access attachment storage")
	}
}

func attachmentChatError(err error) *apigen.ProviderError {
	for _, typed := range []struct {
		err  error
		code string
	}{{store.ErrAttachmentMissing, "attachment_unavailable"}, {store.ErrAttachmentLimit, "attachment_limit"}, {store.ErrAttachmentConflict, "attachment_conflict"}} {
		if errors.Is(err, typed.err) {
			return &apigen.ProviderError{Code: typed.code, Message: err.Error(), Reason: apigen.ProviderFailureReasonMalformed}
		}
	}
	return nil
}
