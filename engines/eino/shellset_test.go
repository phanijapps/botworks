package eino

import (
	"testing"
	"zbot/shard/engine/wardtest"
)

// TestWardToolSetIncludesShell: the hosted plane offers shell
// (root and child shapes).
func TestWardToolSetIncludesShell(t *testing.T) {
	host := (&wardtest.Provider{}).NewHost()
	set := wardToolSet(runInput{wardHost: host, isChild: true})
	found := ""
	for _, tl := range set {
		if tl.Def().Name == "shell" {
			found = "yes"
			// The def must convert to eino's parameter shape cleanly.
			p := paramsOneOfFromJSON(tl.Def().ParamsJSON)
			if p == nil {
				t.Fatal("shell params failed to convert")
			}
		}
	}
	if found == "" {
		names := make([]string, 0, len(set))
		for _, tl := range set {
			names = append(names, tl.Def().Name)
		}
		t.Fatalf("shell missing from hosted set: %v", names)
	}
}

// TestRestrictiveAllowlistGovernsWardPlane (final-review P2-7): a
// non-empty agent allowlist filters the ward plane (shell drops);
// nil keeps everything.
func TestRestrictiveAllowlistGovernsWardPlane(t *testing.T) {
	host := (&wardtest.Provider{}).NewHost()
	allow := []string{"read"}
	filtered := filterWardTools(wardToolSet(runInput{wardHost: host, isChild: true}), allow)
	for _, tl := range filtered {
		if tl.Def().Name != "read" {
			t.Fatalf("restrictive allowlist leaked %q", tl.Def().Name)
		}
	}
	if len(filtered) != 1 {
		t.Fatalf("want exactly read, got %d", len(filtered))
	}
	all := filterWardTools(wardToolSet(runInput{wardHost: host, isChild: true}), nil)
	found := 0
	for _, tl := range all {
		if tl.Def().Name == "shell" {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("nil allowlist must keep shell, found %d", found)
	}
}
