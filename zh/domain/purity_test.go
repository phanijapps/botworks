package domain

import (
	"os/exec"
	"strings"
	"testing"
)

// TestPurity enforces the kernel's boundary: this package — tests
// included — imports the standard library and nothing else. The build
// fails the moment a violating import lands.
//
// Two guards, because the obvious one is blind to the likeliest
// violation: an intra-zh import (zbot/zh/compose) has no dot in its
// first path segment, so the stdlib rule cannot see it.
func TestPurity(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-test", ".").Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}
	self := "zbot/zh/domain"
	var offenders []string
	for _, dep := range strings.Fields(string(out)) {
		if dep == "." || dep == self || dep == self+".test" {
			continue
		}
		if strings.HasPrefix(dep, "zbot/zh/") || strings.HasPrefix(dep, "zbot/shard/") {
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
		t.Fatalf("domain purity violated — stdlib only; offending deps: %s", strings.Join(offenders, ", "))
	}
}
