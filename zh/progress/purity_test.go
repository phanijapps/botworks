package progress

import (
	"os/exec"
	"strings"
	"testing"
)

// TestPurity enforces the kernel's boundary: this package — tests
// included — imports the standard library, zbot/zh/domain and nothing
// else. Intra-zh imports outside domain are caught explicitly (no dot
// in their first path segment).
func TestPurity(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-test", ".").Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}
	self := "zbot/zh/progress"
	var offenders []string
	for _, dep := range strings.Fields(string(out)) {
		if dep == "." || dep == self || dep == self+".test" || dep == "zbot/zh/domain" {
			continue
		}
		if strings.HasPrefix(dep, "zbot/") {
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
		t.Fatalf("progress purity violated — stdlib + domain only; offending deps: %s", strings.Join(offenders, ", "))
	}
}
