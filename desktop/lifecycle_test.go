package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zbot/desktop/sidecar"
)

// The fake product is this test binary re-executed by the sidecar package's
// own machinery (KARTA_FAKE_DAEMON=1 is routed in sidecar's TestMain; here
// the binary is the main package's test binary, so the fake is this file's
// TestMain below — the same contract, a few lines).
func TestMain(m *testing.M) {
	if os.Getenv("KARTA_FAKE_DAEMON") == "1" {
		// With a gate dir: say "started", then serve only once the test says
		// "go" — so a test can close the shell at a KNOWN point of the launch.
		if dir := os.Getenv("KARTA_FAKE_GATE_DIR"); dir != "" {
			_ = os.WriteFile(filepath.Join(dir, "started"), []byte("1"), 0o600)
			for {
				if _, err := os.Stat(filepath.Join(dir, "go")); err == nil {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
		} else {
			time.Sleep(300 * time.Millisecond)
		}
		serveHealthz(os.Getenv("KARTA_FAKE_PORT"))
		return
	}
	os.Exit(m.Run())
}

func TestLaunchThenCloseStopsTheProduct(t *testing.T) {
	addr := freePort(t)
	var sh shell
	got, err := launchFake(t, &sh, addr)
	if err != nil {
		t.Fatal(err)
	}
	if got != addr {
		t.Fatalf("launch returned %q, want %q", got, addr)
	}
	sh.close()
	if !refused(addr) {
		t.Fatal("the product outlived close()")
	}
	sh.close() // idempotent
	if err := sh.stopError(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

// Interleaving 1 — the window closes BEFORE launch is called: the product
// that launch then starts is stopped at once (lifecycle.go's alreadyClosed
// branch). Deterministic: close first, then launch.
func TestLaunchAfterCloseStopsTheProductAtOnce(t *testing.T) {
	addr := freePort(t)
	var sh shell
	sh.close()
	_, err := launchFake(t, &sh, addr)
	if !errors.Is(err, errClosed) {
		t.Fatalf("launch after close: %v (want errClosed)", err)
	}
	assertNothingListening(t, addr)
}

// Interleaving 2 — the window closes WHILE launch waits for readiness: the
// product is stopped by close(), and launch reports "closed", not a product
// failure. Deterministic: the fake product says when it has started and
// waits for the test's go before answering, so close() lands inside
// WaitReady for certain.
func TestCloseDuringWaitReadyIsReportedAsClosed(t *testing.T) {
	addr := freePort(t)
	gate := t.TempDir()
	t.Setenv("KARTA_FAKE_GATE_DIR", gate)
	var sh shell
	done := make(chan error, 1)
	go func() {
		_, err := launchFake(t, &sh, addr)
		done <- err
	}()
	waitFor(t, filepath.Join(gate, "started"))
	sh.close()
	_ = os.WriteFile(filepath.Join(gate, "go"), []byte("1"), 0o600)
	err := <-done
	if !errors.Is(err, errClosed) {
		t.Fatalf("launch closed during WaitReady: %v (want errClosed)", err)
	}
	assertNothingListening(t, addr)
}

func TestLaunchIsOnce(t *testing.T) {
	addr := freePort(t)
	var sh shell
	if _, err := launchFake(t, &sh, addr); err != nil {
		t.Fatal(err)
	}
	if _, err := launchFake(t, &sh, freePort(t)); err == nil || !strings.Contains(err.Error(), "already launched") {
		t.Fatalf("second launch: %v", err)
	}
	sh.close()
	assertNothingListening(t, addr)
}

func TestLaunchFailureIsReportedAndNothingIsHeld(t *testing.T) {
	var sh shell
	_, err := sh.launch(context.Background(), sidecar.Spec{Bin: "/nonexistent/agent-jk", Home: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "task build:desktop") {
		t.Fatalf("launch: %v", err)
	}
	sh.close() // nothing to stop; must not panic
}

// launchFake runs the fake product through the shell; it answers /healthz
// on addr after ~300 ms.
func launchFake(t *testing.T, sh *shell, addr string) (string, error) {
	t.Helper()
	t.Setenv("KARTA_FAKE_DAEMON", "1")
	t.Setenv("KARTA_FAKE_PORT", strings.TrimPrefix(addr, "127.0.0.1:"))
	return sh.launch(context.Background(), sidecar.Spec{Bin: os.Args[0], Home: t.TempDir(), Address: addr, Timeout: 10 * time.Second})
}

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

// waitFor polls for a file the fake product writes (a deterministic
// handshake instead of a sleep).
func waitFor(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the fake product never wrote %s", path)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// assertNothingListening holds until nothing accepts on addr (a product
// that was listening there is gone), failing after a grace period.
func assertNothingListening(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !refused(addr) {
		if time.Now().After(deadline) {
			t.Fatalf("something still listens on %s", addr)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// refused reports that nothing accepts connections on addr (a product that
// was listening there is gone).
func refused(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 300*time.Millisecond)
	if err != nil {
		return true
	}
	c.Close()
	return false
}

func serveHealthz(port string) {
	l, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		os.Exit(1)
	}
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func(c net.Conn) {
			defer c.Close()
			buf := make([]byte, 4096)
			_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
			_, _ = c.Read(buf)
			_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok"))
		}(c)
	}
}
