package lib_test

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestLibBoundary enforces that every package under engines/einohand/lib/...
// stays strictly Eino-free and decoupled from shards, daemon, product, and
// the Eino-coupled engine driver — so daemon/server, daemon/chat, and
// agent-jk/wardtools can import einohand/lib/* without pulling in Eino.
func TestLibBoundary(t *testing.T) {
	dir, _ := os.Getwd()
	cmd := exec.Command("go", "list", "-deps", "-test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -deps failed: %v\n%s", err, stderr.String())
	}
	var offenders []string
	for _, dep := range strings.Fields(string(out)) {
		if strings.Contains(dep, "cloudwego/eino") {
			offenders = append(offenders, dep)
			continue
		}
		if !strings.HasPrefix(dep, "zbot/") {
			continue
		}
		if strings.HasPrefix(dep, "zbot/zh") || strings.HasPrefix(dep, "zbot/engine/einohand/lib") {
			continue
		}
		offenders = append(offenders, dep)
	}
	if len(offenders) > 0 {
		t.Fatalf("einohand/lib boundary violated — must be Eino-free and import only zbot/zh + einohand/lib/*; offenders: %s", strings.Join(offenders, ", "))
	}
}
