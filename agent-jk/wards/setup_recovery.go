package wards

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
)

func syncSetupPath(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(file.Sync(), file.Close())
}

func syncSetupDir(root *os.Root, name string) error {
	file, err := root.Open(name)
	if err != nil {
		return err
	}
	return errors.Join(file.Sync(), file.Close())
}

func syncSetupTree(root *os.Root) error {
	return fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return syncSetupDir(root, path)
		}
		return nil
	})
}

func (v *Vault) saveSetupLocations() error {
	if err := v.locations.save(); err != nil {
		return err
	}
	return syncSetupPath(filepath.Dir(v.locations.file))
}

func (v *Vault) moveSetupEntry(root *os.Root, dir, source, destination string) error {
	if _, err := root.Lstat(destination); err == nil {
		return setupConflict("a folder already occupies " + destination)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	opened, openErr := root.Stat(".")
	current, pathErr := os.Lstat(dir)
	if openErr != nil || pathErr != nil || !os.SameFile(opened, current) {
		return setupConflict("the ward folder moved during setup")
	}
	if err := v.locations.move(filepath.Join(dir, source), filepath.Join(dir, destination)); err != nil {
		return err
	}
	return syncSetupDir(root, ".")
}

func (v *Vault) setupManifestMatches(record setupRecord) (bool, error) {
	path := filepath.Join(v.locations.home, "agents", record.Agent+".yaml")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || !validSetupDigest(record.ManifestDigest) {
		return false, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(file, 512<<10+1))
	if err != nil {
		return false, err
	}
	return size <= 512<<10 && hex.EncodeToString(hash.Sum(nil)) == record.ManifestDigest, nil
}

func validSetupDigest(value string) bool {
	_, err := hex.DecodeString(value)
	return len(value) == sha256.Size*2 && err == nil
}

func setupTreeDigest(ctx context.Context, root *os.Root, name string) (string, error) {
	dir, err := root.OpenRoot(name)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	return setupRuntimeDigest(ctx, dir)
}

func (v *Vault) finishSetupLocked(ctx context.Context, record setupRecord, commit bool) error {
	file := filepath.Join(v.setupDir(), record.Agent+".json")
	if commit && !record.Done {
		if err := syncSetupPath(filepath.Join(v.locations.home, "agents")); err != nil {
			return err
		}
		record.Done = true
		if err := v.saveSetupRecord(record); err != nil {
			return err
		}
	}
	if !record.FolderMissing || record.CreatedFolder || commit {
		root, err := os.OpenRoot(record.New.Path)
		if err == nil {
			err = v.finishSetupFolder(ctx, root, record, commit)
			_ = root.Close()
		} else if errors.Is(err, os.ErrNotExist) && !commit {
			err = nil
		}
		if err != nil {
			return err
		}
	}
	if commit {
		record.Clean = true
		return v.saveSetupRecord(record)
	}
	if record.CreatedFolder {
		_ = os.Remove(record.New.Path) // Never remove user files added to this folder.
	}
	if record.Old.ID == "" {
		delete(v.locations.entries, record.Ward)
	} else {
		v.locations.entries[record.Ward] = record.Old
	}
	if err := v.saveSetupLocations(); err != nil {
		return err
	}
	if err := os.Remove(file); err != nil {
		return err
	}
	return syncSetupPath(v.setupDir())
}

func (v *Vault) finishSetupFolder(ctx context.Context, root *os.Root, record setupRecord, commit bool) error {
	if !record.StageCreated {
		return nil
	}
	if record.Publishing && !commit {
		if err := v.rollbackPublishedSetup(ctx, root, record); err != nil {
			return err
		}
	}
	if commit && record.BackupDigest != "" {
		if err := removeSetupTree(ctx, root, record.backup(), record.BackupDigest); err != nil {
			return err
		}
	}
	if err := removeSetupTree(ctx, root, record.stage(), record.RuntimeDigest); err != nil {
		return err
	}
	return syncSetupDir(root, ".")
}

func removeSetupTree(ctx context.Context, root *os.Root, name, digest string) error {
	if _, err := root.Lstat(name); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	// During preparation only the unpredictable, recorded stage is eligible
	// for cleanup. A published or backed-up tree must also match its digest.
	if digest != "" {
		current, err := setupTreeDigest(ctx, root, name)
		if err != nil {
			return err
		}
		if current != digest {
			return setupConflict("a setup directory changed and has been retained")
		}
	}
	return root.RemoveAll(name)
}

func (v *Vault) rollbackPublishedSetup(ctx context.Context, root *os.Root, record setupRecord) error {
	_, backupErr := root.Lstat(record.backup())
	if backupErr != nil && !errors.Is(backupErr, os.ErrNotExist) {
		return backupErr
	}
	backup := backupErr == nil && record.BackupDigest != ""
	if !backup && !record.RuntimeMissing {
		return nil
	}
	_, stageErr := root.Lstat(record.stage())
	if stageErr != nil && !errors.Is(stageErr, os.ErrNotExist) {
		return stageErr
	}
	if errors.Is(stageErr, os.ErrNotExist) {
		digest, err := setupTreeDigest(ctx, root, ".zbot")
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil {
			if digest != record.RuntimeDigest {
				return setupConflict("ward files changed during setup; the previous runtime was retained")
			}
			if err := v.moveSetupEntry(root, record.New.Path, ".zbot", record.stage()); err != nil {
				return err
			}
		}
	}
	if backup {
		digest, err := setupTreeDigest(ctx, root, record.backup())
		if err != nil {
			return err
		}
		if digest != record.BackupDigest {
			return setupConflict("ward backup changed; both versions have been retained")
		}
		// If an external editor occupied .zbot after the backup, this move
		// refuses to overwrite it and leaves the original intact in backup.
		return v.moveSetupEntry(root, record.New.Path, record.backup(), ".zbot")
	}
	return nil
}

func (v *Vault) recoverWardSetups(ctx context.Context) error {
	files, err := os.ReadDir(v.setupDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
		record, err := readSetupRecord(filepath.Join(v.setupDir(), file.Name()))
		if err != nil {
			return err
		}
		if record.Clean {
			continue
		}
		path, err := v.locationPath(record.New.Path)
		if err != nil {
			return err
		}
		if path != record.New.Path {
			return setupConflict("interrupted ward destination changed")
		}
		matches, err := v.setupManifestMatches(record)
		if err != nil {
			return err
		}
		if err := v.finishSetupLocked(ctx, record, record.Done || matches); err != nil {
			log.Printf("ward setup %s needs recovery: %v", record.Ward, err)
		}
	}
	return nil
}
