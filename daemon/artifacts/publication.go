package artifacts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"zbot/zh/domain"
)

const maxBytes = 64 << 20
const maxStore = 1 << 30

type pending struct {
	s        *Service
	source   domain.ArtifactSource
	revision Revision
	staging  string
	epoch    uint64
	done     bool
}

// Prepare captures a bounded immutable snapshot before commit.
func (s *Service) Prepare(ctx context.Context, source domain.ArtifactSource, reader io.Reader) (domain.ArtifactPublication, error) {
	s.mu.Lock()
	if !s.settings.Enabled {
		s.mu.Unlock()
		return nil, ErrDisabled
	}
	epoch := s.epoch
	s.mu.Unlock()
	if source.SessionID == "" || strings.TrimSpace(source.Title) == "" || len(source.Title) > 200 || source.Filename != filepath.Base(source.Filename) || source.Filename == "." || len(source.Filename) > 255 {
		return nil, errors.New("invalid artifact metadata")
	}
	select {
	case s.staging <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
		return nil, errors.New("artifact publication busy")
	}
	p := &pending{s: s, source: source, epoch: epoch}
	file, err := os.CreateTemp(s.root, "*.stage")
	if err != nil {
		p.Abort()
		return nil, err
	}
	p.staging = file.Name()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(contextReader{ctx, reader}, maxBytes+1))
	if err == nil && n == 0 {
		err = errors.New("empty artifact file")
	}
	if err == nil && n > maxBytes {
		err = errors.New("artifact exceeds 64 MiB")
	}
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); closeErr != nil {
		err = errors.Join(err, closeErr)
	}
	if err != nil {
		p.Abort()
		return nil, err
	}
	sample, err := os.Open(p.staging)
	if err != nil {
		p.Abort()
		return nil, err
	}
	chunk := make([]byte, 512)
	count, readErr := sample.Read(chunk)
	closeErr := sample.Close()
	if readErr != nil && !errors.Is(readErr, io.EOF) || closeErr != nil {
		p.Abort()
		return nil, errors.Join(readErr, closeErr)
	}
	kind := http.DetectContentType(chunk[:count])
	if strings.HasPrefix(kind, "text/plain") || kind == "application/zip" || kind == "application/octet-stream" {
		if ext := mime.TypeByExtension(strings.ToLower(filepath.Ext(source.Filename))); ext != "" {
			kind = ext
		}
	}
	p.revision = Revision{ShareAllowed: !source.LocalOnly, ID: newID(), Filename: source.Filename, MIME: kind, Size: n, Digest: hex.EncodeToString(hash.Sum(nil)), CreatedAt: timestamp()}
	return p, nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(b)
}

// Abort removes an uncommitted staged snapshot.
func (p *pending) Abort() {
	if p.done {
		return
	}
	p.done = true
	if p.staging != "" {
		if err := os.Remove(p.staging); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("artifact staging cleanup deferred: %v", err)
		}
	}
	<-p.s.staging
}

// Commit publishes the snapshot after authorization.
func (p *pending) Commit(ctx context.Context) (domain.ArtifactReceipt, error) {
	defer p.Abort()
	s := p.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.done || ctx.Err() != nil || !s.settings.Enabled || s.epoch != p.epoch {
		return domain.ArtifactReceipt{}, ErrDisabled
	}
	var bytes int64
	for _, a := range s.artifacts {
		for _, r := range a.Revisions {
			bytes += r.Size
		}
	}
	if bytes+p.revision.Size > maxStore || (p.source.ArtifactID == "" && len(s.artifacts) >= 500) {
		return domain.ArtifactReceipt{}, errors.New("artifact store quota reached")
	}
	a := Artifact{ID: newID(), Title: p.source.Title, SessionID: p.source.SessionID, ExecutionID: p.source.ExecutionID, Agent: p.source.Agent, Ward: p.source.Ward, Published: true}
	idx := -1
	if p.source.ArtifactID != "" {
		idx = s.find(p.source.ArtifactID)
		if idx < 0 {
			return domain.ArtifactReceipt{}, ErrMissing
		}
		a = clone(s.artifacts[idx])
		if len(a.Revisions) >= 100 {
			return domain.ArtifactReceipt{}, errors.New("artifact revision limit reached")
		}
		if !a.Published || a.SessionID != p.source.SessionID || a.Ward != p.source.Ward || a.CurrentRevision != p.source.ExpectedRevision {
			return domain.ArtifactReceipt{}, errors.New("artifact revision conflict")
		}
	}
	a.CurrentRevision = p.revision.ID
	a.Published = true
	a.Revisions = append(a.Revisions, p.revision)
	if err := os.Rename(p.staging, s.blob(p.revision.ID)); err != nil {
		return domain.ArtifactReceipt{}, err
	}
	p.staging = ""
	next := slices.Clone(s.artifacts)
	if idx >= 0 {
		next[idx] = a
	} else {
		next = append([]Artifact{a}, next...)
	}
	if err := s.save("catalog.json", next); err != nil {
		if removeErr := os.Remove(s.blob(p.revision.ID)); removeErr != nil {
			return domain.ArtifactReceipt{}, errors.Join(err, removeErr)
		}
		return domain.ArtifactReceipt{}, err
	}
	s.artifacts = next
	return domain.ArtifactReceipt{ID: a.ID, Revision: p.revision.ID, Viewer: "/a/" + a.ID, Content: "/api/artifacts/" + a.ID + "/content"}, nil
}
