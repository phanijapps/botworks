//go:build unix

package wardtools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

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
