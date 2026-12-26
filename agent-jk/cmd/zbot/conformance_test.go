package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	c "zbot/daemon/apiclient"
	"zbot/daemon/apiconformance"
)

// The CLI passes the client conformance suite twice over (cli-foundation
// tasks 3.2): the manifest's scenarios through the suite's driver (the
// same generated client + sse decoder this CLI uses), and then the CLI's
// OWN commands end to end through its wrapper against the throwaway
// daemon. Each test skips itself unless ZBOT_CONFORMANCE=1 is set (task
// test:conformance) — there is deliberately NO TestMain early exit: the
// package's unit tests must run under `task test` (cli-lifecycle G1 #12).
func optIn() bool { return os.Getenv("ZBOT_CONFORMANCE") == "1" }

func requireOptIn(t *testing.T) {
	t.Helper()
	if !optIn() {
		t.Skip("set ZBOT_CONFORMANCE=1 to run against a real daemon (task test:cli)")
	}
}

func TestConformanceSuite(t *testing.T) {
	requireOptIn(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	d := apiconformance.StartDaemon(ctx, t)
	t.Cleanup(func() { d.Stop(ctx) })
	driver, err := apiconformance.NewDriver(d)
	if err != nil {
		t.Fatal(err)
	}
	apiconformance.RunAll(ctx, t, driver)
}

func TestCommandsAgainstTheThrowawayDaemon(t *testing.T) {
	requireOptIn(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	d := apiconformance.StartDaemon(ctx, t)
	t.Cleanup(func() { d.Stop(ctx) })

	// An unknown id is the typed 404 before any stream (contract-parity).
	wroot := NewRootCmd()
	var wout, werr bytes.Buffer
	wroot.SetOut(&wout)
	wroot.SetErr(&werr)
	wroot.SetArgs([]string{"--address", d.Address(), "sessions", "watch", "no-such-session"})
	if err := wroot.Execute(); err == nil || !strings.Contains(err.Error(), "not_found") {
		t.Fatalf("watch <unknown> must be the typed 404: %v", err)
	}
	// A session to show and watch, created through the typed client.
	api, err := newGenAPI(d.Address())
	if err != nil {
		t.Fatal(err)
	}
	title := "cli conformance"
	created, err := api.(*genAPI).typed.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Title: &title})
	if err != nil || created.JSON201 == nil {
		t.Fatalf("create: %v", err)
	}

	run := func(args ...string) (string, string, error) {
		root := NewRootCmd()
		var out, errb bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&errb)
		root.SetArgs(append([]string{"--address", d.Address()}, args...))
		err := root.Execute()
		return out.String(), errb.String(), err
	}

	if out, _, err := run("health"); err != nil || !strings.Contains(out, "service zbotd · status ok") {
		t.Fatalf("health: %q %v", out, err)
	}
	// health.memory-embeddings: a fresh home → the producer is off, the
	// reason code and the command are on the status line (memory-recall-embeddings)
	if out, _, err := run("daemon", "status"); err != nil || !strings.Contains(out, "memory embeddings off — cold_cache; run `zbot daemon setup`") {
		t.Fatalf("daemon status memory line: %q %v", out, err)
	}
	if out, _, err := run("sessions", "list"); err != nil || !strings.Contains(out, created.JSON201.Id) {
		t.Fatalf("sessions list: %q %v", out, err)
	}
	if out, _, err := run("wards", "list"); err != nil || !strings.Contains(out, "NAME") {
		t.Fatalf("wards list: %q %v", out, err)
	}
	if out, _, err := run("prefs", "get"); err != nil || !strings.Contains(out, "\"epoch\"") {
		t.Fatalf("prefs get: %q %v", out, err)
	}
	if out, _, err := run("sessions", "show", created.JSON201.Id); err != nil || !strings.Contains(out, "type research") {
		t.Fatalf("sessions show: %q %v", out, err)
	}
	if _, _, err := run("sessions", "show", "no-such-session"); err == nil || !strings.Contains(err.Error(), "not_found") {
		t.Fatalf("an unknown id must be the typed 404: %v", err)
	}
	// Agent CRUD via CLI against the real throwaway daemon.
	agentDir := t.TempDir()
	if out, _, err := run("agents", "create", "cli-coder", "--folder", agentDir, "--description", "CLI created agent", "--prompt", "Be concise.", "--max-steps", "12"); err != nil || !strings.Contains(out, "agent $cli-coder") {
		t.Fatalf("agents create: %q %v", out, err)
	}
	if out, _, err := run("agents", "list"); err != nil || !strings.Contains(out, "$cli-coder") {
		t.Fatalf("agents list: %q %v", out, err)
	}
	if out, _, err := run("agents", "show", "cli-coder"); err != nil || !strings.Contains(out, "Be concise.") {
		t.Fatalf("agents show: %q %v", out, err)
	}
	if out, _, err := run("agents", "update", "cli-coder", "--description", "Updated CLI agent"); err != nil || !strings.Contains(out, "Updated CLI agent") || !strings.Contains(out, "Be concise.") {
		t.Fatalf("agents update: %q %v", out, err)
	}
	if out, _, err := run("agents", "delete", "cli-coder"); err != nil || !strings.Contains(out, "deleted agent $cli-coder") {
		t.Fatalf("agents delete: %q %v", out, err)
	}
	if _, _, err := run("agents", "show", "cli-coder"); err == nil || !strings.Contains(err.Error(), "not_found") {
		t.Fatalf("deleted agent must return 404: %v", err)
	}
	// watch on a quiet session: the stream opens, nothing arrives, the hint
	// is printed, Ctrl-C (a cancelled context) ends it with 130 semantics.
	root := NewRootCmd()
	wout, werrb := bytes.Buffer{}, bytes.Buffer{}
	root.SetOut(&wout)
	root.SetErr(&werrb)
	root.SetArgs([]string{"--address", d.Address(), "sessions", "watch", created.JSON201.Id})
	wctx, wcancel := context.WithTimeout(context.Background(), 6*time.Second) // the idle hint fires at 2 s; leave room under -race
	defer wcancel()
	root.SetContext(wctx)
	err = root.ExecuteContext(wctx)
	if !errors.Is(err, errInterrupted) {
		t.Fatalf("watch must end interrupted on Ctrl-C, got %v (out %q err %q)", err, wout.String(), werrb.String())
	}
	if !strings.Contains(werrb.String(), "stream open, no events yet") {
		t.Fatalf("watch must explain an idle stream, got %q", werrb.String())
	}
}
