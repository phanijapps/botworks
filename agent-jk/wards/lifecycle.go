package wards

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
	"zbot/zh/domain"
)

const wardIDFile = ".zbot/ward-id"

type wardRegistration struct {
	ID   string `yaml:"id"`
	Path string `yaml:"path"`
}

type locationRegistry struct {
	mu      sync.RWMutex
	home    string
	file    string
	entries map[string]wardRegistration
	move    func(string, string) error
}

// OpenManaged opens an indexed vault backed by daemon-owned location metadata.
// move must refuse to replace an occupied destination.
func OpenManaged(ctx context.Context, vaultRoot, home string, move func(string, string) error) (*Vault, error) {
	vault, err := Open(ctx, vaultRoot)
	if err != nil {
		return nil, err
	}
	r := &locationRegistry{home: home, file: filepath.Join(home, "config", "wards.yaml"), entries: make(map[string]wardRegistration), move: move}
	if err := r.load(); err != nil {
		return nil, err
	}
	vault.locations = r
	if err := vault.recoverWardSetups(ctx); err != nil {
		return nil, fmt.Errorf("recover ward setup: %w", err)
	}
	return vault, vault.registerLegacy(ctx)
}

func (r *locationRegistry) load() error {
	raw, err := os.ReadFile(r.file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := yaml.Unmarshal(raw, &r.entries); err != nil {
		return fmt.Errorf("load ward locations: %w", err)
	}
	ids := map[string]bool{}
	for name, entry := range r.entries {
		if !validWardName(name) || !filepath.IsAbs(entry.Path) || !validWardID(entry.ID) || ids[entry.ID] {
			return fmt.Errorf("invalid location entry for ward %q", name)
		}
		ids[entry.ID] = true
	}
	if r.entries == nil {
		r.entries = make(map[string]wardRegistration)
	}
	return nil
}

func validWardID(id string) bool {
	if len(id) != 26 {
		return false
	}
	return strings.Trim(id, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
}

func readWardID(dir string) (string, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w: ward location must be a directory", domain.ErrWardLocationConflict)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	meta, err := root.Lstat(".zbot")
	if err != nil {
		return "", err
	}
	if !meta.IsDir() {
		return "", fmt.Errorf("%w: .zbot must be a directory", domain.ErrWardLocationConflict)
	}
	info, err = root.Lstat(wardIDFile)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%w: ward identity must be a regular file", domain.ErrWardLocationConflict)
	}
	file, err := root.Open(wardIDFile)
	if err != nil {
		return "", err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 64))
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(raw))
	if !validWardID(id) {
		return "", fmt.Errorf("%w: invalid ward identity", domain.ErrWardLocationConflict)
	}
	return id, nil
}

func ensureWardID(dir string) (string, error) {
	id, err := readWardID(dir)
	if !errors.Is(err, os.ErrNotExist) {
		return id, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err := root.Mkdir(".zbot", 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	meta, err := root.Lstat(".zbot")
	if err != nil || !meta.IsDir() {
		return "", fmt.Errorf("%w: .zbot must be a directory", domain.ErrWardLocationConflict)
	}
	file, err := root.OpenFile(wardIDFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return readWardID(dir)
	}
	if err != nil {
		return "", err
	}
	id = rand.Text()
	_, writeErr := io.WriteString(file, id+"\n")
	return id, errors.Join(writeErr, file.Sync(), file.Close())
}

func (r *locationRegistry) save() (savedErr error) {
	body, err := yaml.Marshal(r.entries)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(r.file), 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(r.file), ".wards-*.yaml")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.Remove(file.Name()); savedErr != nil && !errors.Is(err, os.ErrNotExist) {
			savedErr = errors.Join(savedErr, err)
		}
	}()
	_, writeErr := file.Write(body)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), r.file)
}

func (v *Vault) registerLegacy(ctx context.Context) error {
	entries, err := os.ReadDir(v.root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := entry.Name()
		if !entry.IsDir() || !validWardName(name) || v.locations.entries[name].ID != "" {
			continue
		}
		path := filepath.Join(v.root, name)
		id, err := readWardID(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			continue // user-managed metadata remains as-is; adoption reports the issue
		}
		if v.locations.usedBy(name, id, path) {
			continue // a moved registered folder stays orphaned until explicitly relinked
		}
		id, err = ensureWardID(path)
		if err != nil {
			return fmt.Errorf("register existing ward %q: %w", name, err)
		}
		v.locations.entries[name] = wardRegistration{ID: id, Path: path}
	}
	return v.locations.save()
}

func (r *locationRegistry) usedBy(name, id, path string) bool {
	for other, entry := range r.entries {
		if other != name && (entry.ID == id || pathContains(entry.Path, path) || pathContains(path, entry.Path)) {
			return true
		}
	}
	return false
}

func pathContains(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (v *Vault) locationPath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("ward location must be an absolute path")
	}
	physical := resolveExistingAncestors(filepath.Clean(path))
	home := resolveExistingAncestors(v.locations.home)
	vault := resolveExistingAncestors(v.root)
	if pathContains(home, physical) || pathContains(physical, home) || pathContains(physical, vault) {
		return "", fmt.Errorf("%w: choose a folder outside the daemon home and distinct from the vault root", domain.ErrWardLocationConflict)
	}
	return physical, nil
}

func (v *Vault) location(name string) *domain.WardLocation {
	r := v.locations
	if r == nil {
		return nil
	}
	r.mu.RLock()
	entry, ok := r.entries[name]
	r.mu.RUnlock()
	if !ok {
		return nil
	}
	id, err := readWardID(entry.Path)
	return &domain.WardLocation{ID: entry.ID, Path: entry.Path, Orphaned: err != nil || id != entry.ID}
}

// RegisteredWardLocation checks identity independently of ward content or lint findings.
func (v *Vault) RegisteredWardLocation(name string) *domain.WardLocation {
	return v.location(name)
}

// RegisterWard creates or adopts a folder on explicit user request.
func (v *Vault) RegisterWard(ctx context.Context, name, path, mode string) (domain.WardInfo, error) {
	if !domain.ValidWardName(name) || (mode != "create" && mode != "adopt") || v.locations == nil {
		return domain.WardInfo{}, fmt.Errorf("valid ward name and create or adopt mode required")
	}
	if path == "" && mode == "create" {
		path = filepath.Join(v.root, name)
	}
	resolved, err := v.locationPath(path)
	if err != nil {
		return domain.WardInfo{}, err
	}
	r := v.locations
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return domain.WardInfo{}, err
	}
	if prior, ok := r.entries[name]; ok {
		if id, err := readWardID(resolved); resolved == prior.Path && err == nil && id == prior.ID {
			return locatedWard(name, prior), nil // retry of a successful registration
		}
		return domain.WardInfo{}, fmt.Errorf("%w: ward name is already registered", domain.ErrWardLocationConflict)
	}
	if r.usedBy(name, "", resolved) {
		return domain.WardInfo{}, fmt.Errorf("%w: location overlaps a registered ward", domain.ErrWardLocationConflict)
	}
	if mode == "create" {
		if err := os.Mkdir(resolved, 0o755); err != nil {
			if errors.Is(err, os.ErrExist) {
				return domain.WardInfo{}, fmt.Errorf("%w: choose a different location for the new folder", domain.ErrWardLocationConflict)
			}
			return domain.WardInfo{}, err
		}
	}
	id, err := ensureWardID(resolved)
	if err != nil {
		return domain.WardInfo{}, err
	}
	if r.usedBy(name, id, resolved) {
		return domain.WardInfo{}, fmt.Errorf("%w: this folder belongs to another ward; relink it instead", domain.ErrWardLocationConflict)
	}
	entry := wardRegistration{ID: id, Path: resolved}
	r.entries[name] = entry
	if err := r.save(); err != nil {
		delete(r.entries, name)
		return domain.WardInfo{}, fmt.Errorf("save ward location: %w", err)
	}
	return locatedWard(name, entry), nil
}

// RelocateWard either moves a folder or verifies its identity at a new path.
func (v *Vault) RelocateWard(ctx context.Context, name, path, mode string) (domain.WardInfo, error) {
	if (mode != "move" && mode != "relink") || v.locations == nil {
		return domain.WardInfo{}, fmt.Errorf("move or relink mode required")
	}
	resolved, err := v.locationPath(path)
	if err != nil {
		return domain.WardInfo{}, err
	}
	r := v.locations
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return domain.WardInfo{}, err
	}
	old, ok := r.entries[name]
	if !ok {
		return domain.WardInfo{}, domain.ErrUnknownWard
	}
	if r.usedBy(name, old.ID, resolved) {
		return domain.WardInfo{}, fmt.Errorf("%w: location overlaps a registered ward", domain.ErrWardLocationConflict)
	}
	currentID, identityErr := readWardID(old.Path)
	available := identityErr == nil && currentID == old.ID
	if resolved == old.Path && available {
		return locatedWard(name, old), nil
	}
	if mode == "move" {
		if !available {
			return domain.WardInfo{}, domain.ErrWardOrphaned
		}
		if err := r.move(old.Path, resolved); err != nil {
			return domain.WardInfo{}, fmt.Errorf("move ward folder: %w", err)
		}
	} else {
		if available {
			return domain.WardInfo{}, fmt.Errorf("%w: the registered folder is still present", domain.ErrWardLocationConflict)
		}
		id, readErr := readWardID(resolved)
		if readErr != nil || id != old.ID {
			return domain.WardInfo{}, fmt.Errorf("%w: selected folder does not contain the original ward ID", domain.ErrWardLocationConflict)
		}
	}
	next := wardRegistration{ID: old.ID, Path: resolved}
	r.entries[name] = next
	if err := r.save(); err != nil {
		r.entries[name] = old
		if mode == "move" {
			err = errors.Join(err, r.move(resolved, old.Path))
		}
		return domain.WardInfo{}, fmt.Errorf("save moved ward location: %w", err)
	}
	return locatedWard(name, next), nil
}

func locatedWard(name string, entry wardRegistration) domain.WardInfo {
	return domain.WardInfo{Name: name, Archetype: "generic", Location: &domain.WardLocation{ID: entry.ID, Path: entry.Path}}
}

// VerifyStagedWard checks that deletion staged the registered folder before committing.
func (v *Vault) VerifyStagedWard(name, stagedPath string) error {
	r := v.locations
	if r == nil {
		return nil
	}
	r.mu.RLock()
	entry, exists := r.entries[name]
	r.mu.RUnlock()
	if !exists {
		return nil
	}
	id, err := readWardID(stagedPath)
	if err != nil || id != entry.ID {
		return fmt.Errorf("%w: staged folder does not match the registered ward", domain.ErrWardLocationConflict)
	}
	return nil
}

// ForgetDeletedWard removes only metadata for a completed vault deletion.
func (v *Vault) ForgetDeletedWard(name string) error {
	r := v.locations
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.entries[name]
	if !ok {
		return nil
	}
	if _, err := os.Lstat(entry.Path); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: ward directory still exists", domain.ErrWardLocationConflict)
	}
	delete(r.entries, name)
	if err := r.save(); err != nil {
		r.entries[name] = entry
		return err
	}
	return nil
}

// LocalOnlyFolder checks a prospective link without creating or writing any files.
func (v *Vault) LocalOnlyFolder(path string) (bool, error) {
	if v.locations == nil {
		return false, fmt.Errorf("ward location management is unavailable")
	}
	resolved, err := v.locationPath(path)
	if err != nil {
		return false, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, fmt.Errorf("choose an existing ward folder")
	}
	return ReadLocalOnly(resolved)
}

// RegisterCreatedWard adds a folder created by the vault's existing template tool.
func (v *Vault) RegisterCreatedWard(ctx context.Context, name string) error {
	if v.locations == nil {
		return nil
	}
	_, err := v.RegisterWard(ctx, name, filepath.Join(v.root, name), "adopt")
	return err
}
