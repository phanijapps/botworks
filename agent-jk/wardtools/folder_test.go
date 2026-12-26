package wardtools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/zh/domain"
)

func TestShellToolRunsInAgentFolderWithoutPollutingIt(t *testing.T) {
	homeDir := t.TempDir()
	agentFolder := t.TempDir()
	runRoot := t.TempDir()
	h := NewHost(nil)
	h.SetHomeDir(homeDir)
	h.SetRunDir(func(sessionID string) string { return filepath.Join(runRoot, sessionID) })

	// Symlinked folder pointing inside Karta home must fail BEFORE os.MkdirAll runs.
	escapeLink := filepath.Join(t.TempDir(), "escape")
	if err := os.Symlink(homeDir, escapeLink); err != nil {
		t.Fatal(err)
	}
	badTarget := filepath.Join(escapeLink, "sub-created-never")
	badCtx := domain.WithWorkDir(context.Background(), badTarget)
	if badRes := (ShellTool{Host: h}).Exec(badCtx, `{"command":"pwd"}`); badRes.Err == nil {
		t.Fatal("symlink pointing into Karta home must fail closed")
	}
	if _, err := os.Stat(filepath.Join(homeDir, "sub-created-never")); !os.IsNotExist(err) {
		t.Fatal("os.MkdirAll must not create directories inside Karta home via symlink")
	}

	ctx := domain.WithRunScope(context.Background(), domain.RunScope{SessionID: "s-folder", ExecutionID: "e1", Agent: "coder"})
	ctx = domain.WithWorkDir(ctx, agentFolder)
	res := (ShellTool{Host: h}).Exec(ctx, `{"command":"pwd"}`)
	if res.Err != nil {
		t.Fatalf("shell exec in agent folder failed: %v", res.Err)
	}
	if !strings.Contains(res.Output, agentFolder) {
		t.Fatalf("expected pwd to be %q, got:\n%s", agentFolder, res.Output)
	}

	// Truncated output (>50 KB) must save outside agentFolder and report an existing absolute path.
	bigRes := (ShellTool{Host: h}).Exec(ctx, `{"command":"python3 -c 'print(\"A\" * 70000)'"}`)
	if bigRes.Err != nil {
		t.Fatalf("truncated shell exec failed: %v", bigRes.Err)
	}
	entries, err := os.ReadDir(agentFolder)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("agent folder was polluted with %d entries: %+v", len(entries), entries)
	}
	const marker = "full output saved to "
	idx := strings.Index(bigRes.Output, marker)
	if idx < 0 {
		t.Fatalf("expected saved log path in truncated output:\n%s", bigRes.Output)
	}
	saved := strings.TrimRight(bigRes.Output[idx+len(marker):], "]\n ")
	if i := strings.IndexByte(saved, ']'); i >= 0 {
		saved = saved[:i]
	}
	if !filepath.IsAbs(saved) {
		t.Fatalf("expected absolute log path when logRoot != agentFolder, got %q", saved)
	}
	if _, err := os.Stat(saved); err != nil {
		t.Fatalf("reported saved log %q does not exist: %v", saved, err)
	}
}
