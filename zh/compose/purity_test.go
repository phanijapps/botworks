package compose

import (
	"os/exec"
	"strings"
	"testing"
)

// TestPurity enforces the plate's boundary: this package — tests included
// (-test) — imports the standard library and nothing else — no harness package, no shard, no
// third-party module. The build fails the moment a violating import lands.
func TestPurity(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-test", ".").Output()
	if err != nil {
		t.Fatalf("go list -deps .: %v", err)
	}
	var offenders []string
	for _, dep := range strings.Fields(string(out)) {
		if dep == "." || dep == "zbot/zh/compose" || dep == "zbot/zh/compose.test" {
			continue
		}
		if strings.HasPrefix(dep, "zbot/zh/") {
			// Intra-module imports have no dot in their first segment, so
			// the stdlib rule below cannot see them — the most likely
			// violation needs its own guard.
			offenders = append(offenders, dep)
			continue
		}
		first := dep
		if i := strings.IndexByte(dep, '/'); i >= 0 {
			first = dep[:i]
		}
		if strings.Contains(first, ".") {
			offenders = append(offenders, dep)
		}
	}
	if len(offenders) > 0 {
		t.Fatalf("compose purity violated — stdlib only; offending deps: %s",
			strings.Join(offenders, ", "))
	}
}
