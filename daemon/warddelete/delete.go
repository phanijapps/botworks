// Package warddelete coordinates explicitly requested removal of user wards.
package warddelete

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

// ErrMissing means the requested name is not a real ward directory.
var ErrMissing = errors.New("ward not found")

// Coordinator must be called with agent work excluded by the caller.
type Coordinator struct {
	Store  *store.Store
	Root   string
	forget func(string) error
	verify func(string, string) error
	// ForgetMemory removes the ward's memory realm (knowledge-graph R3 —
	// "deletion removes the ward, its sessions and its memory"); set by the
	// server when alaya is bound. Called after the commit, on the live path
	// and on recovery alike; idempotent.
	ForgetMemory func(ctx context.Context, ward string) error
}

// ForVault coordinates journal recovery and registry cleanup for an attached vault.
func ForVault(db *store.Store, vault domain.WardVault) Coordinator {
	c := Coordinator{Store: db, Root: vault.Root()}
	if managed, ok := vault.(interface {
		ForgetDeletedWard(string) error
		VerifyStagedWard(string, string) error
	}); ok {
		c.forget = managed.ForgetDeletedWard
		c.verify = managed.VerifyStagedWard
	}
	return c
}

func validName(s string) bool {
	return s != "" && !strings.HasPrefix(s, ".") && s == filepath.Base(s) && !strings.ContainsAny(s, `/\`)
}

func stagedName(s string) bool {
	if !strings.HasPrefix(s, ".ward-delete-") || len(s) != len(".ward-delete-")+32 {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(s, ".ward-delete-"))
	return err == nil
}

func syncRoot(root string) error {
	f, err := os.Open(root)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return f.Sync()
}

func syncDir(root *os.Root, name string) error {
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return f.Sync()
}

// Delete stages one directory, commits its session deletion, then cleans up.
// A failure leaves a journal record for Recover; it never hides the error.
func (c Coordinator) Delete(ctx context.Context, name string) (ids []string, committed bool, err error) {
	ids, err = c.delete(ctx, name, &committed)
	return ids, committed, err
}

func (c Coordinator) delete(ctx context.Context, name string, committed *bool) ([]string, error) {
	if !validName(name) {
		return nil, ErrMissing
	}
	root, err := os.OpenRoot(c.Root)
	if err != nil {
		return nil, fmt.Errorf("open vault: %w", err)
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) || err == nil && !info.IsDir() {
		return nil, ErrMissing
	}
	if err != nil {
		return nil, fmt.Errorf("inspect ward: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, fmt.Errorf("create deletion id: %w", err)
	}
	staged := ".ward-delete-" + hex.EncodeToString(nonce[:])
	if _, err := root.Lstat(staged); err == nil || !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("deletion staging path unavailable")
	}
	d := store.WardDeletion{Ward: name, VaultRoot: c.Root, Staged: staged}
	if err := c.Store.BeginWardDeletion(d); err != nil {
		return nil, err
	}
	if err := root.Mkdir(staged, 0o700); err != nil {
		return nil, fmt.Errorf("create deletion staging: %w", err)
	}
	token, err := root.OpenFile(staged+"/token", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create deletion token: %w", err)
	}
	_, writeErr := token.WriteString(staged)
	if writeErr == nil {
		writeErr = token.Sync()
	}
	closeErr := token.Close()
	if writeErr != nil {
		return nil, fmt.Errorf("write deletion token: %w", writeErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close deletion token: %w", closeErr)
	}
	if err := syncDir(root, staged); err != nil {
		return nil, fmt.Errorf("sync deletion token: %w", err)
	}
	if err := syncRoot(c.Root); err != nil {
		return nil, fmt.Errorf("sync deletion staging: %w", err)
	}
	if err := root.Rename(name, staged+"/ward"); err != nil {
		return nil, fmt.Errorf("stage ward: %w", err)
	}
	if err := syncDir(root, staged); err != nil {
		return nil, fmt.Errorf("sync staged directory: %w", err)
	}
	stagedInfo, err := root.Lstat(staged + "/ward")
	if err != nil || !stagedInfo.IsDir() || !os.SameFile(info, stagedInfo) {
		return nil, fmt.Errorf("ward changed while staging; recovery required")
	}
	if err := syncRoot(c.Root); err != nil {
		return nil, fmt.Errorf("sync staged ward: %w", err)
	}
	if c.verify != nil {
		if err := c.verify(name, filepath.Join(c.Root, staged, "ward")); err != nil {
			return nil, fmt.Errorf("verify staged ward before deletion: %w", err)
		}
	}
	ids, err := c.Store.CommitWardDeletion(name)
	if err != nil {
		return nil, err
	}
	*committed = true
	if c.ForgetMemory != nil {
		if err := c.ForgetMemory(ctx, name); err != nil {
			return ids, fmt.Errorf("ward deleted; memory realm pending: %w", err)
		}
	}
	if err := cleanup(root, staged); err != nil {
		return ids, fmt.Errorf("ward deleted; cleanup pending: %w", err)
	}
	if err := syncRoot(c.Root); err != nil {
		return ids, fmt.Errorf("ward deleted; cleanup sync pending: %w", err)
	}
	if err := c.finish(name, true); err != nil {
		return ids, fmt.Errorf("ward deleted; cleanup journal pending: %w", err)
	}
	return ids, nil
}

func cleanup(root *os.Root, staged string) error {
	if err := root.RemoveAll(staged + "/ward"); err != nil {
		return err
	}
	if err := syncDir(root, staged); err != nil {
		return err
	}
	if err := root.Remove(staged + "/token"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := syncDir(root, staged); err != nil {
		return err
	}
	return root.Remove(staged)
}

// Recover rolls back undecided operations and completes committed ones.
// It must run before migration or accepting work.
func (c Coordinator) Recover(ctx context.Context) error {
	entries, err := c.Store.WardDeletions()
	if err != nil {
		return err
	}
	for _, d := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.VaultRoot != c.Root || !validName(d.Ward) || !stagedName(d.Staged) {
			return fmt.Errorf("invalid ward deletion journal; manual recovery required")
		}
		if err := c.recoverOne(ctx, d); err != nil {
			return fmt.Errorf("recover ward %s: %w", d.Ward, err)
		}
	}
	return nil
}

func (c Coordinator) recoverOne(ctx context.Context, d store.WardDeletion) error {
	root, err := os.OpenRoot(c.Root)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat(d.Staged)
	containerExists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if containerExists && !info.IsDir() {
		return fmt.Errorf("staging entry is not a directory")
	}
	stagedExists := false
	if containerExists {
		info, err = root.Lstat(d.Staged + "/ward")
		stagedExists = err == nil
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if stagedExists && !info.IsDir() {
			return fmt.Errorf("staged ward is not a directory")
		}
		token, tokenErr := root.ReadFile(d.Staged + "/token")
		if tokenErr != nil || string(token) != d.Staged {
			if !stagedExists && errors.Is(tokenErr, os.ErrNotExist) {
				if err := root.Remove(d.Staged); err != nil {
					return err
				}
				containerExists = false
			} else if !d.Committed && !stagedExists && tokenErr == nil && strings.HasPrefix(d.Staged, string(token)) {
				original, originalErr := root.Lstat(d.Ward)
				tokenInfo, tokenStatErr := root.Lstat(d.Staged + "/token")
				if originalErr != nil || !original.IsDir() || tokenStatErr != nil || !tokenInfo.Mode().IsRegular() {
					return fmt.Errorf("incomplete staging cannot be safely recovered")
				}
				if err := root.Remove(d.Staged + "/token"); err != nil {
					return err
				}
				if err := root.Remove(d.Staged); err != nil {
					return err
				}
				containerExists = false
			} else {
				return fmt.Errorf("staging identity changed")
			}
		}
	}
	if d.Committed {
		if c.ForgetMemory != nil { // a crash between the commit and the forget lands here on the next boot
			if err := c.ForgetMemory(ctx, d.Ward); err != nil {
				return fmt.Errorf("committed ward's memory realm pending: %w", err)
			}
		}
		if containerExists {
			if err := cleanup(root, d.Staged); err != nil {
				return err
			}
		}
	} else {
		_, originalErr := root.Lstat(d.Ward)
		if originalErr != nil && !errors.Is(originalErr, os.ErrNotExist) {
			return originalErr
		}
		if stagedExists && originalErr == nil {
			return fmt.Errorf("both original and staged ward exist")
		}
		if !stagedExists && errors.Is(originalErr, os.ErrNotExist) {
			return fmt.Errorf("original and staged ward are both missing")
		}
		if stagedExists {
			if err := root.Rename(d.Staged+"/ward", d.Ward); err != nil {
				return err
			}
			if err := syncDir(root, d.Staged); err != nil {
				return err
			}
			if err := syncRoot(c.Root); err != nil {
				return err
			}
		}
		if containerExists {
			if err := root.Remove(d.Staged + "/token"); err != nil {
				return err
			}
			if err := root.Remove(d.Staged); err != nil {
				return err
			}
		}
	}
	if err := syncRoot(c.Root); err != nil {
		return err
	}
	return c.finish(d.Ward, d.Committed)
}

func (c Coordinator) finish(name string, committed bool) error {
	if committed && c.forget != nil {
		if err := c.forget(name); err != nil {
			return err
		}
	}
	return c.Store.FinishWardDeletion(name)
}
