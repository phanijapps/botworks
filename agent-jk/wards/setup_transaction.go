package wards

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	"zbot/zh/domain"
)

var setupAgentName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
var setupOperation = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

type setupRecord struct {
	Ward, Agent, Operation, Fingerprint, Action          string
	Scratch, RuntimeDigest, BackupDigest, ManifestDigest string
	Old, New                                             wardRegistration
	FolderMissing, RuntimeMissing                        bool
	CreatedFolder, StageCreated, Publishing, Done, Clean bool
}

func (r setupRecord) stage() string  { return ".karta-setup-" + r.Scratch }
func (r setupRecord) backup() string { return ".karta-previous-" + r.Scratch }

func setupConflict(message string) error {
	return fmt.Errorf("%w: %s", domain.ErrWardLocationConflict, message)
}

func (v *Vault) setupDir() string { return filepath.Join(v.locations.home, "config", "ward-setup") }
func readSetupRecord(file string) (setupRecord, error) {
	var record setupRecord
	raw, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(raw, &record)
	}
	if err == nil && (!setupAgentName.MatchString(record.Agent) || !setupOperation.MatchString(record.Operation) || !validWardID(record.Scratch) ||
		filepath.Base(file) != record.Agent+".json" || !domain.ValidWardName(record.Ward)) {
		err = fmt.Errorf("invalid ward setup record")
	}
	return record, err
}

func (v *Vault) saveSetupRecord(record setupRecord) error {
	if err := os.MkdirAll(v.setupDir(), 0o700); err != nil {
		return err
	}
	dir, err := os.OpenRoot(v.setupDir())
	if err != nil {
		return err
	}
	defer dir.Close()
	body, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if err := writeRuntimeFile(dir, record.Agent+".json", body, false); err != nil {
		return err
	}
	if err := syncSetupDir(dir, "."); err != nil {
		return err
	}
	return syncSetupPath(filepath.Dir(v.setupDir()))
}

// CompletedWardSetup resolves an ambiguous success without running setup twice.
func (v *Vault) CompletedWardSetup(ctx context.Context, req domain.WardSetupRequest) (bool, error) {
	if v.locations == nil || !setupAgentName.MatchString(req.Agent) || !setupOperation.MatchString(req.OperationID) {
		return false, setupConflict("invalid setup operation")
	}
	v.locations.mu.Lock()
	defer v.locations.mu.Unlock()
	record, err := readSetupRecord(filepath.Join(v.setupDir(), req.Agent+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if record.Operation != req.OperationID {
		return false, nil
	}
	if record.Ward != req.Ward || record.Action != req.Action || record.Fingerprint != req.Fingerprint {
		return false, setupConflict("the setup operation differs from the original request")
	}
	matches, err := v.setupManifestMatches(record)
	if err != nil || !matches {
		return false, err
	}
	if !record.Clean {
		return true, v.finishSetupLocked(context.WithoutCancel(ctx), record, true)
	}
	return true, nil
}

// ConfirmWardSetup recognizes a durably committed operation even if the operator
// has subsequently edited the agent. Interrupted commits still require the
// exact manifest digest before recovery.
func (v *Vault) ConfirmWardSetup(ctx context.Context, req domain.WardSetupRequest) (bool, error) {
	if v.locations == nil || !setupAgentName.MatchString(req.Agent) || !setupOperation.MatchString(req.OperationID) {
		return false, setupConflict("invalid setup operation")
	}
	v.locations.mu.Lock()
	defer v.locations.mu.Unlock()
	record, err := readSetupRecord(filepath.Join(v.setupDir(), req.Agent+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if record.Operation != req.OperationID {
		return false, nil
	}
	if record.Ward != req.Ward || record.Action != req.Action || record.Fingerprint != req.Fingerprint {
		return false, setupConflict("the setup operation differs from the original request")
	}
	if record.Done && v.locations.entries[req.Ward].ID != record.New.ID {
		return false, nil
	}
	if !record.Done {
		matches, err := v.setupManifestMatches(record)
		if err != nil || !matches {
			return false, err
		}
	}
	if !record.Clean {
		return true, v.finishSetupLocked(context.WithoutCancel(ctx), record, true)
	}
	return true, nil
}

// PrepareWardSetup applies the inspected destination under the ward and registry
// mutation locks. The caller must finish the transaction after the manifest write.
func (v *Vault) PrepareWardSetup(ctx context.Context, req domain.WardSetupRequest) (func(bool) error, error) {
	if v.locations == nil || !setupAgentName.MatchString(req.Agent) || !setupOperation.MatchString(req.OperationID) {
		return nil, setupConflict("invalid setup operation")
	}
	v.locations.mu.Lock()
	defer v.locations.mu.Unlock()
	s, err := v.inspectSetup(ctx, req.Ward, req.Path)
	if err != nil {
		return nil, err
	}
	if s.Fingerprint != req.Fingerprint || !slices.Contains(s.Actions, req.Action) {
		return nil, setupConflict("the folder changed; check the destination again")
	}
	if req.Action == "replace" && !req.ConfirmReplace {
		return nil, setupConflict("confirm replacement of the ward runtime directory")
	}
	if req.AllowRemote && (!s.LocalityUnknown || s.prior.ID == "" || (s.hasConfig && req.Action != "replace")) {
		return nil, setupConflict("an explicit locality change is unavailable for this recovery choice")
	}
	if !validSetupDigest(req.ManifestDigest) {
		return nil, setupConflict("invalid agent manifest digest")
	}
	if len(req.Prompt) > wardPromptLimit {
		return nil, fmt.Errorf("ward prompt exceeds %d bytes", wardPromptLimit)
	}
	if !s.HasInstructions || req.Action == "replace" {
		if strings.TrimSpace(req.Prompt) == "" {
			return nil, fmt.Errorf("enter ward instructions")
		}
	}
	if existing, readErr := readSetupRecord(filepath.Join(v.setupDir(), req.Agent+".json")); readErr == nil && !existing.Done {
		return nil, setupConflict("an interrupted setup still needs recovery")
	} else if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return nil, readErr
	}
	identity := s.prior.ID
	if identity == "" {
		identity = s.id
	}
	if identity == "" {
		identity = rand.Text()
	}
	record := setupRecord{Ward: req.Ward, Agent: req.Agent, Operation: req.OperationID,
		Fingerprint: req.Fingerprint, Action: req.Action, Old: s.prior, Scratch: rand.Text(), ManifestDigest: req.ManifestDigest,
		New: wardRegistration{ID: identity, Path: s.Path}, FolderMissing: !s.folder, RuntimeMissing: !s.runtime}
	if err := v.saveSetupRecord(record); err != nil {
		return nil, err
	}
	if err := v.applySetup(ctx, req, s, &record); err != nil {
		return nil, errors.Join(err, v.finishSetupLocked(context.WithoutCancel(ctx), record, false))
	}
	return func(commit bool) error {
		v.locations.mu.Lock()
		defer v.locations.mu.Unlock()
		return v.finishSetupLocked(context.WithoutCancel(ctx), record, commit)
	}, nil
}

func (v *Vault) applySetup(ctx context.Context, req domain.WardSetupRequest, s setupInspection, record *setupRecord) error {
	if !s.folder {
		if err := os.Mkdir(s.Path, 0o755); err != nil {
			return err
		}
		record.CreatedFolder = true
		if err := syncSetupPath(filepath.Dir(s.Path)); err != nil {
			return err
		}
		if err := v.saveSetupRecord(*record); err != nil {
			return err
		}
	}
	root, err := os.OpenRoot(s.Path)
	if err != nil {
		return err
	}
	defer root.Close()
	replace := req.Action == "replace"
	if !replace && s.id == record.New.ID && s.HasInstructions && setupFilesPresent(root) {
		v.locations.entries[req.Ward] = record.New
		return v.saveSetupLocations()
	}
	if err := root.Mkdir(record.stage(), 0o700); err != nil {
		return err
	}
	record.StageCreated = true
	if err := v.saveSetupRecord(*record); err != nil {
		return err
	}
	stage, err := root.OpenRoot(record.stage())
	if err != nil {
		return err
	}
	defer stage.Close()
	if s.runtime && !replace {
		if err := copySetupRuntime(ctx, root, stage); err != nil {
			return err
		}
	}
	if err := seedSetupRuntime(root, stage, req, s, record.New.ID); err != nil {
		return err
	}
	// Recheck the original ward after staging and before moving its runtime.
	if s.folder {
		current, err := v.inspectSetup(ctx, req.Ward, s.Path)
		if err != nil {
			return err
		}
		if current.Fingerprint != s.Fingerprint {
			return setupConflict("the ward changed while setup was being prepared")
		}
	}
	opened, openErr := root.Stat(".")
	current, pathErr := os.Stat(s.Path)
	if openErr != nil || pathErr != nil || !os.SameFile(opened, current) {
		return setupConflict("the selected ward folder moved while setup was being prepared")
	}
	record.RuntimeDigest, err = setupRuntimeDigest(ctx, stage)
	if err != nil {
		return err
	}
	if err := syncSetupTree(stage); err != nil {
		return err
	}
	if err := syncSetupDir(root, "."); err != nil {
		return err
	}
	record.BackupDigest = s.runtimeDigest
	record.Publishing = true
	if err := v.saveSetupRecord(*record); err != nil {
		return err
	}
	if s.runtime {
		if err := v.moveSetupEntry(root, record.New.Path, ".zbot", record.backup()); err != nil {
			return err
		}
		actual, err := setupTreeDigest(ctx, root, record.backup())
		if err != nil || actual != record.BackupDigest {
			// Return the edited tree if the destination is still empty.
			// A newly occupied destination and the backup are both retained.
			restoreErr := v.moveSetupEntry(root, record.New.Path, record.backup(), ".zbot")
			return errors.Join(setupConflict("ward runtime changed after inspection"), err, restoreErr)
		}
	}
	if err := v.moveSetupEntry(root, record.New.Path, record.stage(), ".zbot"); err != nil {
		return err
	}
	v.locations.entries[req.Ward] = record.New
	return v.saveSetupLocations()
}

func setupFilesPresent(root *os.Root) bool {
	for _, name := range []string{wardMemoryFile, wardHistoryFile} {
		info, err := root.Lstat(".zbot/" + name)
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	info, err := root.Lstat(".zbot/skills")
	return err == nil && info.IsDir()
}

func copySetupRuntime(ctx context.Context, root, stage *os.Root) error {
	source, err := root.OpenRoot(".zbot")
	if err != nil {
		return err
	}
	defer source.Close()
	return fs.WalkDir(source.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		target := path
		info, err := entry.Info()
		if err != nil {
			return err
		}
		switch {
		case info.IsDir():
			return stage.Mkdir(target, info.Mode().Perm())
		case info.Mode()&os.ModeSymlink != 0:
			link, err := source.Readlink(path)
			if err != nil {
				return err
			}
			return stage.Symlink(link, target)
		case info.Mode().IsRegular():
			return copySetupFile(source, stage, path, target, info.Mode().Perm())
		default:
			return setupConflict("unsupported ward runtime file")
		}
	})
}

func copySetupFile(source, destination *os.Root, from, to string, mode os.FileMode) error {
	in, err := source.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := destination.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Sync(), out.Close())
}

func readSetupLocality(runtime *os.Root) (bool, error) {
	raw, err := readRuntimeFile(runtime, "config.yaml", wardPromptLimit)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return true, err
	}
	var config struct {
		LocalOnly bool `yaml:"local_only"`
	}
	if err := yaml.Unmarshal(raw, &config); err != nil {
		return true, err
	}
	return config.LocalOnly, nil
}

func seedSetupRuntime(root, stage *os.Root, req domain.WardSetupRequest, s setupInspection, id string) error {
	for name, body := range map[string]string{
		"ward-id": id + "\n", wardInstructionsFile: req.Prompt,
		wardMemoryFile: "# Ward memory\n", wardHistoryFile: "",
	} {
		if err := seedWardRuntimeFile(stage, name, body); err != nil {
			return err
		}
	}
	if err := ensureRuntimeDir(stage, "skills"); err != nil {
		return err
	}
	switch {
	case s.LocalityUnknown && (!s.hasConfig || req.Action == "replace"):
		body := "local_only: true\n"
		if req.AllowRemote {
			body = "local_only: false\n"
		}
		return writeRuntimeFile(stage, "config.yaml", []byte(body), false)
	case req.Action == "replace" && s.runtime:
		raw, err := readRuntimeFile(root, ".zbot/config.yaml", wardPromptLimit)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		return seedWardRuntimeFile(stage, "config.yaml", string(raw))
	default:
		return nil
	}
}
