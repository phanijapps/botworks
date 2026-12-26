package wards

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"zbot/zh/domain"
)

func TestWardRuntimeFilesFollowRelinkAndKeepOneRecordPerDay(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "vault")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	vault, err := OpenManaged(t.Context(), root, filepath.Join(base, "home"), os.Rename)
	if err != nil {
		t.Fatal(err)
	}
	ward, err := vault.RegisterWard(t.Context(), "notes", "", "create")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := vault.SaveAgentPrompt("notes", "reviewer", "# Approved instructions", true); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{wardInstructionsFile, "skills"} {
		if _, err := os.Stat(filepath.Join(ward.Location.Path, ".zbot", name)); err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
	memoryPath := filepath.Join(ward.Location.Path, ".zbot", wardMemoryFile)
	if err := os.WriteFile(memoryPath, []byte("Keep shared notes."), 0o600); err != nil {
		t.Fatal(err)
	}
	undo, err := vault.SaveAgentPrompt("notes", "reviewer", "# Pending edit", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := undo(); err != nil {
		t.Fatal(err)
	}
	location := filepath.Join(base, "moved")
	if err := os.Rename(ward.Location.Path, location); err != nil {
		t.Fatal(err)
	}
	if _, err := vault.RelocateWard(t.Context(), "notes", location, "relink"); err != nil {
		t.Fatal(err)
	}
	if prompt, err := vault.ReadAgentPrompt("notes", "reviewer"); err != nil || prompt != "# Approved instructions" {
		t.Fatalf("prompt = %q, error %v", prompt, err)
	}
	if memory, err := vault.ReadWardMemory("notes"); err != nil || memory != "Keep shared notes." {
		t.Fatalf("memory = %q, error %v", memory, err)
	}
	day := time.Date(2026, time.December, 13, 12, 0, 0, 0, time.Local)
	var writers sync.WaitGroup
	for _, id := range []string{"one", "two", "one"} {
		writers.Go(func() {
			if err := vault.RecordWardCompletion("notes", id, "Check links", "completed", day); err != nil {
				t.Error(err)
			}
		})
	}
	writers.Wait()
	if err := vault.RecordWardCompletion("notes", "one", "Check links", "failed", day.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(location, ".zbot", wardHistoryFile))
	if err != nil {
		t.Fatal(err)
	}
	rows := bytes.Split(bytes.TrimSpace(body), []byte("\n"))
	if len(rows) != 2 {
		t.Fatalf("history has %d records: %s", len(rows), body)
	}
	var first, second wardDay
	if err := json.Unmarshal(rows[0], &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(rows[1], &second); err != nil {
		t.Fatal(err)
	}
	if first.Date != "2026-12-13" || first.Summary != "Ward sessions: 2 completed." || len(first.Sessions) != 2 ||
		second.Date != "2026-12-14" || len(second.Sessions) != 1 || second.Sessions[0].Outcome != "failed" {
		t.Fatalf("unexpected history: %s", body)
	}
}

func TestMigrateWardInstructionsPreservesSeparateLegacyPrompts(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "vault")
	home := filepath.Join(base, "home")
	write := func(parts []string, content string) {
		t.Helper()
		path := filepath.Join(append([]string{root}, parts...)...)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write([]string{"solo", ".zbot", "agents", "writer", "prompt.md"}, "Rules from the old prompt.")
	write([]string{"shared", ".zbot", "agents", "writer", "prompt.md"}, "Write.")
	write([]string{"shared", ".zbot", "agents", "reader", "prompt.md"}, "Read.")
	write([]string{"authored", ".zbot", "agents", "writer", "prompt.md"}, "An independent role.")
	write([]string{"authored", ".zbot", wardInstructionsFile}, "Rules picked by the user.")
	vault, err := OpenManaged(t.Context(), root, home, os.Rename)
	if err != nil {
		t.Fatal(err)
	}
	if err := vault.MigrateWardInstructions("solo", "writer"); err != nil {
		t.Fatal(err)
	}
	if err := vault.MigrateWardInstructions("authored", "writer"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "solo", ".zbot", wardInstructionsFile)); err != nil {
		t.Fatal(err)
	}
	if rules, role, err := vault.ReadRunInstructions("solo", "writer"); err != nil || rules != "Rules from the old prompt." || role != "" {
		t.Fatalf("single prompt migration: rules=%q role=%q err=%v", rules, role, err)
	}
	if rules, role, err := vault.ReadRunInstructions("shared", "reader"); err != nil || rules != "" || role != "Read." {
		t.Fatalf("multiple legacy prompts: rules=%q role=%q err=%v", rules, role, err)
	}
	if rules, role, err := vault.ReadRunInstructions("authored", "writer"); err != nil || rules != "Rules picked by the user." || role != "An independent role." {
		t.Fatalf("existing shared instructions: rules=%q role=%q err=%v", rules, role, err)
	}
}

func TestLegacyPromptGuardUsesSourceAndBytes(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "vault")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	vault, err := OpenManaged(t.Context(), root, filepath.Join(base, "home"), os.Rename)
	if err != nil {
		t.Fatal(err)
	}
	ward, err := vault.RegisterWard(t.Context(), "notes", "", "create")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = vault.SaveAgentPrompt("notes", "reviewer", "", true); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(ward.Location.Path, ".zbot", "agents", "reviewer", "prompt.md")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	dedicated, err := vault.ReadAgentPromptSource("notes", "reviewer")
	if err != nil || dedicated.Kind != "dedicated" || dedicated.Text != "" {
		t.Fatalf("dedicated source: %+v, %v", dedicated, err)
	}
	if err := os.Remove(legacy); err != nil {
		t.Fatal(err)
	}
	shared, err := vault.ReadAgentPromptSource("notes", "reviewer")
	if err != nil || shared.Kind != "shared" || shared.Text != dedicated.Text || shared.Revision == dedicated.Revision {
		t.Fatalf("source change: %+v, %v", shared, err)
	}
	if _, err := vault.SaveAgentPromptIfCurrent("notes", "reviewer", "must not overwrite shared rules", dedicated.Revision); !errors.Is(err, domain.ErrWardPromptRevision) {
		t.Fatalf("stale source accepted: %v", err)
	}
	if _, err := vault.SaveAgentPromptIfCurrent("notes", "reviewer", "explicit shared edit", shared.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err := vault.SaveAgentPromptIfCurrent("notes", "reviewer", "stale overwrite", shared.Revision); !errors.Is(err, domain.ErrWardPromptRevision) {
		t.Fatalf("stale content accepted: %v", err)
	}
}
