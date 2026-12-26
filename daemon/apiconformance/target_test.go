package apiconformance

import "testing"

// TestTargetNames (30): one product target — "product-hand", the name the
// second build had (23), maps to it; anything else is the daemon.
func TestTargetNames(t *testing.T) {
	for env, want := range map[string]string{"product": "product", "product-hand": "product", "": "daemon", "nonsense": "daemon"} {
		t.Setenv("ZBOT_CONFORMANCE_TARGET", env)
		if got := Target(); got != want {
			t.Fatalf("Target() with %q = %q, want %q", env, got, want)
		}
	}
}
