//go:build unix

package wardtools

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"zbot/zh/domain"
)

// The pipe is an explicit child readiness signal after an output fragment.
// Measure cancellation from the signal, excluding process startup.
func shellCancellation(t testing.TB) int64 {
	t.Helper()
	dir := t.TempDir()
	host := NewHost(nil)
	host.SetRunDir(func(string) string { return dir })
	ctx, cancel := context.WithTimeout(domain.WithRunScope(t.Context(), domain.RunScope{SessionID: "fixture"}), 5*time.Second)
	defer cancel()
	pipe := filepath.Join(dir, "ready")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(pipe, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.SetReadDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatal(err)
	}
	done := make(chan Result, 1)
	go func() {
		done <- (ShellTool{Host: host}).Exec(ctx, `{"command":"(printf captured; echo $BASHPID > ready; exec sleep 30) & wait"}`)
	}()
	ready, err := bufio.NewReader(f).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(ready))
	if err != nil || pid <= 0 {
		t.Fatal("invalid child identity")
	}
	start := time.Now()
	cancel()
	result := <-done
	elapsed := time.Since(start)
	if !result.Failed || !strings.Contains(result.Output, "\ncaptured\n") || result.Err != nil {
		t.Fatal(result)
	}
	deadline := time.Now().Add(3 * time.Second)
	for !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) && !processIsZombie(pid) {
		if time.Now().After(deadline) {
			t.Fatal("child survived cancellation")
		}
		time.Sleep(time.Millisecond)
	}
	return elapsed.Microseconds()
}

func TestShellInterruptedCapture(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	shellCancellation(t)
}

func BenchmarkShellCancel(b *testing.B) {
	b.Setenv("HOME", b.TempDir())
	var samples []int64
	for i := -1; i < b.N; i++ {
		us := shellCancellation(b)
		if i >= 0 {
			samples = append(samples, us)
		}
	}
	slices.Sort(samples)
	b.ReportMetric(float64(samples[(len(samples)-1)/2]), "cancel_p50_us")
	b.ReportMetric(float64(samples[(len(samples)*95-1)/100]), "cancel_p95_us")
}

func TestShellLocalIsolation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("BOTWORKS_TEST_SECRET", "must-not-appear")
	dir := t.TempDir()
	host := NewHost(nil)
	host.SetRunDir(func(id string) string { return filepath.Join(dir, id) })
	shell := ShellTool{Host: host}
	for _, id := range []string{"alpha", "beta"} {
		ctx := domain.WithRunScope(t.Context(), domain.RunScope{SessionID: id})
		ctx = domain.WithRunBridge(ctx, domain.RunBridge{Socket: filepath.Join(dir, id, "socket"), StepID: id})
		for _, cmd := range []string{"printf '%s\\n' \"$PWD\" \"$KARTA_STEP\" \"${BOTWORKS_TEST_SECRET:-unset}\"", "printf ok; exit 3", "missing_executable_fixture_923"} {
			res := shell.Exec(ctx, fmt.Sprintf(`{"command":%q}`, cmd))
			if res.Err != nil || strings.Contains(res.Output, "must-not-appear") {
				t.Fatal(res)
			}
			if strings.HasPrefix(cmd, "printf '%s") {
				if res.Failed || !strings.Contains(res.Output, filepath.Join(dir, id)+"\n"+id+"\nunset") {
					t.Fatal(res)
				}
			} else if !res.Failed || !strings.Contains(res.Output, "[exit:") {
				t.Fatal(res)
			}
		}
	}
}
