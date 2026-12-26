package providers

import (
	"context"
	"os"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/config"
)

// A create validates the declaration the same way an edit does.
func TestCreateValidatesTheCatalogName(t *testing.T) {
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(paths, config.Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	if _, err := store.Create(context.Background(), Provider{Name: "p", Type: "openai-compatible", BaseURL: "http://localhost:1/v1", Catalog: "a b"}, nil); err == nil || !strings.Contains(err.Error(), "catalog") {
		t.Fatalf("a create with an invalid catalog name: %v", err)
	}
	if _, err := store.Create(context.Background(), Provider{Name: "q", Type: "openai-compatible", BaseURL: "http://localhost:2/v1", Catalog: "zai"}, nil); err != nil {
		t.Fatalf("a valid declaration on create: %v", err)
	}
}
