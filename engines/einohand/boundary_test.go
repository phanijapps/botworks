package einohand_test

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestBoundary enforces rule 6.6 for this engine (the second): the FULL module's
// dependency closure imports zbot/zh, the capability shards
// (zbot/shard/*) and itself — never the daemon, never the product, never
// another engine. A reach through an intermediary counts, because
// go list -deps is transitive. (The shard's rule 6.2 is the mirror image: a
// shard may not reach an engine; both together are what makes engines
// replaceable.)
//
// It runs the module STANDALONE (GOWORK=off) so the check is the module's
// own go.mod, not what a workspace happens to resolve for it. go list
// failing is a FAILURE, not an empty pass.
func TestBoundary(t *testing.T) {
	root, _ := os.Getwd() // the test runs in the module root (engines/einohand)
	cmd := exec.Command("go", "list", "-deps", "-test", "./...")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=1") // eino is cgo
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -deps (GOWORK=off) failed — the module must resolve its own imports: %v\n%s", err, stderr.String())
	}
	var offenders []string
	for _, dep := range strings.Fields(string(out)) {
		if !strings.HasPrefix(dep, "zbot/") {
			continue
		}
		// go list prints a package with in-package tests as "pkg [pkg.test]";
		// Fields splits that into "pkg" (checked) and "[pkg.test]" (no
		// "zbot/" prefix, skipped) — the bracketed token never reaches under.
		if okZ := under("zbot/zh", dep); okZ {
			continue
		}
		// every capability shard: zbot/shard/<name>/… (the name is not ours to list)
		if strings.HasPrefix(dep, "zbot/shard/") {
			continue
		}
		if okE := under("zbot/engine/einohand", dep); okE {
			continue
		}
		offenders = append(offenders, dep)
	}
	if len(offenders) > 0 {
		t.Fatalf("engine boundary violated — zh, the shards and itself only; offending deps: %s", strings.Join(offenders, ", "))
	}
}

// under reports whether dep is prefix itself or a sub-package / test
// variant of it (never a longer name that merely starts with it).
func under(prefix, dep string) bool {
	if !strings.HasPrefix(dep, prefix) {
		return false
	}
	rest := dep[len(prefix):]
	if rest == "" {
		return true
	}
	switch rest[0] {
	case '/', '.', '_':
		return true
	}
	return false
}
