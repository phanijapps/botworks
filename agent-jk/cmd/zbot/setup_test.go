package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	c "zbot/daemon/apiclient"
)

// `zbot daemon setup` runs `zbotd --setup` as an attached child with the
// same spec `daemon start` uses (D-MR3, G1 P0): `--setup --home <h>` and
// the home's env; the child's output streams through and its status is
// the command's. A shell script stands in for the daemon binary.
func writeFakeZbotd(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "zbotd")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDaemonSetupRunsTheDaemonChild(t *testing.T) {
	bin := writeFakeZbotd(t, `echo "fake setup args: $*"; echo "ZBOT_HOME=$ZBOT_HOME GO_TOKENIZER=$GO_TOKENIZER"`)
	home := t.TempDir()
	root := rootCmd(func() API { return &fakeAPI{} })
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"daemon", "setup", "--daemon", bin, "--home", home})
	if err := root.Execute(); err != nil {
		t.Fatalf("setup: %v (out %q)", err, out.String())
	}
	got := out.String()
	for _, want := range []string{"fake setup args: --setup --home " + home, "ZBOT_HOME=" + home, "GO_TOKENIZER=" + filepath.Join(home, "data", "cache", "tokenizer")} {
		if !strings.Contains(got, want) {
			t.Fatalf("output lacks %q:\n%s", want, got)
		}
	}
}

// The documented bare command (no --home): the daemon resolves its own
// home; the child gets --setup and nothing else (G2 P1-1 — the start
// guard used to refuse it).
func TestDaemonSetupWithoutAHomeRunsTheChild(t *testing.T) {
	bin := writeFakeZbotd(t, `echo "fake setup args: $*"; echo "ZBOT_HOME=[$ZBOT_HOME]"`)
	root := rootCmd(func() API { return &fakeAPI{} })
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	t.Setenv("ZBOT_HOME", "") // nothing set: the child sees no home
	root.SetArgs([]string{"daemon", "setup", "--daemon", bin})
	if err := root.Execute(); err != nil {
		t.Fatalf("setup without --home: %v (out %q)", err, out.String())
	}
	if !strings.Contains(out.String(), "fake setup args: --setup\n") || !strings.Contains(out.String(), "ZBOT_HOME=[]") {
		t.Fatalf("the child must get --setup only: %q", out.String())
	}
}

func TestDaemonSetupPropagatesTheChildStatus(t *testing.T) {
	bin := writeFakeZbotd(t, `echo "boom" >&2; exit 3`)
	root := rootCmd(func() API { return &fakeAPI{} })
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"daemon", "setup", "--daemon", bin, "--home", t.TempDir()})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "status 3") || !strings.Contains(out.String(), "boom") {
		t.Fatalf("the child's failure must be ours with its status: %v (out %q)", err, out.String())
	}
}

func TestDaemonSetupRefusesAMissingBinary(t *testing.T) {
	root := rootCmd(func() API { return &fakeAPI{} })
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"daemon", "setup", "--daemon", filepath.Join(t.TempDir(), "nope"), "--home", t.TempDir()})
	if err := root.Execute(); err == nil {
		t.Fatal("a missing daemon binary must be refused before any child runs")
	}
}

var _ = context.Background

// `daemon status` reports the producer (D-E1): on with the model and the
// pending count; off with the contract's reason and the command to run;
// unknown when an older daemon omits the field.
func TestDaemonStatusReportsTheProducer(t *testing.T) {
	for _, tc := range []struct {
		name   string
		health *c.Health
		want   string
	}{
		{"on", &c.Health{Service: "zbotd", Status: "ok", Version: "dev", Memory: &c.MemoryHealth{Embeddings: c.MemoryEmbeddingsHealth{Producer: "on", Model: "BAAI/bge-small-en-v1.5", Pending: 12}}}, "memory embeddings on (BAAI/bge-small-en-v1.5) · 12 pending"},
		{"cold", &c.Health{Service: "zbotd", Status: "ok", Version: "dev", Memory: &c.MemoryHealth{Embeddings: c.MemoryEmbeddingsHealth{Producer: "off", Reason: "cold_cache", Model: "BAAI/bge-small-en-v1.5", Pending: 1049}}}, "memory embeddings off — cold_cache; run `zbot daemon setup`"},
		{"init failed", &c.Health{Service: "zbotd", Status: "ok", Version: "dev", Memory: &c.MemoryHealth{Embeddings: c.MemoryEmbeddingsHealth{Producer: "off", Reason: "init_failed", Model: "m"}}}, "off — init_failed; the model failed to load"},
		{"older daemon", &c.Health{Service: "zbotd", Status: "ok", Version: "dev"}, "memory embeddings: unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeAPI{health: tc.health}
			root := rootCmd(func() API { return f })
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&out)
			root.SetArgs([]string{"daemon", "status"})
			if err := root.Execute(); err != nil || !strings.Contains(out.String(), tc.want) {
				t.Fatalf("status: %v (out %q, want %q)", err, out.String(), tc.want)
			}
		})
	}
}
