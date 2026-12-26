package providers

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/config"
)

// `catalog:` travels config → provider → file → back, survives an edit
// that does not mention it, and never touches the fingerprints routing
// depends on.
func TestCatalogFieldTravelsAndSurvivesAnEdit(t *testing.T) {
	// config.yaml origin.
	set := New([]config.ProviderConfig{{Name: "zai", Type: "openai-compatible", BaseURL: "https://api.z.ai/api/coding/paas/v4", Catalog: "zai-coding-plan"}})
	p, err := set.Lookup("zai")
	if err != nil || p.Catalog != "zai-coding-plan" {
		t.Fatalf("config origin: %+v %v", p, err)
	}
	// file origin.
	dir := t.TempDir()
	path := filepath.Join(dir, "zai.yaml")
	if err := os.WriteFile(path, []byte("name: zai\ntype: openai-compatible\nbase_url: https://api.z.ai/api/coding/paas/v4\ncatalog: zai-coding-plan\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadProviderFile(path, "zai")
	if err != nil || loaded.Catalog != "zai-coding-plan" {
		t.Fatalf("file origin: %+v %v", loaded, err)
	}
	// round trip.
	raw, err := marshalProviderFile(loaded)
	if err != nil || !strings.Contains(string(raw), "catalog: zai-coding-plan\n") {
		t.Fatalf("marshalled file lacks the declaration:\n%s\n%v", raw, err)
	}
	if raw, err := marshalProviderFile(Provider{Name: "x", Type: "openai-compatible", BaseURL: "http://localhost:1/v1"}); err != nil || strings.Contains(string(raw), "catalog") {
		t.Fatalf("an undeclared provider must not gain the key:\n%s", raw)
	}
	// An edit that does not mention the declaration keeps it.
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.ProvidersDir, "zai.yaml"), []byte("name: zai\ntype: openai-compatible\nbase_url: https://api.z.ai/api/coding/paas/v4\nlocality: cloud\ncatalog: zai-coding-plan\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(paths, config.Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	newBase := "https://api.z.ai/api/paas/v4"
	edited, err := store.Update(context.Background(), "zai", ProviderPatch{BaseURL: &newBase})
	if err != nil {
		t.Fatal(err)
	}
	if edited.Catalog != "zai-coding-plan" {
		t.Fatalf("the edit dropped the declaration: %+v", edited)
	}
	after, err := os.ReadFile(filepath.Join(paths.ProvidersDir, "zai.yaml"))
	if err != nil || !strings.Contains(string(after), "catalog: zai-coding-plan") {
		t.Fatalf("file after edit:\n%s\n%v", after, err)
	}
}

// The declaration is not part of a provider's identity for routing.
func TestCatalogFieldIsNotInTheFingerprint(t *testing.T) {
	plain := Provider{Type: "openai-compatible", BaseURL: "https://api.z.ai/api/coding/paas/v4"}
	declared := plain
	declared.Catalog = "zai-coding-plan"
	if Fingerprint(plain) != Fingerprint(declared) || RoutingFingerprint(plain) != RoutingFingerprint(declared) {
		t.Fatal("catalog: changed a fingerprint")
	}
}
