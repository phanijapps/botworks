package wardtools

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestWardArtifactSource(t *testing.T) {
	host, vault := newTestHost(t)
	defer host.Leave()
	ward := filepath.Join(vault.Root(), "stock-analysis")
	file := filepath.Join(ward, "report.txt")
	if err := os.WriteFile(file, []byte("report"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := host.Reenter(t.Context(), "stock-analysis"); err != nil {
		t.Fatal(err)
	}
	identity, err := host.SourceIdentity()
	if err != nil {
		t.Fatal(err)
	}
	read := func(r io.Reader) error {
		raw, err := io.ReadAll(r)
		if string(raw) != "report" {
			t.Fatalf("unexpected content %q", raw)
		}
		return err
	}
	if err = host.ReadWardArtifact(identity, "report.txt", read); err != nil {
		t.Fatal(err)
	}
	if err = os.Link(file, filepath.Join(ward, "linked.txt")); err != nil {
		t.Fatal(err)
	}
	if err = host.ReadWardArtifact(identity, "linked.txt", read); err == nil {
		t.Fatal("hardlink accepted")
	}
	if err = host.ReadWardArtifact(identity, "../report.txt", read); err == nil {
		t.Fatal("escape accepted")
	}
}
