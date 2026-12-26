// Package apiconformance is the client conformance suite: the REAL daemon,
// built fresh and started in a throwaway home, driven through the
// generated client (zbot/daemon/apiclient + its sse decoder) by one scenario
// per manifest id. It is test infrastructure like shards/engine/
// contracttest — the fixture and the driver are NON-test files so that
// cmd/zbot's tests can run the same scenarios through the same transport.
// It runs only with ZBOT_CONFORMANCE=1 (task test:conformance / :product), so the
// budget gate never pays for a build.
package apiconformance

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// Daemon is a real zbotd started by the suite.
type Daemon struct {
	tb       testing.TB
	root     string // the temp root everything lives under
	home     string // ZBOT_HOME
	fakeHome string // the fake HOME — for ~/.lbdb (the official extensions) only; the caches follow the home
	address  string // http://127.0.0.1:<port>
	cmd      *exec.Cmd
	logPath  string
	done     chan error // the process's Wait result

	mu         sync.Mutex
	streams    []context.CancelFunc
	openStream bool // a stream was left open at some point (shutdown then exits 1)
}

var (
	buildOnce sync.Once
	binary    string
	buildErr  error
)

// optIn reports whether the suite was requested.
func optIn() bool { return os.Getenv("ZBOT_CONFORMANCE") == "1" }

// Target is which binary the suite drives: "daemon" (default — zbotd, no
// vault) or "product" (agent-jk, the vault bound). Set ZBOT_CONFORMANCE_TARGET.
func Target() string {
	switch t := os.Getenv("ZBOT_CONFORMANCE_TARGET"); t {
	case "product", "product-hand":
		return "product" // "product-hand" was the second build's name (23); there is one product now (30)
	}
	return "daemon"
}

// DaemonDir is the daemon module's directory (daemon/), resolved from this
// source file (not the working directory): the daemon is built there and
// started there. The vendored LadybugDB driver is reached through the
// module's replace directives, not a cwd-relative walk (04).
func DaemonDir() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("apiconformance: cannot locate daemon/ (runtime.Caller)")
	}
	return filepath.Abs(filepath.Join(filepath.Dir(file), ".."))
}

// BuildDaemon builds the daemon binary once for the caller (the CLI's
// conformance-driven tests, which live in the product module — 09; the
// donor's CLI used the same entry). A tracked artifact is never used: it
// may be stale.
func BuildDaemon(ctx context.Context, tb testing.TB) (string, error) {
	tb.Helper()
	return buildDaemon(ctx, tb)
}

func buildDaemon(ctx context.Context, tb testing.TB) (string, error) {
	buildOnce.Do(func() {
		daemonDir, err := DaemonDir()
		if err != nil {
			buildErr = err
			return
		}
		dir, err := os.MkdirTemp("", "apiconformance-bin-")
		if err != nil {
			buildErr = err
			return
		}
		binary = filepath.Join(dir, "zbotd")
		// The REAL new binary, built fresh — never a tracked artifact (it may
		// be stale). GOWORK=off: the module's own replaces must resolve,
		// which is what shipping means. Two targets (08): the daemon
		// (daemon/cmd/zbotd — no vault) and the product (agent-jk — the
		// vault bound, so the ward scenarios run).
		cmd := exec.CommandContext(ctx, "go", "build", "-o", binary, "./cmd/zbotd")
		cmd.Dir = daemonDir
		if Target() == "product" {
			tags := []string{}
			cmd = exec.CommandContext(ctx, "go", "build", "-o", binary, ".")
			cmd.Dir = filepath.Join(daemonDir, "..", "agent-jk")
			{ // the run bridge's client beside the product (20), as task build:agent-jk ships it
				client := exec.CommandContext(ctx, "go", "build", "-o", filepath.Join(filepath.Dir(binary), "karta-bridge"), "./cmd/karta") // beside the product, where the shell tool looks
				client.Dir, client.Env = cmd.Dir, append(os.Environ(), "CGO_ENABLED=1", "GOWORK=off")
				// Model the desktop distribution's namesake executable. It must
				// never be selected as the script bridge client.
				if err := os.WriteFile(filepath.Join(filepath.Dir(binary), "karta"), []byte("#!/bin/sh\nexit 97\n"), 0o755); err != nil {
					buildErr = err
					return
				}
				if out, err := client.CombinedOutput(); err != nil {
					buildErr = fmt.Errorf("apiconformance: go build (karta client): %w\n%s", err, out)
					return
				}
			}
			// With the UI built (task build:ui ran), drive the product AS
			// SHIPPED — the UI embedded — so the suite is the structural
			// proof the SPA's catch-all shadows no contract route. Without
			// a dist, untagged (the headless product): both are honest
			// configurations; which one ran is in the suite's log line.
			if _, err := os.Stat(filepath.Join(cmd.Dir, "ui", "dist", "index.html")); err == nil {
				tags = append(tags, "embedui")
			} else {
				tb.Logf("apiconformance: %s target built WITHOUT a UI (no ui/dist — run task build:ui for the shipped shape)", Target())
			}
			if len(tags) > 0 {
				cmd.Args = append(cmd.Args[:4], append([]string{"-tags", strings.Join(tags, ",")}, cmd.Args[4:]...)...)
				tb.Logf("apiconformance: %s target built with -tags %s", Target(), strings.Join(tags, ","))
			}
		}
		cmd.Env = append(os.Environ(), "CGO_ENABLED=1", "GOWORK=off")
		out, err := cmd.CombinedOutput()
		if err != nil {
			buildErr = fmt.Errorf("apiconformance: go build (%s): %w\n%s", Target(), err, out)
		}
	})
	if buildErr != nil {
		tb.Helper()
		tb.Fatalf("%v", buildErr)
	}
	return binary, nil
}

// StartDaemon builds the daemon if needed and starts it in a throwaway
// environment per design D-L2: a temp ZBOT_HOME with config.yaml from
// testdata, a temp fake HOME seeded with the operator's ~/.lbdb (the
// embedded core's official-extension location — the documented
// `task setup:alaya` prerequisite), a temp XDG cache, cwd = daemon/ (07),
// a free loopback port (three attempts). It fails the test when /healthz
// does not answer.
func StartDaemon(ctx context.Context, tb testing.TB) *Daemon {
	return startDaemonWithConfig(ctx, tb, nil)
}

func startDaemonWithConfig(ctx context.Context, tb testing.TB, configure func(home, config string) (string, error)) *Daemon {
	tb.Helper()
	bin, err := buildDaemon(ctx, tb)
	if err != nil {
		tb.Fatal(err)
	}
	daemonDir, err := DaemonDir()
	if err != nil {
		tb.Fatal(err)
	}
	lbdb := LbdbDir()
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		d := &Daemon{tb: tb}
		if err := d.start(ctx, bin, daemonDir, lbdb, configure); err != nil {
			lastErr = err
			d.kill()
			continue // kill() removed the attempt's root
		}
		return d
	}
	tb.Fatalf("apiconformance: the daemon did not answer /healthz in three attempts: %v", lastErr)
	return nil
}

func (d *Daemon) start(ctx context.Context, bin, daemonDir, lbdb string, configure func(home, config string) (string, error)) error {
	root, err := os.MkdirTemp("", "apiconformance-")
	if err != nil {
		return err
	}
	d.root = root
	d.home = filepath.Join(root, "zbot")
	fakeHome := filepath.Join(root, "home")
	d.fakeHome = fakeHome
	vault := filepath.Join(root, "vault")
	cache := filepath.Join(root, "cache")
	for _, dir := range []string{d.home, fakeHome, vault, cache} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if err := seedFakeHome(fakeHome, lbdb); err != nil {
		return err
	}
	port, err := freePort()
	if err != nil {
		return err
	}
	d.address = fmt.Sprintf("http://127.0.0.1:%d", port)
	tmpl, err := os.ReadFile(filepath.Join(filepath.Dir(mustFile()), "testdata", "config.yaml"))
	if err != nil {
		return err
	}
	cfg := strings.NewReplacer("__ADDRESS__", strings.TrimPrefix(d.address, "http://"), "__VAULT_ROOT__", vault).Replace(string(tmpl))
	if configure != nil {
		cfg, err = configure(d.home, cfg)
		if err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(d.home, "config.yaml"), []byte(cfg), 0o600); err != nil {
		return err
	}
	d.logPath = filepath.Join(root, "zbotd.log")
	log, err := os.Create(d.logPath)
	if err != nil {
		return err
	}
	// The memory seed (memory-browse): the real distillation path, into the
	// fresh fixture home, before the daemon starts — once per fixture.
	seedEnv := []string{"HOME=" + fakeHome, "ZBOT_HOME=" + d.home, "XDG_CACHE_HOME=" + cache,
		"GO_TOKENIZER=" + filepath.Join(d.home, "data", "cache", "tokenizer")}
	seedPath, err := filepath.Abs(filepath.Join(filepath.Dir(mustFile()), "testdata", "memory-seed.json"))
	if err != nil {
		return err
	}
	seed := exec.Command(bin, "-home", d.home, "-seed-memory", seedPath)
	seed.Dir = daemonDir
	seed.Env = append(os.Environ(), seedEnv...)
	if out, err := seed.CombinedOutput(); err != nil {
		return fmt.Errorf("seed the fixture's memory: %w\n%s", err, out)
	}
	cmd := exec.Command(bin, "-home", d.home)
	cmd.Dir = daemonDir
	cmd.Env = append(os.Environ(),
		"HOME="+fakeHome, "ZBOT_HOME="+d.home, "XDG_CACHE_HOME="+cache,
		// the tokenizer library creates its cache dir at package init from
		// GO_TOKENIZER — under the throwaway home, never the operator's ~/.cache
		"GO_TOKENIZER="+filepath.Join(d.home, "data", "cache", "tokenizer"),
	)
	cmd.Stdout, cmd.Stderr = log, log
	setProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	d.cmd = cmd
	// The exit watcher: an early exit is reported at once, not after the
	// 15 s health timeout (ProcessState is only set by Wait).
	d.done = make(chan error, 1)
	go func() {
		err := cmd.Wait()
		d.done <- err
	}()
	return d.waitHealthy(ctx, d.tb)
}

func (d *Daemon) waitHealthy(ctx context.Context, tb testing.TB) error {
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		res, err := http.Get(d.address + "/healthz")
		if err == nil {
			if _, err := io.Copy(io.Discard, res.Body); err != nil {
				tb.Logf("apiconformance: draining /healthz: %v", err)
			}
			if err := res.Body.Close(); err != nil {
				tb.Logf("apiconformance: closing /healthz: %v", err)
			}
			if res.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case err := <-d.done:
			return fmt.Errorf("the daemon exited early: %w\n%s", err, d.logTail())
		default:
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for /healthz:\n%s", d.logTail())
}

func (d *Daemon) logTail() string {
	b, err := os.ReadFile(d.logPath)
	if err != nil {
		return "(no daemon log: " + err.Error() + ")"
	}
	lines := strings.Split(string(b), "\n")
	if len(lines) > 20 {
		lines = lines[len(lines)-20:]
	}
	return strings.Join(lines, "\n")
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func mustFile() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		panic("apiconformance: runtime.Caller failed")
	}
	return file
}

// Address is the daemon's base URL.
func (d *Daemon) Address() string { return d.address }

// Home is the throwaway ZBOT_HOME.
func (d *Daemon) Home() string { return d.home }

// VaultRoot is the throwaway ward vault (a ward is a directory under it).
func (d *Daemon) VaultRoot() string { return filepath.Join(d.root, "vault") }

// track registers a stream's cancel so Stop can end it before SIGTERM
// (http.Server.Shutdown does not cancel request contexts).
func (d *Daemon) track(cancel context.CancelFunc) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.streams = append(d.streams, cancel)
	d.openStream = true
}

// cleanup removes the daemon's temp root (the fake HOME with the copied
// extensions included).
func (d *Daemon) cleanup() error {
	if d.root == "" {
		return nil
	}
	return os.RemoveAll(d.root)
}

// Cleanup removes the built daemon binary's directory — call once when
// the process is done with the suite (TestMain does).
func Cleanup() {
	if dir := filepath.Dir(binary); strings.HasPrefix(filepath.Base(dir), "apiconformance-bin-") {
		_ = os.RemoveAll(dir)
	}
}

func (d *Daemon) kill() {
	if d.cmd != nil && d.cmd.Process != nil {
		if err := killGroup(d.cmd.Process.Pid); err != nil {
			d.tb.Logf("apiconformance: SIGKILL: %v", err)
		}
		if _, err := d.cmd.Process.Wait(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			d.tb.Logf("apiconformance: wait after SIGKILL: %v", err)
		}
		if err := d.cleanup(); err != nil {
			d.tb.Logf("apiconformance: removing %s: %v", d.root, err)
		}
	}
}

// Stop ends every tracked stream, sends SIGTERM, waits up to 15 s, then
// kills. Exit status 1 is accepted only when a stream was left open (the
// daemon's Shutdown then times out — design D-L2, finding G1 #10).
func (d *Daemon) Stop(ctx context.Context) {
	d.tb.Helper()
	d.mu.Lock()
	cancels := append([]context.CancelFunc(nil), d.streams...)
	d.mu.Unlock()
	for _, c := range cancels {
		c()
	}
	if d.cmd == nil || d.cmd.Process == nil {
		return
	}
	if err := killGroup(d.cmd.Process.Pid); err != nil {
		d.tb.Logf("apiconformance: SIGTERM: %v", err)
	}
	if d.done == nil {
		d.kill()
		return
	}
	select {
	case err := <-d.done:
		if err != nil {
			d.tb.Logf("apiconformance: the daemon's wait: %v", err)
		}
	case <-time.After(15 * time.Second):
		d.kill()
		d.tb.Errorf("apiconformance: the daemon did not stop on SIGTERM within 15 s; killed")
	case <-ctx.Done():
		d.kill()
		return
	}
	st := d.cmd.ProcessState
	if st == nil {
		return
	}
	if code := st.ExitCode(); code != 0 && (code != 1 || !d.openStream) {
		d.tb.Errorf("apiconformance: the daemon exited %d:\n%s", code, d.logTail())
	}
	if err := d.cleanup(); err != nil {
		d.tb.Logf("apiconformance: removing %s: %v", d.root, err)
	}
}

// ErrNoLbdb is returned by SeedFakeHome when ~/.lbdb/extension is absent.
var ErrNoLbdb = errors.New("apiconformance: ~/.lbdb/extension is absent — run `task setup:alaya` once (the daemon's embedded core loads its official extensions from there)")

// LbdbDir is the operator's official-extension directory.
func LbdbDir() string {
	realHome, _ := os.UserHomeDir()
	return filepath.Join(realHome, ".lbdb")
}

func seedFakeHome(fakeHome, lbdb string) error {
	if err := os.MkdirAll(filepath.Join(fakeHome, ".lbdb"), 0o755); err != nil {
		return err
	}
	if err := os.CopyFS(filepath.Join(fakeHome, ".lbdb"), os.DirFS(lbdb)); err != nil {
		return fmt.Errorf("copy ~/.lbdb: %w", err)
	}
	return nil
}

// UiPrefsFiles names the daemon's preferences files under a home — the
// document and the write-order counter. The one place outside
// internal/{uiprefs,server} allowed to name them (rule 5.5a′): tests
// elsewhere assert through these paths instead of writing the literals.
func UiPrefsFiles(home string) (doc, epoch string) {
	return filepath.Join(home, "ui", "appearance.yaml"), filepath.Join(home, "ui", "ui.epoch")
}

// SeedFakeHome copies the operator's ~/.lbdb into fakeHome — the embedded
// core loads its official fts extension from there, so a daemon started
// under HOME=fakeHome needs it. It skips the test (with the setup message)
// when the directory is absent; the copy is a copy, never the original.
func SeedFakeHome(ctx context.Context, tb testing.TB, fakeHome string) {
	tb.Helper()
	lbdb := LbdbDir()
	if st, err := os.Stat(filepath.Join(lbdb, "extension")); err != nil || !st.IsDir() {
		tb.Skip(ErrNoLbdb.Error())
	}
	if err := seedFakeHome(fakeHome, lbdb); err != nil {
		tb.Fatal(err)
	}
}

// VendoredExtensionsDir is where the LadybugDB extensions live in the
// repo — third_party/ladybug-ext, gitignored, vendored by task setup:alaya,
// which the vendored driver replace still points at. Tests that move the
// binary away from its build home (the CLI's lifecycle scenarios) copy
// them from here.
func VendoredExtensionsDir() (string, error) {
	d, err := DaemonDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "..", "third_party", "ladybug-ext"), nil
}
