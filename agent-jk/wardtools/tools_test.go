package wardtools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"zbot/agent-jk/wards"
)

// newTestHost bootstraps a temp vault with the seeded templates.
func newTestHost(t *testing.T) (*Host, *wards.Vault) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "wards")
	if err := wards.Bootstrap(context.Background(), root); err != nil {
		t.Fatalf("vault bootstrap: %v", err)
	}
	vault, err := wards.Open(context.Background(), root)
	if err != nil {
		t.Fatalf("vault open: %v", err)
	}
	// One research ward to enter.
	ward := filepath.Join(root, "stock-analysis")
	if err := os.MkdirAll(ward, 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, content := range map[string]string{
		"ward-conf.yaml": `
archetype: research
layout:
  kind: directory
  children:
    - { id: canonical, match: "{ward}.md", kind: file, format: markdown }
    - { id: log, match: log.md, kind: file, format: markdown }
    - id: tasks
      match: tasks
      kind: directory
      required: false
      children:
        - { id: task, match: "*.md", kind: file, required: false, repeat: true, format: markdown }
`,
		"stock-analysis.md": "# Stock Analysis\nthe canonical page\n",
		"AGENTS.md":         "# Working here\n\nsources/ is immutable intake.\n",
		"log.md":            "log\n",
	} {
		if err := os.WriteFile(filepath.Join(ward, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return NewHost(vault), vault
}

func TestUseTool(t *testing.T) {
	host, vault := newTestHost(t)
	use := UseTool{Host: host, Vault: vault}
	ctx := context.Background()

	t.Run("enters an existing ward with the packet", func(t *testing.T) {
		res := use.Exec(ctx, `{"name":"stock-analysis"}`)
		if res.Err != nil {
			t.Fatalf("Exec: %v", res.Err)
		}
		for _, want := range []string{"ACTIVE WARD: stock-analysis", "digest", "UNTRUSTED LAYOUT DATA", "sources/ is immutable intake", "file canonical ({ward}.md)"} {
			if !strings.Contains(res.Output, want) {
				t.Fatalf("packet missing %q:\n%s", want, res.Output)
			}
		}
		view := host.state()
		if view == nil || view.Name != "stock-analysis" || view.Constitution == "" || view.Digest == "" {
			t.Fatalf("host state: %+v", view)
		}
	})

	t.Run("unknown ward refuses with the roster", func(t *testing.T) {
		res := use.Exec(ctx, `{"name":"nope"}`)
		if res.Err == nil || !strings.Contains(res.Err.Error(), "stock-analysis") {
			t.Fatalf("want roster in error, got %v", res.Err)
		}
	})

	t.Run("switching wards replaces without touching disk", func(t *testing.T) {
		before, _ := os.ReadFile(filepath.Join(vault.Root(), "stock-analysis", "AGENTS.md"))
		create := CreateTool{Host: host, Vault: vault}
		if res := create.Exec(ctx, `{"name":"india-analysis","archetype":"research"}`); res.Err != nil {
			t.Fatalf("create: %v", res.Err)
		}
		after, _ := os.ReadFile(filepath.Join(vault.Root(), "stock-analysis", "AGENTS.md"))
		if string(before) != string(after) {
			t.Fatal("switching wards disturbed the previous ward")
		}
		if view := host.Active(); view.Name != "india-analysis" {
			t.Fatalf("switch: %+v", view)
		}
	})
}

func TestCreateTool(t *testing.T) {
	host, vault := newTestHost(t)
	create := CreateTool{Host: host, Vault: vault}
	ctx := context.Background()

	t.Run("instantiates a lint-clean mini bot and enters it", func(t *testing.T) {
		res := create.Exec(ctx, `{"name":"market-research","archetype":"research"}`)
		if res.Err != nil {
			t.Fatalf("create: %v", res.Err)
		}
		dir := filepath.Join(vault.Root(), "market-research")
		for _, want := range []string{"market-research.md", "ward-conf.yaml", "AGENTS.md", "log.md", "spec.md", "plan.md"} {
			if _, err := os.Stat(filepath.Join(dir, want)); err != nil {
				t.Fatalf("created ward missing %s: %v", want, err)
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "canonical.md")); !os.IsNotExist(err) {
			t.Fatal("canonical starter must be renamed to <name>.md")
		}
		if host.Active() == nil || host.Active().Name != "market-research" {
			t.Fatal("create must enter the ward")
		}
	})

	t.Run("existing ward refused", func(t *testing.T) {
		res := create.Exec(ctx, `{"name":"stock-analysis","archetype":"generic"}`)
		if res.Err == nil || !strings.Contains(res.Err.Error(), "already exists") {
			t.Fatalf("want exists error, got %v", res.Err)
		}
	})

	t.Run("task-specific name refused", func(t *testing.T) {
		for _, bad := range []string{"AMD-Stock", "spy_options", "x"} {
			res := create.Exec(ctx, `{"name":"`+bad+`","archetype":"generic"}`)
			if res.Err == nil || !strings.Contains(res.Err.Error(), "reusable domain category") {
				t.Fatalf("name %q must refuse, got %v", bad, res.Err)
			}
		}
	})

	t.Run("unknown archetype refused", func(t *testing.T) {
		res := create.Exec(ctx, `{"name":"fine-name","archetype":"ebook"}`)
		if res.Err == nil || !strings.Contains(res.Err.Error(), "unknown archetype") {
			t.Fatalf("want archetype error, got %v", res.Err)
		}
	})
}

func TestDigestChange(t *testing.T) {
	host, vault := newTestHost(t)
	use := UseTool{Host: host, Vault: vault}
	ctx := context.Background()
	if res := use.Exec(ctx, `{"name":"stock-analysis"}`); res.Err != nil {
		t.Fatal(res.Err)
	}
	if host.RefreshDigest() {
		t.Fatal("no edits — digest must match")
	}
	// The user edits the constitution concurrently.
	agentsMD := filepath.Join(vault.Root(), "stock-analysis", "AGENTS.md")
	if err := os.WriteFile(agentsMD, []byte("# changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !host.RefreshDigest() {
		t.Fatal("constitution edit must change the digest")
	}
	var _ = errors.New // reserved
}

// The ward-scoped file plane: bounded reads/writes/lists, typed
// escapes, no-ward refusal, lint-voiced write warnings.
func TestFileTools(t *testing.T) {
	host, vault := newTestHost(t)
	ctx := context.Background()
	use := UseTool{Host: host, Vault: vault}
	files := FileTools{Host: host}
	read, write, list := ReadTool{F: files}, WriteTool{F: files}, ListTool{F: files}

	t.Run("no active ward refuses typed", func(t *testing.T) {
		res := read.Exec(ctx, `{"path":"x"}`)
		if res.Err == nil || !strings.Contains(res.Err.Error(), "no active ward") {
			t.Fatalf("want no-ward error, got %v", res.Err)
		}
	})

	if res := use.Exec(ctx, `{"name":"stock-analysis"}`); res.Err != nil {
		t.Fatal(res.Err)
	}

	t.Run("read/write/list round-trip", func(t *testing.T) {
		if res := write.Exec(ctx, `{"path":"tasks/t1.md","content":"# Task one\ndo the thing\n"}`); res.Err != nil {
			t.Fatalf("write: %v", res.Err)
		}
		if res := read.Exec(ctx, `{"path":"tasks/t1.md"}`); res.Err != nil || !strings.Contains(res.Output, "do the thing") {
			t.Fatalf("read: %q %v", res.Output, res.Err)
		}
		if res := list.Exec(ctx, `{}`); res.Err != nil || !strings.Contains(res.Output, "tasks/t1.md") {
			t.Fatalf("list: %q %v", res.Output, res.Err)
		}
	})

	t.Run("layout-conforming write is silent; breaking write warns", func(t *testing.T) {
		if res := write.Exec(ctx, `{"path":"log.md","content":"log line\n"}`); res.Err != nil || strings.Contains(res.Output, "WARNING") {
			t.Fatalf("conforming write must not warn: %q %v", res.Output, res.Err)
		}
		if res := write.Exec(ctx, `{"path":"stray.txt","content":"x"}`); res.Err != nil {
			t.Fatalf("write stands: %v", res.Err)
		} else if !strings.Contains(res.Output, "unexpected_entry") || !strings.Contains(res.Output, "stray.txt") {
			t.Fatalf("breaking write must carry the lint warning: %q", res.Output)
		}
	})

	t.Run("escapes refused typed", func(t *testing.T) {
		for _, p := range []string{"../outside.md", "a/../../escape", "/etc/passwd"} {
			if res := write.Exec(ctx, `{"path":"`+p+`","content":"x"}`); res.Err == nil {
				t.Fatalf("path %q must refuse", p)
			}
		}
	})

	t.Run("symlinked directory refused", func(t *testing.T) {
		outside := t.TempDir()
		link := filepath.Join(vault.Root(), "stock-analysis", "linked")
		if err := os.Symlink(outside, link); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if res := write.Exec(ctx, `{"path":"linked/x.md","content":"x"}`); res.Err == nil || !strings.Contains(res.Err.Error(), "symlink") {
			t.Fatalf("want symlink refusal, got %v", res.Err)
		}
	})
}

// TestOnEnterFires (add-chat-modes): every enter (ward_use,
// ward_create, and the adapter's EnsureWard restart recovery) fires
// the observer exactly once per successful enter — the session-row
// ward binding hangs off it. Failed enters never fire.
func TestOnEnterFires(t *testing.T) {
	host, vault := newTestHost(t)
	var mu sync.Mutex
	var fired []string
	host.SetOnEnter(func(ward string) {
		mu.Lock()
		defer mu.Unlock()
		fired = append(fired, ward)
	})
	ctx := context.Background()

	use := UseTool{Host: host, Vault: vault}
	if res := use.Exec(ctx, `{"name":"stock-analysis"}`); res.Err != nil {
		t.Fatalf("use: %v", res.Err)
	}
	// Reenter via the wiring path (daemon restart recovery).
	if _, err := host.Reenter(ctx, "stock-analysis"); err != nil {
		t.Fatalf("reenter: %v", err)
	}
	// A failed enter (unknown ward) fires nothing.
	if _, err := host.Reenter(ctx, "nope"); err == nil {
		t.Fatal("unknown ward reenter should fail")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(fired) != 2 || fired[0] != "stock-analysis" || fired[1] != "stock-analysis" {
		t.Fatalf("fired: %v", fired)
	}
}

// TestShellTool (task 2.1): shell runs bash pinned to the ward,
// scrubs env, caps output, times out, and refuses without a ward.
// Non-zero exits are RESULTS (model-visible), not tool errors.
func TestShellTool(t *testing.T) {
	t.Parallel()
	host, vault := newTestHost(t)
	sh := ShellTool{Host: host}
	ctx := context.Background()

	t.Run("refuses without a ward", func(t *testing.T) {
		res := sh.Exec(ctx, `{"command":"pwd"}`)
		if res.Err == nil || !strings.Contains(res.Err.Error(), "ward_use") {
			t.Fatalf("want typed refusal naming ward_use, got %v", res.Err)
		}
	})

	enter := func() {
		use := UseTool{Host: host, Vault: vault}
		if res := use.Exec(ctx, `{"name":"stock-analysis"}`); res.Err != nil {
			t.Fatalf("enter: %v", res.Err)
		}
	}
	enter()

	t.Run("cwd pinned to the ward", func(t *testing.T) {
		res := sh.Exec(ctx, `{"command":"pwd"}`)
		if res.Err != nil {
			t.Fatalf("exec: %v", res.Err)
		}
		if !strings.Contains(res.Output, host.state().Dir) {
			t.Fatalf("cwd not the ward: %s", res.Output)
		}
	})

	t.Run("writes and runs code in apps/", func(t *testing.T) {
		res := sh.Exec(ctx, `{"command":"mkdir -p apps && printf 'print(6*7)\\n' > apps/x.py && python3 apps/x.py"}`)
		if res.Err != nil || !strings.Contains(res.Output, "42") {
			t.Fatalf("apps round-trip: %v %s", res.Err, res.Output)
		}
	})

	t.Run("non-zero exit is a result", func(t *testing.T) {
		res := sh.Exec(ctx, `{"command":"exit 3"}`)
		if res.Err != nil {
			t.Fatalf("exit code must not be a tool error: %v", res.Err)
		}
		if !strings.Contains(res.Output, "[exit:") {
			t.Fatalf("exit not reported: %s", res.Output)
		}
	})

	t.Run("timeout bounds the command", func(t *testing.T) {
		res := sh.Exec(ctx, `{"command":"sleep 5","timeout_seconds":1}`)
		if !strings.Contains(res.Output, "[timeout after 1s]") {
			t.Fatalf("timeout missing: %s", res.Output)
		}
	})

	t.Run("large output is summarized head+tail and persisted in full", func(t *testing.T) {
		// 400 numbered lines: the model must see the FIRST lines (what the
		// command was) and the LAST lines (its result), never the middle,
		// and the full text must be on disk in the ward, not discarded.
		// ONE process makes the lines: the former loop forked head+tr 800
		// times, and on this box a fork is ~3ms — the subtest alone cost
		// 2.6s and pushed the suite over its 32s budget (2026-12-02). The
		// output shape is identical (line-NNN + 300 x's); nothing the
		// assertions check depends on how it was produced.
		res := sh.Exec(ctx, `{"command":"awk 'BEGIN { pad=sprintf(\"%0300d\", 0); gsub(/0/, \"x\", pad); for (i = 1; i <= 400; i++) printf \"line-%03d %s\\n\", i, pad }'"}`)
		if !strings.Contains(res.Output, "OUTPUT TRUNCATED") || !strings.Contains(res.Output, "lines omitted") {
			t.Fatalf("missing summary notice: %.300s", res.Output)
		}
		if !strings.Contains(res.Output, "line-001 ") || !strings.Contains(res.Output, "line-400 ") {
			t.Fatalf("head and tail must both survive: head=%v tail=%v", strings.Contains(res.Output, "line-001 "), strings.Contains(res.Output, "line-400 "))
		}
		if strings.Contains(res.Output, "line-200 ") {
			t.Fatal("middle of the output should have been omitted")
		}
		if len(res.Output) > shellShowBytes+4096 {
			t.Fatalf("shown output exceeds the presentation budget: %d", len(res.Output))
		}
		if !strings.Contains(res.Output, "full output saved to data/shell/") {
			t.Fatalf("persisted path not named: %.200s", res.Output[len(res.Output)-200:])
		}
		i := strings.Index(res.Output, "full output saved to ")
		rel := strings.TrimSpace(strings.TrimPrefix(res.Output[i:], "full output saved to "))
		rel = rel[:strings.Index(rel, "]")]
		raw, err := os.ReadFile(filepath.Join(host.state().Dir, rel))
		if err != nil || len(raw) < 100_000 {
			t.Fatalf("full output not persisted intact: %v (%d bytes)", err, len(raw))
		}
		if !strings.Contains(string(raw), "line-200 ") {
			t.Fatal("the omitted middle must be in the saved file")
		}
	})

	t.Run("one very long line is cut, not handed over whole", func(t *testing.T) {
		// Minified JSON / PDF text: a single 300KB line. Hermes's per-line
		// cap applies so the model gets a readable prefix plus the pointer.
		res := sh.Exec(ctx, `{"command":"head -c 300000 /dev/zero | tr '\\0' 'x'"}`)
		if !strings.Contains(res.Output, "line cut; full text in the saved output") {
			t.Fatalf("long line not cut: %d bytes shown", len(res.Output))
		}
		// The shown content is the line between the command echo and the
		// persist notice; it must be the cut line, never the 300KB original.
		firstNL := strings.Index(res.Output, "\n")
		stop := strings.Index(res.Output, "\n[output summarized")
		if firstNL < 0 || stop < firstNL {
			t.Fatalf("expected echo then persist notice: %.200q", res.Output[:200])
		}
		content := res.Output[firstNL+1 : stop]
		if len(content) > shellShowLine+64 {
			t.Fatalf("single-line content exceeds the line cap: %d", len(content))
		}
		if !strings.Contains(content, "line cut; full text in the saved output") {
			t.Fatal("cut line must carry the marker")
		}
		if !strings.Contains(res.Output, "full output saved to data/shell/") {
			t.Fatal("a cut line must still persist the full text")
		}
	})

	t.Run("small output is returned verbatim with no notice", func(t *testing.T) {
		res := sh.Exec(ctx, `{"command":"echo hello; echo world"}`)
		if strings.Contains(res.Output, "TRUNCATED") || strings.Contains(res.Output, "saved to") || !strings.Contains(res.Output, "hello\nworld") {
			t.Fatalf("small output must pass through unchanged: %q", res.Output)
		}
	})
}

// Environment mutation stays serial while the independent shell tests run in parallel.
func TestShellToolScrubsEnvironment(t *testing.T) {
	t.Setenv("SECRET_TOKEN", "leaky")
	host, vault := newTestHost(t)
	ctx := context.Background()
	if result := (UseTool{Host: host, Vault: vault}).Exec(ctx, `{"name":"stock-analysis"}`); result.Err != nil {
		t.Fatal(result.Err)
	}
	result := (ShellTool{Host: host}).Exec(ctx, `{"command":"echo ${SECRET_TOKEN:-no-secret} ${WARD_NAME:-no-ward}"}`)
	if strings.Contains(result.Output, "leaky") {
		t.Fatalf("env leaked: %s", result.Output)
	}
	if !strings.Contains(result.Output, "stock-analysis") {
		t.Fatalf("WARD_NAME missing: %s", result.Output)
	}
}

// TestShellTimeoutKillsGroup (gate fix): a command that backgrounds a
// descendant cannot outlive the timeout — the process GROUP dies.
func TestShellTimeoutKillsGroup(t *testing.T) {
	t.Parallel()
	host, vault := newTestHost(t)
	use := UseTool{Host: host, Vault: vault}
	if res := use.Exec(context.Background(), `{"name":"stock-analysis"}`); res.Err != nil {
		t.Fatalf("enter: %v", res.Err)
	}
	sh := ShellTool{Host: host}
	res := sh.Exec(context.Background(), `{"command":"sleep 30 & echo CHILD=$!; wait","timeout_seconds":1}`)
	if !strings.Contains(res.Output, "[timeout after 1s]") {
		t.Fatalf("timeout missing: %s", res.Output)
	}
	match := regexp.MustCompile(`CHILD=(\d+)`).FindStringSubmatch(res.Output)
	if match == nil {
		t.Fatalf("child PID missing: %s", res.Output)
	}
	pid, err := strconv.Atoi(match[1])
	if err != nil || pid <= 0 {
		t.Fatalf("invalid child PID: %q", match[1])
	}
	// Check the actual descendant, rather than relying on its scheduling to
	// create a later marker. A zombie is dead even if init has not reaped it.
	deadline := time.Now().Add(3 * time.Second)
	for {
		err := syscall.Kill(pid, 0)
		if errors.Is(err, syscall.ESRCH) || processIsZombie(pid) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("descendant %d survived the group kill (probe: %v)", pid, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func processIsZombie(pid int) bool {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false // platforms without procfs rely on reaping instead
	}
	end := strings.LastIndexByte(string(data), ')')
	if end < 0 {
		return false
	}
	fields := strings.Fields(string(data[end+1:]))
	return len(fields) > 0 && fields[0] == "Z"
}

// TestHostLeave (harden-mcp-and-ux): Leave clears the active ward —
// Active() is nil and the shell/file tools refuse until re-entered.
func TestHostLeave(t *testing.T) {
	host, vault := newTestHost(t)
	use := UseTool{Host: host, Vault: vault}
	if res := use.Exec(context.Background(), `{"name":"stock-analysis"}`); res.Err != nil {
		t.Fatal(res.Err)
	}
	if host.Active() == nil {
		t.Fatal("ward not active")
	}
	host.Leave()
	if host.Active() != nil {
		t.Fatal("Leave must clear the active ward")
	}
	if res := (ShellTool{Host: host}).Exec(context.Background(), `{"command":"true"}`); res.Err == nil {
		t.Fatal("shell must refuse after Leave")
	}
}

// TestDigestDiscipline (add-ward-hosting 2.3, gate fix): an EXTERNAL
// edit to ward-conf.yaml OR AGENTS.md is reported by the NEXT ward
// tool call — read, list, and write alike — and a clean call is silent.
func TestDigestDiscipline(t *testing.T) {
	host, vault := newTestHost(t)
	files := FileTools{Host: host}
	use := UseTool{Host: host, Vault: vault}
	if res := use.Exec(context.Background(), `{"name":"stock-analysis"}`); res.Err != nil {
		t.Fatal(res.Err)
	}
	wardDir := host.state().Dir
	// Clean read: no warning.
	if out := (ReadTool{F: files}).Exec(context.Background(), `{"path":"log.md"}`).Output; strings.Contains(out, "digest mismatch") {
		t.Fatalf("clean read must be silent: %s", out)
	}
	// Edit the CONF externally → the next READ warns (the old code
	// hashed the cached conf and never noticed).
	confPath := filepath.Join(wardDir, "ward-conf.yaml")
	conf, _ := os.ReadFile(confPath)
	if err := os.WriteFile(confPath, append(conf, []byte("\n# external edit\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := (ReadTool{F: files}).Exec(context.Background(), `{"path":"log.md"}`).Output; !strings.Contains(out, "digest mismatch") {
		t.Fatalf("conf edit must warn on the next read: %q", out)
	}
	// Digest refreshed: the next read is silent again.
	if out := (ReadTool{F: files}).Exec(context.Background(), `{"path":"log.md"}`).Output; strings.Contains(out, "digest mismatch") {
		t.Fatalf("warning must clear after the refresh: %q", out)
	}
	// Edit AGENTS.md externally → the next LIST warns (list checked
	// nothing before this).
	agents := filepath.Join(wardDir, "AGENTS.md")
	body, _ := os.ReadFile(agents)
	if err := os.WriteFile(agents, append(body, []byte("\nexternal note\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := (ListTool{F: files}).Exec(context.Background(), `{"path":""}`).Output; !strings.Contains(out, "digest mismatch") {
		t.Fatalf("constitution edit must warn on the next list: %q", out)
	}
	// A CONF-LESS ward (nil conf) still detects constitution edits —
	// the old digestOf returned a constant for nil conf, hiding them.
	root := filepath.Join(t.TempDir(), "wards")
	if err := wards.Bootstrap(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	bare := filepath.Join(root, "bare-ward")
	if err := os.MkdirAll(bare, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bare, "AGENTS.md"), []byte("# Bare\nrules v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	vault2, err := wards.Open(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	host2 := NewHost(vault2)
	if res := (UseTool{Host: host2, Vault: vault2}).Exec(context.Background(), `{"name":"bare-ward"}`); res.Err != nil {
		t.Fatal(res.Err)
	}
	files2 := FileTools{Host: host2}
	if err := os.WriteFile(filepath.Join(bare, "AGENTS.md"), []byte("# Bare\nrules v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := (ListTool{F: files2}).Exec(context.Background(), `{"path":""}`).Output; !strings.Contains(out, "digest mismatch") {
		t.Fatalf("conf-less ward: constitution edit must warn on the next list: %q", out)
	}
}

// TestSymlinkContainment (add-ward-hosting 2.2, gate fix): a ward
// file that is a SYMLINK — even to a file INSIDE the ward — is refused
// for read and write (the layout is a tree of real files); a symlink
// to an OUTSIDE file can never be read or overwritten through the tools.
func TestSymlinkContainment(t *testing.T) {
	host, vault := newTestHost(t)
	files := FileTools{Host: host}
	use := UseTool{Host: host, Vault: vault}
	if res := use.Exec(context.Background(), `{"name":"stock-analysis"}`); res.Err != nil {
		t.Fatal(res.Err)
	}
	wardDir := host.state().Dir
	// An outside secret + an inside link to it.
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("TOP SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(wardDir, "leak.md")
	if err := os.Symlink(outside, link); err != nil {
		t.Skip("symlinks unavailable")
	}
	if res := (ReadTool{F: files}).Exec(context.Background(), `{"path":"leak.md"}`); res.Err == nil || strings.Contains(res.Output, "TOP SECRET") {
		t.Fatalf("read through an outside symlink must be refused: %+v", res)
	}
	if res := (WriteTool{F: files}).Exec(context.Background(), `{"path":"leak.md","content":"clobbered"}`); res.Err == nil {
		t.Fatal("write through an outside symlink must be refused")
	}
	raw, _ := os.ReadFile(outside)
	if string(raw) != "TOP SECRET" {
		t.Fatal("the outside file was modified through the ward tools")
	}
	// A symlink to an INSIDE file is refused too (real files only).
	if err := os.Symlink(filepath.Join(wardDir, "log.md"), filepath.Join(wardDir, "inside.md")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if res := (ReadTool{F: files}).Exec(context.Background(), `{"path":"inside.md"}`); res.Err == nil {
		t.Fatal("inside symlinks are refused too (real files only)")
	}
}

// TestShellToolTimeoutReturnsEvenWithPipeHoldingDescendant is the regression
// for the 2026-12-01 hang: a command that backgrounds a child holding the
// output pipe and then sleeps past the bound must RETURN (with the timeout
// marker), never block. The background child prints its own PID to the
// captured output BEFORE the bound, so the test can check that it died
// with the group — by PID, never by name (a name match once caught this
// test's own shell).
func TestShellToolTimeoutReturnsEvenWithPipeHoldingDescendant(t *testing.T) {
	t.Parallel()
	host, vault := newTestHost(t)
	sh := ShellTool{Host: host}
	ctx := context.Background()
	if res := (UseTool{Host: host, Vault: vault}).Exec(ctx, `{"name":"stock-analysis"}`); res.Err != nil {
		t.Fatal(res.Err)
	}
	// The leader prints its PID, backgrounds a child that holds the pipe
	// (it inherits stdout), then sleeps past the 1s bound.
	cmd := `echo "LEADER=$$"; ( exec sleep 30 ) & sleep 30; echo done`
	done := make(chan Result, 1)
	go func() { done <- sh.Exec(ctx, fmt.Sprintf(`{"command":%q,"timeout_seconds":1}`, cmd)) }()
	select {
	case res := <-done:
		if res.Err != nil {
			t.Fatalf("a timeout is a result, not a tool error: %v", res.Err)
		}
		if !strings.Contains(res.Output, "[timeout after") {
			t.Fatalf("missing timeout marker: %q", res.Output)
		}
		m := regexp.MustCompile(`LEADER=(\d+)`).FindStringSubmatch(res.Output)
		if m == nil {
			t.Fatalf("leader did not report its pid: %q", res.Output)
		}
		pid, _ := strconv.Atoi(m[1])
		// Leader and the backgrounded child share one process group; the
		// group kill must have taken both. Reaping can lag under load.
		deadline := time.Now().Add(3 * time.Second)
		for {
			if err := syscall.Kill(pid, 0); err != nil {
				break
			}
			if time.Now().After(deadline) {
				_ = syscall.Kill(pid, syscall.SIGKILL)
				t.Fatalf("leader %d survived the group kill", pid)
			}
			time.Sleep(50 * time.Millisecond)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("shell tool did not return within 10s of a 1s timeout — the hang regressed")
	}
}
