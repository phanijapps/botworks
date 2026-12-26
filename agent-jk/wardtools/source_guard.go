package wardtools

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"zbot/agent-jk/wards"
	"zbot/zh/domain"
)

// wardSourceGuard pins a directory for the host's active ward incarnation.
// Tokens are deliberately process-local; restart requires reauthorization.
type wardSourceGuard struct {
	root  *os.Root
	token string
	path  string
}

func (h *Host) closeSourceGuardLocked() {
	if h.sourceGuard != nil {
		_ = h.sourceGuard.root.Close()
		h.sourceGuard = nil
	}
}

// SourceIdentity captures the active ward and bounded policy snapshot before
// source IO. A nil host represents a run with no ward hosting configured.
func (h *Host) SourceIdentity() (domain.WardSourceIdentity, error) {
	if h == nil {
		return domain.UnhostedWardSourceIdentity(), nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sourceIdentityLocked()
}

// WithWardIdentity binds a history admission to the same ward directory by
// name and applies the CURRENT policy through the admission's own checks. It
// is for reauthorizing recorded sources on continuation. The token is
// deliberately process-local (see wardSourceGuard) and is discarded on every
// Leave, and the recorded policy digest is a snapshot -- Karta itself touches
// last_used in the hashed .zbot/config.yaml on each entry -- so neither can be
// required to hold still; "restart requires reauthorization" means the checks
// run again here, not that the session is refused. Policy changes are
// prospective: they apply at this boundary.
func (h *Host) WithWardIdentity(expected domain.WardSourceIdentity, bind func() error) error {
	if h == nil {
		if expected.Ward != domain.UnhostedWardSourceIdentity().Ward {
			return fmt.Errorf("ward source identity changed; review saved work before continuing")
		}
		return bind()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	check := func() error {
		current, err := h.sourceIdentityLocked()
		if err != nil {
			return err
		}
		if current.Ward != expected.Ward {
			return fmt.Errorf("ward source identity changed; review saved work before continuing")
		}
		return nil
	}
	if err := check(); err != nil {
		return err
	}
	if err := bind(); err != nil {
		return err
	}
	return check()
}

// WithSourceIdentity prevents Karta ward transitions during a short source
// commit or request bind. Direct external edits are prospective: the policy
// is checked immediately before and after bind; no lock spans network IO.
func (h *Host) WithSourceIdentity(expected domain.WardSourceIdentity, sameEpoch bool, bind func() error) error {
	if h == nil {
		unhosted := domain.UnhostedWardSourceIdentity()
		if expected.Ward != unhosted.Ward || expected.Token != unhosted.Token || expected.Policy != unhosted.Policy || (sameEpoch && expected.Epoch != unhosted.Epoch) {
			return fmt.Errorf("ward source identity changed")
		}
		return bind()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	check := func() error {
		current, err := h.sourceIdentityLocked()
		if err != nil {
			return err
		}
		if current.Ward != expected.Ward || current.Token != expected.Token || current.Policy != expected.Policy || (sameEpoch && current.Epoch != expected.Epoch) {
			return fmt.Errorf("ward source identity or policy changed; review saved work before continuing")
		}
		return nil
	}
	if err := check(); err != nil {
		return err
	}
	if err := bind(); err != nil {
		return err
	}
	return check()
}

func (h *Host) sourceIdentityLocked() (domain.WardSourceIdentity, error) {
	if h.wardName == "" {
		identity := domain.UnhostedWardSourceIdentity()
		identity.Epoch = h.sourceEpoch
		return identity, nil
	}
	current, err := os.Lstat(h.wardDir)
	if err != nil || !current.IsDir() || h.wardEntryInfo == nil || !os.SameFile(h.wardEntryInfo, current) {
		return domain.WardSourceIdentity{}, fmt.Errorf("ward source directory was replaced")
	}
	if h.sourceGuard == nil {
		root, err := os.OpenRoot(h.wardDir)
		if err != nil {
			return domain.WardSourceIdentity{}, fmt.Errorf("ward source directory unavailable")
		}
		pinned, err := root.Stat(".")
		if err != nil || !os.SameFile(h.wardEntryInfo, pinned) {
			_ = root.Close()
			return domain.WardSourceIdentity{}, fmt.Errorf("ward source directory was replaced")
		}
		var token [32]byte
		if _, err = rand.Read(token[:]); err != nil {
			_ = root.Close()
			return domain.WardSourceIdentity{}, fmt.Errorf("ward source identity unavailable")
		}
		h.sourceGuard = &wardSourceGuard{root: root, token: hex.EncodeToString(token[:]), path: h.wardDir}
	}
	pinned, err := h.sourceGuard.root.Stat(".")
	if err != nil {
		return domain.WardSourceIdentity{}, fmt.Errorf("ward source directory unavailable")
	}
	current, err = os.Lstat(h.sourceGuard.path)
	if err != nil || !current.IsDir() || !os.SameFile(pinned, current) {
		return domain.WardSourceIdentity{}, fmt.Errorf("ward source directory was replaced")
	}
	policy, err := wardSourcePolicy(h.sourceGuard.root)
	if err != nil {
		return domain.WardSourceIdentity{}, err
	}
	return domain.WardSourceIdentity{Ward: h.wardName, Token: h.sourceGuard.token, Policy: policy, Epoch: h.sourceEpoch}, nil
}

func wardSourcePolicy(root *os.Root) (string, error) {
	hash := sha256.New()
	for _, path := range []string{"AGENTS.md", "ward-conf.yaml", filepath.Join(".zbot", "config.yaml")} {
		info, err := root.Stat(path)
		if os.IsNotExist(err) {
			_, _ = fmt.Fprintf(hash, "%s\x00missing\x00", path)
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return "", fmt.Errorf("ward source policy unavailable")
		}
		file, err := openWardSourcePolicy(root, path)
		if err != nil {
			return "", fmt.Errorf("ward source policy unavailable")
		}
		opened, statErr := file.Stat()
		if statErr != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
			_ = file.Close()
			return "", fmt.Errorf("ward source policy changed during reading")
		}
		const limit = 1024 * 1024
		data, readErr := io.ReadAll(io.LimitReader(file, limit+1))
		_ = file.Close()
		if readErr != nil || len(data) > limit {
			return "", fmt.Errorf("ward source policy exceeds safety limits or cannot be read")
		}
		if path == filepath.Join(".zbot", "config.yaml") {
			data, err = canonicalWardPolicy(data)
			if err != nil {
				return "", fmt.Errorf("ward source policy is invalid")
			}
		}
		_, _ = fmt.Fprintf(hash, "%s\x00%d\x00", path, len(data))
		_, _ = hash.Write(data)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// last_used is daemon-written recency, not user-controlled authorization.
func canonicalWardPolicy(data []byte) ([]byte, error) {
	var valid map[string]any
	if err := yaml.Unmarshal(data, &valid); err != nil {
		return nil, err
	}
	var config wards.ZbotConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, err
	}
	var node yaml.Node
	if err := yaml.Unmarshal(data, &node); err != nil {
		return nil, err
	}
	if len(node.Content) == 0 {
		return data, nil
	}
	root := node.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("ward configuration is not a mapping")
	}
	var keep []*yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value != "last_used" {
			keep = append(keep, root.Content[i], root.Content[i+1])
		}
	}
	root.Content = keep
	return yaml.Marshal(&node)
}

// WithSourceCommit checks the ward before and after staging a transaction,
// then commits while transitions remain locked. External edits are checked
// immediately before the commit; network calls must never run inside it.
func (h *Host) WithSourceCommit(expected domain.WardSourceIdentity, prepare, commit func() error) error {
	return h.withSourceCommit(expected, false, prepare, commit)
}

// WithSourceCommitSameEpoch also rejects ward re-entry since the source IO.
func (h *Host) WithSourceCommitSameEpoch(expected domain.WardSourceIdentity, prepare, commit func() error) error {
	return h.withSourceCommit(expected, true, prepare, commit)
}

func (h *Host) withSourceCommit(expected domain.WardSourceIdentity, sameEpoch bool, prepare, commit func() error) error {
	if h == nil {
		unhosted := domain.UnhostedWardSourceIdentity()
		if expected.Ward != unhosted.Ward || expected.Token != unhosted.Token || expected.Policy != unhosted.Policy || (sameEpoch && expected.Epoch != unhosted.Epoch) {
			return fmt.Errorf("ward source identity changed")
		}
		if err := prepare(); err != nil {
			return err
		}
		return commit()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	check := func() error {
		current, err := h.sourceIdentityLocked()
		if err != nil {
			return err
		}
		if current.Ward != expected.Ward || current.Token != expected.Token || current.Policy != expected.Policy || (sameEpoch && current.Epoch != expected.Epoch) {
			return fmt.Errorf("ward source identity or policy changed; review saved work before continuing")
		}
		return nil
	}
	if err := check(); err != nil {
		return err
	}
	if err := prepare(); err != nil {
		return err
	}
	if err := check(); err != nil {
		return err
	}
	return commit()
}
