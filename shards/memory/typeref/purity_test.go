package typeref

import (
	"os/exec"
	"strings"
	"testing"
)

// TestPurity: this package imports the standard library, zbot/zh/domain,
// and its sibling textutil — nothing else from zbot. textutil's own
// third-party import (golang.org/x/text) is textutil's to justify and
// its own test to pin; here it is an allowed transitive.
func TestPurity(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-test", ".").Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}
	var offenders []string
	for _, dep := range strings.Fields(string(out)) {
		if dep == "." || strings.HasPrefix(dep, "zbot/shard/memory/typeref") || dep == "zbot/zh/domain" || strings.HasPrefix(dep, "zbot/shard/memory/textutil") || strings.HasPrefix(dep, "golang.org/x/text") {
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
		t.Fatalf("typeref purity violated — stdlib + domain + textutil only; offending deps: %s", strings.Join(offenders, ", "))
	}
}
