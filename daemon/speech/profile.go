package speech

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Voice is a registered model speaker.
type Voice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Profile binds a model version to its local adapter.
type Profile struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Engine    string  `json:"engine"`
	Model     string  `json:"model"`
	Version   string  `json:"version"`
	Directory string  `json:"directory,omitempty"`
	Endpoint  string  `json:"endpoint,omitempty"`
	Voices    []Voice `json:"voices"`
	Ready     bool    `json:"ready"`
	Digest    string  `json:"digest,omitempty"`
}

// Selection identifies the profile, voice and speech rate.
type Selection struct {
	ProfileID string  `json:"profile_id"`
	VoiceID   string  `json:"voice_id"`
	Speed     float64 `json:"speed"`
}

// Catalog contains the registered profiles and active default.
type Catalog struct {
	Profiles []Profile  `json:"profiles"`
	Selected *Selection `json:"selected,omitempty"`
}

var profileID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`)

func (s *Service) configPath() string { return filepath.Join(s.home, "config", "speech.json") }

func (s *Service) load() {
	data, err := os.ReadFile(s.configPath())
	if err == nil {
		_ = json.Unmarshal(data, &s.catalog)
	}
	if s.catalog.Profiles == nil {
		s.catalog.Profiles = []Profile{}
	}
}

func (s *Service) save(c Catalog) error {
	dir := filepath.Dir(s.configPath())
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".speech-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), s.configPath())
}

func localEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.Port() == "" {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return ip != nil && ip.IsLoopback()
}

func (s *Service) modelDir(p Profile) (string, error) {
	if !profileID.MatchString(p.Directory) {
		return "", errors.New("model directory must be a single local folder name")
	}
	root := filepath.Join(s.home, "models", "speech", "models")
	path := filepath.Join(root, p.Directory)
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", errors.New("model directory is missing")
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil || !strings.HasPrefix(resolved, realRoot+string(filepath.Separator)) {
		return "", errors.New("model directory is outside the local speech store")
	}
	return resolved, nil
}

func (s *Service) validate(p Profile) error {
	if !profileID.MatchString(p.ID) || strings.TrimSpace(p.Name) == "" || len(p.Name) > 100 || p.Model == "" || len(p.Model) > 128 || p.Version == "" || len(p.Version) > 80 || len(p.Voices) == 0 || len(p.Voices) > 256 {
		return errors.New("provide an ID, name, model, version and voices")
	}
	seen := map[string]bool{}
	for _, v := range p.Voices {
		if v.ID == "" || len(v.ID) > 100 || v.Name == "" || len(v.Name) > 100 || seen[v.ID] {
			return errors.New("invalid or duplicate voice")
		}
		seen[v.ID] = true
		if p.Engine != "local-http" {
			if n, e := strconv.Atoi(v.ID); e != nil || n < 0 || n > 1024 {
				return errors.New("ONNX voices require numeric speaker IDs")
			}
		}
	}
	switch p.Engine {
	case "sherpa-onnx", "piper":
		dir, err := s.modelDir(p)
		if err != nil {
			return err
		}
		files, _ := filepath.Glob(filepath.Join(dir, "*.onnx"))
		if len(files) == 0 {
			return errors.New("no ONNX model found")
		}
		required := []string{"tokens.txt", "espeak-ng-data"}
		if p.Engine == "sherpa-onnx" {
			required = append(required, "voices.bin")
		}
		for _, name := range required {
			if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
				return fmt.Errorf("missing %s", name)
			}
		}
	case "local-http":
		if !localEndpoint(p.Endpoint) {
			return errors.New("speech endpoint must use an explicit loopback IP and port")
		}
	default:
		return errors.New("unsupported speech adapter")
	}
	return nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

func (s *Service) fingerprint(ctx context.Context, p Profile) (string, error) {
	if p.Engine == "local-http" {
		return "", nil
	}
	dir, err := s.modelDir(p)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	var files int
	var total int64
	err = filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		files++
		if files > 20000 {
			return errors.New("speech model has too many files")
		}
		if e.IsDir() {
			return nil
		}
		if !e.Type().IsRegular() {
			return errors.New("model files must be regular files")
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(h, rel+"\x00"); err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		info, statErr := f.Stat()
		if statErr != nil {
			_ = f.Close()
			return statErr
		}
		if info.Size() < 0 || info.Size() > 2<<30-total {
			_ = f.Close()
			return errors.New("speech model exceeds 2 GiB")
		}
		total += info.Size()
		n, err := io.Copy(h, contextReader{ctx, io.LimitReader(f, info.Size()+1)})
		if err == nil && n != info.Size() {
			err = errors.New("model changed while reading")
		}
		closeErr := f.Close()
		return errors.Join(err, closeErr)
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func (s *Service) ready(p Profile) bool {
	if s.validate(p) != nil {
		return false
	}
	if p.Engine == "local-http" {
		return true
	}
	_, err := os.Stat(s.python())
	if err != nil {
		return false
	}
	return p.Digest != ""
}

// Status returns public profile metadata and readiness.
func (s *Service) Status() Catalog {
	s.mu.Lock()
	c := Catalog{Profiles: append([]Profile{}, s.catalog.Profiles...), Selected: s.catalog.Selected}
	s.mu.Unlock()
	for i := range c.Profiles {
		c.Profiles[i].Ready = s.ready(c.Profiles[i])
		c.Profiles[i].Directory = ""
		c.Profiles[i].Endpoint = ""
		c.Profiles[i].Digest = ""
	}
	return c
}

// Register adds an immutable profile after validating its artifacts.
func (s *Service) Register(ctx context.Context, p Profile) error {
	s.registerMu.Lock()
	defer s.registerMu.Unlock()
	s.mu.Lock()
	full := len(s.catalog.Profiles) >= 16
	s.mu.Unlock()
	if full {
		return errors.New("speech profile limit reached")
	}
	if err := s.validate(p); err != nil {
		return err
	}
	digest, err := s.fingerprint(ctx, p)
	if err != nil {
		return err
	}
	p.Digest = digest
	p.Ready = false
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.catalog
	for _, existing := range c.Profiles {
		if existing.ID == p.ID {
			return errors.New("profile ID already exists; register a new version")
		}
	}
	c.Profiles = append(append([]Profile{}, c.Profiles...), p)

	if err := s.save(c); err != nil {
		return err
	}
	s.catalog = c
	return nil
}

func (s *Service) resolve(sel *Selection) (Profile, Selection, error) {
	if sel == nil {
		sel = s.catalog.Selected
	}
	if sel == nil || sel.Speed < 0.5 || sel.Speed > 2 {
		return Profile{}, Selection{}, errors.New("select an installed voice and rate between 0.5 and 2")
	}
	for _, p := range s.catalog.Profiles {
		if p.ID != sel.ProfileID {
			continue
		}

		for _, v := range p.Voices {
			if v.ID == sel.VoiceID {
				return p, *sel, nil
			}
		}
	}
	return Profile{}, Selection{}, errors.New("selected voice is not registered")
}

// Select activates a successfully previewed and still-valid profile.
func (s *Service) Select(ctx context.Context, sel Selection) error {
	s.mu.Lock()
	candidate, _, err := s.resolve(&sel)
	valid := (s.catalog.Selected != nil && *s.catalog.Selected == sel) || s.validated[sel]
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if !valid {
		return errors.New("complete a successful preview before selecting this voice")
	}
	if !s.ready(candidate) {
		return errors.New("selected profile unavailable")
	}
	digest, err := s.fingerprint(ctx, candidate)
	if err != nil || digest != candidate.Digest {
		return errors.New("model artifacts changed; register and preview a new version")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	latest, _, err := s.resolve(&sel)
	if err != nil {
		return err
	}
	if latest.Digest != candidate.Digest || (s.catalog.Selected == nil || *s.catalog.Selected != sel) && !s.validated[sel] {
		return errors.New("selection changed; preview again")
	}
	c := s.catalog
	c.Selected = &sel
	if err := s.save(c); err != nil {
		return err
	}
	s.catalog = c
	return nil
}
