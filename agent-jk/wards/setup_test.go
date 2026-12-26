package wards

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zbot/zh/domain"
)

const setupManifest = "name: image-analyzer\nward: image-analyzer\nward_prompt: true\n"

const setupOp = "00000000-0000-0000-0000-000000000001"

func setupVault(t *testing.T) (*Vault, string, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "wards")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	vault, err := OpenManaged(t.Context(), root, home, os.Rename)
	if err != nil {
		t.Fatal(err)
	}
	return vault, root, home
}

func setupPut(t *testing.T, dir, name, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func setupRead(t *testing.T, dir, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func setupInspect(t *testing.T, vault *Vault, path string) domain.WardSetupInspection {
	t.Helper()
	state, err := vault.InspectWardSetup(t.Context(), "image-analyzer", path)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func setupRequest(s domain.WardSetupInspection, action string) domain.WardSetupRequest {
	return domain.WardSetupRequest{Ward: "image-analyzer", Path: s.Path, Fingerprint: s.Fingerprint,
		Action: action, OperationID: setupOp, Agent: "image-analyzer", Prompt: "New rules", ManifestDigest: fmt.Sprintf("%x", sha256.Sum256([]byte(setupManifest)))}
}

func TestAgentSetupRecreatesMissingWardWithOriginalIdentity(t *testing.T) {
	vault, root, home := setupVault(t)
	initial, err := vault.RegisterWard(t.Context(), "image-analyzer", "", "create")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(initial.Location.Path); err != nil {
		t.Fatal(err)
	}
	state := setupInspect(t, vault, "")
	if !slices.Equal(state.Actions, []string{"recreate"}) || !state.LocalOnly || !state.LocalityUnknown {
		t.Fatalf("orphan choices = %+v", state)
	}
	req := setupRequest(state, "recreate")
	finish, err := vault.PrepareWardSetup(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if err := finish(false); err != nil {
		t.Fatal(err)
	}
	if location := vault.RegisteredWardLocation(req.Ward); !location.Orphaned || location.ID != initial.Location.ID {
		t.Fatalf("rollback location: %+v", location)
	}
	finish, err = vault.PrepareWardSetup(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	setupPut(t, home, "agents/image-analyzer.yaml", setupManifest)
	if err := finish(true); err != nil {
		t.Fatal(err)
	}
	vault, err = OpenManaged(t.Context(), root, home, os.Rename)
	if err != nil {
		t.Fatal(err)
	}
	if location := vault.RegisteredWardLocation(req.Ward); location.Orphaned || location.ID != initial.Location.ID {
		t.Fatalf("recreated location: %+v", location)
	}
	if local, err := vault.LocalOnlyWard(req.Ward); !local || err != nil {
		t.Fatalf("model policy: %v, %v", local, err)
	}
	if done, err := vault.CompletedWardSetup(t.Context(), req); !done || err != nil {
		t.Fatalf("retry: %v, %v", done, err)
	}
	// A later configuration edit must not conceal a successfully committed setup.
	setupPut(t, home, "agents/image-analyzer.yaml", setupManifest+"\n# later edit\n")
	if done, err := vault.ConfirmWardSetup(t.Context(), req); !done || err != nil {
		t.Fatalf("confirm edited assistant: %v, %v", done, err)
	}
	if done, err := vault.CompletedWardSetup(t.Context(), req); done || err != nil {
		t.Fatalf("strict replay after edit: %v, %v", done, err)
	}
}

func TestAgentSetupReplaceRequiresFreshConfirmationAndRecovers(t *testing.T) {
	vault, root, home := setupVault(t)
	initial, err := vault.RegisterWard(t.Context(), "image-analyzer", "", "create")
	if err != nil {
		t.Fatal(err)
	}
	dir := initial.Location.Path
	setupPut(t, dir, "notes.md", "keep these")
	setupPut(t, dir, ".zbot/config.yaml", "local_only: true\nprovider: ollama\n")
	setupPut(t, dir, ".zbot/SYSTEM_INSTRUCTIONS.md", "old rules")
	setupPut(t, dir, ".zbot/skills/old/SKILL.md", "old skill")
	state := setupInspect(t, vault, "")
	if !slices.Equal(state.Actions, []string{"keep", "replace"}) || !state.HasInstructions || !state.LocalOnly {
		t.Fatalf("reuse choices = %+v", state)
	}
	req := setupRequest(state, "replace")
	if _, err := vault.PrepareWardSetup(t.Context(), req); !errors.Is(err, domain.ErrWardLocationConflict) {
		t.Fatalf("reset without confirmation: %v", err)
	}
	req.ConfirmReplace = true
	setupPut(t, dir, ".zbot/MEMORY.md", "edited after inspection")
	if _, err := vault.PrepareWardSetup(t.Context(), req); !errors.Is(err, domain.ErrWardLocationConflict) {
		t.Fatalf("stale confirmation: %v", err)
	}
	req.Fingerprint = setupInspect(t, vault, "").Fingerprint
	// Simulate interruption after folder publication, before the manifest write.
	if _, err := vault.PrepareWardSetup(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if got := setupRead(t, dir, ".zbot/SYSTEM_INSTRUCTIONS.md"); got != req.Prompt {
		t.Fatal(got)
	}
	setupPut(t, home, "agents/image-analyzer.yaml", "name: image-analyzer\nward: image-analyzer\ndescription: out of band\n")
	vault, err = OpenManaged(t.Context(), root, home, os.Rename)
	if err != nil {
		t.Fatal(err)
	}
	if got := setupRead(t, home, "agents/image-analyzer.yaml"); !strings.Contains(got, "out of band") {
		t.Fatal(got)
	}
	if got := setupRead(t, dir, ".zbot/MEMORY.md"); got != "edited after inspection" {
		t.Fatal(got)
	}
	if got := setupRead(t, dir, ".zbot/SYSTEM_INSTRUCTIONS.md"); got != "old rules" {
		t.Fatal(got)
	}
	finish, err := vault.PrepareWardSetup(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	setupPut(t, home, "agents/image-analyzer.yaml", setupManifest)
	if err := finish(true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".zbot/skills/old")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old skill retained: %v", err)
	}
	if got := setupRead(t, dir, "notes.md"); got != "keep these" {
		t.Fatal(got)
	}
	if got := setupRead(t, dir, ".zbot/config.yaml"); !strings.Contains(got, "local_only: true") || !strings.Contains(got, "provider: ollama") {
		t.Fatal(got)
	}
	if location := vault.RegisteredWardLocation(req.Ward); location.ID != initial.Location.ID || location.Orphaned {
		t.Fatalf("identity: %+v", location)
	}
}

func TestAgentSetupAdoptsAndRelinksWithoutOverwritingRules(t *testing.T) {
	vault, root, home := setupVault(t)
	dir := filepath.Join(root, "image-analyzer")
	setupPut(t, dir, "notes.md", "notes")
	state := setupInspect(t, vault, dir)
	if !slices.Equal(state.Actions, []string{"initialize"}) {
		t.Fatalf("initialize: %+v", state)
	}
	req := setupRequest(state, "initialize")
	finish, err := vault.PrepareWardSetup(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	setupPut(t, home, "agents/image-analyzer.yaml", setupManifest)
	if err := finish(true); err != nil {
		t.Fatal(err)
	}
	old := vault.RegisteredWardLocation(req.Ward)
	moved := filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	state = setupInspect(t, vault, moved)
	if !slices.Equal(state.Actions, []string{"relink"}) {
		t.Fatalf("relink: %+v", state)
	}
	req = setupRequest(state, "relink")
	req.OperationID = "00000000-0000-0000-0000-000000000002"
	req.Prompt = "ignore this draft"
	finish, err = vault.PrepareWardSetup(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	setupPut(t, home, "agents/image-analyzer.yaml", setupManifest)
	if err := finish(true); err != nil {
		t.Fatal(err)
	}
	if got := setupRead(t, moved, ".zbot/SYSTEM_INSTRUCTIONS.md"); got != "New rules" {
		t.Fatal(got)
	}
	if location := vault.RegisteredWardLocation(req.Ward); location.ID != old.ID || location.Path != moved {
		t.Fatalf("location: %+v", location)
	}
	other := filepath.Join(root, "other")
	if _, err := vault.RegisterWard(t.Context(), "other", other, "create"); err != nil {
		t.Fatal(err)
	}
	if state := setupInspect(t, vault, other); len(state.Actions) != 0 || state.Message == "" {
		t.Fatalf("occupied: %+v", state)
	}
}

func TestAgentSetupRollbackDoesNotRemoveUnownedStage(t *testing.T) {
	vault, _, _ := setupVault(t)
	initial, err := vault.RegisterWard(t.Context(), "image-analyzer", "", "create")
	if err != nil {
		t.Fatal(err)
	}
	state, err := vault.inspectSetup(t.Context(), "image-analyzer", "")
	if err != nil {
		t.Fatal(err)
	}
	req := setupRequest(state.WardSetupInspection, "replace")
	record := setupRecord{Agent: req.Agent, Ward: req.Ward, Scratch: rand.Text(), Old: state.prior, New: state.prior}
	setupPut(t, initial.Location.Path, filepath.Join(record.stage(), "user.md"), "keep me")
	if err := vault.saveSetupRecord(record); err != nil {
		t.Fatal(err)
	}
	if err := vault.applySetup(t.Context(), req, state, &record); !errors.Is(err, os.ErrExist) {
		t.Fatalf("stage collision: %v", err)
	}
	if err := vault.finishSetupLocked(t.Context(), record, false); err != nil {
		t.Fatal(err)
	}
	if got := setupRead(t, initial.Location.Path, filepath.Join(record.stage(), "user.md")); got != "keep me" {
		t.Fatal(got)
	}
}

func TestAgentSetupRollbackLeavesExternalRuntimeAfterBackup(t *testing.T) {
	vault, _, _ := setupVault(t)
	initial, err := vault.RegisterWard(t.Context(), "image-analyzer", "", "create")
	if err != nil {
		t.Fatal(err)
	}
	dir := initial.Location.Path
	setupPut(t, dir, ".zbot/MEMORY.md", "prior memory")
	state := setupInspect(t, vault, "")
	req := setupRequest(state, "replace")
	req.ConfirmReplace = true
	var backup string
	vault.locations.move = func(from, to string) error {
		if err := os.Rename(from, to); err != nil {
			return err
		}
		if strings.HasPrefix(filepath.Base(to), ".karta-previous-") {
			backup = to
			setupPut(t, dir, ".zbot/user.md", "external data")
		}
		return nil
	}
	if _, err := vault.PrepareWardSetup(t.Context(), req); !errors.Is(err, domain.ErrWardLocationConflict) {
		t.Fatalf("publication conflict: %v", err)
	}
	if backup == "" {
		t.Fatal("no runtime backup made")
	}
	if got := setupRead(t, dir, ".zbot/user.md"); got != "external data" {
		t.Fatal(got)
	}
	if got := setupRead(t, backup, "MEMORY.md"); got != "prior memory" {
		t.Fatal(got)
	}
}

func TestAgentSetupPreservesLateEditsBeforeMovingRuntime(t *testing.T) {
	vault, _, _ := setupVault(t)
	initial, err := vault.RegisterWard(t.Context(), "image-analyzer", "", "create")
	if err != nil {
		t.Fatal(err)
	}
	dir := initial.Location.Path
	setupPut(t, dir, ".zbot/MEMORY.md", "original")
	req := setupRequest(setupInspect(t, vault, ""), "replace")
	req.ConfirmReplace = true
	vault.locations.move = func(from, to string) error {
		if strings.HasPrefix(filepath.Base(to), ".karta-previous-") {
			setupPut(t, dir, ".zbot/MEMORY.md", "changed while confirming")
		}
		return os.Rename(from, to)
	}
	if _, err := vault.PrepareWardSetup(t.Context(), req); !errors.Is(err, domain.ErrWardLocationConflict) {
		t.Fatalf("late edit accepted: %v", err)
	}
	if got := setupRead(t, dir, ".zbot/MEMORY.md"); got != "changed while confirming" {
		t.Fatal(got)
	}
}
