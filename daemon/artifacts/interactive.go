package artifacts

import (
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// InteractiveSession is a capability-scoped local preview handle.
type InteractiveSession struct {
	ID     string `json:"id"`
	Token  string `json:"token"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// InteractiveInput describes one bounded user input to a preview.
type InteractiveInput struct {
	Kind        string
	X, Y, Delta int
	Key, Text   string
}

type interactiveJob struct {
	info               InteractiveSession
	artifact, revision string
	ctx                context.Context
	cancel             context.CancelFunc
	browser            *isolatedBrowser
}

// StartInteractive starts an isolated Chrome process for a published HTML revision.
func (s *Service) StartInteractive(ctx context.Context, id, revision string, width, height int) (InteractiveSession, error) {
	if width < 320 || width > 1600 || height < 240 || height > 1200 {
		return InteractiveSession{}, errors.New("invalid preview size")
	}
	if !browserAvailable() {
		return InteractiveSession{}, ErrPreviewUnavailable
	}
	file, meta, err := s.Open(id, revision, false)
	if err != nil {
		return InteractiveSession{}, err
	}
	defer file.Close()
	if !strings.HasPrefix(meta.MIME, "text/html") || meta.Size > 4<<20 {
		return InteractiveSession{}, ErrPreviewUnavailable
	}
	s.mu.Lock()
	if !s.settings.Enabled || !s.settings.InteractiveHTML {
		s.mu.Unlock()
		return InteractiveSession{}, ErrDisabled
	}
	idx := s.find(id)
	if idx < 0 || !s.artifacts[idx].Published {
		s.mu.Unlock()
		return InteractiveSession{}, ErrMissing
	}
	for key, j := range s.interactive {
		if j.ctx.Err() != nil {
			delete(s.interactive, key)
		}
	}
	if len(s.interactive) >= 2 {
		s.mu.Unlock()
		return InteractiveSession{}, ErrPreviewUnavailable
	}
	jobCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	job := &interactiveJob{info: InteractiveSession{ID: newID(), Token: newID(), Width: width, Height: height}, artifact: id, revision: revision, ctx: jobCtx, cancel: cancel}
	s.interactive[job.info.ID] = job
	s.mu.Unlock()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	dir, err := os.MkdirTemp(s.root, "interactive-")
	if err != nil {
		cancel()
		return InteractiveSession{}, err
	}
	f, err := os.Create(filepath.Join(dir, "index.html"))
	if err == nil {
		_, err = io.Copy(f, contextReader{jobCtx, file})
		if closeErr := f.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}
	if err != nil {
		cancel()
		_ = os.RemoveAll(dir)
		return InteractiveSession{}, err
	}
	browser, err := openBrowser(jobCtx, cancel, dir, width, height)
	if err != nil {
		cancel()
		_ = os.RemoveAll(dir)
		return InteractiveSession{}, ErrPreviewUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if jobCtx.Err() != nil || s.interactive[job.info.ID] != job || !s.settings.Enabled || !s.settings.InteractiveHTML {
		cancel()
		return InteractiveSession{}, ErrDisabled
	}
	job.browser = browser
	return job.info, nil
}

func (s *Service) interactiveJob(id, token string) (*interactiveJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job := s.interactive[id]
	if job == nil || job.browser == nil || job.ctx.Err() != nil || !s.settings.Enabled || !s.settings.InteractiveHTML || subtle.ConstantTimeCompare([]byte(token), []byte(job.info.Token)) != 1 {
		return nil, ErrMissing
	}
	idx := s.find(job.artifact)
	if idx < 0 || !s.artifacts[idx].Published {
		return nil, ErrMissing
	}
	return job, nil
}

// InteractiveFrame returns a frame optionally after applying user input.
func (s *Service) InteractiveFrame(id, token string, input *InteractiveInput) ([]byte, error) {
	job, err := s.interactiveJob(id, token)
	if err != nil {
		return nil, err
	}
	b := job.browser
	b.mu.Lock()
	defer b.mu.Unlock()
	if job.ctx.Err() != nil {
		return nil, ErrMissing
	}
	if input != nil {
		if input.X < 0 || input.X > job.info.Width || input.Y < 0 || input.Y > job.info.Height || input.Delta < -2000 || input.Delta > 2000 || len(input.Key) > 30 || len(input.Text) > 256 {
			return nil, errors.New("invalid preview input")
		}
		if err = b.input(*input); err != nil {
			return nil, err
		}
	}
	return b.frame()
}

// CloseInteractive closes one authorized preview.
func (s *Service) CloseInteractive(id, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	job := s.interactive[id]
	if job == nil || subtle.ConstantTimeCompare([]byte(token), []byte(job.info.Token)) != 1 {
		return ErrMissing
	}
	job.cancel()
	delete(s.interactive, id)
	return nil
}

func (s *Service) cancelInteractiveLocked() {
	for id, job := range s.interactive {
		job.cancel()
		delete(s.interactive, id)
	}
}
