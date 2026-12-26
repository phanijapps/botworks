package engine_test

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestBoundary enforces rule 6.2 for this shard: the FULL module's
// dependency closure imports zbot/zh and itself — never another shard,
// never the product, never the old backend. A reach through an intermediary
// counts, because go list -deps is transitive.
//
// It runs the module STANDALONE (GOWORK=off) so the check is the module's
// own go.mod, not what a workspace happens to resolve for it — a module
// that cannot resolve its own imports has a boundary the gate could only
// verify by accident. go list failing is a FAILURE, not an empty pass.
func TestBoundary(t *testing.T) {
	root, _ := os.Getwd() // the test runs in the module root (shards/engine)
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
		// Same allow-regex as the enforcing gate: the root package,
		// sub-packages, the external _test package, and go list's
		// bracketed variants.
		okZ := strings.HasPrefix(dep, "zbot/zh") && (len(dep) == len("zbot/zh") || dep[len("zbot/zh")] == '/' || dep[len("zbot/zh")] == '.')
		okS := strings.HasPrefix(dep, "zbot/shard/engine") && (len(dep) == len("zbot/shard/engine") || strings.ContainsRune("/._[", rune(dep[len("zbot/shard/engine")])))
		if okZ || okS {
			continue
		}
		offenders = append(offenders, dep)
	}
	if len(offenders) > 0 {
		t.Fatalf("shard boundary violated — zh and itself only; offending deps: %s", strings.Join(offenders, ", "))
	}
}
