package modelaccounts

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/providers"
)

const (
	manifestName    = "registrations.json"
	manifestLimit   = 1 << 20
	manifestVersion = 1
	maxPending      = 128
)

var (
	uuidPattern    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	accountPattern = regexp.MustCompile(`^acct-[0-9a-f]{32}$`)
	bundlePattern  = regexp.MustCompile(`^bundle-[0-9a-f]{32}$`)
)

type manifest struct {
	Version  int             `json:"version"`
	HostID   string          `json:"host_id"`
	Accounts []accountRecord `json:"accounts"`
	Pending  []bundleRef     `json:"pending_cleanup,omitempty"`
}

type accountRecord struct {
	Registration
	Bundle *bundleRef `json:"bundle,omitempty"`
}

type bundleRef struct {
	ID    string `json:"id"`
	Parts int    `json:"parts"`
}

func randomID(prefix string) string {
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	return prefix + hex.EncodeToString(raw[:])
}

func newHostID() string {
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	h := hex.EncodeToString(raw[:])
	return "urn:uuid:" + h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func validHostID(id string) bool {
	return strings.HasPrefix(id, "urn:uuid:") && uuidPattern.MatchString(strings.TrimPrefix(id, "urn:uuid:"))
}

func (r bundleRef) valid() bool {
	return bundlePattern.MatchString(r.ID) && r.Parts > 0 && r.Parts <= maxBundleParts
}

func (m manifest) validate() error {
	if m.Version != manifestVersion || !validHostID(m.HostID) || len(m.Accounts) > config.MaxProviders || m.bundleCount() > maxPending {
		return ErrInvalidManifest
	}
	ids, names, clients, bundles := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, account := range m.Accounts {
		r := account.Registration
		if !accountPattern.MatchString(r.ID) || !providers.ValidManagedName(r.Provider) ||
			r.Generation < 1 || r.AdmissionEpoch < 0 || r.AdmissionEpoch > r.Generation || !validIdentity(r.Identity) || !validLabel(r.Label) ||
			ids[r.ID] || names[r.Provider] || clients[r.Identity.ClientID] {
			return ErrInvalidManifest
		}
		ids[r.ID], names[r.Provider], clients[r.Identity.ClientID] = true, true, true
		if account.Bundle != nil {
			if !account.Bundle.valid() || bundles[account.Bundle.ID] {
				return ErrInvalidManifest
			}
			bundles[account.Bundle.ID] = true
		} else if r.Enabled || r.PlanGranted {
			return ErrInvalidManifest
		}
		if r.Enabled && (!r.PlanGranted || r.QuotaPaused || r.RevocationUnconfirmed || r.ReauthorizationRequired) {
			return ErrInvalidManifest
		}
	}
	for _, ref := range m.Pending {
		if !ref.valid() || bundles[ref.ID] {
			return ErrInvalidManifest
		}
		bundles[ref.ID] = true
	}
	return nil
}

func (m manifest) bundleCount() int {
	n := len(m.Pending)
	for _, a := range m.Accounts {
		if a.Bundle != nil {
			n++
		}
	}
	return n
}

func (m manifest) clone() manifest {
	m.Accounts = append([]accountRecord(nil), m.Accounts...)
	m.Pending = append([]bundleRef(nil), m.Pending...)
	return m
}

// openDirectory verifies each path component within the daemon home. A
// missing directory is a normal passive read, never created during boot.
func openDirectory(paths config.Paths, create bool) (*os.Root, error) {
	home, err := os.OpenRoot(paths.Home)
	if err != nil {
		return nil, err
	}
	defer home.Close()
	rel, err := filepath.Rel(paths.Home, paths.ChatGPTAccountDir())
	if err != nil {
		return nil, err
	}
	prefix := ""
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		parent := prefix
		prefix = filepath.Join(prefix, part)
		info, err := home.Lstat(prefix)
		if errors.Is(err, os.ErrNotExist) && create {
			if err := home.Mkdir(prefix, 0700); err != nil {
				return nil, err
			}
			if err := syncDirectory(home, parent); err != nil {
				return nil, err
			}
			info, err = home.Lstat(prefix)
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, ErrInvalidManifest
		}
	}
	return home.OpenRoot(rel)
}

func readManifest(paths config.Paths) (manifest, error) {
	root, err := openDirectory(paths, false)
	if errors.Is(err, os.ErrNotExist) {
		return manifest{Version: manifestVersion}, nil
	}
	if err != nil {
		return manifest{}, ErrInvalidManifest
	}
	defer root.Close()
	info, err := root.Lstat(manifestName)
	if errors.Is(err, os.ErrNotExist) {
		return manifest{Version: manifestVersion}, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > manifestLimit {
		return manifest{}, ErrInvalidManifest
	}
	file, err := openManifestFile(root)
	if err != nil {
		return manifest{}, ErrInvalidManifest
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return manifest{}, ErrInvalidManifest
	}
	raw, err := io.ReadAll(io.LimitReader(file, manifestLimit+1))
	if err != nil || len(raw) > manifestLimit {
		return manifest{}, ErrInvalidManifest
	}
	var m manifest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&m) != nil || dec.Decode(new(any)) != io.EOF {
		return manifest{}, ErrInvalidManifest
	}
	return m, m.validate()
}

func syncDirectory(root *os.Root, name string) error {
	// Windows does not support syncing a directory handle through os.File.
	// Files are flushed before the same-directory replacement on every OS.
	if runtime.GOOS == "windows" {
		return nil
	}
	if name == "" {
		name = "."
	}
	dir, err := root.Open(name)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// persistManifest returns whether the replacement occurred. A post-rename
// durability failure must fence further writes and cleanup until restart.
func persistManifest(paths config.Paths, m manifest) (bool, error) {
	if err := m.validate(); err != nil {
		return false, err
	}
	body, err := json.Marshal(m)
	if err != nil || len(body) > manifestLimit {
		return false, ErrInvalidManifest
	}
	root, err := openDirectory(paths, true)
	if err != nil {
		return false, err
	}
	defer root.Close()
	tmp := randomID(".registrations-") + ".tmp"
	file, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return false, err
	}
	defer func() {
		if err := root.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Print("model accounts: temporary manifest cleanup failed")
		}
	}()
	_, writeErr := file.Write(body)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if err := file.Close(); writeErr == nil {
		writeErr = err
	}
	if writeErr != nil {
		return false, writeErr
	}
	if info, err := root.Lstat(manifestName); err == nil && !info.Mode().IsRegular() {
		return false, ErrInvalidManifest
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err := root.Rename(tmp, manifestName); err != nil {
		return false, err
	}
	return true, syncDirectory(root, ".")
}
