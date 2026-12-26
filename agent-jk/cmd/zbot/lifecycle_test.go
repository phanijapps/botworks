package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	c "zbot/daemon/apiclient"
)

func TestNormalizeHome(t *testing.T) {
	if got, _ := normalizeHome(""); got != "" {
		t.Fatalf("empty → %q", got)
	}
	if got, _ := normalizeHome("some/rel"); !filepath.IsAbs(got) || !strings.HasSuffix(got, "some/rel") {
		t.Fatalf("relative not absolutized: %q", got)
	}
	if _, err := normalizeHome("~/.zbot"); err == nil || !strings.Contains(err.Error(), "~") {
		t.Fatalf("~ must be refused: %v", err)
	}
}

func TestChildSpec(t *testing.T) {
	// with --home: the flag AND the env, and a log in detached mode only
	s := childSpecFor("/h", false)
	if strings.Join(s.args, " ") != "--home /h" || strings.Join(s.env, " ") != "ZBOT_HOME=/h GO_TOKENIZER=/h/data/cache/tokenizer" || s.logPath != "/h/zbotd.log" {
		t.Fatalf("detached spec = %+v", s)
	}
	s = childSpecFor("/h", true)
	if len(s.args) != 2 || s.logPath != "" {
		t.Fatalf("foreground spec = %+v (no log)", s)
	}
	// without --home: nothing is set — the daemon resolves its own home
	s = childSpecFor("", true)
	if len(s.args) != 0 || len(s.env) != 0 || s.logPath != "" {
		t.Fatalf("no-home spec = %+v (must be empty)", s)
	}
}

// A fake whose Health succeeds stands for "a daemon already answers".
type busyAPI struct{ fakeAPI }

func (b *busyAPI) Health(ctx context.Context) (*c.Health, error) {
	return &c.Health{Service: "zbotd", Status: "ok"}, nil
}

func TestDaemonStartRefusesABusyAddress(t *testing.T) {
	old := newHealthAPI
	newHealthAPI = func(string) (API, error) { return &busyAPI{}, nil }
	t.Cleanup(func() { newHealthAPI = old })
	root := rootCmd(func() API { return &fakeAPI{} })
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	self, err := os.Executable()
	if err != nil {
		t.Skip("no executable path")
	}
	root.SetArgs([]string{"--address", "http://127.0.0.1:1", "daemon", "start", "--foreground", "--home", t.TempDir(), "--daemon", self})
	err = root.Execute()
	if err == nil || !errors.Is(err, errAlreadyListening) {
		t.Fatalf("a busy address must refuse: %v", err)
	}
}

func TestDaemonStartUsageErrors(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want error
	}{
		{"detached needs a home", []string{"daemon", "start"}, errDetachedNeedsHome},
		{"tilde home", []string{"daemon", "start", "--foreground", "--home", "~/x"}, nil},
		{"bad address", []string{"--address", "::::", "daemon", "start", "--foreground", "--home", "/h"}, nil},
	}
	for _, tc := range cases {
		root := rootCmd(func() API { return &fakeAPI{} })
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs(tc.args)
		err := root.Execute()
		var u usageError
		if err == nil || !errors.As(err, &u) {
			t.Errorf("%s: want a usage error, got %v", tc.name, err)
			continue
		}
		if tc.want != nil && !errors.Is(err, tc.want) {
			t.Errorf("%s: want %v, got %v", tc.name, tc.want, err)
		}
	}
	// a missing binary names the build command
	root := rootCmd(func() API { return &fakeAPI{} })
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"--address", "http://127.0.0.1:1", "daemon", "start", "--foreground", "--home", "/h", "--daemon", "/nonexistent/zbotd"})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "task build:agent-jk") {
		t.Fatalf("a missing --daemon must name the build command: %v", err)
	}
}

func TestAppendedLogShowsOnlyThisRun(t *testing.T) {
	p := filepath.Join(t.TempDir(), logName)
	if err := os.WriteFile(p, []byte("old one\nold two\nnew one\nnew two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := appendedLog(p, int64(len("old one\nold two\n")))
	if strings.Contains(got, "old one") || !strings.Contains(got, "new two") || !strings.Contains(got, "earlier runs") {
		t.Fatalf("appendedLog = %q", got)
	}
	if appendedLog("", 0) == "" {
		t.Fatal("no log in the foreground")
	}
}

func TestStatusUnreachableIsExitOne(t *testing.T) {
	root := rootCmd(func() API { return &fakeAPI{err: &transportError{addr: "http://x", err: errors.New("refused")}} })
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"daemon", "status"})
	err := root.Execute()
	var te *transportError
	if !errors.As(err, &te) {
		t.Fatalf("status unreachable → %v", err)
	}
}

func TestWindowsMessageIsStable(t *testing.T) {
	if !strings.Contains(errDetachedUnsupported.Error(), "--foreground") {
		t.Fatal("the Windows message must point at --foreground")
	}
}

func TestFailureMessageShapes(t *testing.T) {
	if got := exitedMsg(2, "http://a", "tail\n"); got != "zbotd exited with status 2 before answering at http://a\ntail\n" {
		t.Fatalf("exitedMsg = %q", got)
	}
	if got := timeoutMsg(42, "http://a", 15*time.Second, ""); !strings.Contains(got, "zbotd 42 has not answered at http://a within 15s; it is still running (no log: the daemon ran in the foreground)") {
		t.Fatalf("foreground timeoutMsg = %q", got)
	}
	if got := timeoutMsg(42, "http://a", 15*time.Second, "/h/zbotd.log"); !strings.HasSuffix(got, "(log: /h/zbotd.log)") {
		t.Fatalf("detached timeoutMsg = %q", got)
	}
}

// A child that exits at once: the detached path reports the exit with the
// lines it appended — end to end, without a daemon (the test binary itself
// refuses the unknown --home flag and exits 2).
func TestDaemonStartReportsAnEarlyExit(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Skip("no executable path")
	}
	home := t.TempDir()
	root := rootCmd(func() API { return &fakeAPI{} })
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"--address", "http://127.0.0.1:1", "daemon", "start", "--home", home, "--daemon", self, "--timeout", "5s"})
	err = root.Execute()
	if err == nil || !strings.Contains(err.Error(), "zbotd exited with status 2 before answering at http://127.0.0.1:1") {
		t.Fatalf("an early exit must be reported with its status: %v", err)
	}
	if !strings.Contains(err.Error(), "this run") {
		t.Fatalf("the report carries the appended log lines: %v", err)
	}
	if _, serr := os.Stat(filepath.Join(home, logName)); serr != nil {
		t.Fatalf("the detached log must exist under the home: %v", serr)
	}
}

func TestDaemonStop(t *testing.T) {
	// 202, then health stops answering → exit 0, "no longer answering".
	f := &fakeAPI{health: &c.Health{Service: "zbotd", Status: "ok"}, healthAfter: &transportError{addr: "http://fake", err: errors.New("refused")}}
	root := rootCmd(func() API { return f })
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"daemon", "stop", "--timeout", "2s"})
	if err := root.Execute(); err != nil || !strings.Contains(out.String(), "no longer answering") {
		t.Fatalf("stop: %v (out %q)", err, out.String())
	}
	// a daemon that keeps answering → exit 1 after the timeout.
	f2 := &fakeAPI{health: &c.Health{Service: "zbotd", Status: "ok"}}
	root2 := rootCmd(func() API { return f2 })
	root2.SetOut(&bytes.Buffer{})
	root2.SetErr(&bytes.Buffer{})
	root2.SetArgs([]string{"daemon", "stop", "--timeout", "120ms"})
	if err := root2.Execute(); err == nil || !strings.Contains(err.Error(), "still answering") {
		t.Fatalf("a daemon that keeps answering must fail: %v", err)
	}
	// 401 surfaces as the typed error (the token hint is the message).
	f3 := &fakeAPI{shutdownErr: &APIError{Status: 401, Code: "unauthorized", Message: "missing or wrong bearer token (server.api_token)"}}
	root3 := rootCmd(func() API { return f3 })
	root3.SetOut(&bytes.Buffer{})
	root3.SetErr(&bytes.Buffer{})
	root3.SetArgs([]string{"daemon", "stop"})
	err := root3.Execute()
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 401 {
		t.Fatalf("401 must surface: %v", err)
	}
}
