package wards

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"zbot/zh/domain"
)

type setupInspection struct {
	domain.WardSetupInspection
	prior                      wardRegistration
	folder, runtime, hasConfig bool
	id                         string
	runtimeDigest              string
}

// InspectWardSetup reads the selected destination without claiming or writing it.
func (v *Vault) InspectWardSetup(ctx context.Context, name, path string) (domain.WardSetupInspection, error) {
	if v.locations == nil {
		return domain.WardSetupInspection{}, domain.ErrUnknownWard
	}
	v.locations.mu.RLock()
	defer v.locations.mu.RUnlock()
	state, err := v.inspectSetup(ctx, name, path)
	return state.WardSetupInspection, err
}

func (v *Vault) inspectSetup(ctx context.Context, name, path string) (s setupInspection, err error) {
	if err = ctx.Err(); err != nil {
		return s, err
	}
	if !domain.ValidWardName(name) {
		return s, fmt.Errorf("invalid ward name")
	}
	s.prior = v.locations.entries[name]
	s.RegisteredPath = s.prior.Path
	if path == "" {
		path = filepath.Join(v.root, name)
	}
	if s.Path, err = v.locationPath(path); err != nil {
		return s, err
	}
	if v.locations.usedBy(name, "", s.Path) {
		s.Message = "The folder overlaps another registered ward."
		return s, nil
	}
	if info, statErr := os.Lstat(s.Path); statErr == nil {
		if !info.IsDir() {
			s.Message = "Choose a directory for the ward."
			return s, nil
		}
		s.folder = true
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return s, statErr
	}
	if s.folder {
		if err = s.readFolder(); err != nil {
			if errors.Is(err, domain.ErrWardLocationConflict) {
				s.Message = err.Error()
				return s, nil
			}
			return s, err
		}
	}
	if v.locations.usedBy(name, s.id, s.Path) {
		s.Message = "This folder belongs to another ward."
		return s, nil
	}
	s.classify()
	if len(s.Actions) == 0 {
		return s, nil
	}
	if s.prior.ID != "" && s.id == "" && !s.hasConfig {
		s.LocalOnly, s.LocalityUnknown = true, true
	}
	s.Fingerprint, err = s.fingerprint(ctx)
	return s, err
}

func (s *setupInspection) readFolder() error {
	root, err := os.OpenRoot(s.Path)
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Lstat(".zbot")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: .zbot must be a directory", domain.ErrWardLocationConflict)
	}
	s.runtime = true
	s.id, err = readWardID(s.Path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	runtime, err := root.OpenRoot(".zbot")
	if err != nil {
		return err
	}
	defer runtime.Close()
	_, err = readRuntimeFile(runtime, wardInstructionsFile, wardPromptLimit)
	s.HasInstructions = err == nil
	// An invalid prompt blocks reuse but can be removed by a confirmed reset.
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		s.Message = "Existing ward instructions cannot be read. Replace the runtime files or choose another location."
	}
	if _, statErr := runtime.Lstat("config.yaml"); !errors.Is(statErr, os.ErrNotExist) {
		s.hasConfig = true
	}
	s.LocalOnly, err = readSetupLocality(runtime)
	if err != nil {
		s.LocalOnly, s.LocalityUnknown = true, true
		s.Message = "The ward model policy cannot be read. Repair it or replace the runtime files."
	}
	return nil
}

func (s *setupInspection) classify() {
	switch {
	case s.prior.ID != "" && s.Path != s.prior.Path:
		id, err := readWardID(s.prior.Path)
		if err == nil && id == s.prior.ID {
			s.Message = "This ward is already registered at another location."
		} else if s.id == s.prior.ID {
			s.Actions = []string{"relink"}
		} else {
			s.Message = "Select the original ward folder to relink it, or use the registered location to recover it."
		}
	case s.prior.ID != "" && s.id != "" && s.id != s.prior.ID:
		s.Message = "The folder has a different ward identity."
	case !s.folder:
		if s.prior.ID != "" {
			s.Actions = []string{"recreate"}
		} else {
			s.Actions = []string{"create"}
		}
	case !s.runtime && s.prior.ID != "":
		s.Actions = []string{"reconnect"}
	case !s.runtime:
		s.Actions = []string{"initialize"}
	default:
		if s.Message == "" {
			action := "keep"
			if s.prior.ID != "" && s.id == "" {
				action = "reconnect"
			}
			s.Actions = []string{action}
		}
		s.Actions = append(s.Actions, "replace")
	}
	if s.Message != "" {
		s.Actions = slices.DeleteFunc(s.Actions, func(action string) bool { return action != "replace" })
	}
}

func (s *setupInspection) fingerprint(ctx context.Context) (string, error) {
	hash := sha256.New()
	fmt.Fprintf(hash, "%q %q %q %q %t %t", s.Path, s.prior.Path, s.prior.ID, s.id, s.folder, s.runtime)
	if !s.runtime {
		return hex.EncodeToString(hash.Sum(nil)), nil
	}
	root, err := os.OpenRoot(filepath.Join(s.Path, ".zbot"))
	if err != nil {
		return "", err
	}
	defer root.Close()
	digest, err := setupRuntimeDigest(ctx, root)
	if err != nil {
		return "", err
	}
	s.runtimeDigest = digest
	_, err = hash.Write([]byte(digest))
	return hex.EncodeToString(hash.Sum(nil)), err
}

func setupRuntimeDigest(ctx context.Context, root *os.Root) (string, error) {
	hash := sha256.New()
	var total int64
	err := fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		fmt.Fprintf(hash, "\n%q %d %d %d\n", path, info.Mode(), info.Size(), info.ModTime().UnixNano())
		switch {
		case info.Mode().IsRegular():
			total += info.Size()
			if total > 128<<20 {
				return fmt.Errorf("ward runtime is too large to inspect safely")
			}
			file, err := root.Open(path)
			if err != nil {
				return err
			}
			_, err = io.Copy(hash, io.LimitReader(file, info.Size()+1))
			return errors.Join(err, file.Close())
		case info.Mode()&os.ModeSymlink != 0:
			target, err := root.Readlink(path)
			if err != nil {
				return err
			}
			_, err = hash.Write([]byte(target))
			return err
		case info.IsDir():
			return nil
		default:
			return fmt.Errorf("unsupported ward runtime entry %q", strings.TrimPrefix(path, ".zbot/"))
		}
	})
	return hex.EncodeToString(hash.Sum(nil)), err
}
