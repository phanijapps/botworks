package wardtest

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"zbot/zh/domain"
)

type wardUseTool struct{ h *host }

func (wardUseTool) Def() domain.Def {
	return domain.Def{Name: "ward_use", Description: "Enter a ward by name.", ParamsJSON: `{"type":"object","properties":{"name":{"type":"string"}},"required":["name"]}`}
}

func (t wardUseTool) Exec(ctx context.Context, args string) domain.Result {
	var in struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(args), &in); err != nil || in.Name == "" {
		return domain.Result{Err: fmt.Errorf("ward_use: name required")}
	}
	if _, err := t.h.Reenter(ctx, in.Name); err != nil {
		return domain.Result{Err: err}
	}
	return domain.Result{Output: t.h.activeLine()}
}

// wardFileTool is the reference file plane: "write" materialises the
// file under the active ward (so the engine's handoff check — Exists —
// sees what the child actually produced); "read" returns it.
type wardFileTool struct {
	h    *host
	verb string
}

func (t wardFileTool) Def() domain.Def {
	return domain.Def{Name: t.verb, Description: "ward file " + t.verb, ParamsJSON: `{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string"}},"required":["path"]}`}
}

func (t wardFileTool) Exec(_ context.Context, args string) domain.Result {
	var in struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal([]byte(args), &in); err != nil || in.Path == "" {
		return domain.Result{Err: fmt.Errorf("%s: path required", t.verb)}
	}
	t.h.mu.Lock()
	v := t.h.view
	t.h.mu.Unlock()
	if v == nil {
		return domain.Result{Err: fmt.Errorf("%s: no active ward", t.verb)}
	}
	abs, err := resolveWardPath(v.Dir, in.Path)
	if err != nil {
		return domain.Result{Err: err}
	}
	if t.verb == "read" {
		b, err := os.ReadFile(abs)
		if err != nil {
			return domain.Result{Err: err}
		}
		return domain.Result{Output: string(b), WardRead: true}
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return domain.Result{Err: err}
	}
	if err := os.WriteFile(abs, []byte(in.Content), 0o644); err != nil {
		return domain.Result{Err: err}
	}
	// WardWrite is the canonical path the engine records as an OBSERVED
	// write — the handoff's "✓ write observed; on disk" receipt.
	return domain.Result{Output: "wrote " + in.Path, WardWrite: filepath.ToSlash(filepath.Clean(strings.TrimSpace(in.Path)))}
}

// resolveWardPath keeps a ward-relative path inside the ward directory
// (the same containment the product enforces).
func resolveWardPath(dir, rel string) (string, error) {
	rel = strings.TrimSpace(rel) // the product trims; " outputs/./x.md " is outputs/x.md
	abs := filepath.Join(dir, filepath.Clean("/"+rel))
	if !strings.HasPrefix(abs, dir+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes ward: %q", rel)
	}
	return abs, nil
}

// wardShellTool runs a command INSIDE the active ward, like the product:
// bash -c with the ward as cwd, a bounded timeout, and Failed set when the
// command exits non-zero (the engine's evidence policy reads that).
type wardShellTool struct{ h *host }

func (wardShellTool) Def() domain.Def {
	return domain.Def{Name: "shell", Description: "Run a bash command inside the active ward.", ParamsJSON: `{"type":"object","properties":{"command":{"type":"string"},"timeout":{"type":"integer"}},"required":["command"]}`}
}

func (t wardShellTool) Exec(ctx context.Context, args string) domain.Result {
	var in struct {
		Command string `json:"command"`
		Timeout int    `json:"timeout"`
	}
	if err := json.Unmarshal([]byte(args), &in); err != nil || strings.TrimSpace(in.Command) == "" {
		return domain.Result{Err: fmt.Errorf("shell: command must not be empty")}
	}
	t.h.mu.Lock()
	v := t.h.view
	t.h.mu.Unlock()
	if v == nil {
		return domain.Result{Err: fmt.Errorf("shell: no active ward — run `karta ward use NAME` first")}
	}
	timeout := 120 * time.Second
	if in.Timeout > 0 {
		timeout = time.Duration(min(in.Timeout, 300)) * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "bash", "-c", in.Command)
	cmd.Dir = v.Dir
	out, err := cmd.CombinedOutput()
	var b strings.Builder
	b.Write(out)
	if err != nil {
		fmt.Fprintf(&b, "\n[exit: %s]", err)
	}
	return domain.Result{Output: b.String(), Failed: err != nil || runCtx.Err() != nil}
}

type wardCreateTool struct{ h *host }

func (wardCreateTool) Def() domain.Def {
	return domain.Def{Name: "ward_create", Description: "Create and enter a ward.", ParamsJSON: `{"type":"object","properties":{"name":{"type":"string"},"archetype":{"type":"string"}},"required":["name"]}`}
}

func (t wardCreateTool) Exec(ctx context.Context, args string) domain.Result {
	var in struct {
		Name      string `json:"name"`
		Archetype string `json:"archetype"`
	}
	if err := json.Unmarshal([]byte(args), &in); err != nil || in.Name == "" {
		return domain.Result{Err: fmt.Errorf("ward_create: name required")}
	}
	if _, err := t.h.Create(ctx, in.Name, in.Archetype); err != nil {
		return domain.Result{Err: err}
	}
	return domain.Result{Output: t.h.activeLine()}
}

// activeLine is the model-facing one-liner for the ward just entered.
func (h *host) activeLine() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.view == nil {
		return ""
	}
	return "ACTIVE WARD: " + h.view.Name + " (digest " + h.view.Digest + ")"
}
