package connectorworker

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPackageVersionReplacementRollbackAndRemoval(t *testing.T) {
	archive, err := os.ReadFile(filepath.Join("..", "..", "scripts", "connectors", "echo.zip"))
	if err != nil {
		t.Fatal(err)
	}
	files, _, err := readPackageZIP(archive)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for _, file := range files {
		header := &zip.FileHeader{Name: file.path, Method: zip.Deflate}
		header.SetMode(file.mode)
		entry, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		data := file.data
		if file.path == "README.md" {
			data = append(append([]byte{}, data...), []byte("\nUpdated instructions.\n")...)
		}
		if _, err := entry.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	ledger := eventTestLedger(t, home)
	_, lifecycle, stop := StartLifecycle(t.Context(), home, "", EventIntake(ledger, testTargetPolicy()), Dispatch{}, nil)
	defer stop()
	original, err := lifecycle.ReviewArchive(t.Context(), archive)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = lifecycle.InstallPackage(t.Context(), original.ReviewId, original.Commit); err != nil {
		t.Fatal(err)
	}
	update, err := lifecycle.ReviewArchive(t.Context(), buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = lifecycle.InstallApprovedVersion(t.Context(), update.ReviewId, update.Commit, update.Commit, nil); !errors.Is(err, ErrLifecycleStale) {
		t.Fatalf("stale update: %v", err)
	}
	if _, err = lifecycle.InstallApprovedVersion(t.Context(), update.ReviewId, update.Commit, original.Commit, nil); err != nil {
		t.Fatal(err)
	}
	versions, err := lifecycle.Versions(t.Context(), "echo")
	if err != nil || !versions.CanReplace || len(versions.Retained) != 1 || *versions.CurrentRevision != update.Commit {
		t.Fatalf("versions: %+v %v", versions, err)
	}
	rollback, err := lifecycle.ReviewRetainedVersion(t.Context(), "echo", original.Commit, versions.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = lifecycle.InstallApprovedVersion(t.Context(), rollback.ReviewId, rollback.Commit, update.Commit, nil); err != nil {
		t.Fatal(err)
	}
	versions, err = lifecycle.Versions(t.Context(), "echo")
	if err != nil || len(versions.Retained) != 1 || *versions.CurrentRevision != original.Commit {
		t.Fatalf("rollback: %+v %v", versions, err)
	}
	versions, err = lifecycle.RemoveRetainedVersion(t.Context(), "echo", update.Commit, versions.Revision)
	if err != nil || len(versions.Retained) != 0 {
		t.Fatalf("remove: %+v %v", versions, err)
	}
	if _, err := os.Stat(filepath.Join(home, "connectors", "echo", update.Commit)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("retained folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, "connectors", "echo", original.Commit)); err != nil {
		t.Fatal(err)
	}
}
