//go:build !windows

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	c "zbot/daemon/apiclient"
	"zbot/daemon/apiconformance"
)

// The lifecycle tests (cli-lifecycle D-M6, opt-in): the REAL daemon
// through the REAL command. The harness isolates the operator: a temp
// ZBOT_HOME with a config pinning a free port and a temp vault, a fake
// HOME seeded from ~/.lbdb, ZBOT_HOME/ZBOT_ADDRESS cleared; the daemon
// binary is the fixture's cgo build with the repo's third_party/ linked
// next to it — which is also how D-M5's exe-dir lookup gets exercised
// from this package's working directory.

type lifecycleEnv struct {
	root    string
	home    string
	fake    string
	bin     string
	address string
}

func newLifecycleEnv(t *testing.T, fresh bool) *lifecycleEnv {
	t.Helper()
	requireOptIn(t)
	t.Setenv("ZBOT_HOME", "")
	t.Setenv("ZBOT_ADDRESS", "")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	bin, err := apiconformance.BuildDaemon(ctx, t)
	if err != nil {
		t.Fatal(err)
	}
	// The vendored LadybugDB tree (third_party/ladybug-ext — gitignored,
	// vendored by task setup:alaya) beside the binary: how the exe-dir lookup gets exercised.
	vendored, err := apiconformance.VendoredExtensionsDir()
	if err != nil {
		t.Fatal(err)
	}
	backend := filepath.Dir(vendored)
	t.Setenv("GOWORK", "off") // the extension lookup is `go list -m` from the cwd — never the workspace's
	link := filepath.Join(filepath.Dir(bin), "third_party")
	if _, err := os.Lstat(link); err != nil {
		if err := os.Symlink(backend, link); err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	e := &lifecycleEnv{root: root, home: filepath.Join(root, "zbot"), fake: filepath.Join(root, "home"), bin: bin}
	for _, d := range []string{e.home, e.fake, filepath.Join(root, "vault")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	apiconformance.SeedFakeHome(ctx, t, e.fake)
	t.Setenv("HOME", e.fake) // the child inherits it for ~/.lbdb only; the tokenizer cache dir is pinned under the home by GO_TOKENIZER
	if fresh {
		e.address = defaultAddress
		return e
	}
	port := freePort(t)
	e.address = fmt.Sprintf("http://127.0.0.1:%d", port)
	cfg := fmt.Sprintf("engine: eino\nserver:\n  address: 127.0.0.1:%d\nwards:\n  vault_root: %s\n", port, filepath.Join(root, "vault"))
	if err := os.WriteFile(filepath.Join(e.home, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return e
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

var pidRe = regexp.MustCompile(`zbotd (\d+) at (http://\S+)`)

// anyPidRe matches the pid in EVERY shape the command prints it — the
// success line AND the timeout/interrupted reports — so a cleanup can be
// registered even when the start failed (G2 P1-1: a timed-out detached
// start leaves the daemon running by design; the test must still reap it).
var anyPidRe = regexp.MustCompile(`zbotd (\d+) `)

// syncBuffer is a writer the command goroutine and the test both touch.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// reap registers the group kill for any pid the command printed, so a
// failed start can never leak the daemon it started.
func reap(t *testing.T, printed string) {
	t.Helper()
	m := anyPidRe.FindStringSubmatch(printed)
	if m == nil {
		return
	}
	pid, _ := strconv.Atoi(m[1])
	t.Cleanup(func() {
		if err := killGroup(pid); err != nil && !errors.Is(err, syscall.ESRCH) {
			t.Logf("cleanup: kill %d: %v", pid, err)
		}
		if p, err := os.FindProcess(pid); err == nil {
			_, _ = p.Wait()
		}
	})
}

// runDetached executes `daemon start` (detached) to completion.
func runDetached(t *testing.T, e *lifecycleEnv) (string, string, error) {
	root := NewRootCmd()
	out, errb := &syncBuffer{}, &syncBuffer{}
	root.SetOut(out)
	root.SetErr(errb)
	root.SetArgs([]string{"--address", e.address, "daemon", "start", "--home", e.home, "--daemon", e.bin})
	err := root.Execute()
	reap(t, out.String()+"\n"+errb.String()+"\n"+fmt.Sprint(err))
	return out.String(), errb.String(), err
}

// runForeground executes `daemon start --foreground` in a goroutine; the
// returned cancel is the Ctrl-C, the buffers fill as the command runs.
func runForeground(t *testing.T, e *lifecycleEnv) (out, errb *syncBuffer, cancel context.CancelFunc) {
	root := NewRootCmd()
	out, errb = &syncBuffer{}, &syncBuffer{}
	root.SetOut(out)
	root.SetErr(errb)
	root.SetArgs([]string{"--address", e.address, "daemon", "start", "--foreground", "--home", e.home, "--daemon", e.bin})
	ctx, cancel := context.WithCancel(context.Background())
	root.SetContext(ctx)
	go func() { _ = root.ExecuteContext(ctx) }()
	for i := 0; i < 300; i++ {
		if pidRe.MatchString(out.String()) || strings.Contains(errb.String(), "exited") {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	reap(t, out.String()+"\n"+errb.String())
	return out, errb, cancel
}

func (e *lifecycleEnv) api(t *testing.T) API {
	t.Helper()
	a, err := newGenAPI(e.address)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func waitHealthy(t *testing.T, e *lifecycleEnv) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if _, err := e.api(t).Health(context.Background()); err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("the daemon never answered")
}

// pidFrom asserts the success line and returns the pid (the cleanup was
// already registered by runDetached/runForeground through reap).
func pidFrom(t *testing.T, out string) int {
	t.Helper()
	m := pidRe.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no `zbotd <pid> at <address>` in %q", out)
	}
	pid, _ := strconv.Atoi(m[1])
	return pid
}

// gone reports the pid no longer exists (ESRCH) — a reaped child, not a zombie.
func gone(pid int) bool { return syscall.Kill(pid, 0) == syscall.ESRCH }

func waitGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && !gone(pid) {
		time.Sleep(100 * time.Millisecond)
	}
	if !gone(pid) {
		t.Fatalf("pid %d still exists 20 s after SIGTERM", pid)
	}
}

func TestLifecycleForegroundGracefulStop(t *testing.T) {
	e := newLifecycleEnv(t, false)
	out, errb, cancel := runForeground(t, e)
	pid := pidFrom(t, out.String())
	waitHealthy(t, e)
	cancel() // Ctrl-C
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(errb.String(), "zbotd stopped") {
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(errb.String(), "zbotd stopped (status 0)") {
		t.Fatalf("the foreground stop must reap status 0 (graceful SIGTERM): %q", errb.String())
	}
	waitGone(t, pid)
}

func TestLifecycleDetachedThenStatusAndHomeReachesEveryFile(t *testing.T) {
	e := newLifecycleEnv(t, false)
	out, errb, err := runDetached(t, e)
	if err != nil {
		t.Fatalf("detached start: %v (out %q err %q)", err, out, errb)
	}
	pid := pidFrom(t, out)
	waitHealthy(t, e)
	// status
	root := NewRootCmd()
	var sout bytes.Buffer
	root.SetOut(&sout)
	root.SetErr(&sout)
	root.SetArgs([]string{"--address", e.address, "daemon", "status"})
	if err := root.Execute(); err != nil || !strings.Contains(sout.String(), "ok") {
		t.Fatalf("status: %q %v", sout.String(), err)
	}
	// the log lives under the home
	if st, err := os.Stat(filepath.Join(e.home, logName)); err != nil || st.Size() == 0 {
		t.Fatalf("no daemon log under the home: %v", err)
	}
	// --home reaches EVERY file: the prefs document + counter under the given
	// home, nothing under the env-less target (the fake HOME's ~/.zbot).
	a := e.api(t)
	ctx := context.Background()
	g, err := a.GetUiPreferences(ctx)
	if err != nil || g.Epoch == nil {
		t.Fatalf("prefs get: %v", err)
	}
	var body c.PutUiPreferencesJSONRequestBody
	body.Epoch, body.Seq = *g.Epoch, 1
	if _, err := a.(*genAPI).typed.PutUiPreferencesWithResponse(ctx, body); err != nil {
		t.Fatal(err)
	}
	doc, epoch := apiconformance.UiPrefsFiles(e.home)
	for _, p := range []string{doc, epoch} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("missing under the given home: %s (%v)", p, err)
		}
	}
	if _, err := os.Stat(filepath.Join(e.fake, ".zbot")); !os.IsNotExist(err) {
		t.Errorf("the env-less home target %s exists — ZBOT_HOME did not reach every file (stat err = %v)", filepath.Join(e.fake, ".zbot"), err)
	}
	// `zbot daemon stop` through the contract: 202, then health stops answering;
	// the process is gone within the grace.
	sroot := NewRootCmd()
	var sout2, serr2 bytes.Buffer
	sroot.SetOut(&sout2)
	sroot.SetErr(&serr2)
	sroot.SetArgs([]string{"--address", e.address, "daemon", "stop", "--timeout", "10s"})
	if err := sroot.Execute(); err != nil || !strings.Contains(sout2.String(), "no longer answering") {
		t.Fatalf("daemon stop: %v (out %q err %q)", err, sout2.String(), serr2.String())
	}
	waitGone(t, pid)
}

// D-N1: the daemon's --home flag ALONE reaches every file — no ZBOT_HOME
// in the child's environment (the CLI keeps passing it as belt-and-braces;
// this test launches the binary directly to prove the daemon itself).
func TestLifecycleHomeAloneReachesEveryFile(t *testing.T) {
	e := newLifecycleEnv(t, false)
	// launch directly: --home, no ZBOT_HOME; HOME=fake for ~/.lbdb.
	cmd := exec.Command(e.bin, "--home", e.home)
	cmd.Env = []string{"HOME=" + e.fake, "PATH=" + os.Getenv("PATH"), "GO_TOKENIZER=" + filepath.Join(e.home, "data", "cache", "tokenizer")}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	waitHealthy(t, e)
	a := e.api(t)
	ctx := context.Background()
	g, err := a.GetUiPreferences(ctx)
	if err != nil || g.Epoch == nil {
		t.Fatalf("prefs get: %v", err)
	}
	var body c.PutUiPreferencesJSONRequestBody
	body.Epoch, body.Seq = *g.Epoch, 1
	if _, err := a.(*genAPI).typed.PutUiPreferencesWithResponse(ctx, body); err != nil {
		t.Fatal(err)
	}
	doc, epoch := apiconformance.UiPrefsFiles(e.home)
	for _, p := range []string{doc, epoch} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("--home alone: missing under the home: %s (%v)", p, err)
		}
	}
	if _, err := os.Stat(filepath.Join(e.fake, ".zbot")); !os.IsNotExist(err) {
		t.Errorf("--home alone: the env-less target %s exists (stat err = %v)", filepath.Join(e.fake, ".zbot"), err)
	}
	_ = pid
}

// D-N2: alaya.extension_dir lets a binary installed AWAY from the
// checkout start from any cwd. Proven with a negative: the same binary
// and cwd fail without the key.
func TestLifecycleExtensionDirConfigured(t *testing.T) {
	e := newLifecycleEnv(t, false)
	extSrc, err := apiconformance.VendoredExtensionsDir()
	if err != nil {
		t.Fatal(err)
	}
	// the binary copied to a dir with no third_party beside it
	binDir := filepath.Join(e.root, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(binDir, "zbotd")
	data, err := os.ReadFile(e.bin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, data, 0o755); err != nil {
		t.Fatal(err)
	}
	// the extensions copied to a dir the walks never reach
	ext := filepath.Join(e.root, "ext")
	if err := os.MkdirAll(ext, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(ext, os.DirFS(extSrc)); err != nil {
		t.Fatal(err)
	}
	e.bin = bin
	t.Chdir(e.root) // the cwd walk finds no third_party from here (nor up the tree)
	// negative: without the key the daemon exits at once
	_, negErr, negErr2 := runDetached(t, e)
	if negErr2 == nil || !strings.Contains(negErr2.Error()+negErr, "exited") || !strings.Contains(negErr2.Error()+negErr, "vendored extension") {
		t.Fatalf("without extension_dir the relocated binary must fail for the missing extension: %v (err %q)", negErr2, negErr)
	}
	// with the key: healthy
	cfg := fmt.Sprintf("engine: eino\nserver:\n  address: %s\nwards:\n  vault_root: %s\nalaya:\n    extension_dir: %s\n", strings.TrimPrefix(e.address, "http://"), filepath.Join(e.root, "vault"), ext)
	if err := os.WriteFile(filepath.Join(e.home, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errb, err := runDetached(t, e)
	if err != nil {
		t.Fatalf("with extension_dir the relocated binary must start: %v (out %q err %q)", err, out, errb)
	}
	_ = pidFrom(t, out)
	waitHealthy(t, e)
	// A CLI-launched daemon leaves no tokenizer trace under the fake HOME's
	// ~/.cache: its dir is under the home (GO_TOKENIZER in the child's env).
	if _, err := os.Stat(filepath.Join(e.home, "data", "cache", "tokenizer")); err != nil {
		t.Errorf("the tokenizer cache dir is not under the home: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.fake, ".cache", "tokenizer")); !os.IsNotExist(err) {
		t.Errorf("a tokenizer cache dir exists under the fake HOME's ~/.cache (stat err = %v)", err)
	}
}

func TestLifecycleFreshHomeStartsOnTheDefaultBind(t *testing.T) {
	if l, err := net.Listen("tcp", "127.0.0.1:8787"); err == nil {
		_ = l.Close()
	} else {
		t.Skipf("127.0.0.1:8787 is taken (%v; `ss -ltnp | grep 8787` names the listener — usually the dev stack) — stop it to run the fresh-home default-bind test", err)
	}
	e := newLifecycleEnv(t, true)
	out, errb, err := runDetached(t, e)
	if err != nil {
		t.Fatalf("fresh-home start: %v (out %q err %q)", err, out, errb)
	}
	_ = pidFrom(t, out)
	if _, err := os.Stat(filepath.Join(e.home, "config.yaml")); err != nil {
		t.Fatalf("the daemon did not bootstrap its config in the fresh home: %v", err)
	}
	waitHealthy(t, e)
}

func TestLifecycleRefusesASecondDaemon(t *testing.T) {
	e := newLifecycleEnv(t, false)
	out, errb, err := runDetached(t, e)
	if err != nil {
		t.Fatalf("first start: %v (out %q err %q)", err, out, errb)
	}
	_ = pidFrom(t, out)
	waitHealthy(t, e)
	root2 := NewRootCmd()
	var ref bytes.Buffer
	root2.SetOut(&ref)
	root2.SetErr(&ref)
	root2.SetArgs([]string{"--address", e.address, "daemon", "start", "--home", e.home, "--daemon", e.bin})
	if err2 := root2.Execute(); !errors.Is(err2, errAlreadyListening) {
		t.Fatalf("a second start must refuse: %v (%s)", err2, ref.String())
	}
}
