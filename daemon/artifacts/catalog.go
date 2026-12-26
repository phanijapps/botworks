package artifacts

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// ErrDisabled is returned when artifact publishing is disabled.
var ErrDisabled = errors.New("artifacts are disabled")

// ErrMissing is returned for an unavailable artifact.
var ErrMissing = errors.New("artifact unavailable")

// Settings is the local artifact feature policy.
type Settings struct {
	Enabled              bool   `json:"enabled"`
	RichPreviews         bool   `json:"rich_previews"`
	InteractiveHTML      bool   `json:"interactive_html"`
	ExternalSharing      bool   `json:"external_sharing"`
	ShareAddress         string `json:"share_address,omitempty"`
	ShareBaseURL         string `json:"share_base_url,omitempty"`
	OfficeAvailable      bool   `json:"office_available,omitempty"`
	InteractiveAvailable bool   `json:"interactive_available,omitempty"`
	ShareEpoch           uint64 `json:"share_epoch,omitempty"`
}

// Revision describes one immutable file.
type Revision struct {
	ShareAllowed bool   `json:"share_allowed"`
	ID           string `json:"id"`
	Filename     string `json:"filename"`
	MIME         string `json:"mime"`
	Size         int64  `json:"size"`
	Digest       string `json:"digest"`
	CreatedAt    string `json:"created_at"`
}

// Artifact is one stable publication identity.
type Artifact struct {
	ID              string     `json:"id"`
	Title           string     `json:"title"`
	SessionID       string     `json:"session_id"`
	ExecutionID     string     `json:"execution_id"`
	Agent           string     `json:"agent"`
	Ward            string     `json:"ward"`
	CurrentRevision string     `json:"current_revision"`
	ShareEpoch      uint64     `json:"share_epoch,omitempty"`
	Published       bool       `json:"published"`
	Revisions       []Revision `json:"revisions"`
}

// Service owns the artifact catalog and publication policy.
type Service struct {
	shares                 []shareRecord
	shareHTTP              *http.Server
	mu                     sync.Mutex
	root                   string
	settings               Settings
	artifacts              []Artifact
	epoch                  uint64
	staging                chan struct{}
	officeRoot             string
	officeCancel           context.CancelFunc
	officeCache            officeCache
	thumbnailGate          chan struct{}
	thumbnailAdmission     chan struct{}
	thumbnailEpoch         uint64
	guestMarkdownAdmission chan struct{}
	thumbnailCancel        context.CancelFunc
	thumbnails             map[thumbnailKey][]byte
	interactive            map[string]*interactiveJob
}

// New opens the local artifact store.
func New(home string) (*Service, error) {
	s := &Service{interactive: map[string]*interactiveJob{}, officeRoot: filepath.Join(home, "runtime", "artifacts", "office", "root"), root: filepath.Join(home, "data", "artifacts"), settings: Settings{Enabled: true, RichPreviews: true}, artifacts: []Artifact{}, staging: make(chan struct{}, 4), thumbnailGate: make(chan struct{}, 1), thumbnailAdmission: make(chan struct{}, 8), guestMarkdownAdmission: make(chan struct{}, 4), thumbnails: make(map[thumbnailKey][]byte)}
	if err := os.MkdirAll(s.root, 0700); err != nil {
		return nil, err
	}
	for path, out := range map[string]any{"settings.json": &s.settings, "catalog.json": &s.artifacts} {
		if err := s.load(path, out); err != nil {
			return nil, err
		}
	}
	if err := s.reap(); err != nil {
		return nil, err
	}
	if err := s.loadShares(); err != nil {
		// A port conflict must not keep the local publishing library offline.
		s.settings.ExternalSharing = false
		s.settings.ShareEpoch++
		s.shares = nil
		if err := s.save("settings.json", s.settings); err != nil {
			return nil, err
		}
	}
	return s, nil
}
func (s *Service) load(path string, out any) error {
	raw, err := os.ReadFile(filepath.Join(s.root, path))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func (s *Service) reap() error {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return err
	}
	referenced := map[string]bool{}
	for _, a := range s.artifacts {
		for _, r := range a.Revisions {
			referenced[r.ID+".blob"] = true
		}
	}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ".stage" || (filepath.Ext(entry.Name()) == ".blob" && !referenced[entry.Name()]) {
			if err = os.Remove(filepath.Join(s.root, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) save(name string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(s.root, ".manifest-*.stage")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(raw); err != nil {
		if closeErr := file.Close(); closeErr != nil {
			return errors.Join(err, closeErr)
		}
		return err
	}
	if err = file.Sync(); err != nil {
		if closeErr := file.Close(); closeErr != nil {
			return errors.Join(err, closeErr)
		}
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(s.root, name))
}

// Settings returns the active policy.
func (s *Service) Settings() Settings { s.mu.Lock(); defer s.mu.Unlock(); return s.settingsLocked() }
func (s *Service) settingsLocked() Settings {
	value := s.settings
	value.OfficeAvailable = s.officeAvailable()
	value.InteractiveAvailable = browserAvailable()
	return value
}

// Enabled reports whether new publications are admitted.
func (s *Service) Enabled() bool { return s.Settings().Enabled }

// SetSettings updates policy atomically. Optional workers are canceled when their policy is disabled.
func (s *Service) SetSettings(value Settings) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if value.InteractiveHTML && !browserAvailable() {
		return s.settings, ErrPreviewUnavailable
	}
	value.OfficeAvailable = false
	value.InteractiveAvailable = false
	var err error
	value, err = normalizeIngress(value)
	if err != nil {
		return s.settings, err
	}
	value.ShareEpoch = s.settings.ShareEpoch
	if (s.settings.Enabled && !value.Enabled) || (s.settings.ExternalSharing && !value.ExternalSharing) || s.settings.ShareAddress != value.ShareAddress || s.settings.ShareBaseURL != value.ShareBaseURL {
		value.ShareEpoch++
	}
	listener, err := s.prepareIngress(value)
	if err != nil {
		return s.settings, err
	}
	if err = s.save("settings.json", value); err != nil {
		if listener != nil {
			_ = listener.Close()
		}
		return s.settings, err
	}
	s.applyIngressLocked(value, listener)
	if value.Enabled != s.settings.Enabled {
		s.epoch++
	}
	if !value.Enabled || !value.InteractiveHTML {
		s.cancelInteractiveLocked()
	}
	if !value.Enabled || !value.RichPreviews {
		s.cancelOfficeLocked()
	}
	s.settings = value
	return s.settingsLocked(), nil
}

func clone(a Artifact) Artifact { a.Revisions = slices.Clone(a.Revisions); return a }
func (s *Service) find(id string) int {
	return slices.IndexFunc(s.artifacts, func(a Artifact) bool { return a.ID == id })
}

// List returns catalog metadata for one session or the entire library.
func (s *Service) List(session string) ([]Artifact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.settings.Enabled {
		return nil, ErrDisabled
	}
	list := []Artifact{}
	for _, a := range s.artifacts {
		if session == "" || a.SessionID == session {
			list = append(list, clone(a))
		}
	}
	return list, nil
}

// Get returns metadata for a committed artifact.
func (s *Service) Get(id string) (Artifact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.settings.Enabled {
		return Artifact{}, ErrDisabled
	}
	idx := s.find(id)
	if idx < 0 {
		return Artifact{}, ErrMissing
	}
	return clone(s.artifacts[idx]), nil
}

// SetPublication changes the current revision and publication state.
func (s *Service) SetPublication(id, revision string, published bool) (Artifact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.settings.Enabled {
		return Artifact{}, ErrDisabled
	}
	idx := s.find(id)
	if idx < 0 {
		return Artifact{}, ErrMissing
	}
	a := clone(s.artifacts[idx])
	if !slices.ContainsFunc(a.Revisions, func(r Revision) bool { return r.ID == revision }) {
		return Artifact{}, ErrMissing
	}
	a.CurrentRevision = revision
	if a.Published && !published {
		a.ShareEpoch++
	}
	a.Published = published
	next := slices.Clone(s.artifacts)
	next[idx] = a
	if err := s.save("catalog.json", next); err != nil {
		return Artifact{}, err
	}
	s.artifacts = next
	s.epoch++
	s.cancelOfficeLocked()
	s.cancelInteractiveLocked()
	return clone(a), nil
}

// Delete removes the catalog entry and its content.
func (s *Service) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.settings.Enabled {
		return ErrDisabled
	}
	idx := s.find(id)
	if idx < 0 {
		return ErrMissing
	}
	a := s.artifacts[idx]
	next := slices.Delete(slices.Clone(s.artifacts), idx, idx+1)
	if err := s.save("catalog.json", next); err != nil {
		return err
	}
	s.artifacts = next
	s.epoch++
	s.cancelOfficeLocked()
	s.cancelInteractiveLocked()
	for _, r := range a.Revisions {
		if err := os.Remove(s.blob(r.ID)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
func (s *Service) blob(id string) string { return filepath.Join(s.root, id+".blob") }
func newID() string                      { return rand.Text() }
func timestamp() string                  { return time.Now().UTC().Format(time.RFC3339Nano) }

// DetachSource preserves published files while removing deleted conversation links.
func (s *Service) DetachSource(session, ward string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := slices.Clone(s.artifacts)
	changed := false
	for i, a := range next {
		if session != "" && a.SessionID == session {
			a.SessionID = ""
			changed = true
		}
		if ward != "" && a.Ward == ward {
			a.Ward = ""
			a.SessionID = ""
			changed = true
		}
		next[i] = a
	}
	if !changed {
		return nil
	}
	if err := s.save("catalog.json", next); err != nil {
		return err
	}
	s.artifacts = next
	s.epoch++
	s.cancelOfficeLocked()
	s.cancelInteractiveLocked()
	return nil
}

func (s *Service) cancelOfficeLocked() {
	if s.officeCancel != nil {
		s.officeCancel()
	}
	s.officeCache = officeCache{}
	if s.thumbnailCancel != nil {
		s.thumbnailCancel()
	}
	clear(s.thumbnails)
	s.thumbnailEpoch++
}

// Close terminates local preview workers.
func (s *Service) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelOfficeLocked()
	s.cancelInteractiveLocked()
	if s.shareHTTP != nil {
		_ = s.shareHTTP.Close()
		s.shareHTTP = nil
	}
}
