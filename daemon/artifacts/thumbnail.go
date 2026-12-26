package artifacts

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"strings"
	"time"
)

type thumbnailKey struct{ artifact, revision string }

// Thumbnail renders a bounded first-page PNG. Admission is serialized so
// visible cards cannot spawn an unbounded number of document converters.
func (s *Service) Thumbnail(ctx context.Context, id, revision string) ([]byte, error) {
	s.mu.Lock()
	enabled := s.settings.Enabled && s.settings.RichPreviews
	epoch := s.thumbnailEpoch
	s.mu.Unlock()
	if !enabled {
		return nil, ErrDisabled
	}
	select {
	case s.thumbnailAdmission <- struct{}{}:
		defer func() { <-s.thumbnailAdmission }()
	default:
		return nil, ErrPreviewUnavailable
	}
	work, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	select {
	case s.thumbnailGate <- struct{}{}:
		defer func() { <-s.thumbnailGate }()
	case <-work.Done():
		return nil, ErrPreviewUnavailable
	}
	file, meta, err := s.Open(id, revision, false)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	key := thumbnailKey{id, revision}
	s.mu.Lock()
	if !s.settings.Enabled || !s.settings.RichPreviews || s.thumbnailEpoch != epoch {
		s.mu.Unlock()
		return nil, ErrDisabled
	}
	idx := s.find(id)
	if idx < 0 || !s.artifacts[idx].Published {
		s.mu.Unlock()
		return nil, ErrMissing
	}
	if cached := s.thumbnails[key]; cached != nil {
		s.mu.Unlock()
		return cached, nil
	}
	s.thumbnailCancel = cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		s.thumbnailCancel = nil
		s.mu.Unlock()
	}()
	var input io.Reader = file
	if strings.Split(meta.MIME, ";")[0] != "application/pdf" {
		pdf, err := s.OfficePreview(work, id, revision)
		if err != nil {
			return nil, err
		}
		input = bytes.NewReader(pdf)
	}
	png, err := pdfThumbnail(work, input)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if work.Err() != nil || s.thumbnailEpoch != epoch || !s.settings.Enabled || !s.settings.RichPreviews {
		return nil, ErrDisabled
	}
	if len(s.thumbnails) >= 16 {
		for old := range s.thumbnails {
			delete(s.thumbnails, old)
			break
		}
	}
	s.thumbnails[key] = png
	return png, nil
}

func pdfThumbnail(ctx context.Context, input io.Reader) ([]byte, error) {
	if _, err := exec.LookPath("pdftoppm"); err != nil || !previewRuntimeAvailable() {
		return nil, ErrPreviewUnavailable
	}
	args := []string{"--unshare-all", "--die-with-parent", "--new-session", "--clearenv",
		"--ro-bind", "/usr", "/usr", "--ro-bind", "/lib", "/lib", "--ro-bind", "/lib64", "/lib64",
		"--ro-bind", "/etc/fonts", "/etc/fonts", "--ro-bind", "/etc/ld.so.cache", "/etc/ld.so.cache",
		"--proc", "/proc", "--dev", "/dev", "--size", "67108864", "--tmpfs", "/tmp", "--chdir", "/tmp",
		"--setenv", "HOME", "/tmp", "--", "/usr/bin/pdftoppm", "-f", "1", "-l", "1", "-scale-to", "480", "-png", "-"}
	cmd := previewCommand(ctx, args)
	cmd.Stdin = input
	cmd.Stderr = io.Discard
	var output bytes.Buffer
	cmd.Stdout = &limitedPreviewWriter{output: &output, limit: 2 << 20}
	if err := cmd.Run(); err != nil || !bytes.HasPrefix(output.Bytes(), []byte("\x89PNG\r\n\x1a\n")) {
		return nil, ErrPreviewUnavailable
	}
	return output.Bytes(), nil
}
