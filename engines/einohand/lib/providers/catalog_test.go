package providers

import (
	"reflect"
	"sync"
	"testing"
)

func TestCatalogEmptyStart(t *testing.T) {
	snap := NewCatalog().Snapshot()
	if len(snap.Models) != 0 || len(snap.RefreshedAt) != 0 {
		t.Fatalf("fresh catalog must be empty: %+v", snap)
	}
}

func TestCatalogSetGetSnapshot(t *testing.T) {
	c := NewCatalog()
	c.Set("ollama", []Model{{ID: "b"}, {ID: "a"}})
	c.Set("zai", []Model{{ID: "glm"}})

	if models, _, ok := c.Get("ollama"); !ok || len(models) != 2 {
		t.Fatalf("Get: %+v ok=%v", models, ok)
	}
	if _, _, ok := c.Get("never"); ok {
		t.Fatal("unrefreshed provider must report ok=false")
	}

	snap := c.Snapshot()
	// Stable order: provider name first, then the provider's list order.
	want := []CatalogModel{{Provider: "ollama", ID: "b"}, {Provider: "ollama", ID: "a"}, {Provider: "zai", ID: "glm"}}
	if len(snap.Models) != 3 {
		t.Fatalf("want 3 entries, got %+v", snap.Models)
	}
	for i, w := range want {
		if !reflect.DeepEqual(snap.Models[i], w) {
			t.Fatalf("order: got %+v want %+v", snap.Models, want)
		}
	}
	if len(snap.RefreshedAt) != 2 || snap.RefreshedAt["zai"].IsZero() {
		t.Fatalf("timestamps: %+v", snap.RefreshedAt)
	}

	// A later Set replaces the entry (no accumulation).
	c.Set("ollama", []Model{{ID: "only"}})
	if models, _, _ := c.Get("ollama"); len(models) != 1 || models[0].ID != "only" {
		t.Fatalf("replacement: %+v", models)
	}
}

func TestCatalogConcurrentAccess(t *testing.T) {
	c := NewCatalog()
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(2)
		go func(i int) { defer wg.Done(); c.Set("p", []Model{{ID: "m"}}) }(i)
		go func() { defer wg.Done(); _ = c.Snapshot() }()
	}
	wg.Wait()
}

// Windows ride the entries: Set carries them, Snapshot reads them, and
// Lookup finds one entry for the limits resolution.
func TestCatalogCarriesWindows(t *testing.T) {
	c := NewCatalog()
	c.Set("ollama", []Model{{ID: "glm5", ContextWindow: 1048576}, {ID: "qwen3", ContextWindow: 40960}})
	c.Set("zai", []Model{{ID: "glm-5.3-flash"}})
	m, ok := c.Lookup("ollama", "qwen3")
	if !ok || m.ContextWindow != 40960 {
		t.Fatalf("Lookup: %+v %v", m, ok)
	}
	if _, ok := c.Lookup("ollama", "nope"); ok {
		t.Fatal("unknown model must miss")
	}
	if _, ok := c.Lookup("never", "x"); ok {
		t.Fatal("unknown provider must miss")
	}
	snap := c.Snapshot()
	for _, cm := range snap.Models {
		switch cm.ID {
		case "glm5":
			if cm.ContextWindow != 1048576 {
				t.Fatalf("snapshot window: %+v", cm)
			}
		case "glm-5.3-flash":
			if cm.ContextWindow != 0 {
				t.Fatalf("no window stays 0: %+v", cm)
			}
		}
	}
}

// An uncatalogued model still reaches the limits table: ModelOrID
// returns a bare entry carrying the id.
func TestCatalogModelOrID(t *testing.T) {
	c := NewCatalog()
	c.Set("ollama", []Model{{ID: "glm5", ContextWindow: 1048576}})
	if m := c.ModelOrID("ollama", "glm5"); m.ContextWindow != 1048576 {
		t.Fatalf("catalogued: %+v", m)
	}
	m := c.ModelOrID("zai", "llama3.1:8b")
	w, src := ResolveWindow(m, BuiltinLimits())
	if m.ID != "llama3.1:8b" || w != 131072 || src != WindowTable {
		t.Fatalf("uncatalogued must resolve through the table: %+v %d %s", m, w, src)
	}
}
