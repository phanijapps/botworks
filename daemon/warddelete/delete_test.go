package warddelete

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"zbot/engine/einohand/lib/store"
)

func fixture(t *testing.T) (Coordinator, string) {
	t.Helper()
	dir := t.TempDir()
	root := filepath.Join(dir, "vault")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(dir, "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return Coordinator{Store: db, Root: root}, root
}

func TestDeleteWardAndSessions(t *testing.T) {
	c, root := fixture(t)
	if err := os.Mkdir(filepath.Join(root, "ward-a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ward-a", "file"), []byte("owned"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"target", "other"} {
		if _, err := c.Store.EnsureSession(id, "research"); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Store.SetSessionWard("target", "ward-a"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Store.EnsureWardenSession("ward-a"); err != nil {
		t.Fatal(err)
	}
	ids, committed, err := c.Delete(context.Background(), "ward-a")
	if err != nil || !committed || len(ids) != 2 {
		t.Fatalf("delete: %v, ids %v", err, ids)
	}
	if _, err := os.Stat(filepath.Join(root, "ward-a")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ward remains: %v", err)
	}
	for _, id := range ids {
		if s, err := c.Store.Session(id); err != nil || s != nil {
			t.Fatalf("session remains: %s %v", id, err)
		}
	}
	if s, err := c.Store.Session("other"); err != nil || s == nil {
		t.Fatal("unrelated session lost")
	}
	if entries, err := c.Store.WardDeletions(); err != nil || len(entries) != 0 {
		t.Fatalf("journal remains: %v %v", entries, err)
	}
}

func TestRecoveryBeforeAndAfterCommit(t *testing.T) {
	for _, committed := range []bool{false, true} {
		t.Run(map[bool]string{false: "rollback", true: "cleanup"}[committed], func(t *testing.T) {
			c, root := fixture(t)
			stage := ".ward-delete-0123456789abcdef0123456789abcdef"
			if err := os.MkdirAll(filepath.Join(root, stage, "ward"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, stage, "token"), []byte(stage), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := c.Store.BeginWardDeletion(store.WardDeletion{Ward: "alpha", VaultRoot: root, Staged: stage}); err != nil {
				t.Fatal(err)
			}
			if committed {
				if _, err := c.Store.CommitWardDeletion("alpha"); err != nil {
					t.Fatal(err)
				}
			}
			if err := c.Recover(context.Background()); err != nil {
				t.Fatal(err)
			}
			_, err := os.Stat(filepath.Join(root, "alpha"))
			if committed && !errors.Is(err, os.ErrNotExist) || !committed && err != nil {
				t.Fatalf("wrong recovery: %v", err)
			}
			if _, err := os.Stat(filepath.Join(root, stage)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("stage remains: %v", err)
			}
		})
	}
}

func TestRejectOutsideAndSymlinkWard(t *testing.T) {
	c, root := fixture(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "safe"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skip(err)
	}
	for _, name := range []string{"../outside", ".hidden", "link", "missing"} {
		if _, _, err := c.Delete(context.Background(), name); !errors.Is(err, ErrMissing) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "safe")); err != nil {
		t.Fatal(err)
	}
}

func TestSwitchedWardenSurvivesDeletion(t *testing.T) {
	c, root := fixture(t)
	if err := os.Mkdir(filepath.Join(root, "alpha"), 0o755); err != nil {
		t.Fatal(err)
	}
	id, _, err := c.Store.EnsureWardenSession("alpha")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.SetSessionWard(id, "other"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Delete(context.Background(), "alpha"); err != nil {
		t.Fatal(err)
	}
	sess, err := c.Store.Session(id)
	if err != nil || sess == nil || sess.Ward != "other" {
		t.Fatalf("switched warden was removed: %v %v", sess, err)
	}
}

func TestRecoveryRefusesChangedStaging(t *testing.T) {
	c, root := fixture(t)
	stage := ".ward-delete-0123456789abcdef0123456789abcdef"
	if err := os.MkdirAll(filepath.Join(root, stage, "ward"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := c.Store.BeginWardDeletion(store.WardDeletion{Ward: "alpha", VaultRoot: root, Staged: stage}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Store.CommitWardDeletion("alpha"); err != nil {
		t.Fatal(err)
	}
	if err := c.Recover(context.Background()); err == nil {
		t.Fatal("recovery accepted missing token")
	}
	if _, err := os.Stat(filepath.Join(root, stage, "ward")); err != nil {
		t.Fatal("changed staging removed", err)
	}
}

func TestRecoveryCompletesAfterCleanupMarkerRemoved(t *testing.T) {
	c, root := fixture(t)
	stage := ".ward-delete-0123456789abcdef0123456789abcdef"
	if err := os.Mkdir(filepath.Join(root, stage), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := c.Store.BeginWardDeletion(store.WardDeletion{Ward: "alpha", VaultRoot: root, Staged: stage}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Store.CommitWardDeletion("alpha"); err != nil {
		t.Fatal(err)
	}
	if err := c.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestRecoveryOfIncompleteToken(t *testing.T) {
	for _, partial := range []string{"", ".ward-delete-0123"} {
		t.Run(fmt.Sprintf("bytes-%d", len(partial)), func(t *testing.T) {
			c, root := fixture(t)
			stage := ".ward-delete-0123456789abcdef0123456789abcdef"
			if err := os.Mkdir(filepath.Join(root, "alpha"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(root, stage), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, stage, "token"), []byte(partial), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := c.Store.BeginWardDeletion(store.WardDeletion{Ward: "alpha", VaultRoot: root, Staged: stage}); err != nil {
				t.Fatal(err)
			}
			if err := c.Recover(context.Background()); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(root, "alpha")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRecoveryLeavesConflictingFoldersUntouched(t *testing.T) {
	c, root := fixture(t)
	stage := ".ward-delete-0123456789abcdef0123456789abcdef"
	for _, name := range []string{"alpha", stage + "/ward"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name, "keep"), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, stage, "token"), []byte(stage), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.Store.BeginWardDeletion(store.WardDeletion{Ward: "alpha", VaultRoot: root, Staged: stage}); err != nil {
		t.Fatal(err)
	}
	if err := c.Recover(context.Background()); err == nil {
		t.Fatal("recovery ignored a conflicting original")
	}
	for _, name := range []string{"alpha", stage + "/ward"} {
		if _, err := os.Stat(filepath.Join(root, name, "keep")); err != nil {
			t.Fatal(err)
		}
	}
}

// Knowledge-graph R3: the ward's memory realm is forgotten after the
// commit — on the live path and, when a crash left a committed deletion,
// on recovery.
func TestDeleteForgetsTheWardMemoryRealm(t *testing.T) {
	c, root := fixture(t)
	if err := os.Mkdir(filepath.Join(root, "ward-a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ward-a", "file"), []byte("owned"), 0o600); err != nil {
		t.Fatal(err)
	}
	var forgotten []string
	c.ForgetMemory = func(_ context.Context, ward string) error {
		forgotten = append(forgotten, ward)
		return nil
	}
	if _, committed, err := c.Delete(context.Background(), "ward-a"); err != nil || !committed {
		t.Fatalf("delete: %v %v", committed, err)
	}
	if len(forgotten) != 1 || forgotten[0] != "ward-a" {
		t.Fatalf("the realm was forgotten once, by ward name: %v", forgotten)
	}
}

func TestRecoveryForgetsTheCommittedWardMemoryRealm(t *testing.T) {
	// A deletion that COMMITTED before the memory forget ran (a crash in
	// between): the next boot's recovery forgets the realm.
	c, root := fixture(t)
	stage := ".ward-delete-0123456789abcdef0123456789abcdef"
	if err := os.MkdirAll(filepath.Join(root, stage, "ward"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, stage, "token"), []byte(stage), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.Store.BeginWardDeletion(store.WardDeletion{Ward: "alpha", VaultRoot: root, Staged: stage}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Store.CommitWardDeletion("alpha"); err != nil {
		t.Fatal(err)
	}
	var forgotten []string
	c.ForgetMemory = func(_ context.Context, ward string) error {
		forgotten = append(forgotten, ward)
		return nil
	}
	if err := c.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(forgotten) != 1 || forgotten[0] != "alpha" {
		t.Fatalf("recovery forgets the committed ward's realm: %v", forgotten)
	}
}
