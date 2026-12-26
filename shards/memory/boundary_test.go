package memory_test

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestBoundary enforces rule 6.2 for this shard: the FULL module's
// dependency closure imports zbot/zh and itself — never another shard,
// never agent-jk, never the old backend. Runs STANDALONE (GOWORK=off)
// so the check is the module's own go.mod; go list failing is a failure.
func TestBoundary(t *testing.T) {
	root, _ := os.Getwd()
	cmd := exec.Command("go", "list", "-deps", "-test", "./...")
	cmd.Dir = root // the test runs in the module root (shards/memory)
	cmd.Env = append(os.Environ(), "GOWORK=off")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list (GOWORK=off) failed — the module must resolve its own imports: %v\n%s", err, stderr.String())
	}
	for _, dep := range strings.Fields(string(out)) {
		if !strings.HasPrefix(dep, "zbot/") {
			continue
		}
		okZ := strings.HasPrefix(dep, "zbot/zh") && (len(dep) == len("zbot/zh") || strings.ContainsRune("/.", rune(dep[len("zbot/zh")])))
		okS := strings.HasPrefix(dep, "zbot/shard/memory") && (len(dep) == len("zbot/shard/memory") || strings.ContainsRune("/._[", rune(dep[len("zbot/shard/memory")])))
		if okZ || okS {
			continue
		}
		t.Fatalf("shard boundary violated — zh and itself only; offending dep: %s", dep)
	}
}
