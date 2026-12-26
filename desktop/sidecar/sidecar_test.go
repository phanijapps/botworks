package sidecar

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// The fake product is this test binary re-executed: TestMain routes on
// KARTA_FAKE_DAEMON before any test flag is parsed (the sidecar hands the
// child `-home <dir>`, which the testing flag set would reject).
func TestMain(m *testing.M) {
	if os.Getenv("KARTA_FAKE_DAEMON") == "1" {
		fakeProduct()
		return
	}
	os.Exit(m.Run())
}

func fakeProduct() {
	if os.Getenv("KARTA_DESKTOP_PARENT_PIPE") == "1" {
		go func() { _, _ = io.Copy(io.Discard, os.Stdin); os.Exit(0) }()
	}
	mode := os.Getenv("KARTA_FAKE_MODE")
	if rec := os.Getenv("KARTA_FAKE_RECORD"); rec != "" {
		_ = os.WriteFile(rec, []byte(strings.Join(os.Args[1:], " ")+"\n"), 0o600)
	}
	switch mode {
	case "exit":
		fmt.Fprintln(os.Stderr, "fake product: boom")
		os.Exit(3)
	case "never":
		fmt.Println("fake product: pretending to boot")
		time.Sleep(10 * time.Minute)
		os.Exit(0)
	case "never-says-8787":
		fmt.Println("zbotd dev listening on 127.0.0.1:8787 (home /tmp/x)")
		time.Sleep(10 * time.Minute)
		os.Exit(0)
	case "never-says-colon-port":
		fmt.Println("zbotd dev listening on :8787 (home /tmp/x)")
		time.Sleep(10 * time.Minute)
		os.Exit(0)
	case "never-says-ipv6":
		fmt.Println("zbotd dev listening on [::1]:8787 (home /tmp/x)")
		time.Sleep(10 * time.Minute)
		os.Exit(0)
	default: // ready after a moment, on the port the test chose
		time.Sleep(300 * time.Millisecond)
		mux := http.NewServeMux()
		mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
		_ = http.ListenAndServe("127.0.0.1:"+os.Getenv("KARTA_FAKE_PORT"), mux)
		os.Exit(0)
	}
}

// FreePort returns a loopback port nobody is listening on — for tests and
// fixtures that need to tell the product where to listen.
func FreePort() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer l.Close()
	_, port, err := net.SplitHostPort(l.Addr().String())
	return "127.0.0.1:" + port, err
}

func fakeSpec(t *testing.T, mode string) (Spec, string) {
	t.Helper()
	addr, err := FreePort()
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(addr)
	t.Setenv("KARTA_FAKE_DAEMON", "1")
	t.Setenv("KARTA_FAKE_MODE", mode)
	t.Setenv("KARTA_FAKE_PORT", port)
	return Spec{Bin: os.Args[0], Home: t.TempDir(), Address: addr}, port
}

func TestStartWaitReadyStop(t *testing.T) {
	spec, port := fakeSpec(t, "ready")
	sc, err := Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sc.Stop() })
	got, err := sc.WaitReady(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got != spec.Address || !strings.HasSuffix(got, ":"+port) {
		t.Fatalf("WaitReady returned %q, want %q", got, spec.Address)
	}
	if err := sc.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	// Stop returns only once the child is reaped; a refused dial proves the product is gone.
	if c, err := net.DialTimeout("tcp", spec.Address, 300*time.Millisecond); err == nil {
		c.Close()
		t.Fatal("the product is still listening after Stop")
	}
}

func TestNeverReadyTimesOutAndStops(t *testing.T) {
	spec, _ := fakeSpec(t, "never")
	spec.Timeout = 1200 * time.Millisecond
	started := time.Now()
	sc, err := Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	_, err = sc.WaitReady(context.Background())
	if err == nil {
		t.Fatal("WaitReady succeeded against a product that never listens")
	}
	for _, want := range []string{"did not answer /healthz", spec.Address, "1.2s", "pretending to boot"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%s", want, err)
		}
	}
	if time.Since(started) > 5*time.Second {
		t.Errorf("WaitReady took %s; the deadline was 1.2s", time.Since(started))
	}
	// WaitReady's error path stops the product; a refused dial proves it is gone.
	if c, err := net.DialTimeout("tcp", spec.Address, 300*time.Millisecond); err == nil {
		c.Close()
		t.Fatal("the product outlived the readiness timeout")
	}
	if err := sc.Stop(); err != nil {
		t.Errorf("Stop after the timeout: %v", err)
	}
}

func TestProductExitsEarly(t *testing.T) {
	spec, _ := fakeSpec(t, "exit")
	sc, err := Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	_, err = sc.WaitReady(context.Background())
	if err == nil {
		t.Fatal("WaitReady succeeded against a product that exited")
	}
	for _, want := range []string{"exited before it was ready", "exit status 3", "boom"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%s", want, err)
		}
	}
	if err := sc.Stop(); err != nil {
		t.Errorf("Stop on an exited product: %v", err)
	}
}

func TestStopIsIdempotent(t *testing.T) {
	spec, _ := fakeSpec(t, "ready")
	sc, err := Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sc.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := sc.Stop(); err != nil {
			t.Fatalf("Stop #%d: %v", i+1, err)
		}
	}
}

func TestProductGetsTheHome(t *testing.T) {
	spec, _ := fakeSpec(t, "ready")
	rec := filepath.Join(t.TempDir(), "args")
	t.Setenv("KARTA_FAKE_RECORD", rec)
	sc, err := Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sc.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = sc.Stop()
	got, err := os.ReadFile(rec)
	if err != nil {
		t.Fatal(err)
	}
	if want := "-home " + spec.Home; strings.TrimSpace(string(got)) != want {
		t.Fatalf("the product got %q, want %q", got, want)
	}
}

func TestOutputIsCopiedToTheOperatorWriter(t *testing.T) {
	spec, _ := fakeSpec(t, "exit")
	var out safeBuilder // written from two copying goroutines (stdout, stderr): must be concurrency-safe
	spec.Output = &out
	sc, err := Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = sc.WaitReady(context.Background())
	if !strings.Contains(out.String(), "fake product: boom") {
		t.Errorf("the operator's writer got %q", out.String())
	}
}

func TestResolve(t *testing.T) {
	dir := t.TempDir()
	exe := "karta"
	product := "agent-jk"
	if runtime.GOOS == "windows" {
		exe += ".exe"
		product += ".exe"
	}
	shell := filepath.Join(dir, exe)
	if got := Resolve("", shell); got != filepath.Join(dir, product) {
		t.Errorf("beside the executable: %q", got)
	}
	explicit := filepath.Join(t.TempDir(), product)
	if got := Resolve(explicit, shell); got != explicit {
		t.Errorf("explicit: %q", got)
	}
}

func TestStartRefusesAMissingOrUnexecutableBinary(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "agent-jk")
	_, err := Start(Spec{Bin: missing, Home: dir})
	if err == nil || !strings.Contains(err.Error(), missing) || !strings.Contains(err.Error(), "task build:desktop") {
		t.Fatalf("missing binary: %v", err)
	}
	notExec := filepath.Join(dir, "plain")
	if err := os.WriteFile(notExec, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = Start(Spec{Bin: notExec, Home: dir})
	if err == nil || !strings.Contains(err.Error(), "not an executable") {
		t.Fatalf("unexecutable: %v", err)
	}
	_, err = Start(Spec{Bin: os.Args[0], Home: ""})
	if err == nil || !strings.Contains(err.Error(), "no home") {
		t.Fatalf("no home: %v", err)
	}
	_, err = Start(Spec{Bin: "definitely-not-a-binary-on-path", Home: dir})
	if err == nil || !strings.Contains(err.Error(), "PATH") {
		t.Fatalf("bare name not on PATH: %v", err)
	}
}

func TestAddressMismatchIsNamedForEveryServerAddressForm(t *testing.T) {
	for mode, listening := range map[string]string{"never-says-colon-port": ":8787", "never-says-ipv6": "[::1]:8787"} {
		spec, _ := fakeSpec(t, mode)
		spec.Timeout = 600 * time.Millisecond
		sc, err := Start(spec)
		if err != nil {
			t.Fatal(err)
		}
		_, err = sc.WaitReady(context.Background())
		if err == nil || !strings.Contains(err.Error(), "the product is listening on "+listening+", not "+spec.Address) {
			t.Errorf("%s: error lacks the hint for %q: %v", mode, listening, err)
		}
		_ = sc.Stop()
	}
}

func TestAddressMismatchIsNamed(t *testing.T) {
	spec, _ := fakeSpec(t, "never")
	spec.Timeout = 600 * time.Millisecond
	// The fake product says where it listens, like the real one does.
	t.Setenv("KARTA_FAKE_MODE", "never-says-8787")
	sc, err := Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	_, err = sc.WaitReady(context.Background())
	if err == nil {
		t.Fatal("WaitReady succeeded against a product that never listens")
	}
	for _, want := range []string{"the product is listening on 127.0.0.1:8787, not " + spec.Address, "pass -address 127.0.0.1:8787", spec.Home + "/config.yaml"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%s", want, err)
		}
	}
	_ = sc.Stop()
}

// safeBuilder is a mutex-guarded strings.Builder — Spec.Output's contract.
type safeBuilder struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *safeBuilder) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuilder) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
