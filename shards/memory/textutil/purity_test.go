package textutil

import (
	"os/exec"
	"strings"
	"testing"
)

// TestPurity: this package imports the standard library, exactly one
// third-party module (golang.org/x/text — Unicode normalization, the
// package's whole purpose), and nothing from zbot. It lives in the
// memory shard rather than zh precisely because of that import: zh is
// stdlib-only by constitution, and a boundary that admits "whatever we
// need" is not one.
func TestPurity(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-test", ".").Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}
	var offenders []string
	for _, dep := range strings.Fields(string(out)) {
		if dep == "." || dep == "zbot/shard/memory/textutil" || dep == "zbot/shard/memory/textutil.test" || strings.HasPrefix(dep, "golang.org/x/text") {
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
		t.Fatalf("textutil purity violated — stdlib + golang.org/x/text only; offending deps: %s", strings.Join(offenders, ", "))
	}
}
