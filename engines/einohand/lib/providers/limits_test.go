package providers

import (
	"os"
	"path/filepath"
	"testing"

	"zbot/engine/einohand/lib/modelsdev"

	"gopkg.in/yaml.v3"
)

// The resolution chain: file → discovered → catalog → table →
// catalog-min → fallback, each step with the later sources populated,
// and the source reported alongside.
func TestResolveWindowChain(t *testing.T) {
	limits := NewLimits(builtinLimits, []limitEntry{{prefix: "deepseek-v4", window: 163840}})
	bound := Model{ID: "anything", CatalogScope: modelsdev.ScopeBound, CatalogContext: 1000000, CatalogOutput: 131072}
	cases := []struct {
		name string
		m    Model
		want int
		src  WindowSource
	}{
		{"the file outranks a provider report, the catalog and the table", Model{ID: "deepseek-v4.1-flash", ContextWindow: 999, CatalogScope: modelsdev.ScopeBound, CatalogContext: 999}, 163840, WindowFile},
		{"the provider's own report outranks the catalog", Model{ID: "glm5:latest", ContextWindow: 1048576, CatalogScope: modelsdev.ScopeBound, CatalogContext: 999}, 1048576, WindowOllama},
		{"the bound catalog outranks the residual table", Model{ID: "llama3.1:8b", CatalogScope: modelsdev.ScopeBound, CatalogContext: 999000}, 999000, WindowCatalog},
		{"the residual table", Model{ID: "llama3.1:8b"}, 131072, WindowTable},
		{"the residual table outranks a cross minimum", Model{ID: "llama3.1:8b", CatalogScope: modelsdev.ScopeCross, CatalogContextMin: 999000}, 131072, WindowTable},
		{"the cross minimum", Model{ID: "anything", CatalogScope: modelsdev.ScopeCross, CatalogContextMin: 131072}, 131072, WindowCatalogMin},
		{"a bound match that declares no limit lends nothing", Model{ID: "glm-5v-turbo", CatalogScope: modelsdev.ScopeBound}, DefaultContextWindow, WindowFallback},
		{"nobody declares a window", Model{ID: "mystery"}, 128000, WindowFallback},
	}
	for _, c := range cases {
		w, src := ResolveWindow(c.m, limits)
		if w != c.want || src != c.src {
			t.Errorf("%s: %+v: got %d/%s want %d/%s", c.name, c.m, w, src, c.want, c.src)
		}
	}
	if w, r, src := Resolve(bound, limits); w != 1000000 || r != 0 || src != WindowCatalog {
		t.Fatalf("Resolve(bound) = %d %d %s", w, r, src)
	}
	if _, src := ResolveWindow(Model{ID: "x"}, nil); src != WindowFallback {
		t.Fatal("a nil table still resolves to the fallback")
	}
	if _, src := ResolveWindow(Model{ID: "llama3.1:8b"}, nil); src != WindowFallback {
		t.Fatal("a nil table has no residual rows")
	}
}

// The file is strict, overrides the built-in table, and accepts the
// documented glob form; an absent file is an empty table.
func TestLimitsFileOverridesBuiltIn(t *testing.T) {
	dir := t.TempDir()
	if entries, err := LoadLimitsFile(dir); err != nil || entries != nil {
		t.Fatalf("absent file: %v %v", entries, err)
	}
	file := filepath.Join(dir, LimitsFileName)
	raw := "models:\n  \"glm-5.3*\": 200000\n  \"gpt-x*\": 400000\n  \"bad\": 0\n"
	if err := os.WriteFile(file, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := LoadLimitsFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	limits := NewLimits(builtinLimits, entries)
	if w, ok := limits.Lookup("glm-5.3-flash"); !ok || w != 200000 {
		t.Fatalf("file must override built-in: %d %v", w, ok)
	}
	if w, ok := limits.Lookup("gpt-x-1"); !ok || w != 400000 {
		t.Fatalf("glob form matches as a prefix: %d %v", w, ok)
	}
	if _, ok := limits.Lookup("bad"); ok {
		t.Fatal("a non-positive window is dropped")
	}
	// Unknown key → strict error (the table is user-edited; silent
	// typos would hide a mistyped prefix).
	if err := os.WriteFile(file, []byte("modelz:\n  a: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadLimitsFile(dir); err == nil {
		t.Fatal("unknown key must fail strictly")
	}
	// Longest prefix wins when two entries overlap.
	l2 := NewLimits([]limitEntry{{prefix: "glm", window: 1000}, {prefix: "glm-5", window: 2000}}, nil)
	if w, _ := l2.Lookup("glm-5.3"); w != 2000 {
		t.Fatalf("longest prefix wins: %d", w)
	}
	// The YAML glob form decodes as written.
	var f limitsFile
	if err := yaml.Unmarshal([]byte(raw), &f); err != nil || f.Models["glm-5.3*"].window != 200000 {
		t.Fatalf("yaml shape: %v %v", f, err)
	}
}

// The limits table shares config/providers/ without entering the
// provider namespace: its stem is reserved and its file is skipped by
// the provider loader; the store serves the merged table.
func TestModelLimitsStemReserved(t *testing.T) {
	if ValidManagedName(LimitsStem) {
		t.Fatal("model_limits must not be a valid provider name")
	}
	s, _, paths := newTestStore(t)
	if err := os.WriteFile(filepath.Join(paths.ProvidersDir, LimitsFileName), []byte("models:\n  \"zz-*\": 123000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Reload(); err != nil {
		t.Fatalf("the limits file must not break the provider reload: %v", err)
	}
	if files, errs := loadProviderFiles(paths.ProvidersDir); len(errs) != 0 || len(files) != 0 {
		t.Fatalf("limits file leaked into the provider set: %v %v", files, errs)
	}
	if w, ok := s.Limits().Lookup("zz-1"); !ok || w != 123000 {
		t.Fatalf("store serves the file table: %d %v", w, ok)
	}
	// A broken table keeps the last good one serving.
	if err := os.WriteFile(filepath.Join(paths.ProvidersDir, LimitsFileName), []byte("nope: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = s.Reload()
	if w, ok := s.Limits().Lookup("zz-1"); !ok || w != 123000 {
		t.Fatalf("last good table must keep serving after a broken edit: %d %v", w, ok)
	}
}

// TestBuiltinLimitsPerModel: the residual table holds only local
// families and embedding models — every cloud row is the catalog's now
// (shards/engine/modelsdev). TestResidualTableStaysLocal keeps it that
// way against the pin. Each row names the source the number came from.
func TestBuiltinLimitsPerModel(t *testing.T) {
	cases := []struct {
		model, source string
		window        int
	}{
		{"qwen3.5:397b-cloud", "HF Qwen3.5-397B-A17B card: 262144 native", 262144},
		{"gpt-oss:latest", "OpenAI gpt-oss model card 131072", 131072},
		{"llama3.1:8b", "Meta Llama 3.1 128K", 131072},
		{"llama3.2:3b", "Meta Llama 3.2 128K", 131072},
		{"qwen3:32b", "Ollama tag metadata", 40960},
		{"bge-large:latest", "embedding model: 512", 512},
		{"mxbai-embed-large:latest", "embedding model: 512", 512},
		{"nomic-embed-text:latest", "embedding model: 2048 (its only catalog match is below the run floor)", 2048},
		{"snowflake-arctic-embed:latest", "embedding model: 512", 512},
	}
	l := BuiltinLimits()
	for _, c := range cases {
		w, ok := l.Lookup(c.model)
		if !ok || w != c.window {
			t.Errorf("%s: got %d (found=%v), want %d [%s]", c.model, w, ok, c.window, c.source)
		}
	}
	// Ollama-discovered windows still beat the table for the same model.
	if m := (Model{ID: "glm-5.3:cloud", ContextWindow: 1048576}); true {
		if w, src := ResolveWindow(m, l); w != 1048576 || src != WindowOllama {
			t.Fatalf("discovered window must win: %d %v", w, src)
		}
	}
	// A user file override beats a MORE SPECIFIC built-in entry.
	file := []limitEntry{{prefix: "llama3.1", window: 123456}}
	if w, ok := NewLimits(builtinLimits, file).Lookup("llama3.1:8b"); !ok || w != 123456 {
		t.Fatalf("user override did not shadow the specific built-in entry: %d %v", w, ok)
	}
	// No cloud model is the table's any more.
	for _, gone := range []string{"glm-5.3", "minimax-m2.7", "gemini-3-flash-preview", "qwen3-vl"} {
		if _, ok := l.Lookup(gone); ok {
			t.Fatalf("%s is still in the residual table — it is the catalog's", gone)
		}
	}
}

// TestLimitsFileStructuredEntry: a file entry may be a bare window or carry
// its own output reserve; the glob form and the bare-prefix form both match.
func TestLimitsFileStructuredEntry(t *testing.T) {
	dir := t.TempDir()
	raw := "models:\n  \"glm-5.3*\": {window: 1048576, reserve_output: 32000}\n  \"qwen3:32b\": 40960\n"
	if err := os.WriteFile(filepath.Join(dir, LimitsFileName), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := LoadLimitsFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	l := NewLimits(builtinLimits, entries)
	if w, r, fromFile := l.lookupEntry("glm-5.3-flash"); w != 1048576 || r != 32000 || !fromFile {
		t.Fatalf("structured entry: %d %d %v", w, r, fromFile)
	}
	if w, r, fromFile := l.lookupEntry("qwen3:32b"); w != 40960 || r != 0 || !fromFile {
		t.Fatalf("bare entry: %d %d %v", w, r, fromFile)
	}
}

// TestResolveOrderIsFileProviderTableDefault pins the single chain.
func TestResolveOrderIsFileProviderTableDefault(t *testing.T) {
	file := []limitEntry{{prefix: "glm-5.3", window: 999999, reserve: 11111}}
	l := NewLimits(builtinLimits, file)
	// 1. file wins, and carries its reserve.
	if w, r, src := Resolve(Model{ID: "glm-5.3-flash", ContextWindow: 1048576}, l); w != 999999 || r != 11111 || src != WindowFile {
		t.Fatalf("file: %d %d %v", w, r, src)
	}
	// 2. provider-reported beats table (ollama-only model not in file).
	if w, r, src := Resolve(Model{ID: "llama3.1:8b", ContextWindow: 131072}, l); w != 131072 || r != 0 || src != WindowOllama {
		t.Fatalf("provider: %d %d %v", w, r, src)
	}
	// 3. the residual table for a local family with no file entry.
	if w, _, src := Resolve(Model{ID: "llama3.2:3b"}, l); w != 131072 || src != WindowTable {
		t.Fatalf("table: %d %v", w, src)
	}
	// 4. the 128K default.
	if w, _, src := Resolve(Model{ID: "totally-unknown"}, l); w != DefaultContextWindow || src != WindowFallback {
		t.Fatalf("default: %d %v", w, src)
	}
	if DefaultContextWindow != 128000 || DefaultReserveTokens != 64000 {
		t.Fatalf("defaults drifted: %d %d", DefaultContextWindow, DefaultReserveTokens)
	}
}
