// Package sidecar runs the product binary for the Karta window and owns its
// lifetime: start it with the home the operator chose, wait until it answers
// the contract's GET /healthz, and take it down — SIGTERM, a grace period,
// SIGKILL — when the window closes. Plain Go: no cgo, no Wails, so every
// line of it is tested headless (sidecar_test.go drives it with a fake
// product; conformance_test.go drives it with the real one).
package sidecar

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"zbot/daemon/apiclient"
)

// DefaultAddress is the product's default `server.address`
// (shards/engine/config/defaults.go). The product's address comes from
// <home>/config.yaml only — it has no flag or env for it; karta's `-address`
// / ZBOT_ADDRESS override where the SHELL polls, and must match that config.
const DefaultAddress = "127.0.0.1:8787"

// Defaults for Spec.
const (
	DefaultTimeout  = 90 * time.Second
	StopGrace       = 10 * time.Second
	killWait        = 5 * time.Second // how long Stop waits for the reap after a SIGKILL before giving up with an error
	pollInterval    = 250 * time.Millisecond
	probeTimeout    = 2 * time.Second // one /healthz attempt: a hanging connect must not stall the loop
	productBinName  = "agent-jk"
	binNotFoundHint = "build it with `task build:desktop`, or pass -daemon PATH"
)

// Spec is everything Start needs to know about the product.
type Spec struct {
	ConnectorTicket string        // one desktop launch ticket, scoped to connector management
	Bin             string        // the product binary; "" = Resolve beside the shell's executable
	Home            string        // passed to the product as -home (the shell's -home)
	Address         string        // host:port the product will listen on; "" = DefaultAddress
	Dir             string        // the product's working directory; "" = the shell's cwd
	Timeout         time.Duration // readiness deadline; 0 = DefaultTimeout
	Output          io.Writer     // the product's combined output is copied here (os.Stderr); nil = tail only. Written from two goroutines (stdout and stderr): it must be safe for concurrent use
	TailN           int           // output lines kept for the error; 0 = 40
}

// Sidecar is one running product. Start it, WaitReady, and always Stop it.
type Sidecar struct {
	spec     Spec
	cmd      *exec.Cmd
	child    childLifetime
	tail     *tail
	done     chan struct{} // closed once the child has exited and been reaped
	waitErr  error
	mu       sync.Mutex // guards waitErr and stopErr
	stopOnce sync.Once
	stopErr  error
}

// Resolve names the product binary: an explicit path as given (a bare name
// is looked up on PATH), else the product beside the shell's own executable
// — `desktop/bin/agent-jk` next to `desktop/bin/karta`, the same side-by-side
// convention the CLI uses for the daemon.
func Resolve(explicit, exe string) string {
	explicit = strings.TrimSpace(explicit)
	if explicit != "" {
		return explicit
	}
	name := productBinName
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(filepath.Dir(exe), name)
}

// Start launches the product. The binary must exist and be executable; a
// missing one is the one error every operator will hit first, so it says
// what to do about it.
func Start(spec Spec) (*Sidecar, error) {
	if spec.Address == "" {
		spec.Address = DefaultAddress
	}
	if spec.Timeout <= 0 {
		spec.Timeout = DefaultTimeout
	}
	if strings.TrimSpace(spec.Home) == "" {
		return nil, errors.New("sidecar: no home given for the product (pass -home)")
	}
	bin := spec.Bin
	if bin == "" {
		return nil, fmt.Errorf("sidecar: no product binary given and none to resolve: %s", binNotFoundHint)
	}
	if !filepath.IsAbs(bin) && !strings.Contains(bin, string(filepath.Separator)) {
		found, err := exec.LookPath(bin)
		if err != nil {
			return nil, fmt.Errorf("sidecar: product binary %q not found on PATH: %s", bin, binNotFoundHint)
		}
		bin = found
	}
	info, err := os.Stat(bin)
	switch {
	case err != nil:
		return nil, fmt.Errorf("sidecar: product binary %s not found: %s", bin, binNotFoundHint)
	case !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode()&0o111 == 0) || (runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(bin), ".exe")):
		return nil, fmt.Errorf("sidecar: %s is not an executable file: %s", bin, binNotFoundHint)
	}
	s := &Sidecar{spec: spec, tail: newTail(spec.TailN), done: make(chan struct{})}
	s.cmd = exec.Command(bin, "-home", spec.Home)
	if err := s.child.prepare(s.cmd); err != nil {
		s.child.close()
		return nil, fmt.Errorf("sidecar: prepare product lifetime: %w", err)
	}
	s.cmd.Dir = spec.Dir
	s.cmd.WaitDelay = killWait
	if spec.ConnectorTicket != "" {
		s.cmd.Env = append(s.cmd.Environ(), "KARTA_DESKTOP_CONNECTOR_TICKET="+spec.ConnectorTicket)
	}
	s.cmd.Stdout = s.sink()
	s.cmd.Stderr = s.sink()
	if err := s.cmd.Start(); err != nil {
		s.child.close()
		return nil, fmt.Errorf("sidecar: starting %s: %w", bin, err)
	}
	if err := s.child.started(s.cmd); err != nil {
		stopErr := s.child.force(s.cmd.Process)
		waitErr := s.cmd.Wait()
		s.child.close()
		return nil, errors.Join(err, stopErr, waitErr)
	}
	go func() {
		err := s.cmd.Wait()
		s.child.close()
		s.mu.Lock()
		s.waitErr = err
		s.mu.Unlock()
		close(s.done)
	}()
	return s, nil
}

// sink is where the product's output goes: the tail (always) and the
// operator's writer when there is one.
func (s *Sidecar) sink() io.Writer {
	if s.spec.Output == nil {
		return s.tail
	}
	return io.MultiWriter(s.tail, s.spec.Output)
}

// WaitReady polls GET /healthz through the generated client until the product
// answers 200, and returns its address. It returns an error — after stopping
// the product — when the deadline passes or the product exits first; the
// error carries the product's last output lines.
func (s *Sidecar) WaitReady(ctx context.Context) (string, error) {
	deadline := time.NewTimer(s.spec.Timeout)
	defer deadline.Stop()
	client, err := apiclient.NewClient("http://" + s.spec.Address)
	if err != nil {
		return "", s.failed(fmt.Errorf("sidecar: %w", err))
	}
	for {
		probe, cancel := context.WithTimeout(ctx, probeTimeout)
		resp, err := client.GetHealth(probe)
		cancel()
		if err == nil {
			_ = resp.Body.Close()
			proof := sha256.Sum256([]byte(s.spec.ConnectorTicket))
			owned := s.spec.ConnectorTicket == "" || resp.Header.Get("X-Karta-Desktop-Proof") == hex.EncodeToString(proof[:])
			if resp.StatusCode == 200 && owned {
				return s.spec.Address, nil
			}
		}
		select {
		case <-s.done:
			return "", fmt.Errorf("the product exited before it was ready (%v): %s", s.exitStatus(), s.tail.String())
		case <-ctx.Done():
			return "", s.failed(fmt.Errorf("waiting for the product was cancelled: %w", ctx.Err()))
		case <-deadline.C:
			return "", s.failed(fmt.Errorf("the product did not answer /healthz on %s within %s%s: %s", s.spec.Address, s.spec.Timeout, s.addressHint(), s.tail.String()))
		case <-time.After(pollInterval):
		}
	}
}

// Stop ends the product: SIGTERM, up to StopGrace, then SIGKILL; it returns
// once the child has been reaped. Calling it again is a no-op.
func (s *Sidecar) Stop() error {
	s.stopOnce.Do(func() {
		select {
		case <-s.done:
			return // already gone (it exited on its own)
		default:
		}
		if err := s.child.terminate(s.cmd.Process); err != nil && !errors.Is(err, os.ErrProcessDone) {
			s.stopErr = errors.Join(s.stopErr, s.child.force(s.cmd.Process))
		}
		select {
		case <-s.done:
		case <-time.After(StopGrace):
			// Out of grace: kill, and wait for the reap so no zombie is left —
			// but not forever: a kill that fails (EPERM) leaves the child
			// alive, and the error must say so rather than hang every caller.
			s.stopErr = errors.Join(s.stopErr, s.child.force(s.cmd.Process))
			select {
			case <-s.done:
			case <-time.After(killWait):
				s.stopErr = errors.Join(s.stopErr, fmt.Errorf("the product is still running after SIGKILL (pid %d)", s.cmd.Process.Pid))
			}
		}
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopErr
}

// kill ends the product outright; "already done" is not an error here.
func kill(p *os.Process) error {
	if err := p.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("kill: %w", err)
	}
	return nil
}

// failed is how WaitReady returns: the product is stopped first (a product
// that could not come up must not linger), and a stop failure is joined
// into the error rather than discarded.
func (s *Sidecar) failed(err error) error {
	if stopErr := s.Stop(); stopErr != nil {
		return errors.Join(err, fmt.Errorf("and stopping the product failed: %w", stopErr))
	}
	return err
}

// listeningOn is the daemon's own startup line ("... listening on
// <host:port> ..." — daemon/boot/boot.go) — the one place the product says
// where it actually is. The host may be empty (":8787") or a bracketed
// IPv6 loopback ("[::1]:8787"); both are legal server.address values.
var listeningOn = regexp.MustCompile(`listening on (\[[^\]]+\]|[0-9A-Za-z.\-]*)(:[0-9]+)?`)

// addressHint explains the commonest failure: the shell polls one address,
// the product listens on another — the product's address comes from
// server.address in <home>/config.yaml, never from this shell. When the
// product's output says where it is listening, the error says so.
func (s *Sidecar) addressHint() string {
	m := listeningOn.FindStringSubmatch(s.tail.String())
	if m == nil {
		return ""
	}
	listening := m[1] + m[2]
	if listening == s.spec.Address {
		return ""
	}
	return fmt.Sprintf(" — the product is listening on %s, not %s: pass -address %s to karta, or set server.address in %s/config.yaml to %s",
		listening, s.spec.Address, listening, s.spec.Home, s.spec.Address)
}

// exitStatus describes how the product ended, from the Wait error
// ("exit status 3", "signal: terminated").
func (s *Sidecar) exitStatus() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waitErr == nil {
		return "exit status 0"
	}
	return s.waitErr.Error()
}
