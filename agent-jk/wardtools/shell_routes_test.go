package wardtools

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"zbot/engine/einohand/lib/shellroute"
	"zbot/zh/domain"
)

// The same test runs against installed PowerShell 7 on Unix and the
// discovered native interpreter on Windows. The real bridge client crosses
// the socket with JSON quotes and stdin intact.
func TestPowerShellRouteAndBridge(t *testing.T) {
	route, ok := shellroute.Find(shellroute.PowerShell)
	if !ok && runtime.GOOS != "windows" {
		name, err := exec.LookPath("pwsh")
		if err != nil {
			t.Skip("PowerShell is not installed")
		}
		route = shellroute.Route{Name: shellroute.PowerShell, Executable: name}
	} else if !ok {
		t.Fatal("native PowerShell discovery failed")
	}
	if override := os.Getenv("BOTWORKS_TEST_POWERSHELL"); override != "" {
		route.Executable = override
	}
	dir := filepath.Join(t.TempDir(), "workspace with spaces Ω")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	bridgeDir, err := os.MkdirTemp("", "bk-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(bridgeDir) })
	sock := filepath.Join(bridgeDir, "karta.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if err := os.Chmod(sock, 0o600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(bridgeDir, "karta-bridge")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-o", bin, "../cmd/karta")
	build.Env = append(os.Environ(), "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build bridge: %v %s", err, out)
	}
	type request struct {
		Argv   []string
		Cwd    string
		StepID string `json:"step_id"`
	}
	calls := make(chan request, 2)
	go func() {
		for i := 0; i < 2; i++ {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			var call request
			if err := json.NewDecoder(conn).Decode(&call); err == nil {
				calls <- call
				_ = json.NewEncoder(conn).Encode(map[string]any{"stdout": "accepted\n", "code": 0})
			}
			_ = conn.Close()
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	script := `Write-Output (Get-Location).Path
karta memory remember --json '{"text":"a \"quote\" Ω"}'
'{"query":"from stdin"}' | karta memory recall --json -
[Console]::Error.WriteLine("stderr Ω")
exit 7`
	cmd, cleanup, err := shellCommand(ctx, route, script, dir, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "KARTA_BIN="+bin, "KARTA_SOCKET="+sock, "KARTA_STEP=probe", "KARTA_MODE=")
	output, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 7 || !strings.Contains(string(output), "stderr Ω") || !strings.Contains(string(output), "workspace with spaces Ω") {
		t.Fatalf("PowerShell route: %v %s", err, output)
	}
	for _, expected := range []string{`{"text":"a \"quote\" Ω"}`, `{"query":"from stdin"}`} {
		select {
		case call := <-calls:
			if len(call.Argv) != 4 || call.Argv[3] != expected || call.StepID != "probe" || !sameDirectory(t, call.Cwd, dir) {
				t.Fatalf("literal argv or step lost: %#v", call)
			}
		default:
			t.Fatal("missing bridge request")
		}
	}
}

// Exercise the actual ward capability, including timeout and workspace selection.
func TestDetectedPowerShellExecutor(t *testing.T) {
	if _, ok := shellroute.Find(shellroute.PowerShell); !ok {
		if runtime.GOOS == "windows" {
			t.Fatal("native PowerShell discovery failed")
		}
		t.Skip("native PowerShell route unavailable")
	}
	dir := filepath.Join(t.TempDir(), "workspace with spaces")
	host := &Host{runDir: func(string) string { return dir }}
	ctx := domain.WithRunScope(t.Context(), domain.RunScope{SessionID: "powershell-test"})
	ctx = domain.WithShellRuntime(ctx, shellroute.PowerShell)
	sh := ShellTool{Host: host}
	res := sh.Exec(ctx, `{"command":"Write-Output (Get-Location).Path; Write-Output 'native route'"}`)
	lines := strings.Split(res.Output, "\n")
	if res.Err != nil || len(lines) < 3 || !sameDirectory(t, strings.TrimSpace(lines[1]), dir) || strings.TrimSpace(lines[2]) != "native route" {
		t.Fatalf("native route: %+v", res)
	}
	res = sh.Exec(ctx, `{"command":"Start-Sleep -Seconds 30","timeout_seconds":1}`)
	if res.Err != nil || !strings.Contains(res.Output, "[timeout after 1s]") {
		t.Fatalf("native timeout: %+v", res)
	}
}

func sameDirectory(t *testing.T, got, expected string) bool {
	t.Helper()
	a, err := os.Stat(got)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.Stat(expected)
	if err != nil {
		t.Fatal(err)
	}
	return os.SameFile(a, b)
}
